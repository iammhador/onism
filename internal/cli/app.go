// Package cli implements the vault command line.
package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/term"

	"vault/internal/blob"
	"vault/internal/config"
	"vault/internal/keys"
	"vault/internal/search"
	"vault/internal/session"
	"vault/internal/store"
	"vault/internal/vcrypto"
	"vault/internal/words"
)

// Exit codes. Scripts (the Omarchy menu, widgets) rely on these.
const (
	exitOK            = 0
	exitErr           = 1
	exitUsage         = 2
	exitLocked        = 3 // a needed group is locked and no terminal to ask
	exitAmbiguous     = 4 // reference matched several items, or none
	exitNeedsTerminal = 5 // input (a secret, the editor) needs a terminal
)

type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }

func fail(code int, format string, a ...any) error {
	return &exitError{code, fmt.Errorf(format, a...)}
}

// App carries everything a command needs.
type App struct {
	// pullTried: when autoPull last tried (unix ms), success or not. A
	// failing bucket is tried once a minute, not before every read.
	pullTried atomic.Int64
	// bg: the request being served is a background refresh (a timer on
	// the page, a calendar app): it reads with the keys but doesn't count
	// as use, so the vault still locks after lock_minutes. Under apiMu.
	bg bool
	// recentFixes are the website fixes made since the server started
	// (newest first), for Undo on Settings → Password health → Websites.
	recentFixes []urlFix
	Home        string
	Cfg         *config.Config
	st          *store.Store
	cache       *session.Cache
	out         io.Writer
	errw        io.Writer
	in          io.Reader
	passRd      *bufio.Reader // --pass-fd source, nil when prompting on /dev/tty
	gmks        map[string][]byte
	now         func() time.Time
	self        string
	sty         style
	// serving: running under `onism serve`; never prompt on a terminal.
	serving bool
	// apiMu serialises vault access by the web app's API.
	apiMu sync.Mutex
	// signIn is the one-time link that onism serve --open gives a browser.
	signIn signInCode
	// allowedHosts: the Host headers the web app answers to.
	allowedHosts map[string]bool
	ssh          *sshState
	// updating: a downloaded update is being installed; updateNeedsRestart:
	// one is in place, but this process still runs the old version.
	updating, updateNeedsRestart atomic.Bool
}

// Run executes one vault command and returns the process exit code.
func Run(args []string) int {
	if len(args) > 0 && args[0] == "_clipclear" {
		return runClipClear(args[1:])
	}
	if len(args) == 2 && args[0] == "_agent" {
		vcrypto.Harden()
		if err := session.RunAgent(args[1]); err != nil {
			return exitErr
		}
		return exitOK
	}
	vcrypto.Harden()
	a, rest, err := newApp(args)
	if err == nil {
		err = a.dispatch(rest)
	}
	if err == nil {
		return exitOK
	}
	var ee *exitError
	code := exitErr
	if errors.As(err, &ee) {
		code = ee.code
	} else if errors.Is(err, store.ErrNotInitialized) {
		code = exitUsage
	}
	fmt.Fprintln(os.Stderr, "onism: "+err.Error())
	return code
}

func newApp(args []string) (*App, []string, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, fmt.Errorf("config %s: %w", config.Path(), err)
	}
	self, err := os.Executable()
	if err != nil {
		self = "vault"
	}
	a := &App{
		Home: config.Home(),
		Cfg:  cfg,
		out:  os.Stdout,
		errw: os.Stderr,
		in:   os.Stdin,
		gmks: map[string][]byte{},
		now:  time.Now,
		self: self,
		sty:  newStyle(os.Stdout),
	}
	a.cache = session.New(a.Home, time.Duration(cfg.LockMinutes)*time.Minute)

	// Global flag: --pass-fd N reads passphrases and secrets, one per line,
	// from file descriptor N instead of the terminal (scripts and tests).
	var rest []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			rest = append(rest, args[i:]...)
			break
		}
		if args[i] == "--pass-fd" && i+1 < len(args) {
			fd, err := strconv.Atoi(args[i+1])
			if err != nil {
				return nil, nil, fail(exitUsage, "--pass-fd needs a number")
			}
			a.passRd = bufio.NewReader(os.NewFile(uintptr(fd), "pass-fd"))
			i++
			continue
		}
		rest = append(rest, args[i])
	}
	return a, rest, nil
}

func (a *App) store() (*store.Store, error) {
	if a.st != nil {
		return a.st, nil
	}
	st, err := store.Open(a.Home)
	if err != nil {
		return nil, err
	}
	a.st = st
	return st, nil
}

func (a *App) warn(format string, args ...any) {
	fmt.Fprintf(a.errw, "onism: "+format+"\n", args...)
}

// ---- prompts ---------------------------------------------------------------

var errNoTTY = errors.New("no terminal")

func (a *App) tty() (*os.File, error) {
	if a.serving {
		return nil, errNoTTY
	}
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, errNoTTY
	}
	return f, nil
}

// interactive reports whether we can ask the user something.
func (a *App) interactive() bool {
	if a.serving {
		return false
	}
	if a.passRd != nil {
		return true
	}
	f, err := a.tty()
	if err != nil {
		return false
	}
	f.Close()
	return true
}

// readSecret reads a hidden line from --pass-fd or the terminal.
func (a *App) readSecret(prompt string) ([]byte, error) {
	if a.passRd != nil {
		line, err := a.passRd.ReadString('\n')
		if err != nil && line == "" {
			return nil, errors.New("--pass-fd: no more input")
		}
		return []byte(strings.TrimRight(line, "\r\n")), nil
	}
	t, err := a.tty()
	if err != nil {
		return nil, err
	}
	defer t.Close()
	fmt.Fprint(t, prompt)
	b, err := term.ReadPassword(int(t.Fd()))
	fmt.Fprintln(t)
	return b, err
}

// readLine reads a visible line from the terminal.
func (a *App) readLine(prompt string) (string, error) {
	t, err := a.tty()
	if err != nil {
		return "", err
	}
	defer t.Close()
	fmt.Fprint(t, prompt)
	line, err := bufio.NewReader(t).ReadString('\n')
	return strings.TrimSpace(line), err
}

func (a *App) confirm(prompt string) bool {
	ans, err := a.readLine(prompt + " [y/N] ")
	return err == nil && (ans == "y" || ans == "Y" || ans == "yes")
}

// newPassphrase asks twice and enforces a minimum length.
func (a *App) newPassphrase(group string) ([]byte, error) {
	if a.passRd == nil {
		if t, err := a.tty(); err == nil {
			// On the terminal only, never in a pipe or a log.
			fmt.Fprintf(t, "Six random words make a good one, for example:  %s\nType those, or your own (at least 12 characters), and write it down on paper.\n", words.Passphrase(6))
			t.Close()
		}
	}
	for attempt := 0; attempt < 3; attempt++ {
		p1, err := a.readSecret(fmt.Sprintf("New passphrase for %q: ", group))
		if err != nil {
			return nil, fail(exitNeedsTerminal, "setting a passphrase needs a terminal")
		}
		if len([]rune(string(p1))) < 12 {
			a.warn("too short: use at least 12 characters (6 random words is best)")
			continue
		}
		p2, err := a.readSecret("Repeat passphrase: ")
		if err != nil {
			return nil, err
		}
		if string(p1) != string(p2) {
			a.warn("passphrases do not match")
			continue
		}
		vcrypto.Wipe(p2)
		if len(p1) < 20 {
			a.warn("tip: a 6-word random phrase is far stronger than a short password")
		}
		return p1, nil
	}
	return nil, fail(exitErr, "no passphrase set")
}

// ---- unlocking -------------------------------------------------------------

func (a *App) defaultGroup() string {
	gs := keys.Groups(a.Home)
	for _, g := range gs {
		if g == "daily" {
			return g
		}
	}
	if len(gs) > 0 {
		return gs[0]
	}
	return "daily"
}

// gmk returns the group master key from this process, the keyring, or (when
// prompt is set) by asking for the passphrase.
func (a *App) gmk(group string, prompt bool) ([]byte, error) {
	if k, ok := a.gmks[group]; ok {
		return k, nil
	}
	get := a.cache.Get
	if a.bg {
		get = a.cache.Peek
	}
	if k, err := get(group); err == nil {
		a.gmks[group] = k
		if keys.HasPending(a.Home, group) {
			keys.ReconcilePending(a.Home, group, k)
		}
		return k, nil
	}
	if !prompt {
		return nil, fail(exitLocked, "%s is locked: run `onism unlock %s`", group, group)
	}
	pass, err := a.readSecret(fmt.Sprintf("Passphrase (%s): ", group))
	if err != nil {
		return nil, fail(exitLocked, "%s is locked: run `onism unlock %s` in a terminal", group, group)
	}
	defer vcrypto.Wipe(pass)
	k, err := keys.UnlockGroup(a.Home, group, pass)
	if errors.Is(err, keys.ErrWrongPassphrase) {
		return nil, fail(exitErr, "wrong passphrase")
	}
	if err != nil {
		return nil, err
	}
	if err := a.cache.Put(group, k); err != nil {
		a.warn("key cache unavailable; you will be asked for the passphrase each time")
	}
	a.gmks[group] = k
	if group == a.defaultGroup() {
		a.cacheCreds(k)
	}
	return k, nil
}

// workspaces loads the keys of every unlocked group. When promptDefault is
// set and the default group is locked, it asks for its passphrase.
func (a *App) workspaces(promptDefault bool) (wss []keys.Workspace, locked []string, err error) {
	if _, err := a.store(); err != nil {
		return nil, nil, err
	}
	groups := keys.Groups(a.Home)
	if len(groups) == 0 {
		return nil, nil, store.ErrNotInitialized
	}
	def := a.defaultGroup()
	for _, g := range groups {
		k, err := a.gmk(g, promptDefault && g == def && a.interactive())
		if err != nil {
			var ee *exitError
			if errors.As(err, &ee) && ee.code == exitLocked {
				locked = append(locked, g)
				continue
			}
			return nil, nil, err
		}
		a.applyRetirements(g, k)
		ws, err := keys.LoadWorkspaces(a.Home, g, k)
		if err != nil {
			return nil, nil, err
		}
		wss = append(wss, ws...)
	}
	if len(wss) == 0 && len(locked) > 0 {
		return nil, locked, fail(exitLocked, "vault is locked: run `onism unlock`")
	}
	return wss, locked, nil
}

// applyRetirements finishes a `onism rekey` done on another device: entries
// this device wrote to the old workspace that the re-keying device had not
// seen are copied into the new one, then the old key is deleted here.
func (a *App) applyRetirements(group string, gmk []byte) {
	pend, err := keys.PendingRetirements(a.Home, group, gmk)
	if err != nil || len(pend) == 0 {
		return
	}
	active, err := keys.LoadWorkspaces(a.Home, group, gmk)
	if err != nil {
		return
	}
	moved := false
	for _, rw := range pend {
		if rw.R.New == "" {
			// Deleted (Settings → Places → Delete): no replacement, so this
			// device's late entries go with it. Aliases and the default
			// that pointed there are dropped.
			next := ""
			if len(active) > 0 {
				next = active[0].Name
			}
			if err := a.retarget(rw.Old.Name, "", next); err != nil {
				a.warn("updating aliases after %s was deleted: %v", rw.Old.Name, err)
			}
			if err := keys.DropKey(a.Home, group, rw.Old.IDHex()); err != nil {
				a.warn("could not delete the key of %s: %v", rw.Old.Name, err)
			}
			continue
		}
		var neu *keys.Workspace
		for i := range active {
			if active[i].IDHex() == rw.R.New {
				neu = &active[i]
			}
		}
		if neu == nil {
			continue // the new workspace key has not synced yet
		}
		n, err := a.st.MoveLate(rw, *neu)
		if err == nil {
			// Attachments here under the old key (added on this device while
			// it was offline, or not yet carried over) follow too.
			_, err = blob.Rekey(a.Home, rw.Old, *neu)
		}
		if err != nil {
			a.warn("finishing the rekey of %s: %v", rw.Old.Name, err)
			continue
		}
		if neu.Name != rw.Old.Name { // renamed: follow it in aliases and the default
			if err := a.retarget(rw.Old.Name, neu.Name, neu.Name); err != nil {
				a.warn("updating aliases after %s was renamed: %v", rw.Old.Name, err)
			}
		}
		if err := keys.DropKey(a.Home, group, rw.Old.IDHex()); err != nil {
			a.warn("could not delete the old key of %s: %v", rw.Old.Name, err)
			continue
		}
		if n > 0 {
			moved = true
			a.warn("%s was re-keyed on another device; moved %d entries written here", rw.Old.Name, n)
		}
	}
	if moved {
		a.pushInBackground()
	}
}

// views loads and materializes every item in unlocked workspaces.
func (a *App) views(promptDefault bool) ([]*store.View, []keys.Workspace, []string, error) {
	wss, locked, err := a.workspaces(promptDefault)
	if err != nil {
		return nil, nil, locked, err
	}
	a.autoPull()
	ents, stats, err := a.st.Load(wss)
	if err != nil {
		return nil, nil, locked, err
	}
	for _, b := range stats.Bad {
		a.warn("skipped unreadable entry %s", b)
	}
	vs := store.Materialize(ents)
	if _, ok := a.gmks[a.defaultGroup()]; ok {
		a.writeAgenda(vs)
	}
	return vs, wss, locked, nil
}

func live(vs []*store.View) []*store.View {
	var out []*store.View
	for _, v := range vs {
		if !v.Deleted {
			out = append(out, v)
		}
	}
	return out
}

func findWS(wss []keys.Workspace, name string) *keys.Workspace {
	for i := range wss {
		if wss[i].Name == name {
			return &wss[i]
		}
	}
	return nil
}

// projectHome finds the workspace that has a project called name (any
// case). It returns "" when no workspace or more than one has it.
func (a *App) projectHome(name string) (ws, project string) {
	if name == "" || strings.Contains(name, "/") {
		return "", ""
	}
	vs, err := a.liveViews()
	if err != nil {
		return "", ""
	}
	for _, v := range vs {
		if v.Project == "" || !strings.EqualFold(v.Project, name) {
			continue
		}
		if ws != "" && ws != v.WS.Name {
			return "", ""
		}
		ws, project = v.WS.Name, v.Project
	}
	return ws, project
}

// isPlace reports whether name is a workspace, an alias or a project name.
func (a *App) isPlace(name string) bool {
	if name == "" {
		return false
	}
	ws, _ := a.Cfg.Resolve(name)
	wss, _, err := a.workspaces(false)
	if err == nil && findWS(wss, ws) != nil {
		return true
	}
	h, _ := a.projectHome(name)
	return h != ""
}

// projectHomes lists every "workspace/project" called name (for the error
// when a bare project name is ambiguous).
func (a *App) projectHomes(name string) []string {
	vs, err := a.liveViews()
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, v := range vs {
		if v.Project != "" && strings.EqualFold(v.Project, name) && !seen[where(v)] {
			seen[where(v)] = true
			out = append(out, where(v))
		}
	}
	sort.Strings(out)
	return out
}

func (a *App) projectOwner(name string) string { ws, _ := a.projectHome(name); return ws }

// target resolves "@alias" (without @) to an unlocked workspace and project.
func (a *App) target(raw string, wss []keys.Workspace, locked []string) (*keys.Workspace, string, error) {
	wsName, project := a.Cfg.Resolve(raw)
	w := findWS(wss, wsName)
	if w == nil && project == "" {
		// "@webshop" finds the project agency/webshop when only one
		// workspace has a project by that name.
		if ws, p := a.projectHome(wsName); ws != "" {
			w, project = findWS(wss, ws), p
		}
	}
	if w == nil && project == "" {
		if hs := a.projectHomes(wsName); len(hs) > 1 {
			return nil, "", fail(exitUsage, "@%s is a project in more than one workspace: use @%s", wsName, strings.Join(hs, " or @"))
		}
	}
	if w == nil {
		var names []string
		for _, x := range wss {
			names = append(names, x.Name)
		}
		msg := fmt.Sprintf("no workspace %q (have: %s)", wsName, strings.Join(names, ", "))
		if len(locked) > 0 {
			msg += fmt.Sprintf("; locked groups: %s (onism unlock %s)", strings.Join(locked, ", "), locked[0])
		}
		return nil, "", fail(exitUsage, "%s", msg)
	}
	return w, project, nil
}

// filterTarget keeps items in the workspace/project named by raw.
func (a *App) filterTarget(vs []*store.View, raw string) []*store.View {
	if raw == "" {
		return vs
	}
	wsName, project := a.Cfg.Resolve(raw)
	if project == "" && !strings.Contains(raw, "/") {
		known := false
		for _, v := range vs {
			if v.WS.Name == wsName {
				known = true
				break
			}
		}
		if !known {
			if ws, p := a.projectHome(wsName); ws != "" {
				wsName, project = ws, p
			}
		}
	}
	var out []*store.View
	for _, v := range vs {
		if v.WS.Name == wsName && (project == "" || strings.EqualFold(v.Project, project)) {
			out = append(out, v)
		}
	}
	return out
}

// resolve finds one item by id prefix or search query. With several matches
// it asks in a terminal and fails with exitAmbiguous otherwise, because
// copying the wrong password silently is worse than asking.
func (a *App) resolve(vs []*store.View, ref string) (*store.View, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, fail(exitUsage, "which item? give an id or search words")
	}
	if len(ref) >= 3 {
		var hits []*store.View
		for _, v := range vs {
			if strings.HasPrefix(v.ID, strings.ToLower(ref)) {
				hits = append(hits, v)
			}
		}
		if len(hits) == 1 {
			return hits[0], nil
		}
	}
	scored := search.Hits(ref, vs)
	if len(scored) == 0 {
		return nil, fail(exitAmbiguous, "nothing matches %q", ref)
	}
	if v := search.Best(scored); v != nil {
		return v, nil
	}
	hits := search.Rank(ref, vs)
	if len(hits) > 9 {
		hits = hits[:9]
	}
	if t, err := a.tty(); err == nil {
		for i, v := range hits {
			fmt.Fprintf(t, "  %d) %s\n", i+1, a.listLine(v))
		}
		t.Close()
		ans, err := a.readLine(fmt.Sprintf("Which one? [1-%d] ", len(hits)))
		if n, e := strconv.Atoi(ans); err == nil && e == nil && n >= 1 && n <= len(hits) {
			return hits[n-1], nil
		}
		return nil, fail(exitAmbiguous, "no item chosen")
	}
	var lines []string
	for _, v := range hits {
		lines = append(lines, "  "+a.listLine(v))
	}
	return nil, fail(exitAmbiguous, "%q matches several items:\n%s", ref, strings.Join(lines, "\n"))
}

// ---- flags -----------------------------------------------------------------

type flagSet struct {
	b    map[string]bool
	v    map[string]string
	rest []string
}

// parseFlags pulls --name and --name value flags out of args. Everything
// after "--" is left untouched in rest (capture bodies use it).
func parseFlags(args []string, bools, vals []string, short map[string]string) (*flagSet, error) {
	fs := &flagSet{b: map[string]bool{}, v: map[string]string{}}
	isBool := map[string]bool{}
	for _, n := range bools {
		isBool[n] = true
	}
	isVal := map[string]bool{}
	for _, n := range vals {
		isVal[n] = true
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			fs.rest = append(fs.rest, args[i:]...)
			break
		}
		name := ""
		if s, ok := short[arg]; ok {
			name = s
		} else if strings.HasPrefix(arg, "--") {
			name = arg[2:]
		} else {
			fs.rest = append(fs.rest, arg)
			continue
		}
		if n, val, ok := strings.Cut(name, "="); ok && isVal[n] {
			fs.v[n] = val
			continue
		}
		switch {
		case isBool[name]:
			fs.b[name] = true
		case isVal[name]:
			if i+1 >= len(args) {
				return nil, fail(exitUsage, "--%s needs a value", name)
			}
			fs.v[name] = args[i+1]
			i++
		default:
			return nil, fail(exitUsage, "unknown flag %s", arg)
		}
	}
	return fs, nil
}
