package server

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/df-mc/go-nethernet/endpoint"
)

// A signaling answer closes its connection, so a client never sends a request on one from before the
// server was restarted.
func TestSignalingClosesItsConnections(t *testing.T) {
	s := httptest.NewServer(logHTTPRequests(slog.Default(), endpoint.NewHandler()))
	defer s.Close()
	for method, path := range map[string]string{http.MethodGet: "/v1/join", http.MethodPost: "/v1/join/1"} {
		req, err := http.NewRequest(method, s.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := s.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if !resp.Close {
			t.Errorf("%s %s keeps its connection", method, path)
		}
	}
}
