package api

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/prasenjit-net/openid-connect-server/internal/accountmail"
	"github.com/prasenjit-net/openid-connect-server/internal/clientaddr"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"github.com/prasenjit-net/openid-connect-server/internal/metrics"
)

// register creates an account at once when unverified email addresses are
// allowed. Otherwise it answers identically whether or not the address has an
// account; the mail worker looks that up later.
func (h *authHandler) register(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Password string `json:"password"`
		Redirect string `json:"redirect"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !h.registerLimiter.allow(clientaddr.From(r), strings.ToLower(strings.TrimSpace(in.Email))) {
		w.Header().Set("Retry-After", "900")
		respondError(w, 429, "RATE_LIMITED", "Too many attempts to create an account. Try again in 15 minutes.")
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		respondError(w, 429, "RATE_LIMITED", "The server is busy. Try again shortly.")
		return
	}
	if !h.cfg.SelfRegistrationNeedsVerification() {
		user, err := h.service.RegisterUnverified(r.Context(), in.Name, in.Email, in.Password)
		if err != nil {
			h.registrationFailure(w, err)
			return
		}
		h.logger.Info("user registered", "user_id", user.ID, "email_verified", false)
		_ = h.signIn(w, r, user.Email, in.Password, http.StatusCreated)
		return
	}
	pending, err := h.service.PrepareRegistration(r.Context(), in.Name, in.Email, in.Password, accountmail.ConfirmationTTL)
	if err != nil {
		h.registrationFailure(w, err)
		return
	}
	redirect := localPath(in.Redirect)
	h.extendSignInRequest(w, r, redirect, accountmail.ConfirmationTTL)
	h.mail.ConfirmRegistration(pending, redirect)
	respondJSON(w, http.StatusAccepted, map[string]string{"status": "verification_required"})
}

func (h *authHandler) confirmRegistration(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !h.registerConfirmLimiter.allow(clientaddr.From(r), in.Token) {
		w.Header().Set("Retry-After", "900")
		respondError(w, 429, "RATE_LIMITED", "Too many attempts. Try again in 15 minutes.")
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		respondError(w, 429, "RATE_LIMITED", "The server is busy. Try again shortly.")
		return
	}
	user, err := h.service.ConfirmRegistration(r.Context(), in.Token, in.Password)
	if err != nil {
		h.registrationFailure(w, err)
		return
	}
	h.logger.Info("user registered", "user_id", user.ID, "email_verified", true)
	_ = h.signIn(w, r, user.Email, in.Password, http.StatusCreated)
}

func (h *authHandler) registrationFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, identity.ErrNotInitialized):
		respondError(w, 503, "NOT_INITIALIZED", "This server is not ready for new accounts yet.")
	case errors.Is(err, identity.ErrConfirmationLink):
		respondError(w, 400, "INVALID_CONFIRMATION_LINK", "This confirmation link is invalid or has expired.")
	case errors.Is(err, identity.ErrCredentials):
		respondError(w, 400, "INCORRECT_PASSWORD", "This is not the password you chose when creating the account.")
	case errors.Is(err, identity.ErrConflict):
		respondError(w, 409, "CONFLICT", "An account already uses this email address.")
	default:
		h.failure(w, err)
	}
}

// signIn starts a session and responds with it. The response is already written
// when it returns an error.
func (h *authHandler) signIn(w http.ResponseWriter, r *http.Request, email, password string, status int) error {
	result, err := h.service.Login(r.Context(), email, password, requestHash(r))
	switch {
	case err == nil:
		h.metrics.SignIn(metrics.SignInBrowser, metrics.ResultSuccess)
	case errors.Is(err, identity.ErrCredentials):
		h.metrics.SignIn(metrics.SignInBrowser, metrics.ResultFailure)
	default:
		h.metrics.SignIn(metrics.SignInBrowser, metrics.ResultError)
	}
	if err != nil {
		h.failure(w, err)
		return err
	}
	_ = h.service.ObserveSession(r.Context(), result.Session.Hash, r.UserAgent())
	h.cookie(w, result.Token, result.Session.ExpiresAt)
	h.knownBrowserCookie(w, result.KnownBrowser)
	respondJSON(w, status, sessionResponse(result.Principal))
	return nil
}

// extendSignInRequest keeps the application sign-in that redirect continues, if
// any, alive while its user waits for an email.
func (h *authHandler) extendSignInRequest(w http.ResponseWriter, r *http.Request, redirect string, linkTTL time.Duration) {
	if h.oidc == nil {
		return
	}
	if target, err := url.Parse(redirect); err == nil && target.Path == "/oidc/continue" {
		h.oidc.ExtendForEmail(w, r, target.Query().Get("tx"), linkTTL)
	}
}
