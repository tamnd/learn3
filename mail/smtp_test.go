package mail

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http/httptest"
	"net/mail"
	"strings"
	"testing"
	"time"
)

// post is a small mail server. It takes one connection and says what it got.
type post struct {
	*testing.T
	address  string
	cert     *tls.Config
	roots    *x509.CertPool
	tls      bool   // from the first byte
	startTLS bool   // it offers STARTTLS
	refuse   string // the command that it refuses
	silent   bool   // it does not answer at all
	got      chan string
}

func newPost(t *testing.T, p post) *post {
	t.Helper()
	// The test server of net/http has a certificate for 127.0.0.1 and example.com.
	web := httptest.NewTLSServer(nil)
	defer web.Close()
	p.T, p.got = t, make(chan string, 1)
	p.cert = &tls.Config{Certificates: web.TLS.Certificates, MinVersion: tls.VersionTLS12}
	p.roots = x509.NewCertPool()
	p.roots.AddCert(web.Certificate())
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	p.address = l.Addr().String()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		p.got <- p.talk(c)
	}()
	return &p
}

// talk returns all commands, and "+" in front of each one that came over TLS.
func (p *post) talk(c net.Conn) string {
	defer func() { _ = c.Close() }()
	var all strings.Builder
	if p.silent {
		_, _ = io.Copy(io.Discard, c)
		return ""
	}
	safe := p.tls
	if p.tls {
		c = tls.Server(c, p.cert)
	}
	r := bufio.NewReader(c)
	say := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
	say("220 ready")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return all.String()
		}
		if safe {
			all.WriteByte('+')
		}
		all.WriteString(line)
		word, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		if word == p.refuse {
			say("550 no")
			continue
		}
		switch word {
		case "EHLO":
			say("250-hello")
			if p.startTLS && !safe {
				say("250-STARTTLS")
			}
			say("250 AUTH PLAIN")
		case "STARTTLS":
			say("220 go")
			c = tls.Server(c, p.cert)
			r, safe = bufio.NewReader(c), true
		case "AUTH":
			say("235 hello")
		case "DATA":
			say("354 go")
			for line != ".\r\n" && err == nil {
				line, err = r.ReadString('\n')
				all.WriteString(line)
			}
			say("250 taken")
		case "QUIT":
			say("221 bye")
			return all.String()
		default:
			say("250 ok")
		}
	}
}

func (p *post) sender(server string) *SMTP {
	p.Helper()
	s, err := NewSMTP(strings.ReplaceAll(server, "HOST", p.address), `"Phòng học" <learn3@example.org>`)
	if err != nil {
		p.Fatal(err)
	}
	s.roots = p.roots
	s.here = !p.startTLS && p.refuse == "" // else the server is somewhere in the network
	return s
}

func TestSMTP(t *testing.T) {
	letter := Message{To: "Kim@Example.org", Subject: "Đăng nhập\r\nBcc: lan@example.org", Text: "Chào @kim,\n\n.\nhttps://learn.example/mail/" + strings.Repeat("a", 90) + "\n", Stop: "https://learn.example/stop/x"}
	for name, c := range map[string]struct {
		post   post
		server string
	}{
		"smtps":            {post{tls: true}, "smtps://kim:a%40b@HOST"},
		"starttls":         {post{startTLS: true}, "smtp://kim:a%40b@HOST"},
		"on this computer": {post{}, "smtp://HOST"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPost(t, c.post)
			if err := p.sender(c.server).Send(t.Context(), letter); err != nil {
				t.Fatal(err)
			}
			got := <-p.got
			safe, want := "", []string{"EHLO example.org\r\n", "MAIL FROM:<learn3@example.org>", "RCPT TO:<kim@example.org>\r\n", "DATA\r\n", "QUIT\r\n"}
			if p.tls || p.startTLS {
				safe = "+"
				want = append(want, "AUTH PLAIN AGtpbQBhQGI=") // kim and a@b
			}
			for _, w := range want {
				if !strings.Contains(got, safe+w) {
					t.Errorf("%q is not in %s", safe+w, got)
				}
			}
			_, text, _ := strings.Cut(got, "DATA\r\n")
			m, err := mail.ReadMessage(strings.NewReader(text))
			if err != nil {
				t.Fatal(err)
			}
			subject, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
			if err != nil || subject != "Đăng nhập  Bcc: lan@example.org" || m.Header.Get("Bcc") != "" {
				t.Errorf("the subject is %q, %v", subject, err)
			}
			if from, err := m.Header.AddressList("From"); err != nil || from[0].Name != "Phòng học" {
				t.Errorf("the sender is %v, %v", from, err)
			}
			if at, err := m.Header.Date(); err != nil || time.Since(at) > time.Hour {
				t.Errorf("the time is %v, %v", at, err)
			}
			if m.Header.Get("Auto-Submitted") != "auto-generated" || !strings.HasSuffix(m.Header.Get("Message-Id"), "@example.org>") {
				t.Errorf("the header is %v", m.Header)
			}
			if m.Header.Get("List-Unsubscribe") != "<https://learn.example/stop/x>" || m.Header.Get("List-Unsubscribe-Post") != "List-Unsubscribe=One-Click" {
				t.Errorf("the letter has no way to stop: %v", m.Header)
			}
			b, err := io.ReadAll(quotedprintable.NewReader(m.Body))
			if err != nil || !strings.HasPrefix(strings.ReplaceAll(string(b), "\r\n", "\n"), strings.Replace(letter.Text, "\n.\n", "\n..\n", 1)) {
				t.Errorf("the text is %q, %v", b, err)
			}
		})
	}
}

func TestSMTPRefuses(t *testing.T) {
	letter := Message{To: "kim@example.org", Subject: "A", Text: "B"}
	for name, c := range map[string]struct {
		post   post
		server string
		want   string
	}{
		"wrong password": {post{tls: true, refuse: "AUTH"}, "smtps://kim:secret@HOST", "550"},
		"no STARTTLS":    {post{refuse: "AUTH"}, "smtp://kim:secret@HOST", "no STARTTLS"},
		"no such person": {post{tls: true, refuse: "RCPT"}, "smtps://HOST", "550"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPost(t, c.post)
			err := p.sender(c.server).Send(t.Context(), letter)
			if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "secret") {
				t.Errorf("the error is %v", err)
			}
			if got := <-p.got; strings.Contains(got, "DATA") {
				t.Errorf("the server got %s", got)
			}
		})
	}
	t.Run("another certificate", func(t *testing.T) {
		p := newPost(t, post{startTLS: true})
		s := p.sender("smtp://kim:secret@HOST")
		s.roots = x509.NewCertPool()
		if err := s.Send(t.Context(), letter); err == nil {
			t.Error("the letter went to a server that nobody knows")
		}
		if got := <-p.got; strings.Contains(got, "AUTH") {
			t.Errorf("the server got %s", got)
		}
	})
	t.Run("no answer", func(t *testing.T) {
		p := newPost(t, post{silent: true})
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		if err := p.sender("smtp://HOST").Check(ctx); err == nil || ctx.Err() == nil {
			t.Errorf("the error is %v", err)
		}
	})
	if err := new(SMTP).Send(t.Context(), Message{To: "kim@example.org\r\nRCPT TO:<lan@example.org>"}); err == nil {
		t.Error("the address has a second line")
	}
}

func TestNewSMTP(t *testing.T) {
	for server, want := range map[string]string{"smtp://mail.example.org": "mail.example.org:587", "smtps://mail.example.org": "mail.example.org:465", "smtp://[::1]:25": "[::1]:25"} {
		if s, err := NewSMTP(server, "learn3@example.org"); err != nil || s.Server() != want || s.From() != "learn3@example.org" {
			t.Errorf("%s: %v, %v", server, s, err)
		}
	}
	for _, server := range []string{"", "mail.example.org:587", "http://mail.example.org", "smtp://", "smtp://kim:secret%zz@mail.example.org", "smtp://kim:secret@mail.example.org/a"} {
		if _, err := NewSMTP(server, "learn3@example.org"); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: the error is %v", server, err)
		}
	}
	if _, err := NewSMTP("smtp://mail.example.org", "learn3"); err == nil {
		t.Error("the sender has no address")
	}
}
