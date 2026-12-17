package cli

import (
	"net/http/httptest"
	"testing"

	"vault/internal/config"
)

// The web app answers only on 127.0.0.1/localhost and the hosts the config
// lists (a tailscale serve address); any other Host is DNS rebinding.
func TestServeHosts(t *testing.T) {
	a := &App{Cfg: &config.Config{ServeHosts: []string{" Desktop.tail1.ts.net:8787 ", ""}}}
	h := a.serveHandler(8787, "t")
	for host, want := range map[string]int{
		"127.0.0.1:8787":            200,
		"localhost:8787":            200,
		"desktop.tail1.ts.net:8787": 200,
		"DESKTOP.tail1.ts.net:8787": 200,
		"desktop.tail1.ts.net":      403,
		"evil.example:8787":         403,
		"127.0.0.1:9999":            403,
	} {
		r := httptest.NewRequest("GET", "/healthz", nil)
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("host %q: got %d want %d", host, w.Code, want)
		}
	}
}
