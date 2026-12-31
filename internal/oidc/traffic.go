package oidc

import (
	"net/http"
	"time"

	"github.com/prasenjit-net/openid-connect-server/internal/clientaddr"
)

func (s *Service) allowTraffic(w http.ResponseWriter, r *http.Request, endpoint string) bool {
	if s.trafficLimiter.take(endpoint+"|"+clientaddr.From(r), 240, time.Minute) {
		return true
	}
	w.Header().Set("Retry-After", "60")
	writeOAuthError(w, http.StatusTooManyRequests, "temporarily_unavailable", "Too many requests. Try again later.")
	return false
}
