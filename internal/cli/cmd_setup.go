package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"vault/internal/config"
	"vault/internal/desktop"
	"vault/internal/keys"
	"vault/internal/remote"
	"vault/internal/store"
	"vault/internal/vcrypto"
)

// Version is the release number people see (the VERSION file), and Build
// the git commit it was made from. Both are set at build time with
// -ldflags "-X vault/internal/cli.Version=… -X vault/internal/cli.Build=…"
// and shown in Settings.
var (
	Version = "dev"
	Build   = "dev"
)

const usage = `onism — notes, credentials and reminders, encrypted on this device.

Start here
  onism serve --open                  the app, in your browser: most of this has buttons there
  onism init                          or set up from the terminal (--join: you already use ONISM elsewhere)
  onism guide                         the full guide with examples (also the app's ? button)

Capture (one line)
  onism add [@where] [type] [!when] [#tag] title [k=v] [-- body]
  onism note [@where] text            note; no text opens $EDITOR
  onism remind [@where] when text     reminder; no "!" needed (tomorrow 10:00, mon, +2h)
  onism meeting [@where] when title   meeting with notes template (with=Rahim url=https://meet…)
  onism log  [@where] text            add a line to today's work log
  onism append <ref> text             add a line to an existing item
  onism add --form < item.json        add from JSON (type, where, title, body, when, tags, fields)

    @where   workspace, workspace/project, or a project name   (@personal, @agency/webshop, @webshop)
    type     note meeting login server env reminder link   (default: note)
    !when    !today !tomorrow 10:00 !mon !25/12 !2026-12-25 !+2h !20:00
             (in bash, quote '!when' or use onism remind; launcher needs no quotes)
    #tag     or +tag in a shell (bash reads " #tag" as a comment)
    secrets  never typed inline: vault prompts (Enter = generate) or --gen

Find and read
  onism find [@where] words           fuzzy search
  onism places                        workspaces and projects (@webshop finds agency/webshop)
  onism tags                          tags, most used first
  onism ls [@where] [type] [--all]    list, grouped by type
  onism show <ref> [--reveal]         read one item (secrets masked)
  onism get <ref> [field] [--print]   copy a field; clipboard clears itself
  onism fill <ref> [--enter]          type user, Tab, password into the focused page (Wayland)
  onism ssh <server>                  connect with ssh (a saved password is copied first)
  onism otp <ref> [--print]           copy a login's current 2FA code
  onism breach                        which saved passwords are in known data breaches
  onism monitor [--once]              servers and websites: up/down, CPU, memory, disk, SSL (--once checks now)
  onism share <ref>                   the item as plain text, without secrets (for LocalSend, chat)
  onism due [--within 24h]            reminders and meetings coming up, overdue reminders
  onism day [when]                    one day: meetings, reminders, work log, notes added
  onism week [when]                   seven days from when (default today)
  onism meetings [--past]             upcoming meetings (or recent ones)

Change
  onism edit <ref>                    edit in $EDITOR (on tmpfs, no swap)
  onism done <ref>                    mark a reminder done
  onism pin <ref> | unpin <ref>       keep an item at the top of TODAY and lists
  onism archive <ref>|@project        hide it (or a whole project); unarchive brings it back
  onism rm <ref>                      delete
  onism resolve <ref>                 pick a version after a sync conflict

Sync, reminders, phone
  onism remote set                    connect this device to your R2 bucket
  onism init --join                   set up another device from the bucket
  onism sync                          push + pull now (also automatic)
  onism today | agenda                what's due (works while locked)
  onism notify                        send due notifications (run by a timer)
  onism serve [--open] [--detach]     the web app on 127.0.0.1 (--detach: keep it running)

Lock and passphrase
  onism unlock                        unlock (auto-locks after 15 min idle)
  onism lock                          lock now
  onism status                        what is unlocked, last sync
  onism passwd                        change your passphrase

Backup
  onism export [file|dir]             encrypted backup (.tar.gz) for a USB stick
  onism import <backup.tar.gz>        restore, or merge a backup into this vault

Advanced (nobody needs these to start)
  onism ws [add <name>]               workspaces, the big folders items are in
  onism ws add <name> --group high    one with its own passphrase, e.g. for production logins;
                                      then: onism unlock high, onism lock high, onism passwd high
  onism rekey <workspace>             new key for a workspace; old secret versions become unreadable
  [alias] in ~/.config/vault/config.toml   short names for places: ms = "work/mysite"
  On Omarchy, shortcuts come as an extra (make install): SUPER+ALT+A opens the app,
  SUPER+ALT+N adds step by step, SUPER+ALT+V searches.

<ref> is an id prefix (abc123) or search words. Output flags: --json, --menu.
`

// writeCommands change the vault; a background push follows them.
var writeCommands = map[string]bool{"add": true, "a": true, "note": true, "n": true, "remind": true, "meeting": true, "meet": true, "log": true,
	"append": true, "edit": true, "e": true, "rm": true, "delete": true, "done": true, "resolve": true, "pin": true, "unpin": true, "archive": true, "unarchive": true, "ws": true, "passwd": true, "import": true}

func (a *App) dispatch(args []string) error {
	err := a.dispatch1(args)
	if err == nil && len(args) > 0 && writeCommands[args[0]] {
		a.refreshAgendaQuiet() // so that a new reminder notifies without the app being opened
		a.pushInBackground()
	}
	if err == nil && len(args) > 0 && (writeCommands[args[0]] || args[0] == "unlock" || args[0] == "lock" || args[0] == "sync") {
		refreshBar()
	}
	return err
}

// refreshBar asks the Omarchy bar widget to re-read status right away.
func refreshBar() {
	if os.Getenv("WAYLAND_DISPLAY") == "" {
		return
	}
	if p, err := exec.LookPath("omarchy-shell"); err == nil {
		cmd := exec.Command(p, "-q", "vault-pulse", "refresh")
		cmd.SysProcAttr = desktop.OwnSession()
		if cmd.Start() == nil {
			_ = cmd.Process.Release()
		}
	}
}

func (a *App) dispatch1(args []string) error {
	if len(args) == 0 {
		fmt.Fprint(a.out, usage)
		return nil
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(a.out, usage)
		return nil
	case "version", "--version":
		fmt.Fprintln(a.out, "onism "+Version)
		return nil
	case "init":
		return a.cmdInit(rest)
	case "unlock":
		return a.cmdUnlock(rest)
	case "lock":
		return a.cmdLock(rest)
	case "status":
		return a.cmdStatus(rest)
	case "passwd":
		return a.cmdPasswd(rest)
	case "ws", "workspace", "workspaces":
		return a.cmdWS(rest)
	case "add", "a":
		return a.cmdAdd(rest, "")
	case "note", "n":
		return a.cmdAdd(rest, "note")
	case "remind":
		return a.cmdAdd(rest, "reminder")
	case "meeting", "meet":
		return a.cmdAdd(rest, "meeting")
	case "day":
		return a.cmdDay(rest)
	case "week":
		return a.cmdWeek(rest)
	case "meetings":
		return a.cmdMeetings(rest)
	case "guide", "help-guide":
		return a.cmdGuide(rest)
	case "places", "where":
		return a.cmdPlaces(rest)
	case "tags":
		return a.cmdTags(rest)
	case "pin", "unpin", "archive", "unarchive":
		return a.cmdFlag(cmd, rest)
	case "ssh", "connect":
		return a.cmdSSH(rest)
	case "fill":
		return a.cmdFill(rest)
	case "otp", "2fa":
		return a.cmdOTP(rest)
	case "breach", "leaks":
		return a.cmdBreach(rest)
	case "monitor":
		return a.cmdMonitor(rest)
	case "share":
		return a.cmdShare(rest)
	case "log":
		return a.cmdLog(rest)
	case "append":
		return a.cmdAppend(rest)
	case "edit", "e":
		return a.cmdEdit(rest)
	case "rm", "delete":
		return a.cmdRm(rest)
	case "done":
		return a.cmdDone(rest)
	case "resolve":
		return a.cmdResolve(rest)
	case "ls", "list":
		return a.cmdLs(rest)
	case "find", "f", "search":
		return a.cmdFind(rest)
	case "show", "s":
		return a.cmdShow(rest)
	case "get", "g", "copy":
		return a.cmdGet(rest)
	case "due":
		return a.cmdDue(rest)
	case "actions":
		return a.cmdActions(rest)
	case "sync":
		return a.cmdSync(rest)
	case "remote":
		return a.cmdRemote(rest)
	case "agenda":
		return a.cmdAgenda(rest)
	case "today":
		return a.cmdToday(rest)
	case "summary":
		return a.cmdSummary(rest)
	case "notify":
		return a.cmdNotify(rest)
	case "serve":
		return a.cmdServe(rest)
	case "rekey":
		return a.cmdRekey(rest)
	case "export", "backup":
		return a.cmdExport(rest)
	case "import", "restore":
		return a.cmdImport(rest)
	}
	return fail(exitUsage, "unknown command %q (onism help)", cmd)
}

func (a *App) cmdInit(args []string) error {
	fs, err := parseFlags(args, []string{"join"}, []string{"ws", "endpoint", "bucket", "access-key"}, nil)
	if err != nil {
		return err
	}
	_, existed := store.Open(a.Home)
	st, err := store.Init(a.Home)
	if err != nil {
		return err
	}
	a.st = st
	if fs.b["join"] {
		return a.joinVault(fs)
	}
	if len(keys.Groups(a.Home)) > 0 {
		if existed != nil {
			fmt.Fprintf(a.out, "this device (%s) joined the existing vault at %s\n", st.DeviceHex(), a.Home)
		} else {
			fmt.Fprintf(a.out, "vault already initialized at %s (device %s)\n", a.Home, st.DeviceHex())
		}
		return nil
	}
	fmt.Fprintf(a.out, "Creating a vault at %s (device %s).\n", a.Home, st.DeviceHex())
	fmt.Fprintln(a.out, "Your passphrase is the only key to it. Nobody can recover it for you, so keep a copy on paper.")
	pass, err := a.newPassphrase("daily")
	if err != nil {
		return err
	}
	defer vcrypto.Wipe(pass)
	names := defaultWorkspaces
	if v, ok := fs.v["ws"]; ok {
		names = v
	}
	made, err := a.createVault(pass, names)
	if err != nil {
		return err
	}
	cfgPath, created, err := config.WriteDefault()
	if err != nil {
		a.warn("could not write %s: %v", cfgPath, err)
	}
	fmt.Fprintf(a.out, "\nReady. Your items go into: %s\n", strings.Join(made, ", "))
	if created {
		fmt.Fprintf(a.out, "Settings for this device: %s\n", cfgPath)
	}
	fmt.Fprintln(a.out, `
Next:
  onism serve --open                      # the app, in your browser
  onism note "my first note"              # or from the terminal
  onism remote set                        # later: sync with your phone and other computers`)
	return nil
}

const defaultWorkspaces = "personal,work"

// createVault makes the "daily" group and its workspaces in an initialized
// store, and unlocks it.
func (a *App) createVault(pass []byte, names string) ([]string, error) {
	gmk, err := keys.CreateGroup(a.Home, "daily", pass)
	if err != nil {
		return nil, err
	}
	var made []string
	for _, n := range strings.Split(names, ",") {
		if n = strings.TrimSpace(n); n == "" {
			continue
		}
		if _, err := keys.CreateWorkspace(a.Home, "daily", gmk, n); err != nil {
			return made, err
		}
		made = append(made, n)
	}
	if err := a.cache.Put("daily", gmk); err != nil {
		a.warn("key cache unavailable; you will be asked for the passphrase each time")
	}
	a.gmks["daily"] = gmk
	return made, nil
}

func (a *App) cmdUnlock(args []string) error {
	fs, err := parseFlags(args, []string{"quiet"}, nil, map[string]string{"-q": "quiet"})
	if err != nil {
		return err
	}
	if _, err := a.store(); err != nil {
		return err
	}
	group := a.defaultGroup()
	if len(fs.rest) > 0 {
		group = fs.rest[0]
	}
	if !keys.GroupExists(a.Home, group) {
		return fail(exitUsage, "no group %q (have: %s)", group, strings.Join(keys.Groups(a.Home), ", "))
	}
	if a.cache.Unlocked(group) {
		_, _ = a.cache.Get(group) // extends the timeout
		if !fs.b["quiet"] {
			fmt.Fprintf(a.out, "%s is already unlocked (timer reset to %d min)\n", group, a.Cfg.LockMinutes)
		}
		return nil
	}
	if _, err := a.gmk(group, true); err != nil {
		return err
	}
	if !fs.b["quiet"] {
		fmt.Fprintf(a.out, "%s unlocked for %d min of inactivity\n", group, a.Cfg.LockMinutes)
	}
	return nil
}

func (a *App) cmdLock(args []string) error {
	groups := keys.Groups(a.Home)
	if len(args) > 0 && args[0] != "--all" {
		groups = args[:1]
	}
	for _, g := range groups {
		a.cache.Clear(g)
	}
	fmt.Fprintf(a.out, "locked: %s\n", strings.Join(groups, ", "))
	return nil
}

func (a *App) cmdStatus(args []string) error {
	fs, err := parseFlags(args, []string{"check", "json"}, nil, nil)
	if err != nil {
		return err
	}
	st, err := a.store()
	if err != nil {
		return err
	}
	groups := keys.Groups(a.Home)
	if fs.b["check"] {
		g := a.defaultGroup()
		if len(fs.rest) > 0 {
			g = fs.rest[0]
		}
		if a.cache.Unlocked(g) {
			return nil
		}
		return &exitError{exitLocked, fmt.Errorf("%s is locked", g)}
	}
	type gs struct {
		Name       string   `json:"name"`
		Unlocked   bool     `json:"unlocked"`
		Workspaces []string `json:"workspaces,omitempty"`
		// NewPassphrase: the passphrase was changed on another device; the
		// next unlock here takes the new one.
		NewPassphrase bool `json:"new_passphrase,omitempty"`
	}
	var out []gs
	for _, g := range groups {
		s := gs{Name: g, Unlocked: a.cache.Unlocked(g), NewPassphrase: keys.HasPending(a.Home, g)}
		if s.Unlocked {
			// Peek: status is polled by the bar and must not extend the lock.
			if k, err := a.cache.Peek(g); err == nil {
				wss, _ := keys.LoadWorkspaces(a.Home, g, k)
				for _, w := range wss {
					s.Workspaces = append(s.Workspaces, w.Name)
				}
			}
		}
		out = append(out, s)
	}
	rs := remote.LoadState(a.Home)
	syncInfo := map[string]any{"configured": a.remoteConfigured(), "last_sync": "", "error": rs.LastErr}
	if !rs.LastSync.IsZero() {
		syncInfo["last_sync"] = rs.LastSync.Format(time.RFC3339)
	}
	n := 0
	_ = filepath.WalkDir(filepath.Join(a.Home, "log"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".ve") {
			n++
		}
		return nil
	})
	if fs.b["json"] {
		return a.writeJSON(map[string]any{"home": a.Home, "device": st.DeviceHex(), "entries": n, "groups": out, "config": a.Cfg.Path, "default": a.Cfg.Default, "sync": syncInfo})
	}
	fmt.Fprintf(a.out, "home    %s\ndevice  %s\nentries %d\nconfig  %s\n\n", a.Home, st.DeviceHex(), n, a.Cfg.Path)
	for _, g := range out {
		state := a.sty.red("locked")
		if g.Unlocked {
			state = "unlocked"
		}
		fmt.Fprintf(a.out, "%-8s %s  %s\n", g.Name, state, a.sty.dim(strings.Join(g.Workspaces, ", ")))
		if g.NewPassphrase {
			fmt.Fprintf(a.out, "         %s\n", a.sty.dim("passphrase changed on another device: unlock with the new one"))
		}
	}
	if a.remoteConfigured() {
		line := "sync     last " + fmtTime(rs.LastSync)
		if rs.LastErr != "" {
			line += "  " + a.sty.red(rs.LastErr)
		}
		fmt.Fprintln(a.out, "\n"+line)
	} else {
		fmt.Fprintln(a.out, "\n"+a.sty.dim("sync     not set up (onism remote set)"))
	}
	return nil
}

func (a *App) cmdPasswd(args []string) error {
	if _, err := a.store(); err != nil {
		return err
	}
	group := a.defaultGroup()
	if len(args) > 0 {
		group = args[0]
	}
	// Always ask for the current passphrase, even if unlocked.
	cur, err := a.readSecret(fmt.Sprintf("Current passphrase (%s): ", group))
	if err != nil {
		return fail(exitNeedsTerminal, "needs a terminal")
	}
	gmk, err := keys.UnlockGroup(a.Home, group, cur)
	vcrypto.Wipe(cur)
	if err != nil {
		return err
	}
	pass, err := a.newPassphrase(group)
	if err != nil {
		return err
	}
	defer vcrypto.Wipe(pass)
	if err := keys.ChangePassphrase(a.Home, group, gmk, pass); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "passphrase for %s changed\n", group)
	return nil
}

func (a *App) cmdWS(args []string) error {
	if len(args) > 0 && args[0] == "add" {
		fs, err := parseFlags(args[1:], nil, []string{"group"}, nil)
		if err != nil {
			return err
		}
		if len(fs.rest) != 1 {
			return fail(exitUsage, "usage: onism ws add <name> [--group daily|high]")
		}
		name := fs.rest[0]
		group := fs.v["group"]
		if group == "" {
			group = a.defaultGroup()
		}
		wss, locked, err := a.workspaces(true)
		if err != nil {
			return err
		}
		if findWS(wss, name) != nil {
			return fail(exitUsage, "workspace %q already exists", name)
		}
		var gmk []byte
		if keys.GroupExists(a.Home, group) {
			if gmk, err = a.gmk(group, true); err != nil {
				return err
			}
		} else {
			if !keys.ValidName(group) {
				return fail(exitUsage, "invalid group name %q", group)
			}
			fmt.Fprintf(a.out, "Group %q is new and gets its own passphrase.\nUse a different one from \"daily\" and keep an offline copy.\n", group)
			pass, err := a.newPassphrase(group)
			if err != nil {
				return err
			}
			gmk, err = keys.CreateGroup(a.Home, group, pass)
			vcrypto.Wipe(pass)
			if err != nil {
				return err
			}
			_ = a.cache.Put(group, gmk)
		}
		if len(locked) > 0 {
			a.warn("could not check names in locked groups (%s)", strings.Join(locked, ", "))
		}
		if _, err := keys.CreateWorkspace(a.Home, group, gmk, name); err != nil {
			return err
		}
		fmt.Fprintf(a.out, "workspace %s added to %s\n", name, group)
		return nil
	}
	if len(args) > 0 && args[0] != "ls" {
		return fail(exitUsage, "usage: onism ws [ls | add <name> [--group g]]")
	}
	wss, locked, err := a.workspaces(true)
	if err != nil {
		return err
	}
	for _, w := range wss {
		fmt.Fprintf(a.out, "%-16s %s\n", w.Name, a.sty.dim(w.Group))
	}
	for _, g := range locked {
		fmt.Fprintf(a.out, "%-16s %s\n", a.sty.dim("("+g+" locked)"), a.sty.dim(g))
	}
	if len(a.Cfg.Alias) > 0 {
		fmt.Fprintln(a.out)
		for k, v := range a.Cfg.Alias {
			fmt.Fprintf(a.out, "@%-15s %s\n", k, a.sty.dim(v))
		}
	}
	return nil
}
