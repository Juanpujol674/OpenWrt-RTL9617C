#!/bin/bash
#
# 基于 P3TERX/Actions-OpenWrt 模板改造
# File name: diy-part1.sh
# Description: RTL9617C OpenWrt DIY script part 1（在 feeds update 之前运行，cwd = openwrt 根目录）
#
# 本仓库（Actions-OpenWrt-RTL9617C）用途：
#   把 lyq1996/rtl9617c-openwrt（默认 refactor 分支）编成固件，内置常用插件组合：
#     - RTL9617C 全套原生 PON / PE / QoS-v2 / FXS / WFO（来自 feeds/rtl9617c）
#     - luci-app-frpc + frpc（官方 luci / packages feed）
#     - luci-app-zerotier（官方 OpenWrt luci 缺此包，从 immortalwrt/luci 稀疏拉取）+ zerotier（官方 packages feed）
#     - gecoosac + luci-app-gecoosac（laipeng668/luci-app-gecoosac）
#

set -o pipefail

echo "=========================================="
echo "拉取可选插件 (diy-part1.sh - RTL9617C)"
echo "=========================================="

# 修复 crysister/rtl9617c-immortalwrt 上游 image/Makefile 中的包名拼写错误：
# net/conntrack-tools 只产出 conntrack / conntrackd，没有名为 conntrack-tools 的包，
# 在 PER_DEVICE_ROOTFS=y 下会导致最后 apk 组装 rootfs 报 "conntrack-tools (no such package)"。
IMG_MK="target/linux/rtl9617c/image/Makefile"
if [ -f "$IMG_MK" ] && grep -qw 'conntrack-tools' "$IMG_MK"; then
  sed -i 's/\bconntrack-tools\b/conntrack/g' "$IMG_MK"
  echo "✅ 已修正 $IMG_MK 中的 conntrack-tools -> conntrack"
fi

PKG_DIR="package/custom"
mkdir -p "$PKG_DIR"

clone() {  # clone <url> <dir> [branch]
  local url="$1" dir="$2" br="$3"
  [ -d "$dir" ] && { echo "已存在，跳过: $dir"; return 0; }
  echo "--- git clone $url -> $dir ---"
  if [ -n "$br" ]; then
    git clone --depth 1 -b "$br" "$url" "$dir" 2>&1 | tail -3
  else
    git clone --depth 1 "$url" "$dir" 2>&1 | tail -3
  fi
  if [ -d "$dir" ]; then
    echo "✅ 克隆成功: $dir"
    return 0
  fi
  echo "::error::克隆失败: $url"
  return 1
}

# ---------------------------------------------------------
# FTTR feeds（设备：天邑 TYFZA1 / RTL9617C）
#
# 1) fengUi/PonWRT-TYFZA1-FTTR：只保留 tyfza1-fttr-olt（当前默认关闭，
#    留着方便切换）。它与下面两个包都会装 luci-app-fttr.json，不能同时开；
#    其余 4 个目录要么不是独立 OpenWrt 包，要么与新 feed 同名，全部清掉。
# 2) LazuliKao/openwrt-fttr @ feat/tianyi-tyfza1：Rust 后端 + TYFZA1 FPGA 驱动
# 3) crysister/luci-app-rtl9617c-fttr @ package：配套 LuCI 控制中心
# 这两个分支正是 crysister/rtl9617c-packages 里的子模块指向版本。
# ---------------------------------------------------------
FTTR_FEED="${GITHUB_WORKSPACE:-$PWD}/fttr-feed"
if [ ! -d "$FTTR_FEED" ]; then
  if ! clone https://github.com/fengUi/PonWRT-TYFZA1-FTTR.git "$FTTR_FEED" main; then
    echo "::error::FTTR feed 源码拉取失败"
    exit 1
  fi
fi
if [ -d "$FTTR_FEED/fttr" ]; then
  rm -rf "$FTTR_FEED/fttr/luci-app-fttr-src" \
         "$FTTR_FEED/fttr/tyfza1-fttr-ni" \
         "$FTTR_FEED/fttr/luci-app-fttr" \
         "$FTTR_FEED/fttr/openwrt-fttr"
  if ! grep -q 'src-link fttr ' feeds.conf.default; then
    echo "src-link fttr $FTTR_FEED/fttr" >> feeds.conf.default
    echo "✅ 已追加 FTTR feed: $FTTR_FEED/fttr"
  fi
  echo "   FTTR 可用包: $(find "$FTTR_FEED/fttr" -mindepth 1 -maxdepth 1 -type d -printf '%f ' 2>/dev/null)"
else
  echo "::error::$FTTR_FEED/fttr 不存在，FTTR feed 未添加"
  exit 1
fi

FTTR_CORE_FEED="${GITHUB_WORKSPACE:-$PWD}/fttr_core-feed"
# 上游 rtl9617c-packages 已把 openwrt-fttr 子模块分支从 feat/tianyi-tyfza1
# 切到 main（TYFZA1 优化已合入 main 并带安全加固），这里跟随保持一致。
if ! clone https://github.com/LazuliKao/openwrt-fttr.git "$FTTR_CORE_FEED" main; then
  echo "::error::openwrt-fttr (main) 拉取失败"
  exit 1
fi
if [ -f "$FTTR_CORE_FEED/fttr/Makefile" ] && [ -f "$FTTR_CORE_FEED/tyfza1-cane-fpga/Makefile" ]; then
  if ! grep -q 'src-link fttr_core ' feeds.conf.default; then
    echo "src-link fttr_core $FTTR_CORE_FEED" >> feeds.conf.default
    echo "✅ 已追加 FTTR core feed: $FTTR_CORE_FEED"
  fi
else
  echo "::error::openwrt-fttr 缺少 fttr/Makefile 或 tyfza1-cane-fpga/Makefile"
  exit 1
fi

FTTR_LUCI_FEED="${GITHUB_WORKSPACE:-$PWD}/fttr_luci-feed"
if ! clone https://github.com/crysister/luci-app-rtl9617c-fttr.git "$FTTR_LUCI_FEED" package; then
  echo "::error::luci-app-rtl9617c-fttr (package) 拉取失败"
  exit 1
fi
if [ -f "$FTTR_LUCI_FEED/Makefile" ]; then
  if ! grep -q 'src-link fttr_luci ' feeds.conf.default; then
    echo "src-link fttr_luci $FTTR_LUCI_FEED" >> feeds.conf.default
    echo "✅ 已追加 FTTR LuCI feed: $FTTR_LUCI_FEED"
  fi
else
  echo "::error::$FTTR_LUCI_FEED/Makefile 不存在"
  exit 1
fi

# ---------------------------------------------------------
# IPK/APK 安装器 feed（dhxdltx/IPK-installer）
# 顶层就是标准 OpenWrt 包目录，直接 src-git 接入即可；feed 名只能用 \w，
# 用下划线不用连字符，否则 scripts/feeds 解析 feeds.conf.default 会报语法错。
# 三个包：luci-app-pkg-installer -> pkg-installer -> pkg-installer-apk。
# ---------------------------------------------------------
if ! grep -q 'src-git ipk_installer ' feeds.conf.default; then
  echo "src-git ipk_installer https://github.com/dhxdltx/IPK-installer.git" >> feeds.conf.default
  echo "✅ 已追加 IPK 安装器 feed: ipk_installer"
fi

# ---------------------------------------------------------
# 插件开关
# ---------------------------------------------------------
ADD_GECOOSAC=true       # gecoosac + luci-app-gecoosac：集客 AC 控制器（JS 增强版）
ADD_ZEROTIER_LUCI=true  # luci-app-zerotier（若上游 feeds 已用 immortalwrt/luci 则自动跳过防撞车）

ADD_PASSWALL2=false     # luci-app-passwall2
ADD_OPENCLASH=false     # luci-app-openclash ⚠ 依赖 Ruby/Rust，编译极慢
ADD_MOSDNS=false        # luci-app-mosdns
ADD_LUCKY=false         # luci-app-lucky（DDNS + socat）

USES_IMMORTAL_LUCI=false
if [ -f feeds.conf.default ] && grep -qi 'immortalwrt/luci' feeds.conf.default; then
  USES_IMMORTAL_LUCI=true
  echo "ℹ️ 检测到上游 feeds 使用 immortalwrt/luci（自带 zerotier LuCI）"
fi

# ---------------------------------------------------------
# luci-app-zerotier（官方 OpenWrt luci 无此包，从 immortalwrt/luci 稀疏拉取）
# ⚠ 必须将 Makefile 里的 `include ../../luci.mk` 改为 `include $(TOPDIR)/feeds/luci/luci.mk`
# ---------------------------------------------------------
if [ "$ADD_ZEROTIER_LUCI" = "true" ]; then
  if [ "$USES_IMMORTAL_LUCI" = "true" ]; then
    echo "⏭️ 跳过 clone luci-app-zerotier（immortalwrt/luci feed 已自带，避免重名包冲突）"
  else
    ZT_TMP="$(mktemp -d)/immortal-luci"
    echo "--- sparse clone immortalwrt/luci applications/luci-app-zerotier ---"
    if git clone --depth 1 --filter=blob:none --sparse -b master https://github.com/immortalwrt/luci "$ZT_TMP" 2>&1 | tail -3 \
       && git -C "$ZT_TMP" sparse-checkout set applications/luci-app-zerotier \
       && [ -f "$ZT_TMP/applications/luci-app-zerotier/Makefile" ]; then
      rm -rf "$PKG_DIR/luci-app-zerotier"
      cp -r "$ZT_TMP/applications/luci-app-zerotier" "$PKG_DIR/luci-app-zerotier"
      sed -i 's|include \.\./\.\./luci\.mk|include $(TOPDIR)/feeds/luci/luci.mk|' "$PKG_DIR/luci-app-zerotier/Makefile"
      if grep -q '\.\./\.\./luci\.mk' "$PKG_DIR/luci-app-zerotier/Makefile"; then
        echo "::error::luci-app-zerotier Makefile 里的 ../../luci.mk 替换失败"
        exit 1
      fi
      echo "✅ 已就绪: luci-app-zerotier（luci.mk 路径已修正）"
    else
      echo "::error::luci-app-zerotier 拉取失败"
      rm -rf "$ZT_TMP"
      exit 1
    fi
    rm -rf "$ZT_TMP"
  fi
fi

# ---------------------------------------------------------
# passwall2
# ---------------------------------------------------------
if [ "$ADD_PASSWALL2" = "true" ]; then
  clone https://github.com/Openwrt-Passwall/openwrt-passwall2 "$PKG_DIR/openwrt-passwall2" main
  clone https://github.com/xiaorouji/openwrt-passwall-packages "$PKG_DIR/openwrt-passwall-packages" main
fi

# ---------------------------------------------------------
# openclash
# ---------------------------------------------------------
if [ "$ADD_OPENCLASH" = "true" ]; then
  echo "::warning::OpenClash 会触发 Ruby/Rust 编译，耗时极长"
  clone https://github.com/vernesong/OpenClash "$PKG_DIR/OpenClash" master
  mv "$PKG_DIR/OpenClash/luci-app-openclash" "$PKG_DIR/luci-app-openclash" 2>/dev/null
  rm -rf "$PKG_DIR/OpenClash"
fi

# ---------------------------------------------------------
# mosdns
# ---------------------------------------------------------
if [ "$ADD_MOSDNS" = "true" ]; then
  MD_TMP="$(mktemp -d)/mosdns"
  if clone https://github.com/sbwml/luci-app-mosdns "$MD_TMP" v5 \
     && [ -f "$MD_TMP/luci-app-mosdns/Makefile" ]; then
    rm -rf "$PKG_DIR/luci-app-mosdns" "$PKG_DIR/geo2txt"
    cp -r "$MD_TMP/luci-app-mosdns" "$PKG_DIR/"
    if [ -f "$MD_TMP/geo2txt/Makefile" ]; then
      cp -r "$MD_TMP/geo2txt" "$PKG_DIR/"
      echo "✅ 已拷贝: geo2txt（luci-app-mosdns 依赖）"
    fi
    echo "✅ 已拷贝: luci-app-mosdns（本体用 feeds）"
  else
    echo "::error::luci-app-mosdns 拉取失败或结构变化"
  fi
  rm -rf "$MD_TMP"
fi

# --- lucky ---
if [ "$ADD_LUCKY" = "true" ]; then
  clone https://github.com/sirpdboy/luci-app-lucky "$PKG_DIR/luci-app-lucky" main
fi

# ---------------------------------------------------------
# gecoosac（集客 AC 控制器，laipeng668 的 JS 增强版）
# ---------------------------------------------------------
if [ "$ADD_GECOOSAC" = "true" ]; then
  GECO_TMP="$(mktemp -d)/gecoosac"
  if clone https://github.com/laipeng668/luci-app-gecoosac "$GECO_TMP" main \
     && [ -f "$GECO_TMP/gecoosac/Makefile" ] \
     && [ -f "$GECO_TMP/luci-app-gecoosac/Makefile" ] \
     && [ -f "$GECO_TMP/LICENSE" ]; then
    rm -rf "$PKG_DIR/gecoosac" "$PKG_DIR/luci-app-gecoosac"
    cp -r "$GECO_TMP/gecoosac" "$PKG_DIR/"
    cp -r "$GECO_TMP/luci-app-gecoosac" "$PKG_DIR/"

    cp -f "$GECO_TMP/LICENSE" "$PKG_DIR/gecoosac/LICENSE"
    sed -i 's|\.\./LICENSE|$(CURDIR)/LICENSE|' "$PKG_DIR/gecoosac/Makefile"
    if grep -q '\.\./LICENSE' "$PKG_DIR/gecoosac/Makefile"; then
      echo "::error::gecoosac Makefile 里的 ../LICENSE 没替换成功，上游结构可能变了"
      exit 1
    fi

    echo "   gecoosac 版本: $(grep -m1 '^PKG_VERSION' "$PKG_DIR/gecoosac/Makefile" 2>/dev/null)"
  else
    echo "::error::gecoosac 拉取失败或仓库结构变化（需要 gecoosac/ 与 luci-app-gecoosac/ 两个子目录）"
    exit 1
  fi
  rm -rf "$GECO_TMP"
fi

# ---------------------------------------------------------
# 校验：默认开启的插件必须拉到，否则 defconfig 会静默剔除
# ---------------------------------------------------------
if [ "$ADD_GECOOSAC" = "true" ]; then
  for d in gecoosac luci-app-gecoosac; do
    if [ ! -f "$PKG_DIR/$d/Makefile" ]; then
      echo "::error::$d 未拉到，config 里的 =y 会被 defconfig 剔除"
      exit 1
    fi
  done
fi

if [ "$USES_IMMORTAL_LUCI" != "true" ]; then
  if [ "$ADD_ZEROTIER_LUCI" = "true" ] && [ ! -f "$PKG_DIR/luci-app-zerotier/Makefile" ]; then
    echo "::error::luci-app-zerotier 未拉到"
    exit 1
  fi
fi

echo "=========================================="
echo "diy-part1.sh 完成"
echo "=========================================="
