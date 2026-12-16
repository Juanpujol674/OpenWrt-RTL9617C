package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/emiago/diago"
	"github.com/emiago/diago/media"
	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
	"github.com/zaf/g711"
	"io"
	"log/slog"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const domain = "gd.ctcims.cn"

type account struct{ Number, Auth, Password string }

func (a account) valid() bool {
	return regexp.MustCompile(`^\+?\d{7,17}$`).MatchString(a.Number) && regexp.MustCompile(`^[+0-9a-zA-Z._-]{3,64}(@gd\.ctcims\.cn)?$`).MatchString(a.Auth) && len(a.Password) > 0 && len(a.Password) < 256 && !strings.ContainsAny(a.Password, "\r\n\x00")
}

type gateway struct {
	acc        account
	proxy      string
	ua         *sipgo.UserAgent
	dg         *diago.Diago
	tx         *diago.RegisterTransaction
	registered atomic.Bool
	busy       atomic.Bool
}

func quiet() {
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
}

var managed bool

func status(msg string) {
	if managed {
		switch msg {
		case "DNS_CHECK_OK":
			return
		case "ON_HOOK", "LINE_RELEASED":
			setState("REGISTERED")
		case "REGISTERING", "REGISTERED", "RINGING", "PICKUP", "OFF_HOOK", "CONNECTED":
			setState(msg)
		}
	}
	fmt.Println(msg)
}
func setState(msg string) {
	if managed {
		_ = os.WriteFile("/var/run/tyvoice.state", []byte(msg+"\n"), 0600)
	}
}

func lineAccount(number, password string) (account, error) {
	if !regexp.MustCompile("^0755[0-9]{8}$").MatchString(number) ||
		!regexp.MustCompile("^[0-9]{8}$").MatchString(password) {
		return account{}, errors.New("INVALID_FIELDS")
	}
	n := "+86" + number[1:]
	return account{Number: n, Auth: n + "@" + domain, Password: password}, nil
}

func newGateway(ctx context.Context, a account, ip string, port int, proxy string, incoming diago.ServeDialogFunc) (*gateway, error) {
	u, err := sipgo.NewUA(sipgo.WithUserAgent(a.Number), sipgo.WithUserAgentHostname(domain))
	if err != nil {
		return nil, err
	}
	g := &gateway{acc: a, proxy: proxy, ua: u}
	g.dg = diago.NewDiago(u, diago.WithTransport(diago.Transport{Transport: "udp", BindHost: ip, BindPort: port}), diago.WithMediaConfig(diago.MediaConfig{Codecs: []media.Codec{media.CodecAudioAlaw, media.CodecAudioUlaw}}))
	if err = g.dg.ServeBackground(ctx, incoming); err != nil {
		u.Close()
		return nil, err
	}
	return g, nil
}
func (g *gateway) register(ctx context.Context) error {
	tx, err := g.dg.RegisterTransaction(ctx, sip.Uri{Scheme: "sip", Host: domain, User: g.acc.Number}, diago.RegisterOptions{
		Username: g.acc.Auth, Password: g.acc.Password, ProxyHost: g.proxy, Expiry: 3600 * time.Second})
	if err != nil {
		return err
	}
	tx.Origin.AppendHeader(sip.NewHeader("User-Agent", "TYVoice/0.1"))
	tx.Origin.AppendHeader(sip.NewHeader("Allow", "INVITE, ACK, CANCEL, BYE, OPTIONS"))
	g.tx = tx
	c, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err = tx.Register(c); err != nil {
		diagnoseRegister(err)
		return err
	}
	g.registered.Store(true)
	return nil
}

// No free-form response text, usernames or challenge parameters leave this process.
func diagnoseRegister(err error) {
	var e *diago.RegisterResponseError
	if !errors.As(err, &e) || e.RegisterReq == nil || e.RegisterRes == nil {
		return
	}
	req, res := e.RegisterReq, e.RegisterRes
	if req.GetHeader("Authorization") != nil || req.GetHeader("Proxy-Authorization") != nil {
		status("PHASE_AFTER_DIGEST")
	} else {
		status("PHASE_BEFORE_DIGEST")
	}
	if h := res.GetHeader("Retry-After"); h != nil {
		n, err := strconv.Atoi(strings.Split(strings.TrimSpace(h.Value()), " ")[0])
		if err == nil && n >= 0 && n <= 86400 {
			status(fmt.Sprintf("RETRY_AFTER_%d", n))
		}
	}
	if h := res.GetHeader("Min-Expires"); h != nil {
		n, err := strconv.Atoi(strings.TrimSpace(h.Value()))
		if err == nil && n > 0 && n <= 86400 {
			status(fmt.Sprintf("MIN_EXPIRES_%d", n))
		}
	}
	s := strings.ToLower(res.Reason)
	for _, k := range []string{"Warning", "Reason"} {
		if h := res.GetHeader(k); h != nil {
			s += " " + strings.ToLower(h.Value())
		}
	}
	for _, word := range []string{"not found", "unknown user", "not exist", "private identity", "public identity", "forbidden", "not allowed", "invalid user", "domain", "timeout", "internal server", "server internal", "routing", "unavailable", "authentication", "overload", "too frequent", "syntax", "format", "not registered", "binding", "illegal", "expired", "wrong password"} {
		if strings.Contains(s, word) {
			status("HINT_" + strings.ToUpper(strings.ReplaceAll(word, " ", "_")))
		}
	}
}

// Limit de-registration to this device's contact only.
func (g *gateway) unregister() {
	if !g.registered.Swap(false) {
		return
	}
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	g.tx.Origin.RemoveHeader("Expires")
	ex := sip.ExpiresHeader(0)
	g.tx.Origin.AppendHeader(&ex)
	if g.tx.Qualify(c) == nil {
		status("UNREGISTERED")
	} else {
		status("UNREGISTER_UNCONFIRMED")
	}
}
func (g *gateway) allowed(d *diago.DialogServerSession) bool {
	from, _, err := net.SplitHostPort(d.InviteRequest.Source())
	if err != nil || !(from == "116.31.226.17" || from == "116.31.226.1") {
		return false
	}
	req := d.InviteRequest
	if req.To() == nil {
		return false
	}
	for _, n := range []string{req.Recipient.User, req.To().Address.User} {
		if strings.TrimPrefix(n, "+") == strings.TrimPrefix(g.acc.Number, "+") {
			return true
		}
	}
	return false
}
func (g *gateway) dial(ctx context.Context, digits string) (*diago.DialogClientSession, *diago.DialogMedia, error) {
	d, err := g.dg.NewDialog(sip.Uri{Scheme: "sip", Host: domain, User: digits}, diago.NewDialogOptions{Transport: "udp"})
	if err != nil {
		return nil, nil, err
	}
	d.InviteRequest.SetDestination(g.proxy)
	opts := diago.InviteClientOptions{Username: g.acc.Auth, Password: g.acc.Password, OnResponse: func(r *sip.Response) error { status(fmt.Sprintf("CALL_RESPONSE_%d", r.StatusCode)); return nil }}
	opts.WithCaller("", g.acc.Number, domain)
	m, err := d.Invite(ctx, opts)
	if err == nil {
		err = d.Ack(ctx)
	}
	if err != nil {
		d.Close()
		return nil, nil, err
	}
	return d, m, nil
}
func code(err error) string {
	var e *diago.RegisterResponseError
	if errors.As(err, &e) {
		return fmt.Sprintf("SIP_%d", e.StatusCode())
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "TIMEOUT"
	}
	return "TRANSPORT_ERROR"
}

type call interface {
	Context() context.Context
	Hangup(context.Context) error
}

func hang(d call) {
	c, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	d.Hangup(c)
}

// Each network packet carries 8 kHz G.711 samples. Keep audio in memory only.
func bridge(ctx context.Context, d call, m *diago.DialogMedia, dev *os.File) {
	defer m.Close()
	var props diago.MediaProps
	in, e := m.AudioReader(diago.WithAudioReaderMediaProps(&props))
	if e != nil {
		return
	}
	out, e := m.AudioWriter()
	if e != nil {
		return
	}
	enc, dec := g711.EncodeAlaw, g711.DecodeAlaw
	if props.Codec.PayloadType == 0 {
		enc, dec = g711.EncodeUlaw, g711.DecodeUlaw
	} else if props.Codec.PayloadType != 8 {
		return
	}
	status("CONNECTED")
	rx := make(chan []byte, 8)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(rx)
		buf := make([]byte, 2048)
		for {
			n, e := in.Read(buf)
			if e != nil {
				return
			}
			if n <= 0 || n > 960 {
				continue
			}
			select {
			case rx <- dec(buf[:n]):
			case <-done:
				return
			default:
			}
		}
	}()
	var sent, received int
	defer func() { status(fmt.Sprintf("RTP_TX_%d_RX_%d", sent, received)) }()
	p := make([]byte, 320)
	for ctx.Err() == nil && d.Context().Err() == nil {
		if _, e = io.ReadFull(dev, p); e != nil {
			return
		}
		if _, e = out.Write(enc(p)); e != nil {
			return
		}
		sent++
		select {
		case b, ok := <-rx:
			if !ok {
				return
			}
			if _, e = dev.Write(b); e != nil {
				return
			}
			received++
		default:
		}
	}
}
