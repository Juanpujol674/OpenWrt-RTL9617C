#!/usr/bin/env bash
# Run from the OpenWrt tree, after feeds update and before feeds install.
set -euo pipefail

scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT

# Resolve pinned modules before OpenWrt scans packages. Build offline afterwards.
mkdir -p package/custom
cp -R "$GITHUB_WORKSPACE/package/rtl9617c-fxs-sip" package/custom/
(
  cd package/custom/rtl9617c-fxs-sip/src
  export GOWORK=off GOTOOLCHAIN=auto CGO_ENABLED=0
  go mod vendor
  go mod verify
  go test -mod=vendor -timeout 30s ./...
)

import_packages() {
  local repository=$1 revision=$2 spec path name source= destination existing
  shift 2
  for spec in "$@"; do
    name=${spec##*:}
    name=${name##*/}
    existing=$(find package feeds -path "*/$name/Makefile" -print -quit)
    if [[ -n "$existing" && "$name" != luci-app-tailscale && "$name" != luci-app-wolultra ]]; then
      printf 'Using existing %s from %s\n' "$name" "$existing"
      continue
    fi
    if [ -z "$source" ]; then
      source=$(mktemp -d "$scratch/source.XXXXXX")
      git -C "$source" init --quiet
      git -C "$source" remote add origin "https://github.com/$repository.git"
      git -C "$source" config remote.origin.promisor true
      git -C "$source" fetch --quiet --depth=1 --filter=blob:none origin "$revision"
    fi
    path=${spec%%:*}
    destination="package/custom/$name"
    mkdir -p "$destination"
    if [ "$path" = . ]; then
      git -C "$source" archive FETCH_HEAD | tar -xf - -C "$destination"
    else
      git -C "$source" archive "FETCH_HEAD:$path" | tar -xf - -C "$destination"
    fi
    if [ ! -f "$destination/Makefile" ]; then
      echo "::error::$repository@$revision does not contain $path/Makefile"
      exit 1
    fi
    # LuCI packages copied out of the feed resolve luci.mk from the build tree.
    sed -i 's|^include \.\./\.\./luci\.mk$|include $(TOPDIR)/feeds/luci/luci.mk|' "$destination/Makefile"
    printf 'Imported %s from %s@%s\n' "$name" "$repository" "$revision"
  done
}

import_packages immortalwrt/luci f510ed8fb75c05df11f00b660bf8a45364b56ac6 applications/luci-app-autoreboot
import_packages 4IceG/luci-app-mini-diskmanager 4b2b7332896063ef888f34da2187c3cc6f366037 luci-app-mini-diskmanager
import_packages muink/openwrt-natmapt fe400b02fa6775b2ed36449659e968eaa46ffa37 .:natmapt
import_packages muink/luci-app-natmapt 67962116a234e6f712a710cadbbe6ca6ca69b878 .:luci-app-natmapt
import_packages nikkinikki-org/OpenWrt-nikki 2f47af550bc2562f103b4966f494e456b0e0b931 luci-app-nikki nikki mihomo-meta
import_packages sirpdboy/luci-app-partexp ef79d6b8c7f1e4d476be55dabb4c34d5b7f334c5 luci-app-partexp
import_packages VIKINGYFY/immortalwrt 8dbd0acc93f316f4604ad6bccd612514fd8ec389 package/emortal/luci-app-router-tool
import_packages asvow/luci-app-tailscale 534eb3f3acba24dac4e6fee9fa33049b004ef121 .:luci-app-tailscale
import_packages anothaDev/luci-theme-vantage 75d5e5673f93d4c85e694b9e79fd60fdf5cbd814 luci-app-vantage luci-theme-vantage
import_packages VIKINGYFY/packages f6b1005336b1d1bcc461044fa754604c28151d18 luci-app-wolultra

# asvow provides both files. Keep the daemon, CLI and state directory in tailscale.
sed -i -E '\#/etc/(init[.]d|config)/tailscale$#d' feeds/packages/net/tailscale/Makefile
