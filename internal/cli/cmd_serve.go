package cli

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/term"

	"vault/internal/capture"
	"vault/internal/desktop"
	"vault/internal/entry"
	"vault/internal/fsutil"
	"vault/internal/keys"
	"vault/internal/remote"
	"vault/internal/search"
	"vault/internal/serve"
	"vault/internal/sshx"
	"vault/internal/store"
	"vault/internal/vcrypto"
)

// `onism serve` runs the web app (docs/SERVE_API.md) on 127.0.0.1 only.

func (a *App) serveToken() (string, error) {
	p := filepath.Join(a.Home, "serve.token")
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) == 64 {
		return strings.TrimSpace(string(b)), nil
	}
	t := hex.EncodeToString(vcrypto.Random(32))
	if err := os.MkdirAll(a.Home, 0o700); err != nil {
		return "", err
	}
	return t, fsutil.WriteAtomic(p, []byte(t+"\n"), 0o600)
}

func openURL(u string) {
	for _, c := range []string{"termux-open-url", "xdg-open"} {
		if p, err := exec.LookPath(c); err == nil {
			cmd := exec.Command(p, u)
			cmd.SysProcAttr = desktop.OwnSession()
			if cmd.Start() == nil {
				_ = cmd.Process.Release()
			}
			return
		}
	}
	fmt.Fprintln(os.Stderr, "onism: can't open the browser: "+desktop.Missing("xdg-open")+". Or open the address yourself: onism serve --print-url")
}

// healthProof is what only a process that read serve.token can answer.
func healthProof(token, challenge string) string {
	m := hmac.New(sha256.New, []byte(token))
	m.Write([]byte("vault-healthz:" + challenge))
	return hex.EncodeToString(m.Sum(nil))
}

// healthy: is this vault's own server on the port? Any program of any user
// can listen there, so it has to prove it before it gets the token.
func healthy(port int, token string) bool {
	c := http.Client{Timeout: 700 * time.Millisecond}
	ch := hex.EncodeToString(vcrypto.Random(16))
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz?c=%s", port, ch))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 256))
	return err == nil && resp.StatusCode == 200 &&
		subtle.ConstantTimeCompare(bytes.TrimSpace(b), []byte(healthProof(token, ch))) == 1
}

// signInCode is a link for one browser, one time, within a minute. The
// address that opens a browser is visible to every user of the computer
// (ps), so it never has the token itself.
type signInCode struct {
	mu    sync.Mutex
	code  string
	until time.Time
}

func (s *signInCode) make() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.code, s.until = hex.EncodeToString(vcrypto.Random(16)), time.Now().Add(time.Minute)
	return s.code
}

func (s *signInCode) take(code string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.code == "" || time.Now().After(s.until) || subtle.ConstantTimeCompare([]byte(code), []byte(s.code)) != 1 {
		return false
	}
	s.code = ""
	return true
}

// openApp opens the browser, signed in with a code from the running server.
func openApp(port int, token string) {
	base := fmt.Sprintf("http://127.0.0.1:%d/", port)
	req, _ := http.NewRequest("POST", base+"signin/new", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	c := http.Client{Timeout: 3 * time.Second}
	if resp, err := c.Do(req); err == nil {
		defer resp.Body.Close()
		var out struct {
			Code string `json:"code"`
		}
		if resp.StatusCode == 200 && json.NewDecoder(io.LimitReader(resp.Body, 1024)).Decode(&out) == nil && out.Code != "" {
			openURL(base + "#code=" + out.Code)
			return
		}
	}
	openURL(base) // a browser that is signed in needs no code
}

// toTerminal: is somebody reading this, and not the journal or a script?
func toTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

func (a *App) cmdServe(args []string) error {
	fs, err := parseFlags(args, []string{"open", "detach", "print-url"}, []string{"port"}, nil)
	if err != nil {
		return err
	}
	port := a.Cfg.ServePort
	if v := fs.v["port"]; v != "" {
		if port, err = strconv.Atoi(v); err != nil || port < 1024 || port > 65535 {
			return fail(exitUsage, "bad --port")
		}
	}
	sshx.Reserved[port] = true // a port forward can't take or reach ONISM's own port
	tok, err := a.serveToken()
	if err != nil {
		return err
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/#token=%s", port, tok)
	if fs.b["print-url"] {
		fmt.Fprintln(a.out, url)
		return nil
	}
	if fs.b["detach"] {
		if !healthy(port, tok) {
			cmd := exec.Command(a.self, "serve", "--port", strconv.Itoa(port))
			cmd.SysProcAttr = desktop.OwnSession()
			if err := cmd.Start(); err != nil {
				return err
			}
			_ = cmd.Process.Release()
			for i := 0; i < 60 && !healthy(port, tok); i++ {
				time.Sleep(50 * time.Millisecond)
			}
			if !healthy(port, tok) {
				return fmt.Errorf("the app didn't start. Is another program using port %d? Start it without --detach to see why", port)
			}
		}
		if fs.b["open"] {
			openApp(port, tok)
		}
		fmt.Fprintln(a.out, "ONISM is running at http://127.0.0.1:"+strconv.Itoa(port))
		return nil
	}

	// Already running (the service from login): just open it.
	if fs.b["open"] && healthy(port, tok) {
		openApp(port, tok)
		fmt.Fprintln(a.out, "ONISM is already running at http://127.0.0.1:"+strconv.Itoa(port))
		a.printSignIn(a.out, url)
		return nil
	}
	a.serving = true
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil && fs.b["open"] && healthy(port, tok) {
		openApp(port, tok) // it runs already (from login, or another terminal): just open it
		fmt.Fprintln(a.out, "ONISM is already running at http://127.0.0.1:"+strconv.Itoa(port))
		return nil
	}
	if err != nil {
		if healthy(port, tok) {
			return fmt.Errorf("ONISM is already running at http://127.0.0.1:%d: open it with onism serve --open", port)
		}
		if errors.Is(err, syscall.EADDRINUSE) {
			return fmt.Errorf("another program uses port %d (%w). Close it, or give ONISM another port: serve_port in config.toml", port, err)
		}
		return fmt.Errorf("listen: %w", err)
	}
	fmt.Fprintf(a.errw, "ONISM is on http://127.0.0.1:%d\n", port)
	a.printSignIn(a.errw, url)
	if fs.b["open"] {
		openURL(fmt.Sprintf("http://127.0.0.1:%d/#code=%s", port, a.signIn.make()))
	}
	srv := &http.Server{Handler: a.serveHandler(port, tok), ReadHeaderTimeout: 10 * time.Second}
	return srv.Serve(&ownListener{Listener: ln, warn: func(m string) { a.warn("%s", m) }})
}

// printSignIn shows the address with the token to a person in a terminal.
// The service's output goes to the journal, which others may read.
func (a *App) printSignIn(w io.Writer, url string) {
	if toTerminal(w) {
		fmt.Fprintf(w, "If the browser isn't signed in, open this once:\n%s\n", url)
	}
}

type apiErr struct {
	status int
	code   string
	msg    string
	extra  map[string]any
}

func (e *apiErr) Error() string { return e.msg }

func (a *App) serveHandler(port int, token string) http.Handler {
	hosts := map[string]bool{fmt.Sprintf("127.0.0.1:%d", port): true, fmt.Sprintf("localhost:%d", port): true}
	for _, h := range a.Cfg.ServeHosts {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			hosts[h] = true
		}
	}
	a.allowedHosts = hosts
	mu := &a.apiMu
	a.sshInit()
	static := http.FileServer(http.FS(serve.Web()))
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		// With ?c=<challenge> it proves it is this vault's server: only a
		// process that read serve.token can answer HMAC(token, challenge).
		// The Android app checks this before it loads the page, so another
		// app listening on the port can't get the token.
		if c := r.URL.Query().Get("c"); c != "" && len(c) <= 128 {
			_, _ = w.Write([]byte(healthProof(token, c)))
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	// onism serve --open asks for a code, and the page it opens trades the
	// code for the token.
	mux.HandleFunc("POST /signin/new", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			writeAPIErr(w, &apiErr{401, "unauthorized", "open the app with onism serve --open", nil})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"code": a.signIn.make()})
	})
	mux.HandleFunc("POST /signin", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var b struct {
			Code string `json:"code"`
		}
		if decode(r, &b) != nil || !a.signIn.take(b.Code) {
			writeAPIErr(w, &apiErr{401, "unauthorized", "this sign-in link was used already or is too old: run onism serve --open again", nil})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"token": token})
	})
	// SSH endpoints that can take a while (connecting, file transfers,
	// commands) run without the API lock; they take it only to read the
	// vault (a.withVault).
	mux.HandleFunc("/api/x/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			writeAPIErr(w, &apiErr{401, "unauthorized", "open the app with onism serve --open", nil})
			return
		}
		a.apiX(w, r)
	})
	// The terminal's WebSocket: a browser can't send the Authorization
	// header here, so it carries a one-time ticket from /api/x/term/open.
	mux.HandleFunc("/term/ws", a.termSocket)
	mux.HandleFunc("/vnc/ws", a.vncSocket) // the screen's, the same way
	mux.HandleFunc("/vnc/sound", a.soundSocket)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			writeAPIErr(w, &apiErr{401, "unauthorized", "open the app with onism serve --open", nil})
			return
		}
		mu.Lock()
		defer mu.Unlock()
		a.gmks = map[string][]byte{} // keys come from the cache on every request
		a.bg = r.Method == http.MethodGet && r.Header.Get("X-Onism-Bg") != ""
		res, status, err := a.api(r)
		a.bg = false
		if err != nil {
			writeAPIErr(w, toAPIErr(err))
			return
		}
		if raw, ok := res.(*rawResp); ok {
			raw.write(w)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(res)
	})
	// Read-only calendar feed for calendar apps on this computer. Its own
	// token (derived from the app token) only opens this feed.
	calTok := calendarToken(token)
	mux.HandleFunc("/calendar/", func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/calendar/"), ".ics")
		if r.Method != http.MethodGet || subtle.ConstantTimeCompare([]byte(got), []byte(calTok)) != 1 {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		a.gmks = map[string][]byte{}
		a.bg = true // a calendar app polling is not someone using ONISM
		vs, err := a.liveViews()
		a.bg = false
		if err != nil {
			http.Error(w, "ONISM is locked: unlock it to refresh the calendar", http.StatusServiceUnavailable)
			return
		}
		(&rawResp{data: a.buildICS(vs), ctype: "text/calendar; charset=utf-8"}).write(w)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			if _, err := fs.Stat(serve.Web(), strings.TrimPrefix(r.URL.Path, "/")); err != nil {
				r.URL.Path = "/" // single-page app fallback
			}
		}
		// The page's own files are checked again on every load, so a new
		// ONISM's screens show at once (they come from this machine).
		if p := r.URL.Path; p == "/" || strings.HasSuffix(p, ".js") || strings.HasSuffix(p, ".css") || strings.HasSuffix(p, ".html") || strings.HasSuffix(p, ".md") {
			w.Header().Set("Cache-Control", "no-cache")
		}
		static.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hosts[strings.ToLower(r.Host)] { // blocks DNS rebinding
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; object-src 'none'; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; font-src 'self'; manifest-src 'self'; worker-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		mux.ServeHTTP(w, r)
	})
}

func writeAPIErr(w http.ResponseWriter, e *apiErr) {
	body := map[string]any{"error": e.msg, "code": e.code}
	for k, v := range e.extra {
		body[k] = v
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.status)
	_ = json.NewEncoder(w).Encode(body)
}

func toAPIErr(err error) *apiErr {
	var ae *apiErr
	if errors.As(err, &ae) {
		return ae
	}
	var ee *exitError
	if errors.As(err, &ee) {
		switch ee.code {
		case exitLocked:
			return &apiErr{423, "locked", ee.Error(), nil}
		case exitAmbiguous:
			return &apiErr{404, "not_found", ee.Error(), nil}
		case exitUsage, exitNeedsTerminal:
			return &apiErr{400, "bad_request", ee.Error(), nil}
		}
	}
	if errors.Is(err, store.ErrNotInitialized) {
		return &apiErr{400, "bad_request", err.Error(), nil}
	}
	return &apiErr{500, "error", err.Error(), nil}
}

func decode(r *http.Request, v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 256<<10)).Decode(v); err != nil {
		return &apiErr{400, "bad_request", "bad JSON body", nil}
	}
	return nil
}

func (a *App) apiItem(v *store.View, body bool) jsonItem { return toJSON(v, body, false) }

// liveViews loads unlocked items without prompting (423 when locked).
func (a *App) liveViews() ([]*store.View, error) {
	vs, _, _, err := a.views(false)
	if err != nil {
		return nil, err
	}
	return live(vs), nil
}

func byID(vs []*store.View, id string) (*store.View, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	var hit *store.View
	for _, v := range vs {
		if len(id) >= 3 && strings.HasPrefix(v.ID, id) {
			if hit != nil {
				return nil, &apiErr{409, "ambiguous", "id prefix matches several items", nil}
			}
			hit = v
		}
	}
	if hit == nil {
		return nil, &apiErr{404, "not_found", "no such item", nil}
	}
	return hit, nil
}

func (a *App) reload(id string) (jsonItem, error) {
	vs, err := a.liveViews()
	if err != nil {
		return jsonItem{}, err
	}
	v, err := byID(vs, id)
	if err != nil {
		return jsonItem{}, err
	}
	return a.apiItem(v, true), nil
}

func (a *App) apiState() map[string]any {
	def := a.defaultGroup()
	_, serr := store.Open(a.Home)
	groups := keys.Groups(a.Home)
	var gs []map[string]any
	for _, g := range groups {
		gs = append(gs, map[string]any{"name": g, "unlocked": a.cache.Unlocked(g)})
	}
	rs := remote.LoadState(a.Home)
	last := ""
	if !rs.LastSync.IsZero() {
		last = rs.LastSync.Format(time.RFC3339)
	}
	dev := ""
	if st, err := store.Open(a.Home); err == nil {
		dev = st.DeviceHex()
	}
	return map[string]any{
		"initialized": serr == nil && len(groups) > 0,
		"locked":      !a.cache.Unlocked(def),
		"groups":      gs, "default": a.Cfg.Default, "device": dev, "lock_minutes": a.Cfg.LockMinutes, "app": appMode(), "version": Version, "build": Build,
		"sync": map[string]any{"configured": a.remoteConfigured(), "last_sync": last, "error": rs.LastErr},
	}
}

func (a *App) api(r *http.Request) (any, int, error) {
	path := strings.TrimPrefix(r.URL.Path, "/api/")
	post := r.Method == http.MethodPost
	if post == (r.Method == http.MethodGet) {
		return nil, 0, &apiErr{405, "bad_request", "method not allowed", nil}
	}
	if res, status, err, ok := a.apiSetup(r, path, post); ok {
		return res, status, err
	}
	for _, h := range []func(*http.Request, string, bool) (any, int, error, bool){a.apiTrash, a.apiExtra, a.apiBackups, a.apiFiles, a.apiImport, a.apiOTP, a.apiAutofill, a.apiSites, a.apiSSH, a.apiSSHKey, a.apiMonitor, a.apiServerField} {
		if res, status, err, ok := h(r, path, post); ok {
			return res, status, err
		}
	}
	switch {
	case path == "touch" && post: // someone is typing: counts as use (the lock waits)
		_, _ = a.gmk(a.defaultGroup(), false)
		return map[string]any{"ok": true}, 200, nil

	case path == "state" && !post:
		return a.apiState(), 200, nil

	case path == "unlock" && post:
		var b struct {
			Passphrase string `json:"passphrase"`
			Group      string `json:"group"`
		}
		if err := decode(r, &b); err != nil {
			return nil, 0, err
		}
		g := b.Group
		if g == "" {
			g = a.defaultGroup()
		}
		pass := []byte(b.Passphrase)
		k, err := keys.UnlockGroup(a.Home, g, pass)
		vcrypto.Wipe(pass)
		if errors.Is(err, keys.ErrWrongPassphrase) {
			return nil, 0, &apiErr{403, "wrong_passphrase", "wrong passphrase", nil}
		}
		if err != nil {
			return nil, 0, err
		}
		if err := a.cache.Put(g, k); err != nil {
			return nil, 0, err
		}
		if g == a.defaultGroup() {
			a.cacheCreds(k)
		}
		a.gmks[g] = k
		_, _ = a.liveViews() // refresh the agenda
		st := a.apiState()
		st["fixed_websites"] = a.fixAfterUnlock() // "gmail" → its sign-in page, etc. (Undo on Websites)
		return st, 200, nil

	case path == "lock" && post:
		for _, g := range keys.Groups(a.Home) {
			a.cache.Clear(g)
		}
		a.sshLockAll()
		return a.apiState(), 200, nil

	case path == "workspaces" && !post:
		wss, _, err := a.workspaces(false)
		if err != nil {
			return nil, 0, err
		}
		var out []map[string]string
		for _, w := range wss {
			out = append(out, map[string]string{"name": w.Name, "group": w.Group})
		}
		return map[string]any{"workspaces": out, "aliases": a.Cfg.Alias, "default": a.Cfg.Default}, 200, nil

	case path == "today" && !post:
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err
		}
		vs = active(vs)
		now := a.now()
		date := now.Format("2006-01-02")
		due, meetings, logs, recent, pinned := []jsonItem{}, []jsonItem{}, []jsonItem{}, []jsonItem{}, []jsonItem{}
		for _, v := range vs {
			if v.Pinned && !v.Done && len(pinned) < 12 {
				pinned = append(pinned, a.apiItem(v, false))
			}
		}
		var dueViews, meetViews []*store.View
		for _, v := range vs {
			t, ok := dueTime(v)
			if !ok || !isPending(v, now) {
				continue
			}
			switch {
			case v.Type == "meeting" && t.Before(now.AddDate(0, 0, 7)):
				meetViews = append(meetViews, v)
			case v.Type != "meeting" && t.Before(now.Add(24*time.Hour)):
				dueViews = append(dueViews, v)
			}
		}
		sortDue(dueViews)
		sortDue(meetViews)
		for _, v := range dueViews {
			due = append(due, a.apiItem(v, false))
		}
		for i, v := range meetViews {
			if i == 6 {
				break
			}
			meetings = append(meetings, a.apiItem(v, false))
		}
		for _, v := range vs {
			if hasTag(v.Tags, "log") && strings.HasPrefix(v.Title, date) {
				logs = append(logs, a.apiItem(v, true))
			}
		}
		for _, v := range vs {
			if len(recent) == 6 {
				break
			}
			if v.Pinned && !v.Done {
				continue // already in PINNED
			}
			recent = append(recent, a.apiItem(v, false))
		}
		// Renewals in the next 30 days (and late ones); the page shows the first few.
		coming, allRenewals := []renewalJSON{}, renewals(vs, now)
		for _, rn := range allRenewals {
			if rn.Days <= 30 {
				coming = append(coming, rn)
			}
		}
		res := map[string]any{"date": date, "due": due, "meetings": meetings, "logs": logs, "recent": recent, "pinned": pinned,
			"renewals": coming, "renewal_count": len(allRenewals), "renewal_totals": renewalTotals(allRenewals)}
		if now.Hour() >= 5 && now.Hour() < 14 { // the morning summary, until 2 PM
			if s := a.buildSummary(now, allRenewals); !s.Empty {
				res["summary"] = s
			}
		}
		return res, 200, nil

	case path == "summary" && !post:
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err
		}
		return a.buildSummary(a.now(), renewals(active(vs), a.now())), 200, nil

	case path == "items" && !post:
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err
		}
		q := r.URL.Query()
		vs = filterType(a.filterTarget(vs, strings.TrimPrefix(q.Get("where"), "@")), q.Get("type"))
		if tag := strings.ToLower(strings.TrimPrefix(q.Get("tag"), "#")); tag != "" {
			var keep []*store.View
			for _, v := range vs {
				if hasTag(v.Tags, tag) {
					keep = append(keep, v)
				}
			}
			vs = keep
		}
		switch {
		case q.Get("archived") != "":
			var keep []*store.View
			for _, v := range vs {
				if v.Archived {
					keep = append(keep, v)
				}
			}
			vs = keep
		case q.Get("all") == "":
			vs = hideDone(vs)
		case q.Get("with_archived") == "":
			vs = active(vs) // "Done" shows finished items, not archived ones
		}
		if s := strings.TrimSpace(q.Get("q")); s != "" {
			vs = search.Rank(s, vs)
		} else if q.Get("sort") == "created" {
			sort.SliceStable(vs, func(i, j int) bool { return vs[i].Created.After(vs[j].Created) })
		}
		if q.Get("q") == "" {
			pinnedFirst(vs)
		}
		total := len(vs)
		if len(vs) > 500 {
			vs = vs[:500]
		}
		out := make([]jsonItem, 0, len(vs))
		for _, v := range vs {
			out = append(out, a.apiItem(v, false))
		}
		return map[string]any{"items": out, "total": total}, 200, nil

	case path == "place" && post:
		return a.apiPlace(r)

	case path == "places" && !post:
		ps, err := a.places()
		if err != nil {
			return nil, 0, err
		}
		return map[string]any{"places": ps, "default": a.Cfg.Default, "archived": a.archivedPlaces()}, 200, nil

	case path == "facets" && !post:
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err
		}
		f := a.facets(active(vs))
		f["archived"] = len(vs) - len(active(vs))
		return f, 200, nil

	case path == "archive" && post:
		// A whole place; single items use /api/edit {"archived":true}.
		var b struct {
			Where string `json:"where"`
			Undo  bool   `json:"undo"`
		}
		if err := decode(r, &b); err != nil {
			return nil, 0, err
		}
		place := strings.TrimPrefix(strings.TrimSpace(b.Where), "@")
		if place == "" {
			return nil, 0, badReq("which place?")
		}
		n, err := a.archivePlace(place, !b.Undo)
		if err != nil {
			return nil, 0, err
		}
		a.pushInBackground()
		return map[string]any{"changed": n}, 200, nil

	case path == "days" && !post:
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err
		}
		q := r.URL.Query()
		from, err1 := time.ParseInLocation("2006-01-02", q.Get("from"), time.Local)
		to, err2 := time.ParseInLocation("2006-01-02", q.Get("to"), time.Local)
		if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 62*24*time.Hour {
			return nil, 0, &apiErr{400, "bad_request", "from/to must be dates (YYYY-MM-DD), at most 62 days apart", nil}
		}
		var out []dayJSON
		for _, d := range daysJSON(buildDays(vs, from, to), false) {
			if len(d.Scheduled)+len(d.Logs)+len(d.Added) > 0 {
				out = append(out, d)
			}
		}
		if out == nil {
			out = []dayJSON{}
		}
		return map[string]any{"from": q.Get("from"), "to": q.Get("to"), "days": out}, 200, nil

	case path == "edit" && post:
		var b editReq
		if err := decode(r, &b); err != nil {
			return nil, 0, err
		}
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err
		}
		v, err := byID(vs, b.ID)
		if err != nil {
			return nil, 0, err
		}
		if (b.Version != nil && *b.Version != v.Version()) || (b.Version == nil && b.Updated != nil && !b.Updated.Equal(v.Updated)) {
			return nil, 0, &apiErr{409, "changed", "this item changed since you opened it (another device or a new line). Copy your text, reopen it and edit again.", nil}
		}
		it, absorb, generated, err := a.applyEdit(v, &b)
		if err != nil {
			return nil, 0, err
		}
		if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), absorb); err != nil {
			return nil, 0, err
		}
		a.pushInBackground()
		out := map[string]any{"generated_copied": generated != ""}
		if generated != "" {
			if appMode() {
				out["generated"] = generated
			} else if err := a.copyValue(generated, true); err != nil {
				out["generated_copied"] = false // no clipboard here: say so, not "copied"
			}
		}
		item, err := a.reload(v.ID)
		if err != nil {
			return nil, 0, err
		}
		out["item"] = item
		return out, 200, nil

	case path == "versions" && !post: // the versions of an item in conflict
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err
		}
		v, err := byID(vs, r.URL.Query().Get("id"))
		if err != nil {
			return nil, 0, err
		}
		out := []map[string]any{}
		for _, h := range v.Heads {
			m := map[string]any{"entry": h.EntryID, "time": time.UnixMilli(h.TS), "op": h.Op, "shown": h.EntryID == v.Win}
			if h.Op == entry.OpPut && h.Item != nil {
				m["title"], m["body"] = h.Item.Title, h.Item.Body
				fs := []map[string]any{}
				for _, f := range h.Item.Fields {
					if f.Secret { // never sent: only whether it differs from the shown one
						same := false
						if g, ok := v.Item.Field(f.K); ok {
							same = g.V == f.V
						}
						fs = append(fs, map[string]any{"k": f.K, "secret": true, "same": same})
					} else {
						fs = append(fs, map[string]any{"k": f.K, "v": f.V})
					}
				}
				m["fields"] = fs
			}
			out = append(out, m)
		}
		return map[string]any{"id": v.ID, "conflict": v.Conflict, "version": v.Version(), "versions": out}, 200, nil

	case path == "resolve" && post: // keep one version of an item in conflict
		var b struct {
			ID      string `json:"id"`
			Keep    string `json:"keep"`    // the entry id of the version to keep
			Version string `json:"version"` // as the page saw it
		}
		if err := decode(r, &b); err != nil {
			return nil, 0, err
		}
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err
		}
		v, err := byID(vs, b.ID)
		if err != nil {
			return nil, 0, err
		}
		if b.Version != v.Version() {
			return nil, 0, &apiErr{409, "changed", "this item changed meanwhile: open it again", nil}
		}
		var keep *store.Head
		for i := range v.Heads {
			if v.Heads[i].EntryID == b.Keep {
				keep = &v.Heads[i]
			}
		}
		if keep == nil {
			return nil, 0, badReq("no such version")
		}
		if keep.Op == entry.OpDel {
			_, err = a.st.Append(*v.WS, &entry.Payload{Op: entry.OpDel, ItemID: v.ID, Prev: v.AllHeadIDs(), TS: a.now().UnixMilli()})
		} else {
			err = a.put(*v.WS, v.ID, *keep.Item, v.AllHeadIDs(), nil)
		}
		if err != nil {
			return nil, 0, err
		}
		a.pushInBackground()
		return map[string]any{"ok": true}, 200, nil

	case path == "rm" && post:
		var b struct{ ID string }
		if err := decode(r, &b); err != nil {
			return nil, 0, err
		}
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err
		}
		v, err := byID(vs, b.ID)
		if err != nil {
			return nil, 0, err
		}
		if _, err := a.st.Append(*v.WS, &entry.Payload{Op: entry.OpDel, ItemID: v.ID, Prev: v.AllHeadIDs(), TS: a.now().UnixMilli()}); err != nil {
			return nil, 0, err
		}
		a.pushInBackground()
		return map[string]any{"deleted": v.ID, "title": v.Title}, 200, nil

	case path == "item" && !post:
		it, err := a.reload(r.URL.Query().Get("id"))
		if err != nil {
			return nil, 0, err
		}
		return it, 200, nil

	case (path == "copy" || path == "reveal") && post:
		var b struct{ ID, Field string }
		if err := decode(r, &b); err != nil {
			return nil, 0, err
		}
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err
		}
		v, err := byID(vs, b.ID)
		if err != nil {
			return nil, 0, err
		}
		val, secret, label, err := pickField(v, b.Field)
		if err != nil {
			return nil, 0, &apiErr{400, "bad_request", err.Error(), nil}
		}
		if path == "reveal" {
			return map[string]string{"value": val}, 200, nil
		}
		if appMode() {
			// The app puts it on the clipboard itself (marked sensitive).
			return map[string]any{"copied": label, "title": v.Title, "clears_in": a.Cfg.ClipSeconds, "value": val, "secret": secret}, 200, nil
		}
		if err := a.copyValue(val, secret); err != nil {
			return nil, 0, err
		}
		return map[string]any{"copied": label, "title": v.Title, "clears_in": a.Cfg.ClipSeconds, "secret": secret}, 200, nil

	case path == "add" && post:
		var b struct {
			Line     string   `json:"line"`
			Form     *addForm `json:"form"`
			Secret   string   `json:"secret"`
			Generate bool     `json:"generate"`
			Skip     bool     `json:"skip"`
			TOTP     string   `json:"totp"` // optional 2FA key for a login
		}
		if err := decode(r, &b); err != nil {
			return nil, 0, err
		}
		if b.TOTP = strings.TrimSpace(b.TOTP); b.TOTP != "" {
			if err := checkSecretValue("totp", b.TOTP); err != nil {
				return nil, 0, err
			}
		}
		var w *keys.Workspace
		var it entry.Item
		var err error
		if b.Form != nil {
			if w, it, err = a.prepareForm(*b.Form, false); err != nil {
				return nil, 0, err
			}
		} else {
			toks, serr := capture.Split(b.Line)
			if serr != nil {
				return nil, 0, &apiErr{400, "bad_request", serr.Error(), nil}
			}
			if _, w, it, err = a.prepareAdd(toks, "", false); err != nil {
				return nil, 0, err
			}
		}
		if strings.TrimSpace(it.Title) == "" {
			return nil, 0, &apiErr{400, "bad_request", "a title is needed", nil}
		}
		key, label, optional, missing := secretSpec(&it)
		generated := ""
		if missing {
			switch {
			case b.Secret != "":
				_, _ = setSecret(&it, key, b.Secret, optional, false)
			case b.Generate:
				generated, _ = setSecret(&it, key, generatePassword(24), false, true)
			case optional && b.Skip:
			default:
				return nil, 0, &apiErr{422, "needs_secret", label + " needed for " + it.Title, map[string]any{"secret_label": label, "optional": optional}}
			}
		}
		if b.TOTP != "" {
			it.SetField(entry.Field{K: "totp", V: b.TOTP, Secret: true})
		}
		id := store.NewItemID()
		if err := a.put(*w, id, it, nil, nil); err != nil {
			return nil, 0, err
		}
		a.pushInBackground()
		out := map[string]any{"generated_copied": generated != ""}
		if generated != "" {
			if appMode() {
				out["generated"] = generated
			} else if err := a.copyValue(generated, true); err != nil {
				out["generated_copied"] = false // no clipboard here: say so, not "copied"
			}
		}
		item, err := a.reload(id)
		if err != nil {
			return nil, 0, err
		}
		out["item"] = item
		return out, 201, nil

	case path == "log" && post:
		var b struct {
			Line  string `json:"line"`
			Where string `json:"where"` // with text: the form, taken as is
			Text  string `json:"text"`
		}
		if err := decode(r, &b); err != nil {
			return nil, 0, err
		}
		tgt := strings.TrimPrefix(strings.TrimSpace(b.Where), "@")
		text := strings.Join(strings.Fields(b.Text), " ")
		if b.Text == "" {
			toks, err := capture.Split(b.Line)
			if err != nil || len(toks) == 0 {
				return nil, 0, &apiErr{400, "bad_request", "nothing to log", nil}
			}
			if strings.HasPrefix(toks[0], "@") {
				tgt, toks = toks[0][1:], toks[1:]
			}
			text = strings.TrimSpace(strings.Join(toks, " "))
		}
		if text == "" {
			return nil, 0, &apiErr{400, "bad_request", "nothing to log", nil}
		}
		id, _, err := a.logLine(tgt, text, false)
		if err != nil {
			return nil, 0, err
		}
		a.pushInBackground()
		item, err := a.reload(id)
		if err != nil {
			return nil, 0, err
		}
		return map[string]any{"item": item}, 200, nil

	case (path == "append" || path == "done") && post:
		var b struct {
			ID   string `json:"id"`
			Text string `json:"text"`
			Undo bool   `json:"undo"`
			Due  string `json:"due"`  // the date the page showed: a renewal moves on only from that one
			Prev string `json:"prev"` // with undo: the date a renewal had before it moved on
		}
		if err := decode(r, &b); err != nil {
			return nil, 0, err
		}
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err
		}
		v, err := byID(vs, b.ID)
		if err != nil {
			return nil, 0, err
		}
		if path == "append" {
			text := strings.TrimSpace(b.Text)
			if text == "" {
				return nil, 0, &apiErr{400, "bad_request", "nothing to add", nil}
			}
			if _, err := a.st.Append(*v.WS, &entry.Payload{Op: entry.OpAppend, ItemID: v.ID, Text: text, TS: a.now().UnixMilli()}); err != nil {
				return nil, 0, err
			}
		} else {
			it := v.Item
			// Undo of a renewal that moved on: its date goes back.
			if _, perr := time.Parse(time.RFC3339, b.Prev); b.Undo && perr == nil && renewOf(v) != "" {
				it.Due, it.Done = b.Prev, false
				if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), nil); err != nil {
					return nil, 0, err
				}
				a.pushInBackground()
				item, err := a.reload(v.ID)
				if err != nil {
					return nil, 0, err
				}
				return map[string]any{"item": item}, 200, nil
			}
			// A renewal that comes back moves to its next date instead of closing.
			if next, ok := renewForward(v, a.now()); ok && !b.Undo {
				if b.Due != "" && b.Due != it.Due {
					// A second tap, or paid on another device already: it moves on once.
					item, err := a.reload(v.ID)
					if err != nil {
						return nil, 0, err
					}
					return map[string]any{"item": item, "stale": true}, 200, nil
				}
				prev := it.Due
				it.Due, it.Done = next, false
				if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), nil); err != nil {
					return nil, 0, err
				}
				a.pushInBackground()
				item, err := a.reload(v.ID)
				if err != nil {
					return nil, 0, err
				}
				return map[string]any{"item": item, "renewed": true, "prev": prev, "next": next}, 200, nil
			}
			it.Done = !b.Undo
			if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), nil); err != nil {
				return nil, 0, err
			}
		}
		a.pushInBackground()
		item, err := a.reload(v.ID)
		if err != nil {
			return nil, 0, err
		}
		return map[string]any{"item": item}, 200, nil

	case path == "sync" && post:
		if !a.remoteConfigured() {
			return nil, 0, &apiErr{400, "bad_request", "sync is not set up on this device (onism remote set)", nil}
		}
		res, err := a.doSync(remote.Both, false, time.Minute)
		if err != nil {
			return map[string]any{"pushed": res.Pushed, "pulled": res.Pulled, "error": err.Error()}, 200, nil
		}
		return map[string]any{"pushed": res.Pushed, "pulled": res.Pulled, "error": ""}, 200, nil
	}
	return nil, 0, &apiErr{404, "not_found", "no such endpoint", nil}
}
