include $(TOPDIR)/rules.mk

PKG_NAME:=rtl9617c-fxs-sip
PKG_VERSION:=0.2.0
PKG_RELEASE:=2
PKG_BUILD_DEPENDS:=golang/host
PKG_BUILD_PARALLEL:=1
PKG_FLAGS:=nonshared

include $(INCLUDE_DIR)/package.mk
include $(TOPDIR)/feeds/packages/lang/golang/golang-package.mk

define Package/rtl9617c-fxs-sip
  SECTION:=net
  CATEGORY:=Network
  TITLE:=Experimental single-line SIP client for RTL9617C FXS
  DEPENDS:=@TARGET_rtl9617c @aarch64 +kmod-rtl9617c-fxs +ip-full +nftables-json +coreutils-timeout +kmod-macvlan +rpcd
endef

define Package/rtl9617c-fxs-sip/description
  Single-line RJ11 SIP gateway for the RTL9617C FXS interface. Shenzhen Telecom
  preset and custom SIP/UDP profiles. Requires network namespaces. Includes LuCI and procd. Disabled by default.
endef

define Package/rtl9617c-fxs-sip/conffiles
/etc/config/tyvoice
endef

define Build/Prepare
	mkdir -p $(PKG_BUILD_DIR)/src
	$(CP) ./src/. $(PKG_BUILD_DIR)/src/
endef

define Build/Configure
endef

define Build/Compile
	cd $(PKG_BUILD_DIR)/src && \
		$(GO_BIN_PATH) $(GO_PKG_BUILD_VARS) \
		GOOS=linux GOARCH=arm64 CGO_ENABLED=0 GOPROXY=off GOWORK=off \
		go build -mod=vendor -buildvcs=false -trimpath -ldflags '-s -w' -o ../tyvoice .
endef

define Package/rtl9617c-fxs-sip/install
	$(INSTALL_DIR) $(1)/usr/libexec/tyvoice
	$(INSTALL_BIN) $(PKG_BUILD_DIR)/tyvoice $(1)/usr/libexec/tyvoice/tyvoice
	$(INSTALL_BIN) ./files/dhcp.sh $(1)/usr/libexec/tyvoice/dhcp.sh
	$(INSTALL_BIN) ./files/run.sh $(1)/usr/libexec/tyvoice/run.sh
	$(INSTALL_DIR) $(1)/etc/config $(1)/etc/init.d $(1)/usr/share/luci/menu.d
	$(INSTALL_DIR) $(1)/usr/share/rpcd/acl.d $(1)/www/luci-static/resources/view
	$(INSTALL_CONF) ./files/tyvoice.config $(1)/etc/config/tyvoice
	$(INSTALL_BIN) ./files/tyvoice.init $(1)/etc/init.d/tyvoice
	$(INSTALL_BIN) ./files/tyvoice-bootfix $(1)/etc/init.d/tyvoice-bootfix
	$(INSTALL_DATA) ./files/menu.json $(1)/usr/share/luci/menu.d/tyvoice.json
	$(INSTALL_DATA) ./files/acl.json $(1)/usr/share/rpcd/acl.d/tyvoice.json
	$(INSTALL_DATA) ./files/tyvoice.js $(1)/www/luci-static/resources/view/tyvoice.js
	$(INSTALL_DIR) $(1)/usr/libexec/rpcd $(1)/etc/uci-defaults
	$(LN) ../tyvoice/tyvoice $(1)/usr/libexec/rpcd/tyvoice
	$(INSTALL_BIN) ./files/99-tyvoice-migrate $(1)/etc/uci-defaults/99-tyvoice-migrate
	$(INSTALL_DIR) $(1)/usr/bin
	$(LN) ../libexec/tyvoice/run.sh $(1)/usr/bin/tyvoice-test
endef

$(eval $(call BuildPackage,rtl9617c-fxs-sip))
