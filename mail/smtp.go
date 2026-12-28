package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/netip"
	"net/smtp"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// SMTP sends letters with a mail server.
type SMTP struct {
	host, port string
	tls        bool // from the first byte, and not after STARTTLS
	here       bool // the mail server is on this computer
	user       *url.Userinfo
	from       mail.Address
	domain     string         // of the sender
	roots      *x509.CertPool // for a test
}

// NewSMTP reads the address of a mail server, as smtp://name:password@mail.example.org:587 or smtps://name:password@mail.example.org:465, and the address of the sender, as "Study room <learn3@example.org>".
//
// With smtps the connection has TLS from the start. With smtp the server must offer STARTTLS. A server on this computer needs no TLS, and its certificate is often one that nobody can check. The port is 465 or 587 when the address has none.
func NewSMTP(server, from string) (*SMTP, error) {
	u, err := url.Parse(server)
	// The error of url.Parse has the complete text in it, and with it the password.
	if err != nil || u.Scheme != "smtp" && u.Scheme != "smtps" || u.Hostname() == "" || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("the address of a mail server is as smtp://name:password@mail.example.org:587 or smtps://name:password@mail.example.org:465, and a special character in the password is written as in a web address")
	}
	a, err := mail.ParseAddress(from)
	if err != nil {
		return nil, fmt.Errorf("the sender %q is not a mail address, as learn3@example.org", from)
	}
	s := &SMTP{host: u.Hostname(), port: u.Port(), tls: u.Scheme == "smtps", user: u.User, from: *a}
	s.domain = a.Address[strings.LastIndex(a.Address, "@")+1:]
	ip, err := netip.ParseAddr(s.host)
	s.here = s.host == "localhost" || err == nil && ip.IsLoopback()
	if s.port == "" {
		s.port = "587"
		if s.tls {
			s.port = "465"
		}
	}
	return s, nil
}

// Server returns the name and the port of the mail server.
func (s *SMTP) Server() string { return net.JoinHostPort(s.host, s.port) }

// From returns the address of the sender.
func (s *SMTP) From() string { return s.from.Address }

// Check connects and signs in, and sends nothing.
func (s *SMTP) Check(ctx context.Context) error {
	return s.with(ctx, func(c *smtp.Client) error { return c.Noop() })
}

// Send gives one letter to the server.
func (s *SMTP) Send(ctx context.Context, m Message) error {
	to, ok := Clean(m.To)
	if !ok {
		return errors.New("mail: the letter has no address")
	}
	m.To = to
	return s.with(ctx, func(c *smtp.Client) error {
		if err := c.Mail(s.from.Address); err != nil {
			return err
		}
		if err := c.Rcpt(m.To); err != nil {
			return err
		}
		w, err := c.Data()
		if err != nil {
			return err
		}
		if err := s.write(w, m, time.Now()); err != nil {
			return err // without the end of the letter, so the server does not send it
		}
		return w.Close()
	})
}

// with opens a connection for one function.
func (s *SMTP) with(ctx context.Context, fn func(c *smtp.Client) error) (err error) {
	wire, err := new(net.Dialer).DialContext(ctx, "tcp", s.Server())
	if err != nil {
		return err
	}
	// The package smtp knows no context, so the end of the context closes the connection.
	defer context.AfterFunc(ctx, func() { _ = wire.Close() })()
	defer func() {
		_ = wire.Close()
		if err != nil && ctx.Err() != nil {
			err = errors.Join(ctx.Err(), err)
		}
	}()
	config := &tls.Config{ServerName: s.host, RootCAs: s.roots, MinVersion: tls.VersionTLS12}
	conn := wire
	if s.tls {
		conn = tls.Client(wire, config)
	}
	c, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return err
	}
	if err := c.Hello(s.domain); err != nil {
		return err
	}
	if !s.tls && !s.here {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("the mail server offers no STARTTLS, so a letter would go over the network as plain text")
		}
		if err := c.StartTLS(config); err != nil {
			return err
		}
	}
	if s.user != nil {
		password, _ := s.user.Password()
		if err := c.Auth(smtp.PlainAuth("", s.user.Username(), password, s.host)); err != nil {
			return err
		}
	}
	if err := fn(c); err != nil {
		return err
	}
	_ = c.Quit() // the server has the letter already, and an error here must not send it a second time
	return nil
}

// write writes a letter with its header.
func (s *SMTP) write(w io.Writer, m Message, now time.Time) error {
	var b bytes.Buffer
	subject := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, m.Subject)
	head := [][2]string{
		{"From", s.from.String()},
		{"To", "<" + m.To + ">"},
		{"Subject", mime.QEncoding.Encode("utf-8", subject)},
		{"Date", now.Format(time.RFC1123Z)},
		{"Message-ID", "<" + strings.ToLower(rand.Text()) + "@" + s.domain + ">"},
		{"Auto-Submitted", "auto-generated"}, // so that nobody answers with "I am on holiday"
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "quoted-printable"},
	}
	if m.Stop != "" {
		stop, err := url.Parse(m.Stop)
		if err != nil {
			return errors.New("mail: the address that ends the letters is not an address")
		}
		head = append(head, [2]string{"List-Unsubscribe", "<" + stop.String() + ">"})
		if stop.Scheme == "https" {
			// The mail program sends the POST itself, and no page opens. This is RFC 8058.
			head = append(head, [2]string{"List-Unsubscribe-Post", "List-Unsubscribe=One-Click"})
		}
	}
	for _, h := range head {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	q := quotedprintable.NewWriter(&b)
	_, _ = io.WriteString(q, m.Text) // a buffer returns no errors
	_ = q.Close()
	_, err := w.Write(b.Bytes())
	return err
}
