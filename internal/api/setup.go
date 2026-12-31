package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/prasenjit-net/openid-connect-server/internal/clientaddr"
	"github.com/prasenjit-net/openid-connect-server/internal/config"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"github.com/prasenjit-net/openid-connect-server/internal/version"
)

// SetupInput is what the setup page submits.
type SetupInput struct {
	Name     string         `json:"name"`
	Email    string         `json:"email"`
	Password string         `json:"password"`
	Settings *SetupSettings `json:"settings"`
}

// SetupSettings are the optional choices saved to the configuration file.
type SetupSettings struct {
	OIDC          bool     `json:"oidc"`
	Registration  bool     `json:"registration"`
	RefreshTokens bool     `json:"refreshTokens"`
	PasswordGrant bool     `json:"passwordGrant"`
	Audience      string   `json:"audience"`
	Scopes        []string `json:"scopes"`
}

// Setup is what the setup API needs from the server.
type Setup struct {
	Code string
	// CanSaveSettings reports whether SetupInput.Settings is accepted.
	CanSaveSettings func() bool
	Complete        func(context.Context, SetupInput) error
}

// setupStatus tells the UI to show the setup page.
type setupStatus struct {
	CanSaveSettings bool `json:"canSaveSettings"`
	OIDCEnabled     bool `json:"oidcEnabled"`
}

// NewSetupRouter serves the API while the server has no users.
func NewSetupRouter(cfg config.Config, logger *slog.Logger, build version.Info, setup Setup) http.Handler {
	r := chi.NewRouter()
	h := NewHandler(cfg, build)
	auth := &authHandler{cfg: cfg, logger: logger, throttle: newPasswordThrottle()}
	r.Use(auth.safety)
	r.Get("/public/config", func(w http.ResponseWriter, _ *http.Request) {
		response := h.configResponse()
		response.Setup = &setupStatus{CanSaveSettings: setup.CanSaveSettings(), OIDCEnabled: cfg.OIDC.Enabled}
		respondJSON(w, http.StatusOK, response)
	})
	r.Post("/setup", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			SetupInput
			Code string `json:"code"`
		}
		if !decode(w, r, &in) {
			return
		}
		wait, finish := auth.throttle.begin(throttleKey{"setup:" + throttleSourceAddress(clientaddr.From(r)), throttleSource})
		if wait > 0 {
			respondThrottled(w, wait, "Too many incorrect setup codes.")
			return
		}
		if subtle.ConstantTimeCompare([]byte(normalizeSetupCode(in.Code)), []byte(normalizeSetupCode(setup.Code))) != 1 {
			finish(identity.ErrCredentials)
			respondError(w, http.StatusForbidden, "INVALID_SETUP_CODE", "The setup code is incorrect. Use the latest one in the server's log.")
			return
		}
		finish(nil)
		err := setup.Complete(r.Context(), in.SetupInput)
		var validation identity.ValidationError
		switch {
		case err == nil:
			w.WriteHeader(http.StatusNoContent)
		case errors.Is(err, identity.ErrInitialized):
			respondError(w, http.StatusConflict, "ALREADY_SET_UP", "This server has already been set up.")
		case errors.As(err, &validation):
			respondError(w, http.StatusBadRequest, "VALIDATION", validation.Error())
		default:
			logger.Error("setup failed", "error", err)
			respondError(w, http.StatusInternalServerError, "SETUP_FAILED", "Setup did not finish, and no administrator was created. See the server's log, then try again.")
		}
	})
	unavailable := func(w http.ResponseWriter, _ *http.Request) {
		respondError(w, http.StatusServiceUnavailable, "SETUP_REQUIRED", "This server has not been set up yet.")
	}
	r.NotFound(unavailable)
	r.MethodNotAllowed(unavailable)
	return r
}

// normalizeSetupCode ignores how the code was typed.
func normalizeSetupCode(code string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
}
