package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"vault/internal/config"
	"vault/internal/fsutil"
)

// Updating ONISM on a laptop. A copy built with make updates from its source
// folder (git pull, test, back up, install: this file); a downloaded one
// from the releases on GitHub (update_release.go).

// SrcDir is the source folder this binary was built from (make sets it).
// Empty: a downloaded release, or the phone app.
var SrcDir = ""

// updateInfo is what the last check found (update.json in the vault home).
type updateInfo struct {
	Checked  int64  `json:"checked"`
	Current  string `json:"current"`          // the version running
	Latest   string `json:"latest,omitempty"` // VERSION on the branch upstream, or the newest release
	Local    string `json:"local,omitempty"`  // VERSION in the source folder now
	Behind   int    `json:"behind"`           // commits to pull
	Ahead    int    `json:"ahead"`            // local commits not pushed
	Dirty    bool   `json:"dirty"`            // uncommitted changes in the source folder
	Branch   string `json:"branch,omitempty"` // e.g. autofill-and-2fa
	Src      string `json:"src,omitempty"`    // the source folder
	URL      string `json:"url,omitempty"`    // the newest release's page
	Err      string `json:"error,omitempty"`
	Notified string `json:"notified,omitempty"` // the version a notification was sent for
}

// Available: there is something newer to install than what runs.
func (u updateInfo) Available() bool {
	if u.Src == "" {
		return u.Err == "" && versionLess(u.Current, u.Latest)
	}
	return u.Err == "" && (u.Behind > 0 || (u.Local != "" && versionLess(u.Current, u.Local))) && !u.Dirty && u.Ahead == 0
}

func (a *App) updatePath() string { return filepath.Join(a.Home, "update.json") }

func (a *App) loadUpdate() updateInfo {
	var u updateInfo
	if b, err := os.ReadFile(a.updatePath()); err == nil {
		_ = json.Unmarshal(b, &u)
	}
	return u
}

func (a *App) saveUpdate(u updateInfo) {
	b, _ := json.MarshalIndent(u, "", "  ")
	_ = fsutil.WriteAtomic(a.updatePath(), b, 0o600)
}

var versionRe = regexp.MustCompile(`(\d+)\.(\d+)(?:\.(\d+))?`)

// versionLess: is a older than b? ("2.3.3" < "2.4.0"; unknown is never older)
func versionLess(a, b string) bool {
	pa, pb := versionRe.FindStringSubmatch(a), versionRe.FindStringSubmatch(b)
	if pa == nil || pb == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(pa[i])
		y, _ := strconv.Atoi(pb[i])
		if x != y {
			return x < y
		}
	}
	return false
}

// git runs git in the source folder (no prompts: a fetch that needs a
// password fails instead of hanging).
func gitIn(ctx context.Context, dir string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=true")
	out, err := c.Output()
	return strings.TrimSpace(string(out)), err
}

// checkUpdate fetches and compares. It never changes the source folder.
func (a *App) checkUpdate(ctx context.Context) updateInfo {
	u := a.loadUpdate()
	u.Checked, u.Current, u.Err, u.URL = a.now().Unix(), Version, "", ""
	u.Latest, u.Local, u.Behind, u.Ahead, u.Dirty, u.Branch, u.Src = "", "", 0, 0, false, "", SrcDir
	defer func() { a.saveUpdate(u) }()
	if SrcDir == "" {
		a.checkRelease(ctx, &u)
		return u
	}
	if _, err := os.Stat(filepath.Join(SrcDir, ".git")); err != nil {
		u.Err = "the source folder " + SrcDir + " isn't there any more"
		return u
	}
	fctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if _, err := gitIn(fctx, SrcDir, "fetch", "--quiet", "origin"); err != nil {
		u.Err = "couldn't reach GitHub (git fetch failed)"
		return u
	}
	u.Branch, _ = gitIn(ctx, SrcDir, "rev-parse", "--abbrev-ref", "HEAD")
	if _, err := gitIn(ctx, SrcDir, "rev-parse", "--abbrev-ref", "@{u}"); err != nil {
		u.Err = "the branch " + u.Branch + " has no upstream on GitHub"
		return u
	}
	if n, err := gitIn(ctx, SrcDir, "rev-list", "--count", "HEAD..@{u}"); err == nil {
		u.Behind, _ = strconv.Atoi(n)
	}
	if n, err := gitIn(ctx, SrcDir, "rev-list", "--count", "@{u}..HEAD"); err == nil {
		u.Ahead, _ = strconv.Atoi(n)
	}
	if s, err := gitIn(ctx, SrcDir, "status", "--porcelain", "--untracked-files=no"); err == nil {
		u.Dirty = s != ""
	}
	u.Latest, _ = gitIn(ctx, SrcDir, "show", "@{u}:VERSION")
	if b, err := os.ReadFile(filepath.Join(SrcDir, "VERSION")); err == nil {
		u.Local = strings.TrimSpace(string(b))
	}
	return u
}

// afterUpdateCheck tells the laptop's owner once per version.
func (a *App) afterUpdateCheck(u *updateInfo) {
	next := u.Latest
	if next == "" || !versionLess(u.Current, next) {
		next = u.Local
	}
	if u.Available() && next != "" && u.Notified != next && !appMode() {
		how := "it tests, backs up and installs"
		if u.Src == "" {
			how = "it checks the download, backs up and installs"
		}
		notify("ONISM "+next+" is ready to install", "Settings → App → Update now ("+how+").", false)
		u.Notified = next
		a.saveUpdate(*u)
	}
}

// updatesOn: may ONISM ask GitHub for a newer version? Read from the file
// each time, so a change counts at once in every process.
func updatesOn() bool {
	c, err := config.Load()
	return err == nil && c.CheckUpdates
}

// updateDue: is the last check 6 hours old?
func (a *App) updateDue(u updateInfo) bool {
	age := a.now().Sub(time.Unix(u.Checked, 0))
	return age < 0 || age >= 6*time.Hour
}

// maybeCheckUpdate runs a check at most every 6 hours (monitor --once).
func (a *App) maybeCheckUpdate() {
	if appMode() || !updatesOn() {
		return
	}
	u := a.loadUpdate()
	if !a.updateDue(u) {
		return
	}
	u = a.checkUpdate(context.Background())
	a.afterUpdateCheck(&u)
}

const updateUnit = "onism-update"

// updateScript runs outside vault serve (a systemd user job), so the
// restart at the end of make install doesn't stop it halfway. Each step
// writes "@step <name>" to the log; a failure writes "@failed <name>".
const updateScript = `cd "$ONISM_SRC" || exit 1
exec >> "$ONISM_LOG" 2>&1
unset TMUX TMUX_PANE
echo "@start $(date +%s)"
step() { echo "@step $1"; shift; "$@" || { echo "@failed $s"; exit 1; }; }
s=pull; step pull git pull --ff-only
s=test; step test make test
s=backup; step backup "$ONISM_BIN" backup "$ONISM_BACKUP"
s=install; step install make install
echo "@done $(date +%s)"
`

func (a *App) updateLog() string { return filepath.Join(a.Home, "update.log") }

func (a *App) updateRunning() bool {
	if SrcDir == "" {
		return a.updating.Load()
	}
	out, _ := exec.Command("systemctl", "--user", "is-active", updateUnit).Output()
	s := strings.TrimSpace(string(out))
	return s == "active" || s == "activating"
}

// updateSteps reads the log of the last run: the steps reached, and
// whether it finished or failed.
func (a *App) updateSteps() map[string]any {
	b, err := os.ReadFile(a.updateLog())
	if err != nil {
		return nil
	}
	s := string(b)
	if i := strings.LastIndex(s, "@start "); i >= 0 {
		s = s[i:]
	} else {
		return nil
	}
	var steps []string
	state, failed := "running", ""
	var tail []string
	for _, l := range strings.Split(s, "\n") {
		switch {
		case strings.HasPrefix(l, "@step "):
			steps = append(steps, strings.TrimPrefix(l, "@step "))
			tail = nil
		case strings.HasPrefix(l, "@failed "):
			state, failed = "failed", strings.TrimPrefix(l, "@failed ")
		case strings.HasPrefix(l, "@done"):
			state = "done"
		case strings.HasPrefix(l, "@start"):
		default:
			if strings.TrimSpace(l) != "" {
				tail = append(tail, l)
				if len(tail) > 12 {
					tail = tail[1:]
				}
			}
		}
	}
	if state == "running" && !a.updateRunning() {
		state = "stopped"
		// The restart ends the process that writes the log.
		if n := len(steps); n > 0 && steps[n-1] == "restart" {
			state = "done"
		}
	}
	return map[string]any{"steps": steps, "state": state, "failed": failed, "tail": strings.Join(tail, "\n")}
}

// xUpdateStatus: GET /api/x/update/status[?check=1]. Outside the API
// lock: a fetch takes seconds. With the checks turned off it asks nobody.
func (a *App) xUpdateStatus(r *http.Request) (any, error) {
	if !updatesOn() {
		return map[string]any{"app": appMode(), "on": false, "info": updateInfo{Current: Version}, "available": false}, nil
	}
	u := a.loadUpdate()
	ask := r.URL.Query().Get("check") == "1" || u.Checked == 0 || u.Src != SrcDir
	if u.Current != Version { // updated since the last check
		ask = ask || SrcDir != "" || u.Err != ""
		u.Current = Version
	}
	if SrcDir == "" && a.updateDue(u) { // the phone, and laptops without the timer, have only this
		ask = true
	}
	if ask && !a.updateRunning() {
		u = a.checkUpdate(r.Context())
		a.afterUpdateCheck(&u)
	}
	res := map[string]any{"app": appMode(), "on": true, "info": u, "available": u.Available()}
	if !appMode() {
		res["source"], res["running"], res["run"] = SrcDir != "", a.updateRunning(), a.updateSteps()
		res["restart"] = a.updateNeedsRestart.Load()
		if SrcDir == "" {
			res["blocked"] = a.updateBlocked()
		}
	}
	return res, nil
}

// xUpdateSetting: POST /api/x/update/setting {"on":false} stops every
// request about updates on this device.
func (a *App) xUpdateSetting(r *http.Request) (any, error) {
	var b struct {
		On *bool `json:"on"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	if b.On == nil {
		return nil, badReq("on is missing")
	}
	a.apiMu.Lock() // the other settings write the same file under it
	defer a.apiMu.Unlock()
	if err := config.SetCheckUpdates(*b.On); err != nil {
		return nil, err
	}
	return map[string]any{"on": *b.On}, nil
}

// xUpdateRun starts the update. Refused when the source folder has local
// work (it never overwrites it) or there's nothing new.
func (a *App) xUpdateRun(r *http.Request) (any, error) {
	if appMode() {
		return nil, badReq("the phone app updates from the GitHub release page")
	}
	if !updatesOn() {
		return nil, badReq("checking for updates is turned off on this computer (Settings → App)")
	}
	if a.updateRunning() {
		return nil, badReq("an update is already running")
	}
	if a.updateNeedsRestart.Load() {
		return nil, badReq("the new version is already installed: stop ONISM and start it again")
	}
	if SrcDir == "" {
		if why := a.updateBlocked(); why != "" {
			return nil, badReq(why)
		}
	}
	u := a.checkUpdate(r.Context())
	switch {
	case u.Err != "":
		return nil, badReq(u.Err)
	case u.Dirty:
		return nil, badReq("the source folder " + u.Src + " has uncommitted changes: commit or stash them first, ONISM won't touch them")
	case u.Ahead > 0:
		return nil, badReq(fmt.Sprintf("the source folder has %d commit(s) not on GitHub: push them first", u.Ahead))
	case !u.Available():
		return nil, badReq("already up to date")
	}
	if SrcDir == "" {
		if err := a.startRelease(u.Latest); err != nil {
			return nil, badReq(err.Error())
		}
		return map[string]any{"ok": true, "from": Version, "to": u.Latest}, nil
	}
	_ = os.WriteFile(a.updateLog(), nil, 0o600)
	args := []string{"--user", "--unit=" + updateUnit, "--collect", "--quiet",
		"--setenv=ONISM_SRC=" + SrcDir, "--setenv=ONISM_LOG=" + a.updateLog(), "--setenv=ONISM_BIN=" + a.self,
		// Into the backups folder: without a name it would land in the source folder.
		"--setenv=ONISM_BACKUP=" + filepath.Join(a.backupDir(), "onism-"+a.now().Format("2006-01-02-1504")+".tar.gz"),
		"--setenv=PATH=" + os.Getenv("PATH"), "--setenv=HOME=" + os.Getenv("HOME"),
		"--setenv=VAULT_HOME=" + a.Home, "/bin/sh", "-c", updateScript}
	if out, err := exec.Command("systemd-run", args...).CombinedOutput(); err != nil {
		return nil, badReq("couldn't start the update: " + shorten(strings.TrimSpace(string(out)), 200))
	}
	return map[string]any{"ok": true, "from": Version, "to": u.Latest}, nil
}
