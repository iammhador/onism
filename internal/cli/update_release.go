package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"vault/internal/fsutil"
	"vault/internal/release"
	"vault/internal/remote"
)

// Updating a downloaded copy from the public releases on GitHub. The
// requests carry nothing about the user: no account, no ids, no version.

// Where releases are, and the key that signs them. Tests change them.
var (
	releaseAPI   = "https://api.github.com/repos/iammhador/onism/releases/latest"
	releasePages = "https://github.com/iammhador/onism/releases"
	releaseKey   = release.PublicKey
)

const (
	maxReleaseJSON = 1 << 20
	maxReleaseSums = 64 << 10
	maxReleaseTar  = 100 << 20
)

// safeURL: https, or a test server on this computer.
func safeURL(u *url.URL) bool {
	return u.Scheme == "https" || (u.Scheme == "http" && u.Hostname() == "127.0.0.1")
}

// fetchRelease downloads at most max bytes.
func fetchRelease(ctx context.Context, addr string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", addr, nil)
	if err != nil {
		return nil, err
	}
	if !safeURL(req.URL) {
		return nil, errors.New("downloads need https")
	}
	req.Header.Set("User-Agent", "onism")
	c := remote.HTTPClient()
	c.Timeout = 0 // the context has the limit: a slow line may need minutes
	local := req.URL.Scheme == "http"
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 || !safeURL(r.URL) || (r.URL.Scheme == "http" && !local) {
			return errors.New("GitHub sent the download somewhere unexpected")
		}
		return nil
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, &httpStatus{resp.StatusCode}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errors.New("the download is too big")
	}
	return b, nil
}

type httpStatus struct{ code int }

func (e *httpStatus) Error() string { return fmt.Sprintf("GitHub answered %d", e.code) }

// checkRelease asks GitHub for the newest release (laptops and the phone).
func (a *App) checkRelease(ctx context.Context, u *updateInfo) {
	if !versionRe.MatchString(Version) {
		u.Err = "this copy wasn't built with make and isn't a release, so ONISM doesn't know how to update it"
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	b, err := fetchRelease(ctx, releaseAPI, maxReleaseJSON)
	var st *httpStatus
	switch {
	case errors.As(err, &st) && st.code == 404:
		u.Err = "there is no release on GitHub yet"
		return
	case errors.As(err, &st) && (st.code == 403 || st.code == 429):
		u.Err = "GitHub is busy with requests from your network: try again in an hour"
		return
	case err != nil:
		u.Err = "couldn't reach GitHub"
		return
	}
	var rel struct {
		Tag string `json:"tag_name"`
	}
	if json.Unmarshal(b, &rel) != nil || !release.TagRe.MatchString(rel.Tag) {
		u.Err = "couldn't read GitHub's answer"
		return
	}
	u.Latest, u.URL = strings.TrimPrefix(rel.Tag, "v"), releasePages+"/tag/"+rel.Tag
}

// updateBlocked: why this copy can't install a download by itself ("" when
// it can).
func (a *App) updateBlocked() string {
	if releaseKey == "" {
		return "This copy has no release key, so it can't check a download. Run the install command from the ONISM page again instead."
	}
	if canWrite(filepath.Dir(a.self)) != nil {
		return "ONISM is installed in " + filepath.Dir(a.self) + ", where it can't write. Update it the way you installed it."
	}
	return ""
}

// startRelease installs version in the background. Each step goes to the
// log as "@step <name>", the same as updateScript.
func (a *App) startRelease(version string) error {
	unlock, err := fsutil.TryLock(filepath.Join(a.Home, "update.lock"))
	if err != nil {
		return errors.New("an update is already running")
	}
	if !a.updating.CompareAndSwap(false, true) {
		unlock()
		return errors.New("an update is already running")
	}
	_ = os.WriteFile(a.updateLog(), []byte(fmt.Sprintf("@start %d\n", a.now().Unix())), 0o600)
	go func() {
		defer unlock()
		defer a.updating.Store(false)
		a.installRelease(version)
	}()
	return nil
}

func (a *App) logUpdate(line string) {
	f, err := os.OpenFile(a.updateLog(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	fmt.Fprintln(f, line)
	f.Close()
}

func (a *App) installRelease(version string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	tag := "v" + version
	asset := "onism-linux-" + runtime.GOARCH + ".tar.gz"
	var sums, sig, tgz []byte
	var files map[string][]byte
	steps := []struct {
		name string
		do   func() error
	}{
		{"download", func() (err error) {
			base := releasePages + "/download/" + tag + "/"
			if sums, err = fetchRelease(ctx, base+"SHA256SUMS", maxReleaseSums); err != nil {
				return err
			}
			if sig, err = fetchRelease(ctx, base+"SHA256SUMS.sig", maxReleaseSums); err != nil {
				return err
			}
			tgz, err = fetchRelease(ctx, base+asset, maxReleaseTar)
			return err
		}},
		{"verify", func() (err error) {
			// The signature first: nothing else in the download counts before it.
			if err := release.Verify(releaseKey, sums, sig); err != nil {
				return err
			}
			if !versionLess(Version, version) {
				return fmt.Errorf("%s isn't newer than %s", version, Version)
			}
			want, err := release.Sum(sums, tag, asset)
			if err != nil {
				return err
			}
			if err := release.CheckSum(tgz, want); err != nil {
				return err
			}
			files, err = release.Unpack(tgz)
			return err
		}},
		{"backup", func() error {
			if !a.initialized() {
				a.logUpdate("nothing to back up yet")
				return nil
			}
			// The same as Back up now in Settings, and listed there.
			a.apiMu.Lock()
			defer a.apiMu.Unlock()
			_, err := a.newBackup(keepBackups())
			return err
		}},
		{"install", func() error {
			if err := replaceProgram(a.self, files["onism/onism"], version); err != nil {
				return err
			}
			a.updateNeedsRestart.Store(true)
			a.replaceScripts(files)
			return nil
		}},
	}
	for _, s := range steps {
		a.logUpdate("@step " + s.name)
		if err := s.do(); err != nil {
			a.logUpdate(err.Error())
			a.logUpdate("@failed " + s.name)
			return
		}
	}
	// Run by the systemd service: it starts the new version. Started by hand:
	// the page says to start it again.
	if ranBySystemd() {
		a.logUpdate("@step restart")
		out, err := exec.Command("systemctl", "--user", "--no-block", "restart", "vault-serve.service").CombinedOutput()
		if err == nil {
			time.Sleep(restartWait) // systemd ends this process here
			return
		}
		a.logUpdate(strings.TrimSpace(string(out)))
	}
	a.logUpdate(fmt.Sprintf("@done %d", time.Now().Unix()))
}

var restartWait = 15 * time.Second

// ranBySystemd: is this process the vault-serve service?
func ranBySystemd() bool {
	out, err := exec.Command("systemctl", "--user", "show", "-p", "MainPID", "--value", "vault-serve.service").Output()
	return err == nil && strings.TrimSpace(string(out)) == strconv.Itoa(os.Getpid())
}

// replaceProgram puts the new program in place of self in one rename, once
// it has shown that it runs here and is the version it should be. The old
// one stays next to it as onism.old.
func replaceProgram(self string, prog []byte, version string) error {
	f, err := os.CreateTemp(filepath.Dir(self), ".onism-new-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	_, err = f.Write(prog)
	if err == nil {
		err = f.Chmod(0o755)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	out, err := tryProgram(tmp)
	if err != nil {
		return fmt.Errorf("the new version doesn't run on this computer: %w", err)
	}
	if out != "onism "+version {
		return fmt.Errorf("the download says it is %q, not %s", shorten(out, 60), version)
	}
	old := self + ".old"
	_ = os.Remove(old)
	if os.Link(self, old) != nil { // a file system without hard links
		b, err := os.ReadFile(self)
		if err != nil {
			return err
		}
		if err := fsutil.WriteAtomic(old, b, 0o755); err != nil {
			return err
		}
	}
	return os.Rename(tmp, self)
}

func tryProgram(p string) (string, error) {
	for i := 0; ; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		out, err := exec.CommandContext(ctx, p, "version").Output()
		cancel()
		// A process started while the file was being written still holds it
		// open for a moment.
		if errors.Is(err, errTextBusy) && i < 20 {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		return strings.TrimSpace(string(out)), err
	}
}

var scriptRe = regexp.MustCompile(`^onism/omarchy/(vault-[a-z.-]+)$`)

// replaceScripts renews the Omarchy scripts that are installed next to the
// program, as make install does. It adds none.
func (a *App) replaceScripts(files map[string][]byte) {
	for name, b := range files {
		m := scriptRe.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		p := filepath.Join(filepath.Dir(a.self), m[1])
		st, err := os.Lstat(p)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		if err := fsutil.WriteAtomic(p, b, st.Mode().Perm()); err != nil {
			a.logUpdate("couldn't renew " + m[1] + ": " + err.Error())
		}
	}
}
