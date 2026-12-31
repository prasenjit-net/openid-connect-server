package oidc

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/prasenjit-net/openid-connect-server/internal/metrics"
)

// tokenRecorder remembers how a token request ended, for metrics.
type tokenRecorder struct {
	http.ResponseWriter
	result string
}

// writeOAuthError writes a JSON OAuth 2.0 error response (RFC 6749 section
// 5.2), used by /token and /userinfo. It never uses internal/api's JSON/CSRF
// management error envelope.
func writeOAuthError(w http.ResponseWriter, status int, code, description string) {
	if recorder, ok := w.(*tokenRecorder); ok {
		recorder.result = code
		if status == http.StatusTooManyRequests {
			recorder.result = metrics.ResultRateLimited
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": description})
}

// errorRedirectURL builds an OAuth authorization error response (RFC 6749
// section 4.1.2.1) against an already-validated redirect URI. Callers must
// only ever pass a redirectURI that was matched exactly against the
// client's registered list; by the time this is called that match has
// already happened, so a parse failure here should be unreachable.
func errorRedirectURL(redirectURI, code, description, state string) string {
	u, err := url.Parse(redirectURI)
	if err != nil {
		return redirectURI
	}
	q := u.Query()
	q.Set("error", code)
	if description != "" {
		q.Set("error_description", description)
	}
	if state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// redirectWithError sends a 302 back to an already-validated client
// redirect URI with an OAuth authorization error response.
func redirectWithError(w http.ResponseWriter, r *http.Request, redirectURI, code, description, state string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, errorRedirectURL(redirectURI, code, description, state), http.StatusFound)
}

// writeAuthorizeErrorPage explains failures that occur before the client and
// redirect URI have been validated. The request itself is untrusted at that
// point, so it must never be redirected anywhere, and the page never repeats
// what it claims.
func (s *Service) writeAuthorizeErrorPage(w http.ResponseWriter, r *http.Request, description string) {
	// The generated ID starts with this machine's name, which is nobody else's
	// business. The rest is still enough to find the request in the log.
	requestID := middleware.GetReqID(r.Context())
	requestID = requestID[strings.LastIndex(requestID, "/")+1:]
	s.renderPage(w, http.StatusBadRequest, page{
		Title: "This sign-in request cannot be completed", Lead: "Stopped by", Broken: true,
		Text:    []string{"The app sent a request this server cannot accept. Nothing was shared with it.", "Go back to the app and try again. If that does not help, send its developer the details below."},
		Problem: description, RequestID: requestID,
	})
}
