package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"github.com/emiago/diago"
	"github.com/zaf/g711"
	"math"
	"net"
	"strings"
	"testing"
	"time"
)

func TestKeys(t *testing.T) {
	var d detector
	got := ""
	for i := 0; i < 16; i++ {
		for j := 0; j < 6; j++ {
			pcm := make([]byte, 320)
			if j < 4 {
				for k := 0; k < 160; k++ {
					phase := 2 * math.Pi * float64(k+160*j) / 8000
					v := math.Sin(phase*freq[i/4]) + math.Sin(phase*freq[4+i%4])
					binary.LittleEndian.PutUint16(pcm[2*k:], uint16(int16(4000*v)))
				}
			}
			if b := d.digit(pcm); b != 0 {
				got += string(b)
			}
		}
	}
	if got != "123A456B789C*0#D" {
		t.Fatal(got)
	}
	for j := 0; j < 10; j++ {
		p := make([]byte, 320)
		for k := 0; k < 160; k++ {
			binary.LittleEndian.PutUint16(p[2*k:], uint16(int16(6000*math.Sin(2*math.Pi*450*float64(k)/8000))))
		}
		if d.digit(p) != 0 {
			t.Fatal("false tone")
		}
	}
}
func localPort(t *testing.T) int {
	a, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	return a.LocalAddr().(*net.UDPAddr).Port
}
func TestRegister(t *testing.T) {
	quiet()
	c, stop := context.WithTimeout(context.Background(), 6*time.Second)
	defer stop()
	mock, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	defer mock.Close()
	a := account{"+8675500000000", "+8675500000000@gd.ctcims.cn", "local-fake"}
	g, e := newGateway(c, a, "127.0.0.1", localPort(t), mock.LocalAddr().String(), func(*diago.DialogServerSession) {})
	if e != nil {
		t.Fatal(e)
	}
	defer g.ua.Close()
	results := make(chan error, 1)
	go func() {
		mock.SetDeadline(time.Now().Add(5 * time.Second))
		b := make([]byte, 8192)
		for i := 0; i < 3; i++ {
			n, src, e := mock.ReadFromUDP(b)
			if e != nil {
				results <- e
				return
			}
			req := string(b[:n])
			hdr := func(k string) string {
				for _, line := range strings.Split(req, "\r\n") {
					if strings.HasPrefix(strings.ToLower(line), strings.ToLower(k)+":") {
						return line
					}
				}
				return ""
			}
			if !strings.HasPrefix(req, "REGISTER sip:"+domain+" SIP/2.0") || !strings.Contains(hdr("To"), a.Number+"@"+domain) || !strings.Contains(hdr("From"), a.Number+"@"+domain) || !strings.Contains(hdr("Contact"), a.Number+"@127.0.0.1") || strings.Contains(req, a.Password) {
				results <- fmt.Errorf("registration identity error")
				return
			}
			status := "200 OK"
			extra := ""
			if i == 0 {
				status = "401 Unauthorized"
				extra = "WWW-Authenticate: Digest realm=\"gd.ctcims.cn\", nonce=\"abc\", algorithm=MD5, qop=\"auth\"\r\n"
			} else if i == 1 && !strings.Contains(hdr("Authorization"), a.Auth) {
				results <- fmt.Errorf("digest missing")
				return
			}
			if i == 2 && hdr("Expires") != "Expires: 0" {
				results <- fmt.Errorf("incorrect expiry")
				return
			}
			resp := "SIP/2.0 " + status + "\r\n" + hdr("Via") + "\r\n" + hdr("Call-ID") + "\r\n" + hdr("CSeq") + "\r\n" + hdr("From") + "\r\n" + hdr("To") + ";tag=testing\r\n" + hdr("Contact") + "\r\n" + extra + "Content-Length: 0\r\n\r\n"
			mock.WriteToUDP([]byte(resp), src)
		}
		results <- nil
	}()
	if e = g.register(c); e != nil {
		select {
		case why := <-results:
			t.Fatal(e, why)
		default:
			t.Fatal(e)
		}
	}
	g.unregister()
	if e := <-results; e != nil {
		t.Fatal(e)
	}
}
func TestCall(t *testing.T) {
	quiet()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	callee := localPort(t)
	signal := make(chan error, 1)
	b, e := newGateway(ctx, account{Number: "12345"}, "127.0.0.1", callee, "", func(d *diago.DialogServerSession) {
		d.Trying()
		d.Ringing()
		m, e := d.Answer(diago.AnswerOptions{})
		if e != nil {
			signal <- e
			return
		}
		defer m.Close()
		r, _ := m.AudioReader()
		w, _ := m.AudioWriter()
		data := make([]byte, 2048)
		n, e := r.Read(data)
		if e != nil {
			signal <- e
			return
		}
		_, e = w.Write(data[:n])
		signal <- e
		select {
		case <-ctx.Done():
		case <-d.Context().Done():
		}
	})
	if e != nil {
		t.Fatal(e)
	}
	defer b.ua.Close()
	a, e := newGateway(ctx, account{Number: "67890"}, "127.0.0.1", localPort(t), fmt.Sprintf("127.0.0.1:%d", callee), func(*diago.DialogServerSession) {})
	if e != nil {
		t.Fatal(e)
	}
	defer a.ua.Close()
	d, m, e := a.dial(ctx, "12345")
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	defer m.Close()
	var prop diago.MediaProps
	r, _ := m.AudioReader(diago.WithAudioReaderMediaProps(&prop))
	w, _ := m.AudioWriter()
	if prop.Codec.PayloadType != 8 {
		t.Fatal(prop.Codec)
	}
	data := g711.EncodeAlaw(bytes.Repeat([]byte{11, 22}, 160))
	if _, e = w.Write(data); e != nil {
		t.Fatal(e)
	}
	select {
	case e = <-signal:
		if e != nil {
			t.Fatal(e)
		}
	case <-ctx.Done():
		t.Fatal("no return")
	}
	ret := make([]byte, 2048)
	n, e := r.Read(ret)
	if e != nil || !bytes.Equal(ret[:n], data) {
		t.Fatal(n, e)
	}
	hang(d)
}

func TestLineAccount(t *testing.T) {
	a, err := lineAccount("075500000000", "00123456")
	if err != nil || a.Number != "+8675500000000" || a.Auth != a.Number+"@"+domain || a.Password != "00123456" {
		t.Fatal("bad identity")
	}
	for _, x := range [][2]string{{"07550000000", "00123456"}, {"075500000000", "1234567"}, {"075500000000", "0123456\n"}, {"075500000000", "abcdef12"}} {
		if _, err := lineAccount(x[0], x[1]); err == nil {
			t.Error("invalid input accepted")
		}
	}
}
