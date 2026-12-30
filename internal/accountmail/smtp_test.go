package accountmail

import (
	"context"
	"encoding/base64"
	"mime"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/prasenjit-net/openid-connect-server/internal/accountmail/mailtest"
	"github.com/prasenjit-net/openid-connect-server/internal/config"
)

func testSender(t *testing.T, server *mailtest.Server, mode string) *smtpSender {
	t.Helper()
	sender, err := newSMTPSender(config.EmailConfig{Host: "127.0.0.1", Port: server.Port, From: "Identität <identity@example.com>", Username: "user", Password: "secret", TLS: mode})
	if err != nil {
		t.Fatal(err)
	}
	sender.roots = server.Roots
	return sender
}

func testContext(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestSendInEachTLSMode(t *testing.T) {
	body := "Hëllo\n.leading dot\n" + strings.Repeat("https://example.com/long?x=y&", 10) + "\n"
	for _, mode := range []string{"none", "starttls", "tls"} {
		t.Run(mode, func(t *testing.T) {
			server := mailtest.Start(t, mode)
			if err := testSender(t, server, mode).send(testContext(t), message{to: "person@example.com", subject: "Résumé", body: body}); err != nil {
				t.Fatal(err)
			}
			got := server.Next(t)
			if got.Secure != (mode != "none") {
				t.Errorf("secure = %t", got.Secure)
			}
			if strings.ReplaceAll(got.Body, "\r\n", "\n") != body {
				t.Errorf("body changed in transit: %q", got.Body)
			}
			if subject, _ := new(mime.WordDecoder).DecodeHeader(got.Header.Get("Subject")); subject != "Résumé" {
				t.Errorf("subject = %q", subject)
			}
			if !strings.HasPrefix(got.To, "<person@example.com>") || got.Header.Get("To") != "<person@example.com>" {
				t.Errorf("recipient = %q, header %q", got.To, got.Header.Get("To"))
			}
			if want := base64.StdEncoding.EncodeToString([]byte("\x00user\x00secret")); got.Auth != want {
				t.Errorf("credentials were not sent")
			}
		})
	}
}

func TestSendRefusesInsecureConnections(t *testing.T) {
	m := message{to: "person@example.com", subject: "s", body: "b"}
	t.Run("starttls not offered", func(t *testing.T) {
		server := mailtest.Start(t, "none")
		if err := testSender(t, server, "starttls").send(testContext(t), m); err == nil || len(server.Messages) != 0 {
			t.Fatalf("sent without TLS: %v", err)
		}
	})
	t.Run("untrusted certificate", func(t *testing.T) {
		server := mailtest.Start(t, "starttls")
		sender := testSender(t, server, "starttls")
		sender.roots = nil
		if err := sender.send(testContext(t), m); err == nil || len(server.Messages) != 0 {
			t.Fatalf("trusted an unknown certificate: %v", err)
		}
	})
}

func TestEncodeRejectsHeaderInjection(t *testing.T) {
	data, err := encode(mail.Address{Address: "a@example.com"}, message{to: "b@example.com", subject: "x\r\nBcc: c@example.com"}, time.Now())
	if err == nil && strings.Contains(string(data), "\nBcc:") {
		t.Fatal("subject injected a header")
	}
}
