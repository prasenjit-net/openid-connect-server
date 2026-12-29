package app

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckLiveness(t *testing.T) {
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/livez" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.WriteHeader(status)
	}))
	port := server.Listener.Addr().(*net.TCPAddr).Port
	for _, host := range []string{"", "0.0.0.0", "::", "127.0.0.1"} {
		if err := checkLiveness(context.Background(), host, port); err != nil {
			t.Errorf("host %q: %v", host, err)
		}
	}
	status = http.StatusServiceUnavailable
	if err := checkLiveness(context.Background(), "", port); err == nil {
		t.Error("expected an error for an unhealthy server")
	}
	server.Close()
	if err := checkLiveness(context.Background(), "", port); err == nil {
		t.Error("expected an error for a stopped server")
	}
}
