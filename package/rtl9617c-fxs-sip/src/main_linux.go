package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/emiago/diago"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

const sys = "/sys/class/fxs/fxs0/"

func read(attr string) string {
	b, e := os.ReadFile(sys + attr)
	if e != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
func set(attr, v string) error { return os.WriteFile(sys+attr, []byte(v), 0600) }
func tone(v string) {
	if set("tone", v) != nil {
		status("TONE_FAILED")
	}
}
func hook() bool { return read("hook") == "1" }

// Open the PCM FIFO only after answer. First open resets both FIFOs in
// rtl9617c-fxs, so audio recorded while dialing cannot enter the RTP leg.
func talk(ctx context.Context, d call, m *diago.DialogMedia) {
	dev, err := os.OpenFile("/dev/fxs0", os.O_RDWR, 0)
	if err != nil {
		status("DEVICE_ERROR")
		m.Close()
		return
	}
	defer dev.Close()
	bridge(ctx, d, m, dev)
}
func watch(ctx context.Context) (context.Context, context.CancelFunc) {
	c, cancel := context.WithCancel(ctx)
	go func() {
		for c.Err() == nil {
			if !hook() {
				cancel()
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	return c, cancel
}
func (g *gateway) incoming(ctx context.Context, d *diago.DialogServerSession) {
	if !g.registered.Load() || !g.allowed(d) {
		status("INCOMING_REJECTED")
		d.Respond(403, "Forbidden", nil)
		return
	}
	if hook() || !g.busy.CompareAndSwap(false, true) {
		status("INCOMING_BUSY")
		d.Respond(486, "Busy Here", nil)
		return
	}
	defer func() { g.busy.Store(false); status("LINE_RELEASED") }()
	if d.Trying() != nil || d.Ringing() != nil {
		return
	}
	if set("ring", "1") != nil {
		d.Respond(480, "Unavailable", nil)
		return
	}
	defer set("ring", "0")
	status("RINGING")
	end := time.Now().Add(45 * time.Second)
	for !hook() {
		if ctx.Err() != nil || d.Context().Err() != nil {
			status("RING_CANCELLED")
			return
		}
		if time.Now().After(end) {
			d.Respond(480, "Temporarily Unavailable", nil)
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	set("ring", "0")
	tone("off")
	status("PICKUP")
	c, cancel := watch(ctx)
	defer cancel()
	m, err := d.Answer(diago.AnswerOptions{})
	if err != nil {
		status("ANSWER_FAILED")
		return
	}
	talk(c, d, m)
	hang(d)
	if hook() {
		tone("busy")
	}
	for hook() && ctx.Err() == nil {
		time.Sleep(100 * time.Millisecond)
	}
	tone("off")
}
func collect(ctx context.Context, dev *os.File, local bool) string {
	var detector detector
	deadline := time.Now().Add(30 * time.Second)
	digits := ""
	tone("dial")
	defer tone("off")
	p := make([]byte, 320)
	for ctx.Err() == nil && time.Now().Before(deadline) {
		if _, e := io.ReadFull(dev, p); e != nil {
			return ""
		}
		d := detector.digit(p)
		if d == 0 {
			continue
		}
		if len(digits) == 0 {
			tone("off")
		}
		if local {
			status("KEY_DETECTED")
		}
		if d == '#' {
			return digits
		}
		if d < '0' || d > '9' || len(digits) >= 20 {
			return ""
		}
		digits += string(d)
		deadline = time.Now().Add(6 * time.Second)
	}
	if ctx.Err() == nil {
		return digits
	}
	return ""
}
func (g *gateway) outgoing(ctx context.Context, local bool) {
	defer g.busy.Store(false)
	status("OFF_HOOK")
	defer func() { tone("off"); status("ON_HOOK") }()
	c, cancel := watch(ctx)
	defer cancel()
	dev, err := os.OpenFile("/dev/fxs0", os.O_RDWR, 0)
	if err != nil {
		status("DEVICE_ERROR")
		return
	}
	digits := collect(c, dev, local)
	dev.Close()
	if c.Err() != nil {
		return
	}
	if local {
		if digits == "159" {
			status("KEY_SEQUENCE_OK")
			tone("ringback")
		} else {
			status("KEY_SEQUENCE_INCOMPLETE")
			tone("busy")
		}
	} else if len(digits) >= 3 && g.registered.Load() {
		tone("ringback")
		cc, stop := context.WithTimeout(c, 65*time.Second)
		d, m, err := g.dial(cc, digits)
		stop()
		tone("off")
		if err == nil {
			talk(c, d, m)
			hang(d)
			d.Close()
		} else {
			status("CALL_FAILED")
		}
		if c.Err() == nil {
			tone("busy")
		}
	} else {
		tone("busy")
	}
	<-c.Done()
}
func (g *gateway) handleLine(ctx context.Context, local bool) {
	for ctx.Err() == nil {
		if hook() && g.busy.CompareAndSwap(false, true) {
			g.outgoing(ctx, local)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Test provider DNS separately from SIP. Never use the home network resolver.
func getSetting(key string) string {
	b, err := exec.Command("/sbin/uci", "-q", "get", "tyvoice.main."+key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(string(b), "\n")
}

func checkVoiceNetwork(ctx context.Context, g *gateway, ip string, cancel context.CancelFunc) {
	failures := 0
	resolver := &net.Resolver{PreferGo: true, Dial: func(c context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(c, network, "192.168.200.1:53")
	}}
	tick := time.NewTicker(25 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			c, cancel := context.WithTimeout(ctx, 4*time.Second)
			addrs, err := resolver.LookupIP(c, "ip4", "bac01.sz.gd.ctcims.cn.")
			cancel()
			if ctx.Err() != nil {
				return
			}
			if err != nil || len(addrs) == 0 {
				status("DNS_CHECK_FAILED")
				failures++
			} else {
				status("DNS_CHECK_OK")
				failures = 0
			}
			if managed && !g.busy.Load() {
				iface, err := net.InterfaceByName("pon0.46")
				found := false
				if err == nil {
					addrs, _ := iface.Addrs()
					for _, a := range addrs {
						x, _, _ := net.ParseCIDR(a.String())
						if x.String() == ip {
							found = true
						}
					}
				}
				if !found || failures >= 3 {
					cancel()
					return
				}
			}
		}
	}
}
func run(ctx context.Context) error {
	if read("auto_mode") != "1" || read("hook") != "0" || read("loopback") != "0" {
		return errors.New("CHECK_HOOK_OR_MODE")
	}
	dir := "/var/run/rtl9617c-fxs"
	if os.MkdirAll(dir, 0700) != nil {
		return errors.New("LOCK_DIR")
	}
	lock, err := os.OpenFile(dir+"/fxs0.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return errors.New("LOCK_FILE")
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("LINE_BUSY")
	}
	defer set("ring", "0")
	defer tone("off")
	if len(os.Args) == 2 && os.Args[1] == "local" {
		g := new(gateway)
		status("LOCAL_READY")
		g.handleLine(ctx, true)
		return nil
	}
	if len(os.Args) != 3 || (!managed && os.Args[1] != "ims") {
		return errors.New("INVALID_MODE")
	}
	proxy := os.Args[2]
	if proxy != "116.31.226.17" && proxy != "116.31.226.1" {
		return errors.New("UNKNOWN_PROXY")
	}
	var acc account
	if managed {
		if getSetting("enabled") != "1" {
			return errors.New("STOPPED")
		}
		acc, err = lineAccount(getSetting("number"), getSetting("password"))
		if err != nil {
			return err
		}
	} else if json.NewDecoder(io.LimitReader(os.Stdin, 2048)).Decode(&acc) != nil || !acc.valid() {
		return errors.New("INVALID_FIELDS")
	}
	iface, err := net.InterfaceByName("pon0.46")
	if err != nil {
		return errors.New("NO_VLAN")
	}
	addrs, _ := iface.Addrs()
	ip := ""
	for _, a := range addrs {
		x, _, _ := net.ParseCIDR(a.String())
		if x.To4() != nil {
			ip = x.String()
		}
	}
	if ip == "" {
		return errors.New("NO_IPV4")
	}
	if _, err := net.InterfaceByName("br-lan"); err == nil {
		return errors.New("NETWORK_NOT_ISOLATED")
	}
	var target atomic.Pointer[gateway]
	// Keep the SIP socket open until our own Contact has been removed.
	sipCtx, stopSIP := context.WithCancel(context.Background())
	defer stopSIP()
	g, err := newGateway(sipCtx, acc, ip, 5060, proxy+":5060", func(d *diago.DialogServerSession) {
		if h := target.Load(); h != nil {
			h.incoming(ctx, d)
		} else {
			d.Respond(480, "Unavailable", nil)
		}
	})
	if err != nil {
		return errors.New("SIP_INIT_FAILED")
	}
	defer g.ua.Close()
	target.Store(g)
	if proxy == "116.31.226.17" {
		status("PROXY_A")
	} else {
		status("PROXY_B")
	}
	if acc.Auth == acc.Number+"@"+domain {
		status("AUTH_FULL")
	} else if strings.Contains(acc.Auth, "@") {
		status("AUTH_OTHER_DOMAIN_ID")
	} else {
		status("AUTH_PLAIN")
	}
	status("REGISTERING")
	if err = g.register(ctx); err != nil {
		return errors.New(code(err))
	}
	defer g.unregister()
	status("REGISTERED")
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	go checkVoiceNetwork(c, g, ip, cancel)
	refreshDone := make(chan struct{})
	go func() {
		defer close(refreshDone)
		if err := g.tx.QualifyLoop(c); err != nil && c.Err() == nil {
			status("REFRESH_FAILED")
			cancel()
		}
	}()
	g.handleLine(c, false)
	cancel()
	<-refreshDone // QualifyLoop and unregister share the REGISTER request.
	if managed && ctx.Err() == nil {
		return errors.New("RECONNECTING")
	}
	return nil
}
func main() {
	quiet()
	managed = len(os.Args) == 3 && os.Args[1] == "service"
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt, syscall.SIGHUP)
	defer cancel()
	if err := run(ctx); err != nil {
		fmt.Println(err)
		setState(err.Error())
		switch err.Error() {
		case "RECONNECTING", "NO_IPV4", "NO_VLAN", "TIMEOUT", "TRANSPORT_ERROR":
			os.Exit(75)
		}
		os.Exit(1)
	}
}
