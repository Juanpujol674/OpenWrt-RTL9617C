package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func customSettings() settings {
	return settings{"profile": "custom", "number": "line01", "auth": "agent01@auth.example.org", "registrar": "registrar.example.org", "reg_port": "5070", "domain": "example.org", "proxy": "192.0.2.8", "proxy_port": "5080", "local_port": "5090", "link": "vlan", "parent": "pon0", "vlan": "100", "expires": "900", "codec": "ulaw"}
}

func TestProfiles(t *testing.T) {
	p, err := parseProfile(settings{"number": "075500000000"})
	if err != nil || p.Number != "+8675500000000" || p.Auth != p.Number+"@"+szDomain || p.VLAN != 46 || p.Method != "dhcp" || len(p.codecs()) != 2 {
		t.Fatal("preset")
	}
	if _, err = p.account("00123456"); err != nil {
		t.Fatal(err)
	}
	if _, err = p.account("1234567"); err == nil {
		t.Fatal("short password")
	}
	if _, _, err = p.peers([]string{"192.0.2.1"}); err == nil {
		t.Fatal("unexpected preset proxy")
	}
	if hop, _, err := p.peers([]string{szPeers[1], szPeers[0]}); err != nil || hop != szPeers[0] {
		t.Fatal("proxy preference")
	}
	s := customSettings()
	p, err = parseProfile(s)
	if err != nil || p.nextHost() != s["proxy"] || p.destination("192.0.2.8") != "192.0.2.8:5080" || len(p.codecs()) != 1 || p.LocalPort != 5090 || p.Expiry != 900 {
		t.Fatal("proxy")
	}
	if ip, peers, err := p.peers([]string{"127.0.0.1", "192.0.2.8", "224.0.0.1"}); err != nil || ip != "192.0.2.8" || len(peers) != 1 {
		t.Fatal("peer filtering")
	}
	s["link"] = "macvlan"
	s["parent"] = "pon0.100"
	s["method"] = "static"
	s["address"] = "192.0.2.10/24"
	s["gateway"] = "192.0.2.1"
	delete(s, "proxy")
	delete(s, "domain")
	delete(s, "auth")
	if _, err := parseProfile(s); err == nil {
		t.Fatal("missing static DNS")
	}
	s["dns"] = "192.0.2.2"
	p, err = parseProfile(s)
	if err != nil || p.VLAN != 0 || p.Domain != p.Registrar || p.Auth != p.Number || p.nextHost() != p.Registrar || p.destination("192.0.2.9") != "192.0.2.9:5070" {
		t.Fatal("direct")
	}
}

func TestInvalidProfiles(t *testing.T) {
	for _, pair := range [][2]string{{"profile", "unexpected"}, {"number", "a\r\nb"}, {"number", "u@d"}, {"auth", "bad user"}, {"domain", "invalid..example"}, {"registrar", "sip:example.org"}, {"proxy", "127.0.0.1"}, {"proxy", "999.2.3.4"}, {"proxy", "224.0.0.1"}, {"reg_port", "0"}, {"proxy_port", "65536"}, {"local_port", "53"}, {"expires", "59"}, {"reconnect", "yes"}, {"codec", "unknown"}, {"link", "bridge"}, {"parent", "br-lan"}, {"parent", "x;id"}, {"parent", "-a"}, {"vlan", "0"}, {"vlan", "4095"}, {"method", "auto"}, {"dns", "::1"}} {
		s := customSettings()
		s[pair[0]] = pair[1]
		if _, err := parseProfile(s); err == nil {
			t.Errorf("accepted %q", pair)
		}
	}
	for _, pair := range [][2]string{{"192.0.2.4", "192.0.2.1"}, {"192.0.2.4/24", "192.0.2.4"}, {"192.0.2.4/24", "198.51.100.1"}, {"192.0.2.4/24", "192.0.2.255"}, {"192.0.2.0/24", "192.0.2.1"}} {
		s := customSettings()
		s["method"] = "static"
		s["address"] = pair[0]
		s["gateway"] = pair[1]
		if _, err := parseProfile(s); err == nil {
			t.Errorf("accepted %q", pair)
		}
	}
}

func TestPrepareSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device.key")
	s := customSettings()
	const pass = "test only +/="
	prepare := func(password, secret string) map[string]string {
		cfg, _ := json.Marshal(s)
		req, _ := json.Marshal(map[string]string{"settings": string(cfg), "password": password, "secret": secret})
		return prepareSecret(path, bytes.NewReader(req))
	}
	if prepare("", "")["error"] != "RESET_PASSWORD" {
		t.Fatal("empty first save")
	}
	sealed := prepare(pass, "")["secret"]
	if !strings.HasPrefix(sealed, "v2.") || strings.Contains(sealed, pass) || sealed == prepare(pass, "")["secret"] {
		t.Fatal("encryption")
	}
	key, err := deviceKey(path, false)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := parseProfile(s)
	a, err := p.open(key, sealed)
	if err != nil || a.Password != pass {
		t.Fatal("round trip")
	}
	for k, v := range map[string]string{"number": "line02", "auth": "other", "registrar": "another.example.org", "domain": "new.example.org", "proxy": "192.0.2.5", "proxy_port": "5088", "vlan": "101"} {
		old := s[k]
		s[k] = v
		if prepare("", sealed)["error"] != "RESET_PASSWORD" {
			t.Errorf("credential reused after changing %s", k)
		}
		s[k] = old
	}
	s["codec"] = "both"
	s["expires"] = "600"
	s["reconnect"] = "0"
	if prepare("", sealed)["secret"] != sealed || prepare("", sealed[:len(sealed)-4])["error"] != "RESET_PASSWORD" {
		t.Fatal("reuse or tampering")
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := deviceKey(path, false); err == nil {
			t.Fatal("key permissions")
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if prepare("", "")["error"] != "RESET_PASSWORD" || prepare(pass, "")["secret"] == "" || prepare("", sealed)["error"] != "RESET_PASSWORD" {
		t.Fatal("key replacement")
	}
}
