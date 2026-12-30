// Package mailtest provides a minimal SMTP server for tests.
package mailtest

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"io"
	"mime/quotedprintable"
	"net"
	"net/http/httptest"
	"net/mail"
	"strings"
	"testing"
	"time"
)

// Message is one accepted email. Secure reports whether it arrived over TLS.
type Message struct {
	From, To string
	Header   mail.Header
	Body     string
	Auth     string
	Secure   bool
}

type Server struct {
	Port     int
	Roots    *x509.CertPool
	Messages chan Message
}

// Start listens on 127.0.0.1. mode is "none", "starttls", or "tls".
func Start(t *testing.T, mode string) *Server {
	t.Helper()
	// Borrow httptest's certificate, which is valid for 127.0.0.1.
	certificates := httptest.NewTLSServer(nil)
	config := certificates.TLS.Clone()
	config.NextProtos = nil
	roots := x509.NewCertPool()
	roots.AddCert(certificates.Certificate())
	certificates.Close()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	server := &Server{Port: listener.Addr().(*net.TCPAddr).Port, Roots: roots, Messages: make(chan Message, 20)}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go server.serve(conn, mode, config)
		}
	}()
	return server
}

// Next returns the next message, failing the test if none arrives.
func (s *Server) Next(t *testing.T) Message {
	t.Helper()
	select {
	case m := <-s.Messages:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no email arrived")
		return Message{}
	}
}

func (s *Server) serve(conn net.Conn, mode string, config *tls.Config) {
	defer func() { conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	secure := mode == "tls"
	if secure {
		conn = tls.Server(conn, config)
	}
	reader := bufio.NewReader(conn)
	reply := func(line string) { _, _ = io.WriteString(conn, line+"\r\n") }
	reply("220 mailtest")
	var m Message
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		switch command := strings.ToUpper(line); {
		case strings.HasPrefix(command, "EHLO"):
			if mode == "starttls" && !secure {
				reply("250-mailtest")
				reply("250 STARTTLS")
			} else {
				reply("250-mailtest")
				reply("250 AUTH PLAIN")
			}
		case command == "STARTTLS":
			reply("220 ready")
			conn = tls.Server(conn, config)
			reader = bufio.NewReader(conn)
			secure = true
		case strings.HasPrefix(command, "AUTH PLAIN "):
			m.Auth = line[len("AUTH PLAIN "):]
			reply("235 ok")
		case strings.HasPrefix(command, "MAIL FROM:"):
			m.From = line[len("MAIL FROM:"):]
			reply("250 ok")
		case strings.HasPrefix(command, "RCPT TO:"):
			m.To = line[len("RCPT TO:"):]
			reply("250 ok")
		case command == "DATA":
			reply("354 go")
			var data strings.Builder
			for {
				part, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				if part == ".\r\n" {
					break
				}
				data.WriteString(strings.TrimPrefix(part, "."))
			}
			parsed, err := mail.ReadMessage(strings.NewReader(data.String()))
			if err != nil {
				reply("554 malformed")
				continue
			}
			body, err := io.ReadAll(quotedprintable.NewReader(parsed.Body))
			if err != nil {
				reply("554 malformed")
				continue
			}
			m.Header, m.Body, m.Secure = parsed.Header, string(body), secure
			s.Messages <- m
			reply("250 ok")
		case command == "QUIT":
			reply("221 bye")
			return
		default:
			reply("250 ok")
		}
	}
}
