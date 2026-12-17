"""Run from the checked-out OpenWrt tree during firmware builds."""
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import zipfile

CONFIG = Path(".config")
IMAGE = Path("target/linux/rtl9617c/image/Makefile")
UI = Path("etc/nikki/run/ui/zashboard")
# Board DTS enables &usb3 on these families. PT1500 and TYFCA1 have no port.
USB = ("youhua_pt1570_", "tianyi_tyfza1_")
SIP = "rtl9617c-fxs-sip"
DISK = "luci-app-mini-diskmanager"
USB_PACKAGES = (
    DISK, "usbutils", "kmod-usb-net", "kmod-usb-net-rndis",
    "kmod-usb-net-cdc-ncm", "kmod-usb-net-cdc-eem",
    "kmod-usb-net-cdc-ether", "kmod-usb-net-huawei-cdc-ncm",
)
PREFIX = "CONFIG_TARGET_DEVICE_PACKAGES_rtl9617c_generic_DEVICE_"


def require(ok, message):
    if not ok:
        raise SystemExit(f"::error::{message}")


def fxs_boards():
    # Follow each upstream Device definition, not the model name or an LED.
    devices = re.findall(r"^define Device/([\w-]+)\s*\n(.*?)^endef", IMAGE.read_text(), re.M | re.S)
    return {name for name, body in devices if "$(RTL9617C_FXS_PACKAGES)" in body}


def configure():
    profile = os.environ["PROFILE"]
    boards = re.findall(r"^TARGET_DEVICES\s*\+=\s*([\w-]+)", IMAGE.read_text(), re.M)
    usb = [b for b in boards if b.startswith(USB) and profile in ("all", b)]
    require(profile == "all" or profile in boards, f"Unknown profile {profile}")
    # Build modules once. Only the named devices request installation in rootfs.
    fxs = fxs_boards()
    sip = [b for b in boards if b in fxs and profile in ("all", b)]
    keys = {"CONFIG_PACKAGE_" + p for p in (*USB_PACKAGES, SIP)}
    lines = [s for s in CONFIG.read_text().splitlines()
             if re.split(r"[ =]", s.removeprefix("# "), maxsplit=1)[0] not in keys
             and not s.startswith(PREFIX)]
    if usb:
        lines.extend("CONFIG_PACKAGE_" + pkg + "=m" for pkg in USB_PACKAGES)
    if sip:
        lines.append("CONFIG_PACKAGE_" + SIP + "=m")
    for b in boards:
        packages = list(USB_PACKAGES) if b in usb else []
        if b in sip:
            packages.append(SIP)
        if packages:
            lines.append(f'{PREFIX}{b}="{" ".join(packages)}"')
    CONFIG.write_text("\n".join(lines) + "\n")


def check():
    text = CONFIG.read_text()
    selected = re.findall(r"^CONFIG_TARGET_DEVICE_rtl9617c_generic_DEVICE_([\w-]+)=y$", text, re.M)
    require(os.environ["PROFILE"] == "all" or selected == [os.environ["PROFILE"]], "Wrong profile")
    require(selected and "CONFIG_TARGET_PER_DEVICE_ROOTFS=y" in text, "Missing per-device rootfs")
    cfg = dict(line.split("=", 1) for line in text.splitlines() if line.startswith("CONFIG_") and "=" in line)
    fxs = fxs_boards()
    for b in selected:
        packages = cfg.get(PREFIX + b, "").strip('"').split()
        expected = set(USB_PACKAGES) if b.startswith(USB) else set()
        if b in fxs:
            expected.add(SIP)
        require(set(packages) == expected, f"{b}: unexpected device packages {packages}")
    require(cfg.get("CONFIG_PACKAGE_" + SIP, "n") == ("m" if fxs.intersection(selected) else "n"),
            "Unexpected SIP package selection")
    for pkg in USB_PACKAGES:
        value = cfg.get("CONFIG_PACKAGE_" + pkg)
        if any(b.startswith(USB) for b in selected):
            require(value == "m", f"{pkg}: expected module, got {value}")
        else:
            require(value != "y", f"{pkg} unexpectedly included")
    return selected


def dashboard(archive):
    dest = Path("files") / UI
    with zipfile.ZipFile(archive) as z:
        prefix = "dist/" if "dist/index.html" in z.namelist() else ""
        require(prefix + "index.html" in z.namelist(), "Missing Zashboard index.html")
        for info in z.infolist():
            if info.is_dir() or not info.filename.startswith(prefix):
                continue
            path = dest / info.filename.removeprefix(prefix)
            require(path.resolve().is_relative_to(dest.resolve()), "Unsafe ZIP path")
            path.parent.mkdir(parents=True, exist_ok=True)
            with z.open(info) as src, path.open("wb") as out:
                shutil.copyfileobj(src, out)
    require((dest / "index.html").stat().st_size, "Empty Zashboard index.html")


def read(path):
    return path.read_text(errors="replace") if path.is_file() else ""


def report():
    boards = check()
    roots = [p for p in Path("build_dir").glob("target-*/linux-*/target-dir-*") if p.is_dir()]
    require(roots, "No per-device root filesystems found")
    disks = set()
    sip = set()
    for root in roots:
        menu = root / "usr/share/luci/menu.d"
        for app in ("wolultra", "tailscale"):
            require((menu / f"luci-app-{app}.json").is_file(), f"{root}: missing {app} menu")
        for f in ("etc/config/wolultra", "etc/config/tailscale", "etc/init.d/tailscale",
                  "usr/sbin/tailscaled", UI / "index.html"):
            require((root / f).is_file(), f"{root}: missing {f}")
        installed = (root / "usr/libexec/tyvoice/tyvoice").is_file()
        sip.add(installed)
        for f in ("etc/config/tyvoice", "usr/libexec/rpcd/tyvoice", "etc/init.d/tyvoice", "etc/init.d/tyvoice-bootfix", "usr/libexec/tyvoice/run.sh",
                  "usr/libexec/tyvoice/dhcp.sh", "usr/share/luci/menu.d/tyvoice.json",
                  "usr/share/rpcd/acl.d/tyvoice.json", "www/luci-static/resources/view/tyvoice.js"):
            require((root / f).is_file() == installed, f"{root}: incomplete SIP package ({f})")
        disks.add((menu / f"{DISK}.json").is_file())
    fxs = fxs_boards()
    require(sip == {b in fxs for b in boards}, "Unexpected SIP coverage")
    require(disks == {b.startswith(USB) for b in boards}, "Unexpected disk manager coverage")
    # OpenWrt writes the manifest from TARGET_DIR_ORIG, before device extras.
    manifests = list(Path("bin/targets/rtl9617c/generic").glob("*.manifest"))
    require(manifests, "No firmware manifest")
    packages = {}
    for m in manifests:
        for line in m.read_text().splitlines():
            name, sep, version = line.partition(" - ")
            if sep:
                packages[name] = version
    for p in ("luci-app-wolultra", "luci-app-tailscale", "tailscale", "etherwake"):
        require(p in packages, f"Missing package {p}")
    for p in ("luci-app-homeproxy", "luci-app-squishybird", SIP, *USB_PACKAGES):
        require(p not in packages, f"Unexpected common package {p}")
    apps = sorted(p for p in packages if p.startswith(("luci-app-", "luci-theme-")))
    kernel = re.match(r"\d+\.\d+(?:\.\d+)?", packages.get("kernel", ""))
    versions = sorted({p.name for p in roots[0].glob("lib/modules/*") if p.is_dir()})
    version = kernel[0] if kernel else ", ".join(versions)
    require(version, "Cannot determine kernel version")
    root = roots[0]
    lan = re.search(r'lan\)\s+ipad=\$\{ipaddr:-"?([0-9.]+)', read(root / "bin/config_generate"))
    password = "无（请首次登录后设置）" if read(root / "etc/shadow").startswith("root::") else "请查阅所选源码的默认设置"
    wifi = [b for b in boards if b.startswith(("youhua_pt1570_", "tianyi_"))]
    # In an all-profile build the first root may be an Ethernet-only model.
    wireless = next((read(r / "lib/wifi/mac80211.uc") for r in roots
                     if (r / "lib/wifi/mac80211.uc").is_file()), "")
    ssid = re.search(r'\.ssid=.*?\|\|\s*"([^"]+)"', wireless)
    name = (ssid[1] + "（默认值）" if ssid else "由设备初始化配置决定") if wifi else "不适用"
    key = "以设备初始化配置为准" if wifi else "不适用"
    if wifi and 'defaults?.key || ""' in wireless and "encryption = 'none'" in wireless:
        key = "默认无（启用无线后请设置密码）"
    commit = subprocess.check_output(["git", "rev-parse", "HEAD"], text=True).strip()
    env = os.environ
    print(f"## RTL9617C 固件 · {env['PROFILE']}\n")
    print(f"源码：{env['REPO_URL']}  ")
    print(f"分支：{env['REPO_BRANCH']}  ")
    print(f"提交：{commit}\n")
    print(f"配置：{env['BUILD_CONFIG']}  ")
    print("平台：rtl9617c/generic  ")
    print("机型：" + "、".join(boards) + "\n")
    print("### 首次启动（未保留配置）\n")
    print(f"登录地址：{lan[1] if lan else '以设备 LAN 配置为准'}  ")
    print(f"登录密码：{password}\n")
    print(f"WiFi 名称：{name}  ")
    print(f"WiFi 密码：{key}  ")
    if wifi and len(wifi) < len(boards):
        print("仅适用于带无线的机型：" + "、".join(wifi))
    print(f"\n内核版本：{version}  ")
    print("插件列表：" + " ".join(apps) + "  ")
    if True in sip:
        print("实验性 RJ11 SIP（V0.2，默认关闭，深圳电信预设及自定义 SIP/UDP）：" +
              "、".join(b for b in boards if b in fxs) + "  ")
    if True in disks:
        print(f"USB 机型另含 {DISK} 和 USB 5G 通信壳驱动：" +
              "、".join(b for b in boards if b.startswith(USB)) + "  ")
    print(f"Zashboard：/{UI.as_posix()}/")


if __name__ == "__main__":
    {"configure": configure, "check": check, "dashboard": dashboard,
     "report": report}[sys.argv[1]](*sys.argv[2:])
