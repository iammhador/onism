package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"vault/internal/entry"
	"vault/internal/monitor"
	"vault/internal/remote"
	"vault/internal/sshx"
	"vault/internal/store"
	"vault/internal/vcrypto"
)

// sshState is the web app's SSH side: shared connections, open terminals,
// this device's trusted server keys, port forwards and one-time tickets for
// the terminal WebSocket.
type sshState struct {
	pool     *sshx.Pool
	mon      *sshx.Pool    // read-only monitoring connections (the live overview)
	rest     *monitor.Rest // servers the live overview leaves alone after a failure
	terms    *sshx.Registry
	hostKeys *sshx.HostKeys
	fwds     *sshx.Forwards
	vncs     *sshx.VNCs // open screens
	dial     sshx.DialFunc

	mu      sync.Mutex
	tickets map[string]ticket
}

type ticket struct {
	sid string
	exp time.Time
}

func (a *App) sshInit() {
	if a.ssh != nil {
		return
	}
	var ro []string
	if !appMode() {
		if h, err := os.UserHomeDir(); err == nil {
			ro = append(ro, filepath.Join(h, ".ssh", "known_hosts"))
		}
	}
	a.ssh = &sshState{
		pool:     sshx.NewPool(),
		mon:      sshx.NewPool(),
		rest:     &monitor.Rest{},
		terms:    sshx.NewRegistry(),
		hostKeys: sshx.NewHostKeys(filepath.Join(a.Home, "known_hosts"), ro...),
		fwds:     sshx.NewForwards(),
		vncs:     sshx.NewVNCs(),
		dial:     remote.Dial,
		tickets:  map[string]ticket{},
	}
}

// withVault runs fn holding the API lock, with fresh keys, like /api/ calls.
func (a *App) withVault(fn func() error) error {
	a.apiMu.Lock()
	defer a.apiMu.Unlock()
	a.gmks = map[string][]byte{}
	return fn()
}

// sshCred is everything needed to connect to one server item.
type sshCred struct {
	id, title string
	target    sshx.Target
	auth      sshx.Auth
	pinned    string
	item      *store.View
}

// poolKey: one shared connection per server, address and login.
func (c sshCred) poolKey() string {
	h := sha256.New()
	for _, k := range c.auth.Keys {
		h.Write(k)
		h.Write([]byte{0})
	}
	h.Write([]byte(c.auth.Password))
	return c.id + "|" + c.target.String() + "|" + hex.EncodeToString(h.Sum(nil)[:8])
}

func toSSHTarget(t sshTarget) sshx.Target {
	return sshx.Target{Host: strings.Trim(t.Host, "[]"), Port: t.Port, User: t.User}
}

// sshCreds reads a server's address and login from the vault (423 when locked).
func (a *App) sshCreds(id string) (sshCred, error) {
	var c sshCred
	err := a.withVault(func() error {
		vs, err := a.liveViews()
		if err != nil {
			return err
		}
		v, err := byID(vs, id)
		if err != nil {
			return err
		}
		t, err := sshTargetOf(v)
		if err != nil {
			return err
		}
		c = sshCred{id: v.ID, title: v.Title, target: toSSHTarget(t), item: v}
		if f, ok := v.Field("hostkey"); ok {
			c.pinned = f.V
		}
		if f, ok := v.Field("private_key"); ok && f.V != "" {
			c.auth.Keys = append(c.auth.Keys, []byte(normalizePEM(f.V)))
		}
		if f, ok := v.Field("identity"); ok && strings.TrimSpace(f.V) != "" {
			k, err := byID(vs, strings.TrimSpace(f.V))
			if err != nil || k.Type != "sshkey" {
				return badReq("this server's SSH key (identity) is missing: pick a key again on the server")
			}
			if pf, ok := k.Field("private_key"); ok && pf.V != "" {
				c.auth.Keys = append(c.auth.Keys, []byte(normalizePEM(pf.V)))
			}
		}
		if f, ok := v.Field("pass"); ok && f.Secret {
			c.auth.Password = f.V
		}
		return nil
	})
	return c, err
}

// normalizePEM: keys pasted into a one-line field lose their line breaks.
func normalizePEM(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if strings.Contains(s, "\n") || !strings.HasPrefix(s, "-----BEGIN ") {
		return s + "\n"
	}
	// "-----BEGIN X----- AAA BBB -----END X-----" → proper lines
	i := strings.Index(s[5:], "-----")
	j := strings.LastIndex(s, "-----END ")
	if i < 0 || j < 0 {
		return s
	}
	head := s[:5+i+5]
	body := strings.Join(strings.Fields(s[5+i+5:j]), "\n")
	return head + "\n" + body + "\n" + s[j:] + "\n"
}

// connect returns a pooled connection to the server (release when done).
func (a *App) connect(ctx context.Context, c sshCred) (*ssh.Client, func(), error) {
	return a.ssh.pool.Get(ctx, c.poolKey(), func(ctx context.Context) (*ssh.Client, error) {
		return sshx.Dial(ctx, c.target, c.auth, sshx.Options{Dial: a.ssh.dial, HostKeys: a.ssh.hostKeys, Pinned: c.pinned})
	})
}

// sshErr turns connection errors into API errors the page understands.
func sshErr(err error) error {
	var uh *sshx.UnknownHostError
	var ch *sshx.ChangedHostError
	var ae *sshx.AuthError
	var ce *sshx.CheckError
	switch {
	case errors.As(err, &ce):
		return &apiErr{409, "ssh_check", ce.Error(), map[string]any{"addr": ce.Addr, "url": ce.URL}}
	case errors.As(err, &uh):
		return &apiErr{409, "unknown_host", uh.Error(), map[string]any{"addr": uh.Addr, "fingerprint": uh.Fingerprint, "key": uh.Key, "key_type": uh.KeyType}}
	case errors.As(err, &ch):
		return &apiErr{409, "host_changed", ch.Error(), map[string]any{"addr": ch.Addr, "fingerprint": ch.Fingerprint, "want": ch.Want}}
	case errors.As(err, &ae):
		return &apiErr{400, "ssh_auth", ae.Error() + ": check the user, password or key", nil}
	case errors.Is(err, sshx.ErrTooMany):
		return badReq(err.Error())
	}
	var ae2 *apiErr
	if errors.As(err, &ae2) {
		return err
	}
	if errors.Is(err, store.ErrNotInitialized) {
		return err
	}
	return &apiErr{502, "ssh_failed", err.Error(), nil}
}

func writeJSONResp(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// setServerField saves one field on a server item (e.g. the trusted host key).
func (a *App) setServerField(id string, f entry.Field) error {
	return a.withVault(func() error {
		vs, err := a.liveViews()
		if err != nil {
			return err
		}
		v, err := byID(vs, id)
		if err != nil {
			return err
		}
		if old, ok := v.Field(f.K); ok && old.V == f.V && old.Secret == f.Secret {
			return nil
		}
		it := v.Item
		it.Fields = append([]entry.Field(nil), v.Fields...)
		it.SetField(f)
		if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), nil); err != nil {
			return err
		}
		a.pushInBackground()
		if vs, err := a.liveViews(); err == nil { // monitoring follows (claude=on, hostkey…)
			a.refreshMonitor(vs)
		}
		return nil
	})
}

// newTicket: a one-time pass for the terminal WebSocket, valid 30 seconds.
func (s *sshState) newTicket(sid string) string {
	t := hex.EncodeToString(vcrypto.Random(32))
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, v := range s.tickets {
		if now.After(v.exp) {
			delete(s.tickets, k)
		}
	}
	s.tickets[t] = ticket{sid: sid, exp: now.Add(30 * time.Second)}
	return t
}

// useTicket spends a ticket: the session id it was for, or "".
func (s *sshState) useTicket(t string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	tk, ok := s.tickets[t]
	delete(s.tickets, t)
	if !ok || time.Now().After(tk.exp) {
		return ""
	}
	return tk.sid
}

// sshLockAll: the Lock button closes every terminal, forward, screen and connection.
func (a *App) sshLockAll() {
	if a.ssh == nil {
		return
	}
	a.ssh.terms.CloseAll()
	a.ssh.fwds.StopAll()
	a.ssh.vncs.CloseAll()
	a.ssh.pool.CloseAll()
}
