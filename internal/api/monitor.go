package api

import (
	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"net/http"
	"strconv"
	"time"
)

func (h *authHandler) activity(w http.ResponseWriter, r *http.Request) {
	switch chi.URLParam(r, "kind") {
	case "op-sessions", "app-sessions", "logout-events":
		h.sessionActivity(w, r)
		return
	}
	h.listActivity(w, r, chi.URLParam(r, "kind"))
}

// activityRecords lists all kinds of records, or the one in the query.
func (h *authHandler) activityRecords(w http.ResponseWriter, r *http.Request) {
	h.listActivity(w, r, r.URL.Query().Get("kind"))
}

func (h *authHandler) listActivity(w http.ResponseWriter, r *http.Request, kind string) {
	page, ok := searchPage(w, r)
	if !ok {
		return
	}
	result, err := h.service.Activity(r.Context(), current(r).Session.Hash, kind, identity.ActivityOptions{Query: r.URL.Query().Get("q"), Status: r.URL.Query().Get("status"), GrantType: r.URL.Query().Get("grantType"), Audience: r.URL.Query().Get("audience"), Page: page})
	if err != nil {
		h.failure(w, err)
		return
	}
	respondJSON(w, 200, result)
}
func (h *authHandler) overview(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.ActivityOverview(r.Context(), current(r).Session.Hash)
	if err != nil {
		h.failure(w, err)
		return
	}
	body := struct {
		identity.ActivityOverview
		ProtocolEnabled     bool       `json:"protocolEnabled"`
		SigningKeyExpiresAt *time.Time `json:"signingKeyExpiresAt,omitempty"`
	}{ActivityOverview: result, ProtocolEnabled: h.cfg.OIDC.Enabled}
	if h.oidc != nil {
		if expiry := h.oidc.Keys.ActiveExpiry(); !expiry.IsZero() {
			body.SigningKeyExpiresAt = &expiry
		}
	}
	respondJSON(w, 200, body)
}

func (h *authHandler) accessList(w http.ResponseWriter, r *http.Request) {
	page, ok := searchPage(w, r)
	if !ok {
		return
	}
	q, refresh := r.URL.Query(), h.cfg.OAuth.RefreshTokensEnabled
	result, err := h.service.AccessList(r.Context(), current(r).Session.Hash, identity.AccessOptions{Query: q.Get("q"), Subject: q.Get("subject"), Show: q.Get("show"), ID: q.Get("id"), RefreshDisabled: !refresh, Page: page})
	h.respondActivity(w, struct {
		identity.AccessPage
		RefreshEnabled bool `json:"refreshEnabled"`
	}{result, refresh}, err)
}

func (h *authHandler) signInRequests(w http.ResponseWriter, r *http.Request) {
	page, ok := searchPage(w, r)
	if !ok {
		return
	}
	q, kept := r.URL.Query(), h.cfg.OIDC.TransactionTTL
	result, err := h.service.SignInRequests(r.Context(), current(r).Session.Hash, identity.SignInRequestOptions{Query: q.Get("q"), Status: q.Get("status"), KeptFor: kept, Page: page})
	h.respondActivity(w, struct {
		identity.SignInRequestPage
		KeptSeconds int `json:"keptSeconds"`
	}{result, int(kept.Seconds())}, err)
}

func (h *authHandler) clientsInUse(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.ClientsInUse(r.Context(), current(r).Session.Hash)
	h.respondActivity(w, map[string]any{"clients": result}, err)
}

func (h *authHandler) signInHistory(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.SignInHistory(r.Context(), current(r).Session.Hash)
	h.respondActivity(w, result, err)
}

func (h *authHandler) previewRevocation(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.PreviewRevocation(r.Context(), current(r).Session.Hash, chi.URLParam(r, "kind"), chi.URLParam(r, "id"))
	if !h.cfg.OAuth.RefreshTokensEnabled {
		result.RenewedBy = nil // no refresh token works while they are off
	}
	h.respondActivity(w, result, err)
}

func (h *authHandler) respondActivity(w http.ResponseWriter, result any, err error) {
	switch {
	case errors.Is(err, identity.ErrActivityNotActive):
		respondError(w, http.StatusConflict, "ACTIVITY_NOT_ACTIVE", err.Error())
	case err != nil:
		h.failure(w, err)
	default:
		respondJSON(w, http.StatusOK, result)
	}
}

// searchPage reads the page of a search, or responds and returns false.
func searchPage(w http.ResponseWriter, r *http.Request) (int, bool) {
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		var err error
		if page, err = strconv.Atoi(raw); err != nil || page < 1 {
			respondError(w, 400, "VALIDATION_ERROR", "Page must be a positive integer.")
			return 0, false
		}
	}
	if len(r.URL.Query().Get("q")) > 254 {
		respondError(w, 400, "VALIDATION_ERROR", "Search is too long.")
		return 0, false
	}
	return page, true
}
func (h *authHandler) revokeActivity(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !decode(w, r, &in) {
		return
	}
	if err := h.service.RevokeActivity(r.Context(), current(r).Session.Hash, chi.URLParam(r, "kind"), chi.URLParam(r, "id")); err != nil {
		if errors.Is(err, identity.ErrActivityNotActive) {
			respondError(w, http.StatusConflict, "ACTIVITY_NOT_ACTIVE", err.Error())
			return
		}
		h.failure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
