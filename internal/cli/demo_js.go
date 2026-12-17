package cli

import (
	"io"
	"net/http"
	"strings"
	"time"

	"vault/internal/config"
	"vault/internal/session"
)

// DemoHandler is the app's server for the browser demo (cmd/demo), without a
// network port: the page hands it its requests.
func DemoHandler(token string) (home string, h http.Handler, err error) {
	cfg, err := config.Load()
	if err != nil {
		return "", nil, err
	}
	a := &App{Home: config.Home(), Cfg: cfg, out: io.Discard, errw: io.Discard, in: strings.NewReader(""),
		gmks: map[string][]byte{}, now: time.Now, serving: true}
	a.cache = session.New(a.Home, time.Duration(cfg.LockMinutes)*time.Minute)
	return a.Home, a.serveHandler(8787, token), nil
}
