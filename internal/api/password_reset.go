package api

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

func clientIP(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

// localPath returns value only if it is a path within this application.
func localPath(value string) string {
	parsed, err := url.Parse(value)
	if err != nil || len(value) > 512 || !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") || parsed.IsAbs() || parsed.Host != "" ||
		strings.ContainsFunc(value, func(c rune) bool { return c <= ' ' || c == '\\' || c > '~' }) {
		return "/"
	}
	return value
}

// requestPasswordReset answers identically for every address. The account is
// only looked up later, by the mail worker.
func (h *authHandler) requestPasswordReset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Redirect string `json:"redirect"`
	}
	if !decode(w, r, &in) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if email == "" || len(email) > 254 {
		h.failure(w, identity.ValidationError("Enter a valid email address."))
		return
	}
	if !h.resetLimiter.allow(clientIP(r), email) {
		w.Header().Set("Retry-After", "900")
		respondError(w, 429, "RATE_LIMITED", "Too many password reset requests. Try again in 15 minutes.")
		return
	}
	redirect := localPath(in.Redirect)
	if h.oidc != nil {
		if target, err := url.Parse(redirect); err == nil && target.Path == "/oidc/continue" {
			h.oidc.ExtendForPasswordReset(w, r, target.Query().Get("tx"), h.cfg.Auth.PasswordResetTTL)
		}
	}
	h.mail.RequestReset(email, redirect)
	respondJSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}

// adminPasswordReset takes effect before the email is sent: the user is signed
// out even if delivery fails. The link itself is never returned or logged.
func (h *authHandler) adminPasswordReset(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !decode(w, r, &in) {
		return
	}
	if h.mail == nil {
		respondError(w, 409, "EMAIL_NOT_CONFIGURED", "Configure email on the server to send password resets.")
		return
	}
	admin, id := current(r), chi.URLParam(r, "id")
	if !h.adminResetLimiter.allow("admin:"+admin.User.ID, id) {
		w.Header().Set("Retry-After", "900")
		respondError(w, 429, "RATE_LIMITED", "Too many password resets for this user. Try again in 15 minutes.")
		return
	}
	token, user, err := h.service.AdminCreatePasswordReset(r.Context(), admin.Session.Hash, id, h.cfg.Auth.PasswordResetTTL)
	if err != nil {
		h.failure(w, err)
		return
	}
	h.logger.Info("administrator started a password reset", "admin_id", admin.User.ID, "user_id", user.ID)
	if !h.mail.SendAdminReset(user, token) {
		respondError(w, 503, "EMAIL_BUSY", "The user was signed out, but the email could not be sent. Try again shortly.")
		return
	}
	respondJSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}

func (h *authHandler) resetPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !h.resetConfirmLimiter.allow(clientIP(r), in.Token) {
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
	user, err := h.service.ResetPassword(r.Context(), in.Token, in.Password)
	if errors.Is(err, identity.ErrResetLink) {
		respondError(w, 400, "INVALID_RESET_LINK", "This password reset link is invalid or has expired.")
		return
	}
	if err != nil {
		h.failure(w, err)
		return
	}
	h.mail.PasswordChanged(user)
	h.cookie(w, "", time.Time{})
	w.WriteHeader(204)
}
