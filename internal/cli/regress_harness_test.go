package cli

// Bug-hunt harness (not part of the product): an App on a temp home behind
// the real serveHandler, with the key cache served by an in-process agent.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vault/internal/config"
	"vault/internal/keys"
	"vault/internal/session"
	"vault/internal/testutil"
)

type zzApp struct {
	t    *testing.T
	a    *App
	h    http.Handler
	home string
	tok  string
	bg   bool // send requests as background refreshes
}

// zzEnv isolates everything process-wide once per test.
func zzEnv(t *testing.T) string {
	t.Helper()
	testutil.FastKDF()
	base, err := os.MkdirTemp("", "onism-t") // short: a socket path has a limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	t.Setenv("HOME", filepath.Join(base, "h"))
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(base, "r"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "c"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "d"))
	t.Setenv("VAULT_CONFIG", filepath.Join(base, "c", "config.toml"))
	t.Setenv("VAULT_CACHE", "agent")
	t.Setenv("VAULT_APP", "1") // never touch the real clipboard / notifications
	t.Setenv("VAULT_NO_AUTOSYNC", "1")
	_ = os.MkdirAll(filepath.Join(base, "r"), 0o700)
	return base
}

func zzNew(t *testing.T, base, name string, ttl time.Duration) *zzApp {
	t.Helper()
	home := filepath.Join(base, name)
	t.Setenv("VAULT_HOME", home)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	a := &App{Home: home, Cfg: cfg, out: io.Discard, errw: io.Discard, in: strings.NewReader(""),
		gmks: map[string][]byte{}, now: time.Now, self: "/bin/false", serving: true}
	a.cache = session.New(home, ttl)
	abs, _ := filepath.Abs(home)
	hsum := sha256.Sum256([]byte(abs))
	sock := session.SocketPath(hex.EncodeToString(hsum[:6]))
	go session.RunAgent(sock)
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	z := &zzApp{t: t, a: a, home: home, tok: strings.Repeat("ab", 32)}
	z.h = a.serveHandler(18787, z.tok)
	return z
}

func (z *zzApp) do(method, path string, body any) (int, map[string]any, []byte) {
	z.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	case string:
		rd = strings.NewReader(b)
	default:
		js, _ := json.Marshal(b)
		rd = bytes.NewReader(js)
	}
	r := httptest.NewRequest(method, path, rd)
	r.Host = "127.0.0.1:18787"
	r.Header.Set("Authorization", "Bearer "+z.tok)
	if z.bg {
		r.Header.Set("X-Onism-Bg", "1") // as the page's timer sends it
	}
	w := httptest.NewRecorder()
	z.h.ServeHTTP(w, r)
	raw := w.Body.Bytes()
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return w.Code, m, raw
}

func (z *zzApp) must(method, path string, body any) map[string]any {
	z.t.Helper()
	code, m, raw := z.do(method, path, body)
	if code/100 != 2 {
		z.t.Fatalf("%s %s: HTTP %d %s", method, path, code, raw)
	}
	return m
}

const zzPass = "correct horse battery staple"

func (z *zzApp) init() {
	z.t.Helper()
	z.must("POST", "/api/setup/init", map[string]any{"passphrase": zzPass})
}

// zzCopyTree copies src into dst without replacing existing files (what sync does).
func zzCopyTree(t *testing.T, src, dst string) {
	t.Helper()
	_ = filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(src, p)
		to := filepath.Join(dst, rel)
		if _, err := os.Stat(to); err == nil {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		_ = os.MkdirAll(filepath.Dir(to), 0o700)
		if err := os.WriteFile(to, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return nil
	})
}

// zzSync copies the log both ways between two devices (sync is a file copy).
func zzSync(t *testing.T, x, y *zzApp) {
	t.Helper()
	zzCopyTree(t, filepath.Join(x.home, "log"), filepath.Join(y.home, "log"))
	zzCopyTree(t, filepath.Join(y.home, "log"), filepath.Join(x.home, "log"))
	zzCopyTree(t, filepath.Join(x.home, "files"), filepath.Join(y.home, "files"))
	zzCopyTree(t, filepath.Join(y.home, "files"), filepath.Join(x.home, "files"))
}

// zzJoin makes a second device of the same vault: same keys, own device id.
func zzJoin(t *testing.T, base string, first *zzApp, name string) *zzApp {
	t.Helper()
	z := zzNew(t, base, name, time.Hour)
	zzCopyTree(t, filepath.Join(first.home, "keys"), filepath.Join(z.home, "keys"))
	zzCopyTree(t, filepath.Join(first.home, "log"), filepath.Join(z.home, "log"))
	st, err := storeInit(z.home)
	if err != nil {
		t.Fatal(err)
	}
	z.a.st = st
	z.must("POST", "/api/unlock", map[string]any{"passphrase": zzPass})
	return z
}

func zzItem(m map[string]any) map[string]any {
	it, _ := m["item"].(map[string]any)
	if it == nil {
		return m
	}
	return it
}

type keysWorkspace = keys.Workspace
