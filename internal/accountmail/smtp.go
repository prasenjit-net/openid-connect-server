// Package accountmail sends account security emails.
package accountmail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/prasenjit-net/openid-connect-server/internal/config"
)

type message struct {
	to      string
	subject string
	body    string
}

type sender interface {
	send(context.Context, message) error
}

type smtpSender struct {
	cfg  config.EmailConfig
	from mail.Address
	// roots overrides the system certificate pool in tests.
	roots *x509.CertPool
}

func newSMTPSender(cfg config.EmailConfig) (*smtpSender, error) {
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, fmt.Errorf("email.from: %w", err)
	}
	return &smtpSender{cfg: cfg, from: *from}, nil
}

func (s *smtpSender) send(ctx context.Context, m message) error {
	data, err := encode(s.from, m, time.Now())
	if err != nil {
		return err
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port)))
	if err != nil {
		return err
	}
	defer conn.Close()
	// net/smtp has no context support, so bound the whole conversation here.
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return err
		}
	}
	tlsConfig := &tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12, RootCAs: s.roots}
	if s.cfg.TLS == "tls" {
		conn = tls.Client(conn, tlsConfig)
	}
	client, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		return err
	}
	defer client.Close()
	if err := client.Hello(domain(s.from.Address)); err != nil {
		return err
	}
	if s.cfg.TLS == "starttls" {
		// Never fall back to plain text when the server does not offer it.
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("mail server does not support STARTTLS")
		}
		if err := client.StartTLS(tlsConfig); err != nil {
			return err
		}
	}
	if s.cfg.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)); err != nil {
			return err
		}
	}
	if err := client.Mail(s.from.Address); err != nil {
		return err
	}
	if err := client.Rcpt(m.to); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := writer.Write(data); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	// The server has accepted the message; a failed goodbye does not matter.
	_ = client.Quit()
	return nil
}

func domain(address string) string { return address[strings.LastIndex(address, "@")+1:] }

func encode(from mail.Address, m message, now time.Time) ([]byte, error) {
	var out bytes.Buffer
	for _, header := range [][2]string{
		{"From", from.String()},
		{"To", (&mail.Address{Address: m.to}).String()},
		{"Subject", mime.QEncoding.Encode("utf-8", m.subject)},
		{"Date", now.Format(time.RFC1123Z)},
		{"Message-ID", "<" + rand.Text() + "@" + domain(from.Address) + ">"},
		{"Auto-Submitted", "auto-generated"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "quoted-printable"},
	} {
		if strings.ContainsAny(header[1], "\r\n") {
			return nil, fmt.Errorf("invalid %s header", header[0])
		}
		fmt.Fprintf(&out, "%s: %s\r\n", header[0], header[1])
	}
	out.WriteString("\r\n")
	body := quotedprintable.NewWriter(&out)
	if _, err := body.Write([]byte(m.body)); err != nil {
		return nil, err
	}
	if err := body.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
