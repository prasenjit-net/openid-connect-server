package api

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjit-net/openid-connect-server/internal/accountmail"
	"github.com/prasenjit-net/openid-connect-server/internal/clientaddr"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

func (h *authHandler) verificationAvailable(w http.ResponseWriter) bool {
	if h.mail == nil {
		respondError(w, 409, "EMAIL_NOT_CONFIGURED", "Configure email on the server to send verification emails.")
		return false
	}
	return true
}

func verificationLimited(w http.ResponseWriter, message string) {
	w.Header().Set("Retry-After", "900")
	respondError(w, 429, "RATE_LIMITED", message+" Try again in 15 minutes.")
}

func (h *authHandler) sendEmailVerification(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !decode(w, r, &in) || !h.verificationAvailable(w) {
		return
	}
	p := current(r)
	if p.User.EmailVerified {
		h.verificationFailure(w, identity.ErrEmailVerified)
		return
	}
	// Users can change their own address, so they also have a limit across all
	// addresses. The limit for each address is shared with administrators.
	if !h.verifySelfLimiter.allow(clientaddr.From(r), p.User.ID) || !h.verifySendLimiter.allow("user:"+p.User.ID, p.User.Email) {
		verificationLimited(w, "Too many verification emails.")
		return
	}
	token, user, err := h.service.CreateEmailVerification(r.Context(), p.Session.Hash, accountmail.VerificationTTL)
	if err != nil {
		h.verificationFailure(w, err)
		return
	}
	if !h.mail.SendEmailVerification(user, token, false) {
		respondError(w, 503, "EMAIL_BUSY", "The email could not be sent. Try again shortly.")
		return
	}
	respondJSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}

// adminEmailVerification makes a verified address unverified before the email
// is sent, even if delivery fails. The link itself is never returned or logged.
func (h *authHandler) adminEmailVerification(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !decode(w, r, &in) || !h.verificationAvailable(w) {
		return
	}
	admin, id := current(r), chi.URLParam(r, "id")
	target, err := h.service.GetUser(r.Context(), admin.Session.Hash, id)
	if err != nil {
		h.failure(w, err)
		return
	}
	if !h.verifySendLimiter.allow("admin:"+admin.User.ID, target.Email) {
		verificationLimited(w, "Too many verification emails for this user.")
		return
	}
	token, user, err := h.service.AdminCreateEmailVerification(r.Context(), admin.Session.Hash, id, accountmail.VerificationTTL)
	if err != nil {
		h.verificationFailure(w, err)
		return
	}
	h.logger.Info("administrator started an email verification", "admin_id", admin.User.ID, "user_id", user.ID)
	if !h.mail.SendEmailVerification(user, token, true) {
		respondError(w, 503, "EMAIL_BUSY", "The address is not verified, and the email could not be sent. Try again shortly.")
		return
	}
	respondJSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}

func (h *authHandler) confirmEmailVerification(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &in) {
		return
	}
	p := current(r)
	if !h.verifyConfirmLimiter.allow(clientaddr.From(r), p.User.ID) {
		verificationLimited(w, "Too many attempts.")
		return
	}
	user, err := h.service.VerifyEmail(r.Context(), p.Session.Hash, in.Token)
	if err != nil {
		h.verificationFailure(w, err)
		return
	}
	h.logger.Info("user verified their email address", "user_id", user.ID)
	w.WriteHeader(204)
}

func (h *authHandler) verificationFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, identity.ErrEmailVerified):
		respondError(w, 409, "EMAIL_ALREADY_VERIFIED", "Your email address is already verified.")
	case errors.Is(err, identity.ErrVerificationLink):
		respondError(w, 400, "INVALID_VERIFICATION_LINK", "This verification link is invalid or has expired.")
	case errors.Is(err, identity.ErrVerificationAccount):
		respondError(w, 403, "WRONG_ACCOUNT", "This verification link is for another account. Sign in to that account to use it.")
	default:
		h.failure(w, err)
	}
}
