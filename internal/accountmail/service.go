package accountmail

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/prasenjit-net/openid-connect-server/internal/config"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

const (
	workers     = 4
	queueSize   = 100
	sendTimeout = 20 * time.Second
)

// Service prepares and sends account emails outside the requests that cause
// them. Account lookup also happens here, so a response cannot reveal through
// its content or timing whether an account exists.
type Service struct {
	identity *identity.Service
	sender   sender
	logger   *slog.Logger
	appName  string
	appURL   string
	resetTTL time.Duration
	jobs     chan func(context.Context)
}

// New returns nil when no mail server is configured.
func New(cfg config.Config, users *identity.Service, logger *slog.Logger) (*Service, error) {
	if !cfg.Email.Enabled() {
		return nil, nil
	}
	sender, err := newSMTPSender(cfg.Email)
	if err != nil {
		return nil, err
	}
	return &Service{
		identity: users, sender: sender, logger: logger,
		appName: cfg.App.Name, appURL: strings.TrimRight(cfg.App.URL, "/"), resetTTL: cfg.Auth.PasswordResetTTL,
		jobs: make(chan func(context.Context), queueSize),
	}, nil
}

// Run sends queued emails until ctx ends. Emails still queued then are lost.
func (s *Service) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case job := <-s.jobs:
					jobCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendTimeout)
					job(jobCtx)
					cancel()
				}
			}
		}()
	}
	wg.Wait()
}

func (s *Service) enqueue(kind string, job func(context.Context)) bool {
	select {
	case s.jobs <- job:
		return true
	default:
		s.logger.Error("email queue is full; message dropped", "kind", kind)
		return false
	}
}

// RequestReset never waits for, or reports, the outcome. redirect must already
// be a safe local path; it is where the user continues after signing in.
func (s *Service) RequestReset(email, redirect string) {
	s.enqueue("password_reset", func(ctx context.Context) {
		token, user, err := s.identity.CreatePasswordReset(ctx, email, s.resetTTL)
		if errors.Is(err, identity.ErrNotFound) {
			return
		}
		if err != nil {
			s.logger.Error("create password reset failed", "error", err)
			return
		}
		s.deliver(ctx, "password_reset", user, message{
			to:      user.Email,
			subject: "Reset your " + s.appName + " password",
			body: fmt.Sprintf("Hello %s,\n\nUse this link to choose a new password for %s:\n\n%s\n\n"+
				"The link works once and expires in %s. Open it in the browser you were using to return to the application you were signing in to.\n\n"+
				"If you did not ask for this, ignore this email. Your password has not changed.\n",
				user.Name, s.appName, s.resetLink(token, redirect), minutes(s.resetTTL)),
		})
	})
}

// SendAdminReset emails a link created on an administrator's request. It
// reports whether the email was queued, not whether it was delivered.
func (s *Service) SendAdminReset(user identity.Profile, token string) bool {
	return s.enqueue("admin_password_reset", func(ctx context.Context) {
		s.deliver(ctx, "admin_password_reset", user, message{
			to:      user.Email,
			subject: "Reset your " + s.appName + " password",
			body: fmt.Sprintf("Hello %s,\n\nAn administrator started a password reset for your %s account and signed you out of all devices. Use this link to choose a new password:\n\n%s\n\n"+
				"The link works once and expires in %s. After that, ask your administrator for a new one.\n\n"+
				"If you did not expect this, contact your administrator.\n",
				user.Name, s.appName, s.resetLink(token, ""), minutes(s.resetTTL)),
		})
	})
}

// PasswordChanged tells the owner about a completed password change.
func (s *Service) PasswordChanged(user identity.Profile) {
	s.enqueue("password_changed", func(ctx context.Context) {
		s.deliver(ctx, "password_changed", user, message{
			to:      user.Email,
			subject: "Your " + s.appName + " password was changed",
			body: fmt.Sprintf("Hello %s,\n\nThe password for your %s account was changed, and all devices were signed out.\n\n"+
				"If you did not do this, contact your administrator immediately.\n", user.Name, s.appName),
		})
	})
}

func (s *Service) deliver(ctx context.Context, kind string, user identity.Profile, m message) {
	if err := s.sender.send(ctx, m); err != nil {
		s.logger.Error("send email failed", "kind", kind, "user_id", user.ID, "error", err)
		return
	}
	s.logger.Info("email sent", "kind", kind, "user_id", user.ID)
}

// resetLink uses configured, never request-derived, addresses. The token is in
// the fragment, which browsers do not send to servers or in Referer headers.
func (s *Service) resetLink(token, redirect string) string {
	link := s.appURL + "/reset-password"
	if redirect != "" && redirect != "/" {
		link += "?" + url.Values{"redirect": {redirect}}.Encode()
	}
	return link + "#" + token
}

func minutes(d time.Duration) string { return fmt.Sprintf("%d minutes", int(d.Minutes())) }
