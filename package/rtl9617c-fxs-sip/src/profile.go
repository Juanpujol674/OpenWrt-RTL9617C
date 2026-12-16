package main

import (
	"errors"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/emiago/diago/media"
)

const (
	szDomain    = "gd.ctcims.cn"
	szProxy     = "bac01.sz.gd.ctcims.cn"
	szDNS       = "192.168.200.1"
	voiceDevice = "tyv0"
)

var szPeers = []string{"116.31.226.1", "116.31.226.17"}
var (
	userRE  = regexp.MustCompile("^[+a-zA-Z0-9_.*~-]{1,64}$")
	authRE  = regexp.MustCompile("^[a-zA-Z0-9+_.*~-]{1,96}$")
	devRE   = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,14}$")
	labelRE = regexp.MustCompile("^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$")
)

type settings map[string]string

func (s settings) value(key, fallback string) string {
	if s[key] == "" {
		return fallback
	}
	return s[key]
}
func (s settings) integer(key string, d, min, max int) int {
	n, err := strconv.Atoi(s.value(key, strconv.Itoa(d)))
	if err != nil || n < min || n > max {
		return -1
	}
	return n
}
func unicast(v string) bool {
	ip, err := netip.ParseAddr(v)
	return err == nil && ip.Is4() && ip.IsGlobalUnicast() && ip.As4()[0] != 0 && ip.As4()[0] < 224
}

// /31 permits both endpoint addresses on a point-to-point link.
func usableEndpoint(prefix netip.Prefix, ip netip.Addr) bool {
	if !prefix.Contains(ip) || !unicast(ip.String()) {
		return false
	}
	if prefix.Bits() >= 31 {
		return true
	}
	mask := net.CIDRMask(prefix.Bits(), 32)
	b := ip.As4()
	for i := range b {
		b[i] |= mask[i]
	}
	return ip != prefix.Masked().Addr() && b != [4]byte{255, 255, 255, 255}
}
func validHost(v string) bool {
	if unicast(v) {
		return true
	}
	if len(v) > 253 || v == "" {
		return false
	}
	parts := strings.Split(v, ".")
	for _, l := range parts {
		if !labelRE.MatchString(l) {
			return false
		}
	}
	return strings.Trim(parts[len(parts)-1], "0123456789") != ""
}
func validAuth(a string) bool {
	user, realm, has := strings.Cut(a, "@")
	return authRE.MatchString(user) && (!has || validHost(realm))
}
func validPassword(p string) bool {
	return len(p) > 0 && len(p) <= 255 && !strings.ContainsAny(p, "\r\n\x00")
}

type profile struct {
	Preset, Number, Auth, Domain, Registrar, Proxy, Codec string
	RegPort, ProxyPort, LocalPort, Expiry                 int
	Link, Parent, Method, Address, Gateway, DNS           string
	VLAN                                                  int
	Reconnect                                             bool
}

func shenzhen() profile {
	return profile{Preset: "sz", Domain: szDomain, Registrar: szDomain, Proxy: szProxy,
		RegPort: 5060, ProxyPort: 5060, LocalPort: 5060, Expiry: 3600, Codec: "both",
		Link: "vlan", Parent: "pon0", VLAN: 46, Method: "dhcp", DNS: szDNS, Reconnect: true}
}

func parseProfile(s settings) (profile, error) {
	p := shenzhen()
	p.Preset = s.value("profile", "sz")
	p.Expiry = s.integer("expires", 3600, 60, 86400)
	p.Codec = s.value("codec", "both")
	p.Reconnect = s.value("reconnect", "1") == "1"
	if p.Expiry < 0 || (p.Codec != "alaw" && p.Codec != "ulaw" && p.Codec != "both") ||
		(s["reconnect"] != "" && s["reconnect"] != "1" && s["reconnect"] != "0") {
		return p, errors.New("BAD_OPTIONS")
	}
	if p.Preset == "sz" {
		if !regexp.MustCompile("^0755[0-9]{8}$").MatchString(s["number"]) {
			return p, errors.New("INVALID_FIELDS")
		}
		p.Number = "+86" + s["number"][1:]
		p.Auth = p.Number + "@" + p.Domain
		return p, nil
	}
	if p.Preset != "custom" {
		return p, errors.New("BAD_PROFILE")
	}
	p.Number = s["number"]
	p.Auth = s.value("auth", p.Number)
	p.Registrar = strings.ToLower(s["registrar"])
	p.Domain = strings.ToLower(s.value("domain", p.Registrar))
	p.Proxy = strings.ToLower(s["proxy"])
	if !userRE.MatchString(p.Number) || !validAuth(p.Auth) {
		return p, errors.New("INVALID_FIELDS")
	}
	if !validHost(p.Domain) || !validHost(p.Registrar) || (p.Proxy != "" && !validHost(p.Proxy)) {
		return p, errors.New("BAD_SERVER")
	}
	p.RegPort = s.integer("reg_port", 5060, 1, 65535)
	p.LocalPort = s.integer("local_port", 5060, 1024, 65535)
	if p.Proxy != "" {
		p.ProxyPort = s.integer("proxy_port", 5060, 1, 65535)
	}
	if p.RegPort < 0 || p.ProxyPort < 0 || p.LocalPort < 0 {
		return p, errors.New("BAD_PORT")
	}

	p.Link = s.value("link", "vlan")
	p.Parent = s.value("parent", "pon0")
	if !devRE.MatchString(p.Parent) || p.Parent == "lo" || p.Parent == voiceDevice || p.Parent == "br-lan" {
		return p, errors.New("BAD_DEVICE")
	}
	switch p.Link {
	case "vlan":
		p.VLAN = s.integer("vlan", 0, 1, 4094)
		if p.VLAN < 1 {
			return p, errors.New("BAD_VLAN")
		}
	case "macvlan":
		p.VLAN = 0
	default:
		return p, errors.New("BAD_DEVICE")
	}
	p.Method = s.value("method", "dhcp")
	if p.Method == "static" {
		prefix, err := netip.ParsePrefix(s["address"])
		gw, gwErr := netip.ParseAddr(s["gateway"])
		if err != nil || gwErr != nil || prefix.Bits() < 1 ||
			!usableEndpoint(prefix, prefix.Addr()) || !usableEndpoint(prefix, gw) || gw == prefix.Addr() {
			return p, errors.New("BAD_STATIC")
		}
		p.Address = prefix.String()
		p.Gateway = gw.String()
	} else if p.Method != "dhcp" {
		return p, errors.New("BAD_METHOD")
	}
	p.DNS = s["dns"]
	if (p.DNS != "" && !unicast(p.DNS)) || (p.Method == "static" && !unicast(p.nextHost()) && p.DNS == "") {
		return p, errors.New("BAD_DNS")
	}
	return p, nil
}
func (p profile) nextHost() string {
	if p.Proxy != "" {
		return p.Proxy
	}
	return p.Registrar
}
func (p profile) destination(ip string) string {
	port := p.RegPort
	if p.Proxy != "" {
		port = p.ProxyPort
	}
	return net.JoinHostPort(ip, strconv.Itoa(port))
}
func (p profile) codecs() []media.Codec {
	switch p.Codec {
	case "alaw":
		return []media.Codec{media.CodecAudioAlaw}
	case "ulaw":
		return []media.Codec{media.CodecAudioUlaw}
	default:
		return []media.Codec{media.CodecAudioAlaw, media.CodecAudioUlaw}
	}
}
func (p profile) expiry() time.Duration { return time.Duration(p.Expiry) * time.Second }
func (p profile) account(password string) (account, error) {
	if !validPassword(password) || (p.Preset == "sz" && !regexp.MustCompile("^[0-9]{8}$").MatchString(password)) {
		return account{}, errors.New("INVALID_FIELDS")
	}
	return account{p.Number, p.Auth, password}, nil
}

// Only DNS-confirmed peers for custom lines. Keep the tested Shenzhen
// preference order and the two known SBCs for incoming requests.
func (p profile) peers(answers []string) (string, []string, error) {
	if p.Preset == "sz" {
		for _, preferred := range szPeers {
			for _, ip := range answers {
				if ip == preferred {
					return ip, szPeers, nil
				}
			}
		}
	} else {
		var peers []string
		for _, ip := range answers {
			if unicast(ip) {
				peers = append(peers, ip)
			}
		}
		if len(peers) > 0 && len(peers) <= 32 {
			return peers[0], peers, nil
		}
	}
	return "", nil, errors.New("UNCONFIRMED_PROXY")
}
