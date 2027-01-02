package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"github.com/prasenjit-net/openid-connect-server/internal/oidc"
)

// keyChangeTimeout covers creating a key and recording it. Key files cannot be
// rolled back, so a change finishes even if the browser goes away.
const keyChangeTimeout = 30 * time.Second

func (h *authHandler) keyFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, identity.ErrKeyNotFound):
		respondError(w, 404, "NOT_FOUND", "Key not found.")
	case errors.Is(err, identity.ErrKeyInUse):
		respondError(w, 409, "KEY_IN_USE", "This key is in use. Assign its work to another key first.")
	case errors.Is(err, identity.ErrKeyBusy):
		respondError(w, 409, "KEY_BUSY", "This key was in use until a moment ago. Try again in a minute.")
	default:
		h.failure(w, err)
	}
}

// keys never returns private or secret key material.
func (h *authHandler) keys(w http.ResponseWriter, r *http.Request) {
	encryption, err := h.service.SecretKeys(r.Context(), current(r).Session.Hash)
	if err != nil {
		h.keyFailure(w, err)
		return
	}
	type signing struct {
		Enabled bool           `json:"enabled"`
		Keys    []oidc.KeyInfo `json:"keys"`
		// TokenSeconds is how long an ID token can still be checked after a
		// key has signed it.
		TokenSeconds int `json:"tokenSeconds"`
	}
	body := struct {
		Signing    signing                `json:"signing"`
		Encryption identity.SecretKeyList `json:"encryption"`
	}{signing{Keys: []oidc.KeyInfo{}, TokenSeconds: int(h.cfg.OIDC.IDTokenTTL.Seconds())}, encryption}
	if h.oidc != nil {
		body.Signing.Enabled = true
		if body.Signing.Keys, err = h.oidc.Keys.List(); err != nil {
			h.keyFailure(w, err)
			return
		}
	}
	respondJSON(w, 200, body)
}

// changeSigningKey runs change, which returns what to record about it.
func (h *authHandler) changeSigningKey(w http.ResponseWriter, r *http.Request, status int, change func(context.Context) (oidc.KeyRecord, identity.AuditAction, string, error)) {
	if h.oidc == nil {
		respondError(w, 409, "OIDC_DISABLED", "OpenID Connect is off, so there are no signing keys.")
		return
	}
	// This also makes sure that the storage can be reached to record the change.
	actor, err := h.service.Administrator(r.Context(), current(r).Session.Hash)
	if err != nil {
		h.keyFailure(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), keyChangeTimeout)
	defer cancel()
	record, action, detail, err := change(ctx)
	if err == nil {
		err = h.service.AuditSigningKey(ctx, actor, action, record.KID, record.Label, detail)
	}
	if err != nil {
		h.keyFailure(w, err)
		return
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	respondJSON(w, status, map[string]string{"id": record.KID})
}

func checkPurposes(purposes []oidc.Purpose) error {
	for _, p := range purposes {
		if !slices.Contains(oidc.Purposes, p) {
			return identity.ValidationError("A signing key can be used for id_token and logout_token.")
		}
	}
	return nil
}

func purposeDetail(purposes []oidc.Purpose) string {
	if len(purposes) == 0 {
		return ""
	}
	names := make([]string, len(purposes))
	for i, p := range purposes {
		names[i] = string(p)
	}
	return "now signs: " + strings.Join(names, ", ")
}

func (h *authHandler) createSigningKey(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Label    string         `json:"label"`
		Purposes []oidc.Purpose `json:"purposes"`
	}
	if !decode(w, r, &input) {
		return
	}
	h.changeSigningKey(w, r, 201, func(ctx context.Context) (oidc.KeyRecord, identity.AuditAction, string, error) {
		label, err := identity.NormalizeKeyLabel(input.Label)
		if err == nil {
			err = checkPurposes(input.Purposes)
		}
		if err != nil {
			return oidc.KeyRecord{}, "", "", err
		}
		record, err := h.oidc.Keys.Create(ctx, label, input.Purposes...)
		return record, identity.AuditKeyCreate, purposeDetail(input.Purposes), err
	})
}

func (h *authHandler) assignSigningKey(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Purposes []oidc.Purpose `json:"purposes"`
	}
	if !decode(w, r, &input) {
		return
	}
	h.changeSigningKey(w, r, 200, func(ctx context.Context) (oidc.KeyRecord, identity.AuditAction, string, error) {
		err := checkPurposes(input.Purposes)
		if err == nil && len(input.Purposes) == 0 {
			err = identity.ValidationError("Choose at least one use for the key.")
		}
		if err != nil {
			return oidc.KeyRecord{}, "", "", err
		}
		record, err := h.oidc.Keys.Assign(ctx, chi.URLParam(r, "id"), input.Purposes...)
		return record, identity.AuditKeyAssign, purposeDetail(input.Purposes), err
	})
}

func (h *authHandler) rotateSigningKey(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Label string `json:"label"`
	}
	if !decode(w, r, &input) {
		return
	}
	h.changeSigningKey(w, r, 201, func(ctx context.Context) (oidc.KeyRecord, identity.AuditAction, string, error) {
		label, err := identity.NormalizeKeyLabel(input.Label)
		if err != nil {
			return oidc.KeyRecord{}, "", "", err
		}
		old := chi.URLParam(r, "id")
		record, purposes, err := h.oidc.Keys.Replace(ctx, old, label)
		return record, identity.AuditKeyRotate, "replaces " + old + "; " + purposeDetail(purposes), err
	})
}

func (h *authHandler) deleteSigningKey(w http.ResponseWriter, r *http.Request) {
	h.changeSigningKey(w, r, 204, func(ctx context.Context) (oidc.KeyRecord, identity.AuditAction, string, error) {
		record, err := h.oidc.Keys.Delete(ctx, chi.URLParam(r, "id"))
		return record, identity.AuditKeyDelete, "", err
	})
}

// createEncryptionKey rotates the key if the new one is used at once.
func (h *authHandler) createEncryptionKey(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Label string `json:"label"`
		Use   bool   `json:"use"`
	}
	if !decode(w, r, &input) {
		return
	}
	id, err := h.service.CreateSecretKey(r.Context(), current(r).Session.Hash, input.Label, input.Use)
	if err != nil {
		h.keyFailure(w, err)
		return
	}
	respondJSON(w, 201, map[string]string{"id": id})
}

func (h *authHandler) assignEncryptionKey(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.service.UseSecretKey(r.Context(), current(r).Session.Hash, id); err != nil {
		h.keyFailure(w, err)
		return
	}
	respondJSON(w, 200, map[string]string{"id": id})
}

func (h *authHandler) deleteEncryptionKey(w http.ResponseWriter, r *http.Request) {
	if err := h.service.DeleteSecretKey(r.Context(), current(r).Session.Hash, chi.URLParam(r, "id")); err != nil {
		h.keyFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
