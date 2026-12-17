# Actions-OpenWrt-RTL9617C

用 GitHub Actions 编译 **Realtek RTL9617C（Taurus）** 10G-PON 光猫的原生 OpenWrt 固件（Linux 6.18）。

源码、feeds 与机型定义来自上游 [`lyq1996/rtl9617c-openwrt`](https://github.com/lyq1996/rtl9617c-openwrt)（默认分支 `refactor`，已内置 [`crysister/rtl9617c-packages`](https://github.com/crysister/rtl9617c-packages) 聚合源），同时兼容切换至 [`crysister/rtl9617c-immortalwrt`](https://github.com/crysister/rtl9617c-immortalwrt)。本仓库在保留 RTL9617C 全套原生硬件卸载的基础上，内置常用插件组合与 IPTV 列表定制，并与 Airoha AN758x 仓库（[`jsntit/Actions-OpenWrt-Pon`](https://github.com/jsntit/Actions-OpenWrt-Pon)）完全解耦，独立享有 10 GB Actions 缓存与独立 Release 管理。

一共三个 workflow，各管一件事：

| Workflow | 干什么 | 什么时候用 |
|---|---|---|
| **Toolchain Builder** | 只编工具链（约 20~40 分钟），结果存进缓存 | 上游升了 GCC / 改了 `toolchain/`，或者想提前把工具链准备好 |
| **RTL9617C OpenWrt Builder** | 编固件并发布 Release（tag 前缀 `rtl9617c-`） | 平时编固件都走这个 |
| **Update Checker** | 每 6 小时自动检查 `lyq1996/rtl9617c-openwrt@refactor` 新提交并提醒（不自动触发构建） | 自动巡检或手动检查上游更新 |

工具链编一次可以一直复用，固件构建会自动跳过那一段。两者通过**工具链指纹**（`.github/scripts/toolchain-fingerprint.sh`）对上同一份缓存。

---

## 快速开始

固件每天北京时间 17:00 定时构建，使用 `crysister/rtl9617c-immortalwrt` 的 `master` 分支和 `all` 机型配置。Fork 后需要在仓库的 Actions 页面启用工作流。

PT1570 和 TYFZA1 系列按机型加入磁盘管理器及 USB 通信壳驱动。PT1500、TYFCA1 不加这些包。`all` 使用独立根文件系统，新增机型需核对设备树后更新 `.github/scripts/firmware.py`。

构建时下载 Zashboard 最新版并解压到 `/etc/nikki/run/ui/zashboard/`，保留 Nikki 原来的设置。发布说明从实际源码、构建配置和固件包清单生成，登录和无线信息仅适用于未保留配置的首次启动。

接 USB 5G 通信壳时，固件带 RNDIS、CDC-ECM、CDC-NCM 和 Huawei CDC-NCM 驱动。设备通过 USB 网卡模式出现后，可在 LuCI「网络 → 接口」里绑定该 USB 网卡，按壳子的工作模式配置接口。

### RJ11 SIP V0.2（实验，默认关闭）

按上游机型的 `RTL9617C_FXS_PACKAGES` 分配 `rtl9617c-fxs-sip`，单机型和 `all` 构建采用相同规则。目前包括 PT1500-H10、PT1570-H10-CU、PT1570-H10-CT 及四款 TYFZA1。PT1500-H01、PT1570-R10 和 TYFCA1 不加入。现有 H.248 功能保留。

仅驱动 `/dev/fxs0` 上的一部模拟电话，支持 IPv4、SIP/UDP、Digest 鉴权和 G.711。没有给网线 IP 话机提供注册服务。能否接入取决于运营商的语音网络、鉴权和媒体要求。仅支持已配置的代理或注册服务器所对应的 IPv4 来电来源，独立来电网关、TLS、IMS AKA 等情况暂不支持。

1. 在 Actions 选择含此版本的分支和对应机型。首次使用请先设置管理密码，通过可信的 HTTPS 管理连接访问 LuCI，停用占用电话口的 H.248 等服务并保持挂机。
2. 打开 **网络 → RJ11 SIP → 线路与鉴权**。深圳电信 IMS 预设沿用 `pon0`、VLAN 46、运营商 DHCP 和 DNS、UDP 5060。填 0755 加八位号码以及八位鉴权密码。只适用于参数匹配的线路。
3. 其他线路选择 **自定义 SIP**，按运营商或原光猫的参数填写下表。勾选启用，保存并应用。注册可能替换原来的终端。
4. 状态显示已注册后，先测试来电未接取消，再次来电接听，再从座机手动拨号并按 `#`，确认各次挂机均恢复待机。拨号可能计费，请保留其他紧急呼叫途径。停用时取消启用并应用。

| 自定义项目 | 填写说明 |
| --- | --- |
| SIP 用户名和鉴权账号 | 用户名填写号码或 SIP 用户部分，保留所需的 `+` 或前导零。鉴权账号可带 `@域名`，留空使用用户名。 |
| 注册服务器与 SIP 域名 | 服务器填主机名或 IPv4，不带 `sip:` 或端口。身份域名留空时使用注册服务器。 |
| 出站代理与端口 | 代理留空时直连注册服务器。注册和代理端口分别配置，范围 1–65535，本地端口 1024–65535，默认均为 5060。 |
| 语音网络 | 新建 VLAN 时填底层设备名及 VLAN ID（1–4094）。已有专用语音设备时可选 MACVLAN，不再打标签。该方式生成独立 MAC，需要上游允许额外终端和独立地址，不复用原设备的 IP。 |
| 取址与 DNS | DHCP 默认使用下发的 DNS，可指定语音 DNS。静态模式填独立 IPv4 地址及前缀（格式示例 `192.0.2.10/24`）和同网段网关。需解析下一跳域名时还要填 DNS。 |
| 注册与语音 | 注册有效期 60–86400 秒，可选择断线重连、G.711 A 律或 μ 律。首次注册被拒绝时请核对线路参数。 |

语音服务仅创建临时子接口，使用独立网络命名空间，不移动现有接口或修改主路由。请勿选择家庭 LAN。已有同名 VLAN 时请先确认专用语音设备的用途，避免重复创建。

**凭据与升级**　仅在光猫本地输入凭据，勿提交到源码、Actions 参数或问题报告。V0.2 使用 AES-256-GCM 加密鉴权密码，密文保存在 `/etc/config/tyvoice`，设备随机密钥单独保存在 `/etc/tyvoice/device.key`（0600）。号码和鉴权账号仍可见。更换账号、服务器、语音网络或在缺失密钥的设备上恢复配置后需要重填密码。要删除已保存的密码，请停用并勾选清除后保存。

从 V0.1 保留配置升级时，首次启动会尝试迁移旧的明文密码，迁移成功后删除明文字段。若迁移失败，请重新输入密码并保存。旧备份仍可能包含明文。拥有设备管理员权限或同时取得密钥和配置的人可以恢复密码，请保护备份。此功能仅保护存储的密码，SIP/UDP 和 RTP 通话没有传输加密。

原型已在 TYFZA1 4GE ASIC 验证呼入、呼出和双向语音。V0.2 的自定义线路、升级迁移、自启、续租和断线恢复仍需实机验证。

**PEF31001 冷启动**　部分 TYFZA1 4GE ASIC 开机后已显示注册和待机，但摘机无拨号音。启动脚本 `tyvoice-bootfix` 在开机后最多等待 180 秒，仅当 SIP 已启用并注册、H.248 未启用、PEF31001 自动模式连续四次检查空闲，且没有故障或摘挂机事件时，执行一次与 FXS 页面“停止振铃 / 信号音”相同的操作。它不会发起振铃或拨号。若要停用，可执行 `/etc/init.d/tyvoice-bootfix disable`，下次开机生效。此措施不检测实际线路电压。

### 平时编固件

1. 打开仓库的 **Actions** 页面，左侧选 **RTL9617C OpenWrt Builder**
2. 点 **Run workflow**，核对参数（默认分支 `main`）：
   - **source**：默认 `lyq1996/rtl9617c-openwrt`（也可选 `crysister/rtl9617c-immortalwrt` 或 `fork`）
   - **branch**：默认 `auto`，**按 `source` 自动切换**（`lyq1996` → `refactor`，`crysister` → `master`），无需手动修改；需要编指定分支时才手填覆盖
   - **soc**：`rtl9617c`
   - **profile**：下拉选机型；选 `all` = 所选源码支持的全部机型一起编
   - **profile_custom**：一般留空；上游新增下拉里还没有的机型时才填，**填了会覆盖上面的选择**
   - **config_file**：`auto`（自动加载 `configs/rtl9617c.config`）
   - **reuse_toolchain**：`true`（默认）= 命中缓存跳过工具链；`false` = 强制重编工具链
3. 跑完后在 **Releases** 里下载 `sysupgrade.itb` / `-recovery.itb`，或在本轮 Actions 页面底部下载 Artifacts

### 想单独先把工具链编好

1. Actions 页面左侧选 **Toolchain Builder**
2. 点 **Run workflow**（在默认分支 `main` 上运行，缓存可被全仓库所有分支共享）：
   - **source / branch**：与固件构建保持一致（`branch` 保持 `auto` 即可按 `source` 自动匹配）
   - **soc**：`rtl9617c`
   - **force_rebuild**：`false`（默认）= 已有缓存则跳过；`true` = 强制重编
3. 编完缓存就存好了，之后跑 **RTL9617C OpenWrt Builder** 会自动命中

---

## 支持机型表

均采用 `rtl9617c/generic` + `PER_DEVICE_ROOTFS=y`，构建系统会按机型自动合入 `target/linux/rtl9617c/image/Makefile` 中定义的专属驱动包：

| `profile` | 型号 | 硬件与专属包说明 |
|---|---|---|
| `youhua_pt1500_h10_2p5g` | 友华 Youhua PT1500-H10 (2.5G) | 10G PON + 2.5G 口 + **原生 ARM64 FXS 电话口**（自动并入 `kmod-rtl9617c-fxs`、`rtl9617c-fxs-tools`、`luci-app-rtl9617c-fxs` 及中文包） |
| `youhua_pt1500_h01_2p5g` | 友华 Youhua PT1500-H01 (2.5G) | 10G PON + 2.5G 口，无电话口精简版 |
| `youhua_pt1570_h10_cu_2p5g` | 友华 Youhua PT1570-H10-CU (2.5G) | FXS 电话口 + 10G PON + 2.5G 口 + **Wi-Fi 6 WFO 硬件加速**（自动并入 `wpad-mbedtls`、`kmod-rtw89-8852ce`、`kmod-rtw89-8192xbe`、`kmod-rtl9617c-wfo`） |
| `youhua_pt1570_h10_ct_2p5g` | 友华 Youhua PT1570-H10-CT (2.5G) | Wi-Fi 6 WFO + FXS 电话口 |
| `tianyi_tyfza1_2p5g` | 天邑 Tianyi TYFZA1 (2.5G) | 10G PON + 2.5G 口 + **Wi-Fi 6 WFO 硬件加速** + **原生 ARM64 FXS 电话口与 H.248 语音网关**（通用配置启用 `kmod-rtl9617c-fxs`、`rtl9617c-fxs-tools`、`luci-app-rtl9617c-fxs`、`rtl9617c-fxs-h248` 及中文包；与复古 56k 拨号包互斥） |
| `tianyi_tyfca1_2p5g` | 天邑 Tianyi TYFCA1 (2.5G) | 2026-12 新增机型，RTL9607DM GPON ONT + 2.5G 口 + Wi-Fi 6；SPI-NAND 仅 IO0/IO1 接线、PON 激光使能走 switch GPIO 139 |
| `youhua_pt1570_r10_4ge` | 友华 Youhua PT1570-R10 (4GE) | 10G PON + 4 个千兆网口 + **Wi-Fi 6 WFO 硬件加速**，无电话口 |
| `tianyi_tyfza1_4ge` | 天邑 Tianyi TYFZA1 (4GE FPGA) | 4GE 版 TYFZA1，Wi-Fi 6 WFO + FXS/H.248 |
| `tianyi_tyfza1_2p5g_asic` | 天邑 Tianyi TYFZA1 (2.5G ASIC) | ASIC / UMM1001M 版 TYFZA1，Wi-Fi 6 WFO + FXS/H.248 |
| `tianyi_tyfza1_4ge_asic` | 天邑 Tianyi TYFZA1 (4GE ASIC) | 4GE ASIC / UMM1001M 版 TYFZA1，Wi-Fi 6 WFO + FXS/H.248 |
| `all` | 以上全部机型 | 一次编译所选源码支持的全部 RTL9617C 机型 |

> 注：2026-12 上游两边机型表已对齐，以上 10 款在 `lyq1996/rtl9617c-openwrt` 与 `crysister/rtl9617c-immortalwrt` 均有定义，不再区分源码限制。`fork` 源码不做机型限制，请自行确认设备表。

---

## 内置能力与插件

### 1. RTL9617C 原生硬件栈（来自主仓与 `feeds/rtl9617c`）

- **10G-PON 原生协议栈**：`rtl9617c-pon-control`（C11 + Rust OMCI/OAM）+ `luci-app-rtl9617c-pon`（光功率 DDMI 遥测、LOID/SN 认证、CPU 调频、IPTV & 组播页）
- **双核 800 MHz PE0/PE1 协处理器卸载**：`rtl9617c-pe-offload` + `luci-app-rtl9617c-pe`（FQ-CoDel / IPSec ESP / SRv6 / IPTV 组播硬件直发 / 闲时自动关钟省电）
- **智能硬件流控与首包 DPI（v2）**：`luci-app-rtl9617c-qos-v2`（TLS/QUIC SNI 首包识别、8-VoQ 硬件队列、POL2 硬件限速与流量审计；与 v1 `luci-app-rtl9617c-qos` 互斥）
- **硬件转发与网络基础**：L2/L3 FE 流表卸载（`kmod-nf-flow`、`kmod-nft-offload`、`kmod-nf-conntrack-bridge`、`kmod-nft-tproxy`）、`kmod-wireguard`、`kmod-tcp-bbr`、`kmod-sched-cake`
- **状态页温度挂件**：`luci-app-rtl9617c-status-temp`（来自 `rtl9617c_toys` feed），在 LuCI「状态 → 总览」插入 SoC 温度行；若 `autocore` / `tempinfo` 已显示温度会自动去重，无需给 `feeds/luci` 打补丁。上游已弃用旧的 `apply-luci-patches.sh` 方案。

### 2. 附加插件组合

| 插件 | 本体 / 关键依赖 | 来源说明 |
|---|---|---|
| `luci-app-frpc` | `frpc` | 官方 OpenWrt `luci` / `packages` feed |
| `luci-app-zerotier` | `zerotier` | `zerotier` 来自官方 `packages`；官方 `luci` 缺界面，由 `diy-part1.sh` 从 `immortalwrt/luci` 稀疏拉取并修正 `luci.mk` 路径 |
| `luci-app-tailscale` | `tailscale` | asvow 界面提供配置及启动脚本，系统包提供客户端和守护进程 |
| `luci-app-wolultra` | `etherwake` | VIKINGYFY/packages，入口在「控制」 |
| `luci-app-mini-diskmanager` | `block-mount` 等 | 仅带 USB 的机型 |
| `luci-app-gecoosac` | `gecoosac`、`openssl-util`、`coreutils-timeout` | 由 `diy-part1.sh` 从 `laipeng668/luci-app-gecoosac` 展平拷贝并修正 `LICENSE` 路径 |
| `luci-app-upnp` | `miniupnpd` | 官方 OpenWrt `luci` / `packages` feed |

> 若将 `source` 切换为 `crysister/rtl9617c-immortalwrt`（其 feeds 自带 `immortalwrt/luci`），`diy-part1.sh` 会自动检测并跳过重复克隆 `luci-app-zerotier`，避免重名包冲突。

### 3. IPTV 与组播说明

- **已自带**：内核 `rtl9617c-fe` 硬件组播转发、PE 协处理器 IPTV 组播直发、`luci-app-rtl9617c-pon` 内置「IPTV & 组播」页面（查看 OLT 组播通道、开关网桥 IGMP snooping / querier），以及随 `files/` 打入固件的 `/www/iptv.m3u8`（访问 `http://192.168.1.1/iptv.m3u8`）。
- **IPTV v2 融合套件**：`luci-app-rtl9617c-iptv-v2`（上游 2026-12-10 新增）集成 PE 0-CPU M2U 多播保活 + `rtl9617c-iptv-msd`（FCC 快速换台 / RTSP 转 HTTP 单播）。默认的 `WITH_RTP2HTTPD` 可选依赖已显式关闭——`rtp2httpd` 只在 ImmortalWrt packages feed 存在，默认源码 lyq1996 的官方 feed 没有，开启会让整包被 defconfig 剔除。
- **未默认预装**：不包含 `udpxy` / `luci-app-udpxy` 和 `igmpproxy`；如有需要可在 `configs/rtl9617c.config` 中追加对应包（官方 OpenWrt feeds 均有提供）。

---

## 目录说明

| 路径 | 作用 |
|---|---|
| `.github/workflows/openwrt-builder.yml` | **固件构建**（拉源码 → `diy-part1.sh` → feeds 与 submodule → 配置 → 校验关键包 → 工具链/下载缓存 → 编译 → 发布 Release） |
| `.github/workflows/toolchain-builder.yml` | **工具链构建**（只编 `tools/` + 工具链并存缓存） |
| `.github/workflows/update-checker.yml` | 上游提交定时巡检（每 6 小时检查，只发 Summary 提醒，不自动触发构建） |
| `.github/actions/build-env/action.yml` | 宿主机编译环境准备（apt 依赖 + `clang`/`lld`/`llvm` + Rust `aarch64-unknown-linux-musl` + 时区 + `/workdir`） |
| `.github/scripts/toolchain-fingerprint.sh` | **工具链指纹算法**，两个构建 workflow 共用 |
| `.github/required-packages.txt` | `defconfig` 后的必选包与禁装包（`!` 前缀）硬校验清单 |
| `configs/rtl9617c.config` | RTL9617C 基准配置（公共套件 + 中文 LuCI + 附加插件组合） |
| `configs/release.config` | 额外网络增强包（BBR / CAKE / flow offload / WireGuard / tproxy / UPnP 等），自动叠加 |
| `diy-part1.sh` | feeds update 前拉取 `luci-app-zerotier` / `gecoosac` 到 `package/custom` |
| `diy-part2.sh` | 配置加载后设置默认时区 `Asia/Shanghai` 并校验 `files/www/iptv.m3u8` |
| `files/www/iptv.m3u8` | 自定义 IPTV 直播列表，打包至固件 `/www/iptv.m3u8` |
| `.config` | 与 `configs/rtl9617c.config` 同步的兜底配置 |

---

## 客制化与编译依赖注意点

### 1. 默认值策略（`diy-part2.sh`）

| 项目 | 行为 |
|---|---|
| 时区 | 修改为 **Asia/Shanghai (`CST-8`)** |
| IPTV 列表 | 校验并带入 `/www/iptv.m3u8` |
| 默认 LAN / 主机名 / 版本号 | 保持上游默认（`192.168.1.1` / `OpenWrt`） |
| CPU 默认频率 | 遵循上游首启脚本默认锁定 **1000 MHz**（稳定性优先，可在 LuCI 中按需调整 OPP 档位） |

### 2. RTL9617C 专属宿主机工具链依赖（已在 `build-env` 自动配置）

- **Rust `cargo` + `aarch64-unknown-linux-musl`**：`rtl9617c-pon-control` 编译原生 Rust OMCI 库所需。
- **`clang` + `lld` + `llvm`**：`rtl9617c-wfo-firmware` 每次构建从源码实时编译 Taroko MIPS32 无线卸载固件 `pe-radio.bin` 所需。

### 3. 缓存机制

- **工具链缓存（`toolchain-v3-<fingerprint>`）**：缓存 `staging_dir/host`、`staging_dir/toolchain-*`、`build_dir/toolchain-*`、`build_dir/host` 四块目录，并在恢复后将戳记统一推进到未来 6 小时，确保命中后真正跳过 tools 与工具链编译（省 20~40 分钟）。
- **下载缓存（`dl-<hash>`）**：只对 `.config` 中非注释生效行做 `LC_ALL=C sort | md5sum` 计算 key，避免 feeds 包增删导致缓存频繁失效；清理残缺文件限定在 `dl/` 顶层，避免误删 `dl/go-mod-cache/`。

---

## 关联仓库

- [jsntit/Actions-OpenWrt-Pon](https://github.com/jsntit/Actions-OpenWrt-Pon) —— Airoha AN7581 / AN7583（`pbs05/ponwrt`）独立编译仓库

## 致谢

- [lyq1996/rtl9617c-openwrt](https://github.com/lyq1996/rtl9617c-openwrt) —— RTL9617C 原生 Linux 6.18 OpenWrt 主树
- [crysister/rtl9617c-packages](https://github.com/crysister/rtl9617c-packages) —— RTL9617C 全栈硬件卸载、PON/PE/QoS-v2/FXS（含 H.248 语音网关）/WFO/FTTR 软件包源
- [LazuliKao/openwrt-fttr](https://github.com/LazuliKao/openwrt-fttr/tree/main) —— TYFZA1 Rust FTTR 后端 + Cane 2.5G FPGA 驱动（`main`，TYFZA1 优化已合入）
- [crysister/luci-app-rtl9617c-fttr](https://github.com/crysister/luci-app-rtl9617c-fttr/tree/package) —— 配套 FTTR LuCI 控制中心
- [P3TERX/Actions-OpenWrt](https://github.com/P3TERX/Actions-OpenWrt) —— GitHub Actions workflow 模板
- [laipeng668/luci-app-gecoosac](https://github.com/laipeng668/luci-app-gecoosac) —— 附加插件
- [dhxdltx/IPK-installer](https://github.com/dhxdltx/IPK-installer) —— 设备端 IPK/APK 安装器（含 LuCI 页面，支持 apk 系统上 IPK→APK 转换安装）

## License

[MIT](./LICENSE)
