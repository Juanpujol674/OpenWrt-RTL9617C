package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

const leaseDNS = "/var/run/tyvoice/dns"

func getSetting(key string) string {
	b, err := exec.Command("/sbin/uci", "-q", "get", "tyvoice.main."+key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(string(b), "\n")
}

func currentProfile() (profile, error) {
	if getSetting("enabled") != "1" {
		return profile{}, errors.New("STOPPED")
	}
	s := settings{}
	for _, k := range strings.Fields("profile number auth domain registrar proxy reg_port proxy_port local_port codec expires reconnect link parent vlan method address gateway dns") {
		s[k] = getSetting(k)
	}
	return parseProfile(s)
}

func serviceAccount() (profile, account, error) {
	p, err := currentProfile()
	if err != nil {
		return p, account{}, err
	}
	key, err := deviceKey(keyPath, false)
	if err != nil {
		return p, account{}, errSecret
	}
	a, err := p.open(key, getSetting("secret"))
	return p, a, err
}

// One-time upgrade from 0.1. No plaintext argument, fallback or logging.
func migrate() error {
	password := getSetting("password")
	if password == "" {
		return nil
	}
	if getSetting("secret") != "" {
		return errSecret
	}
	p, err := parseProfile(settings{"profile": "sz", "number": getSetting("number")})
	if err != nil {
		return errSecret
	}
	key, err := deviceKey(keyPath, true)
	if err != nil {
		return err
	}
	secret, err := p.seal(key, password)
	if err != nil {
		return err
	}
	cmd := exec.Command("/sbin/uci", "-q", "batch")
	cmd.Stdin = strings.NewReader("set tyvoice.main.secret='" + secret + "'\ndelete tyvoice.main.password\ncommit tyvoice\n")
	if cmd.Run() != nil || getSetting("secret") != secret || getSetting("password") != "" {
		return errSecret
	}
	return nil
}

func handleHelper() bool {
	switch {
	case len(os.Args) == 2 && os.Args[1] == "list":
		fmt.Println("{\"prepare\":{\"settings\":\"\",\"password\":\"\",\"secret\":\"\"}}")
	case len(os.Args) == 3 && os.Args[1] == "call" && os.Args[2] == "prepare":
		json.NewEncoder(os.Stdout).Encode(prepareSecret(keyPath, os.Stdin))
	case len(os.Args) == 2 && os.Args[1] == "migrate":
		if migrate() != nil {
			os.Exit(1)
		}
	case len(os.Args) == 3 && os.Args[1] == "plan":
		p := shenzhen()
		if os.Args[2] == "service" {
			var err error
			p, _, err = serviceAccount()
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}
		} else if os.Args[2] != "ims" {
			os.Exit(1)
		}
		// This whitespace-separated record contains only validated network fields.
		addr, gw := "-", "-"
		if p.Method == "static" {
			addr, gw = p.Address, p.Gateway
		}
		fmt.Println(p.Link, p.Parent, p.VLAN, p.Method, addr, gw, p.LocalPort, p.Reconnect, p.Preset)
	default:
		return false
	}
	return true
}

func voiceIP() (string, error) {
	// Refuse operation outside the isolated voice network.
	ns, err := exec.Command("ip", "netns", "identify", strconv.Itoa(os.Getpid())).Output()
	if err != nil || strings.TrimSpace(string(ns)) != "tyvoice" {
		return "", errors.New("NETWORK_NOT_ISOLATED")
	}
	i, err := net.InterfaceByName(voiceDevice)
	if err != nil {
		return "", errors.New("NO_VLAN")
	}
	addrs, _ := i.Addrs()
	for _, a := range addrs {
		ip, _, _ := net.ParseCIDR(a.String())
		if ip.To4() != nil && unicast(ip.String()) {
			return ip.String(), nil
		}
	}
	return "", errors.New("NO_IPV4")
}

func (p profile) resolve(parent context.Context) (string, []string, error) {
	if unicast(p.nextHost()) {
		return p.peers([]string{p.nextHost()})
	}
	dns := p.DNS
	if dns == "" {
		b, _ := os.ReadFile(leaseDNS)
		dns = strings.TrimSpace(string(b))
	}
	if !unicast(dns) {
		return "", nil, errors.New("NO_DNS")
	}
	r := &net.Resolver{PreferGo: true, Dial: func(c context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(c, network, net.JoinHostPort(dns, "53"))
	}}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	addrs, err := r.LookupIP(ctx, "ip4", p.nextHost()+".")
	if err != nil || len(addrs) == 0 {
		return "", nil, errors.New("NO_DNS")
	}
	ips := make([]string, 0, len(addrs))
	for _, ip := range addrs {
		ips = append(ips, ip.String())
	}
	return p.peers(ips)
}

func permitSIP(port int, peers []string) error {
	// The base input chain drops SIP, including existing flows, until this rule is installed.
	if port < 1024 || port > 65535 || len(peers) == 0 {
		return errors.New("FIREWALL_ERROR")
	}
	for _, ip := range peers {
		if !unicast(ip) {
			return errors.New("FIREWALL_ERROR")
		}
	}
	cmd := exec.Command("nft", "-f", "-")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("insert rule ip tyvoice input udp dport %d ip saddr { %s } accept\n", port, strings.Join(peers, ", ")))
	if cmd.Run() != nil {
		return errors.New("FIREWALL_ERROR")
	}
	return nil
}

func checkVoiceNetwork(ctx context.Context, g *gateway, ip, proxy string, cancel context.CancelFunc) {
	failures := 0
	tick := time.NewTicker(25 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			current, err := voiceIP()
			_, peers, dnsErr := g.profile.resolve(ctx)
			if ctx.Err() != nil {
				return
			}
			if dnsErr != nil || !slices.Contains(peers, proxy) {
				failures++
				status("DNS_CHECK_FAILED")
			} else {
				failures = 0
				if !managed {
					status("DNS_CHECK_OK")
				}
			}
			if !g.busy.Load() && (err != nil || current != ip || failures >= 3) {
				cancel()
				return
			}
		}
	}
}
