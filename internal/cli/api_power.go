package cli

import (
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"vault/internal/sshx"
)

// Shut down your own computers from ONISM. Only server items marked
// "personal computer" (Settings → Your computers) get it; servers never.

// powerCreds is sshCreds for a personal computer only.
func (a *App) powerCreds(id string) (sshCred, error) {
	c, err := a.sshCreds(id)
	if err != nil {
		return c, err
	}
	if f, ok := c.item.Field("personal"); !ok || f.V != "on" {
		return c, badReq("only computers marked as your personal computer can be shut down from ONISM (Settings → Your computers)")
	}
	return c, nil
}

// xPowerCheck: what's still going on there (Claude working, unsaved git
// work, other people logged in), before asking to shut it down.
func (a *App) xPowerCheck(r *http.Request) (any, error) {
	var b struct{ ID string }
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	if _, err := a.powerCreds(b.ID); err != nil {
		return nil, err
	}
	out, c, err := a.serverRun2(r, b.ID, sshx.PowerCheckCommand, nil, 45*time.Second)
	if err != nil {
		return nil, err
	}
	p := sshx.ParsePowerCheck(out)
	if p.OS != "" && p.OS != "Linux" {
		return nil, badReq("shutting down from ONISM works on Linux computers only (this one runs " + p.OS + ")")
	}
	var claude []map[string]any
	for _, s := range p.BusyClaude(a.now()) {
		claude = append(claude, map[string]any{"state": s.State(), "project": filepath.Base(s.Cwd), "cwd": s.Cwd, "message": s.Message, "tmux": s.Tmux})
	}
	sort.SliceStable(p.Repos, func(i, j int) bool { return p.Repos[i].LastCommit > p.Repos[j].LastCommit })
	if len(p.Repos) > 12 {
		p.Repos = p.Repos[:12]
	}
	if claude == nil {
		claude = []map[string]any{}
	}
	if p.Tmux == nil {
		p.Tmux = []string{}
	}
	if p.Users == nil {
		p.Users = []string{}
	}
	if p.Repos == nil {
		p.Repos = []sshx.PowerRepo{}
	}
	return map[string]any{
		"claude": claude, "tmux": p.Tmux, "users": p.Users, "repos": p.Repos,
		"scheduled": p.Scheduled, "sched_kind": p.SchedKind,
		"self": isSelf(c.target.Host), // the computer this page runs on
	}, nil
}

// xPowerOff shuts the computer down in one minute (shutdown +1), so there
// is time to cancel. needs_setup: this login isn't allowed to yet.
func (a *App) xPowerOff(r *http.Request) (any, error) {
	return a.powerRun(r, sshx.PowerOffCommand, true)
}

// xPowerCancel cancels a pending shutdown.
func (a *App) xPowerCancel(r *http.Request) (any, error) {
	return a.powerRun(r, sshx.PowerCancelCommand, false)
}

func (a *App) powerRun(r *http.Request, cmd string, off bool) (any, error) {
	var b struct{ ID string }
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	if _, err := a.powerCreds(b.ID); err != nil {
		return nil, err
	}
	out, _, err := a.serverRun2(r, b.ID, cmd, nil, 20*time.Second)
	if err != nil {
		return nil, err
	}
	switch {
	case strings.Contains(out, "ONISM-NOT-LINUX"):
		return nil, badReq("shutting down from ONISM works on Linux computers only")
	case strings.Contains(out, "ONISM-OK"):
		res := map[string]any{"ok": true}
		if off {
			res["at"] = a.now().Add(time.Minute).Unix()
		}
		return res, nil
	case sshx.PowerNeedsPermission(out):
		return map[string]any{"ok": false, "needs_setup": true,
			"message": "This computer asks for an admin password when shutdown comes over SSH. Allow it once, then it works from here."}, nil
	}
	return nil, badReq("the computer said: " + shorten(strings.TrimSpace(out), 200))
}

// xPowerSetup leaves a polkit rule in ~/.local/share/onism that lets this
// login shut the computer down, and returns the sudo command that installs
// it (the page types it into a terminal there; the person presses Enter
// and gives the password once).
func (a *App) xPowerSetup(r *http.Request) (any, error) {
	var b struct{ ID string }
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	c, err := a.powerCreds(b.ID)
	if err != nil {
		return nil, err
	}
	out, _, err := a.serverRun2(r, b.ID, "id -un", nil, 10*time.Second)
	if err != nil {
		return nil, err
	}
	user := strings.TrimSpace(out)
	rule, ok := sshx.PowerRule(user)
	if !ok {
		return nil, badReq("that login's name can't be used in a rule: " + shorten(user, 40))
	}
	ctx := r.Context()
	cl, release, err := a.connect(ctx, c)
	if err != nil {
		return nil, err
	}
	defer release()
	if err := writeHomeFile(ctx, cl, sshx.PowerRuleFile, []byte(rule)); err != nil {
		return nil, badReq("couldn't write the rule: " + err.Error())
	}
	return map[string]any{"ok": true, "user": user,
		"command": "sudo install -D -m 644 ~/" + sshx.PowerRuleFile + " " + sshx.PowerRuleDest}, nil
}
