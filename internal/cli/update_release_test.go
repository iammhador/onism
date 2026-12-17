package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"vault/internal/config"
	"vault/internal/release"
	"vault/internal/session"
	"vault/internal/store"
)

// A pretend GitHub with one release, and a pretend installed ONISM: both
// programs are shell scripts that answer "version".
type fakeRelease struct {
	t     *testing.T
	a     *App
	bin   string // the folder ONISM is installed in
	calls string // what the stub systemctl and the programs were asked
	hits  []string
	reqs  []*http.Request
	tag   string
	files map[string][]byte
	key   string
}

func program(version, calls string) string {
	return "#!/bin/sh\n[ \"$1\" = version ] && echo onism " + version + "\necho \"" + version + " $*\" >> '" + calls + "'\n"
}

func tarGz(files map[string]string) []byte {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for n, body := range files {
		_ = tw.WriteHeader(&tar.Header{Name: n, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(body))})
		_, _ = tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return b.Bytes()
}

func newFakeRelease(t *testing.T, tag string) *fakeRelease {
	t.Helper()
	d := t.TempDir()
	f := &fakeRelease{t: t, bin: filepath.Join(d, "bin"), calls: filepath.Join(d, "calls"), tag: tag, files: map[string][]byte{}, key: filepath.Join(d, "key")}
	pub, err := release.NewKey(f.key)
	if err != nil {
		t.Fatal(err)
	}
	stubs := filepath.Join(d, "stubs")
	for p, body := range map[string]string{
		filepath.Join(f.bin, "onism"):      program("2.7.0", f.calls),
		filepath.Join(f.bin, "vault-menu"): "old script",
		// Says this test is the service, and only writes down "restart".
		filepath.Join(stubs, "systemctl"):   "#!/bin/sh\necho \"systemctl $*\" >> '" + f.calls + "'\n[ \"$2\" = show ] && echo \"${FAKE_MAIN_PID:-0}\"\nexit 0\n",
		filepath.Join(stubs, "notify-send"): "#!/bin/sh\n", filepath.Join(stubs, "omarchy-notification-send"): "#!/bin/sh\n",
	} {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits = append(f.hits, r.URL.Path)
		f.reqs = append(f.reqs, r)
		if r.URL.Path == "/api/latest" {
			fmt.Fprintf(w, `{"tag_name":%q,"html_url":"https://example.com/elsewhere"}`, f.tag)
			return
		}
		if b, ok := f.files[strings.TrimPrefix(r.URL.Path, "/releases/download/"+f.tag+"/")]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	t.Setenv("HOME", d)
	t.Setenv("VAULT_HOME", filepath.Join(d, "home"))
	t.Setenv("VAULT_CONFIG", filepath.Join(d, "cfg", "config.toml"))
	t.Setenv("PATH", stubs+":"+os.Getenv("PATH"))
	t.Setenv("VAULT_APP", "")
	oS, oV, oA, oP, oK, oW := SrcDir, Version, releaseAPI, releasePages, releaseKey, restartWait
	t.Cleanup(func() { SrcDir, Version, releaseAPI, releasePages, releaseKey, restartWait = oS, oV, oA, oP, oK, oW })
	SrcDir, Version, releaseAPI, releasePages, releaseKey, restartWait = "", "2.7.0", srv.URL+"/api/latest", srv.URL+"/releases", pub, 0
	f.a = &App{Home: filepath.Join(d, "home"), now: time.Now, self: filepath.Join(f.bin, "onism"), Cfg: &config.Config{}}
	f.a.cache = session.New(f.a.Home, time.Minute)
	f.pack(map[string]string{"onism/onism": program(strings.TrimPrefix(tag, "v"), f.calls), "onism/omarchy/vault-menu": "new script", "onism/omarchy/vault-log": "not installed here"})
	f.sign(tag)
	return f
}

func (f *fakeRelease) asset() string { return "onism-linux-" + runtime.GOARCH + ".tar.gz" }

func (f *fakeRelease) pack(files map[string]string) { f.files[f.asset()] = tarGz(files) }

func (f *fakeRelease) sign(tag string) {
	k, err := release.ReadKey(f.key)
	if err != nil {
		f.t.Fatal(err)
	}
	sums := []byte(fmt.Sprintf("%s\n%x  %s\n", release.SumsHeader(tag), sha256.Sum256(f.files[f.asset()]), f.asset()))
	f.files["SHA256SUMS"], f.files["SHA256SUMS.sig"] = sums, release.Sign(k, sums)
}

func (f *fakeRelease) status(query string) map[string]any {
	f.t.Helper()
	res, err := f.a.xUpdateStatus(httptest.NewRequest("GET", "/api/x/update/status"+query, nil))
	if err != nil {
		f.t.Fatal(err)
	}
	return res.(map[string]any)
}

func (f *fakeRelease) run() error {
	_, err := f.a.xUpdateRun(httptest.NewRequest("POST", "/api/x/update/run", strings.NewReader("{}")))
	for i := 0; i < 200 && f.a.updating.Load(); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	return err
}

func (f *fakeRelease) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(f.bin, name))
	return string(b)
}

// failsAt runs an update that must stop at step with a message, and must
// leave the installed program alone.
func (f *fakeRelease) failsAt(step, want string) {
	f.t.Helper()
	before := f.read("onism")
	if err := f.run(); err != nil {
		f.t.Fatalf("didn't start: %v", err)
	}
	run := f.a.updateSteps()
	if run["state"] != "failed" || run["failed"] != step || !strings.Contains(run["tail"].(string), want) {
		f.t.Fatalf("want a failure at %s with %q, got %v", step, want, run)
	}
	if f.read("onism") != before || f.read("onism.old") != "" || f.read("vault-menu") != "old script" {
		f.t.Fatal("something was installed")
	}
	ents, _ := os.ReadDir(f.bin)
	if len(ents) != 2 {
		f.t.Fatalf("left files behind: %v", ents)
	}
	if calls, _ := os.ReadFile(f.calls); strings.Contains(string(calls), "restart") {
		f.t.Fatalf("restarted: %s", calls)
	}
}

func TestReleaseUpdate(t *testing.T) {
	f := newFakeRelease(t, "v2.8.0")
	if _, err := store.Init(f.a.Home); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(f.a.Home, "keys", "daily"), 0o700)
	_ = os.WriteFile(filepath.Join(f.a.Home, "keys", "daily", "group.json"), []byte("{}"), 0o600)
	if !f.a.initialized() {
		t.Fatal("the test vault isn't one")
	}
	st := f.status("")
	u := st["info"].(updateInfo)
	if st["available"] != true || st["source"] != false || st["blocked"] != "" || u.Latest != "2.8.0" || !strings.HasSuffix(u.URL, "/releases/tag/v2.8.0") {
		t.Fatalf("%+v", st)
	}
	old := f.read("onism")
	if err := f.run(); err != nil {
		t.Fatal(err)
	}
	run := f.a.updateSteps()
	if run["state"] != "done" || strings.Join(run["steps"].([]string), " ") != "download verify backup install" {
		t.Fatalf("%v", run)
	}
	if !strings.Contains(f.read("onism"), "2.8.0") || f.read("onism.old") != old {
		t.Fatal("the program wasn't replaced, or the old one wasn't kept")
	}
	if f.read("vault-menu") != "new script" || f.read("vault-log") != "" {
		t.Fatal("installed scripts are renewed, others aren't added")
	}
	calls, _ := os.ReadFile(f.calls)
	if strings.Contains(string(calls), "restart") {
		t.Fatalf("calls: %s", calls)
	}
	if b := f.a.listBackups(); len(b) != 1 || b[0].Size == 0 {
		t.Fatalf("no backup where Settings lists them: %v", b)
	}
	// Not the service: the page asks for a restart, and a second update waits for it.
	if f.status("")["restart"] != true {
		t.Fatal("no word about starting ONISM again")
	}
	if err := f.run(); err == nil {
		t.Fatal("updated twice without a restart")
	}
	// What was sent: nothing about the user.
	for _, r := range f.reqs {
		if r.UserAgent() != "onism" || r.URL.RawQuery != "" || r.ContentLength > 0 {
			t.Errorf("%s sent %v", r.URL, r.Header)
		}
		for k := range r.Header {
			if k != "User-Agent" && k != "Accept-Encoding" {
				t.Errorf("%s sent %s", r.URL, k)
			}
		}
	}
}

func TestReleaseUpdateRestartsTheService(t *testing.T) {
	f := newFakeRelease(t, "v2.8.0")
	t.Setenv("FAKE_MAIN_PID", fmt.Sprint(os.Getpid()))
	if err := f.run(); err != nil {
		t.Fatal(err)
	}
	if run := f.a.updateSteps(); run["state"] != "done" || strings.Join(run["steps"].([]string), " ") != "download verify backup install restart" {
		t.Fatalf("%v", run)
	}
	if calls, _ := os.ReadFile(f.calls); !strings.Contains(string(calls), "systemctl --user --no-block restart vault-serve.service\n") {
		t.Fatalf("calls: %s", calls)
	}
}

func TestReleaseUpdateRefuses(t *testing.T) {
	for _, c := range []struct {
		name, step, want string
		spoil            func(f *fakeRelease)
	}{
		{"wrong checksum", "verify", "checksum", func(f *fakeRelease) { f.pack(map[string]string{"onism/onism": program("2.8.0", f.calls)}) }},
		{"wrong signature", "verify", "signature", func(f *fakeRelease) {
			f.key += "2"
			_, _ = release.NewKey(f.key)
			f.sign("v2.8.0")
		}},
		{"no signature", "download", "404", func(f *fakeRelease) { delete(f.files, "SHA256SUMS.sig") }},
		{"an old release under a new tag", "verify", "aren't for v2.8.0", func(f *fakeRelease) { f.sign("v2.6.0") }},
		{"a program with another version", "install", "2.6.0", func(f *fakeRelease) {
			f.pack(map[string]string{"onism/onism": program("2.6.0", f.calls)})
			f.sign("v2.8.0")
		}},
		{"a program that doesn't run", "install", "doesn't run", func(f *fakeRelease) {
			f.pack(map[string]string{"onism/onism": "\x7fELF no"})
			f.sign("v2.8.0")
		}},
		{"evil tar", "verify", "where none belongs", func(f *fakeRelease) {
			f.pack(map[string]string{"onism/onism": program("2.8.0", f.calls), "onism/../../evil": "x"})
			f.sign("v2.8.0")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeRelease(t, "v2.8.0")
			c.spoil(f)
			f.failsAt(c.step, c.want)
		})
	}
	t.Run("backup fails", func(t *testing.T) {
		f := newFakeRelease(t, "v2.8.0")
		_, _ = store.Init(f.a.Home)
		_ = os.MkdirAll(filepath.Join(f.a.Home, "keys", "daily"), 0o700)
		_ = os.WriteFile(filepath.Join(f.a.Home, "keys", "daily", "group.json"), []byte("{}"), 0o600)
		_ = os.WriteFile(f.a.backupDir(), []byte("a file, not a folder"), 0o600)
		f.failsAt("backup", "not a directory")
	})
	for _, tag := range []string{"v2.6.9", "v2.7.0"} { // older, the same
		f := newFakeRelease(t, tag)
		if f.status("")["available"] != false {
			t.Errorf("%s is offered", tag)
		}
		if err := f.run(); err == nil {
			t.Errorf("%s was installed", tag)
		}
		f.a.installRelease(strings.TrimPrefix(tag, "v")) // even when asked directly
		if strings.Contains(f.read("onism"), tag[1:]+" $*") && tag != "v2.7.0" || f.read("onism.old") != "" {
			t.Errorf("downgraded to %s", tag)
		}
	}
	t.Run("no key in this copy", func(t *testing.T) {
		f := newFakeRelease(t, "v2.8.0")
		releaseKey = ""
		st := f.status("")
		if st["available"] != true || !strings.Contains(st["blocked"].(string), "release key") {
			t.Fatalf("%v", st)
		}
		if err := f.run(); err == nil || f.read("onism.old") != "" {
			t.Fatal("installed without a key")
		}
	})
	t.Run("strange tag", func(t *testing.T) {
		f := newFakeRelease(t, "v9.0.0/../../x")
		if u := f.status("")["info"].(updateInfo); u.Err == "" || u.Latest != "" {
			t.Fatalf("%+v", u)
		}
	})
}

func TestUpdateChecksSwitchedOff(t *testing.T) {
	f := newFakeRelease(t, "v2.8.0")
	set := func(body string) {
		t.Helper()
		if _, err := f.a.xUpdateSetting(httptest.NewRequest("POST", "/api/x/update/setting", strings.NewReader(body))); err != nil {
			t.Fatal(err)
		}
	}
	set(`{"on":false}`)
	for _, app := range []string{"", "1"} {
		t.Setenv("VAULT_APP", app)
		if st := f.status("?check=1"); st["on"] != false || st["available"] != false {
			t.Fatalf("%v", st)
		}
		f.a.maybeCheckUpdate()
		if err := f.run(); err == nil {
			t.Fatal("updated with the checks off")
		}
	}
	SrcDir = t.TempDir() // a source copy doesn't ask either: no update.json
	f.status("?check=1")
	f.a.maybeCheckUpdate()
	if len(f.hits) != 0 || f.a.loadUpdate().Checked != 0 {
		t.Fatalf("asked anyway: %v", f.hits)
	}
	SrcDir = ""
	t.Setenv("VAULT_APP", "")
	set(`{"on":true}`)
	if f.status("")["available"] != true {
		t.Fatal("still off")
	}
}

// Without a tap, GitHub is asked at most every 6 hours, also after an error.
func TestReleaseCheckEverySixHours(t *testing.T) {
	f := newFakeRelease(t, "v2.8.0")
	now := time.Now()
	f.a.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		f.status("")
		f.a.maybeCheckUpdate()
	}
	if len(f.hits) != 1 {
		t.Fatalf("asked %d times", len(f.hits))
	}
	now = now.Add(5 * time.Hour)
	f.a.maybeCheckUpdate()
	if len(f.hits) != 1 {
		t.Fatal("asked after 5 hours")
	}
	now = now.Add(time.Hour)
	f.a.maybeCheckUpdate()
	if len(f.hits) != 2 {
		t.Fatal("didn't ask after 6 hours")
	}
	f.status("?check=1")
	if len(f.hits) != 3 {
		t.Fatal("Check now didn't ask")
	}
	// Just updated: what was found still holds, without asking.
	Version = "2.8.0"
	if st := f.status(""); st["available"] != false || len(f.hits) != 3 {
		t.Fatalf("%v %v", st, f.hits)
	}
}

func TestPhoneAsksGitHubItself(t *testing.T) {
	f := newFakeRelease(t, "v2.8.0")
	t.Setenv("VAULT_APP", "1")
	st := f.status("")
	if st["app"] != true || st["available"] != true || st["info"].(updateInfo).Latest != "2.8.0" {
		t.Fatalf("%v", st)
	}
	if _, ok := st["run"]; ok {
		t.Fatal("the phone has no update job")
	}
	if err := f.run(); err == nil || f.read("onism.old") != "" {
		t.Fatal("the phone updated itself")
	}
}

func TestFetchReleaseLimits(t *testing.T) {
	var to string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/away" {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		_, _ = w.Write(make([]byte, 100))
	}))
	defer srv.Close()
	ctx := context.Background()
	if b, err := fetchRelease(ctx, srv.URL, 100); err != nil || len(b) != 100 {
		t.Fatal(err)
	}
	if _, err := fetchRelease(ctx, srv.URL, 99); err == nil {
		t.Fatal("no size limit")
	}
	for _, u := range []string{"http://example.com/x", "http://127.0.0.1.example.com/x", "http://127.0.0.1@example.com/x", "file:///etc/passwd"} {
		if _, err := fetchRelease(ctx, u, 10); err == nil || !strings.Contains(err.Error(), "https") {
			t.Errorf("%s: %v", u, err)
		}
		to = u
		if _, err := fetchRelease(ctx, srv.URL+"/away", 10); err == nil || !strings.Contains(err.Error(), "unexpected") {
			t.Errorf("redirect to %s: %v", u, err)
		}
	}
}
