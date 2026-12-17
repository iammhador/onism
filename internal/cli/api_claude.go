package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"vault/internal/entry"
	"vault/internal/fsutil"
	"vault/internal/monitor"
	"vault/internal/sshx"
	"vault/internal/store"
)

// Claude Code from ONISM: the watcher (hooks on each computer, read by the
// monitor), answering from the phone, starting tasks, reviewing changes and
// usage.

var paneRe = regexp.MustCompile(`^%[0-9]{1,6}$`)
var tmuxNameRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// claudeSessionRe is a Claude Code session id (a UUID).
var claudeSessionRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F-]{4,55}$`)

// xClaudeSetup installs the hook on a computer and turns its watching on
// (monitoring too: the watcher's news travels with the stats).
func (a *App) xClaudeSetup(r *http.Request) (any, error) {
	var b struct {
		ID  string `json:"id"`
		Off bool   `json:"off"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	c, err := a.sshCreds(b.ID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	cl, release, err := a.connect(ctx, c)
	if err != nil {
		return nil, err
	}
	defer release()
	if b.Off {
		return a.claudeWatcherOff(ctx, cl, c)
	}
	// The hook script (from stdin, so nothing is interpreted on the way).
	hook := `mkdir -p "$HOME/.local/share/onism" && cat > "$HOME/` + sshx.ClaudeHookPath + `.tmp" && chmod 755 "$HOME/` + sshx.ClaudeHookPath + `.tmp" && mv -f "$HOME/` + sshx.ClaudeHookPath + `.tmp" "$HOME/` + sshx.ClaudeHookPath + `" && printf '%s' "$HOME"`
	out, code, err := sshx.Exec(ctx, cl, hook, []byte(sshx.ClaudeHookScript), 4096, 20*time.Second)
	if err != nil || code != 0 {
		return nil, badReq("couldn't install the hook: " + shorten(strings.TrimSpace(string(out)), 200))
	}
	home := strings.TrimSpace(string(out))
	if !strings.HasPrefix(home, "/") || strings.ContainsAny(home, "\n\"'") {
		return nil, badReq("couldn't find the home folder on that computer")
	}
	// Claude Code's settings: add the hooks, keep everything else.
	cur, _, err := sshx.Exec(ctx, cl, `cat "$HOME/.claude/settings.json" 2>/dev/null || true`, nil, 4<<20, 15*time.Second)
	if err != nil {
		return nil, err
	}
	merged, changed, err := sshx.MergeClaudeHooks(cur, home+"/"+sshx.ClaudeHookPath)
	if err != nil {
		return nil, badReq("~/.claude/settings.json on that computer isn't valid JSON, so ONISM won't touch it. Fix it, then try again.")
	}
	if changed {
		write := `mkdir -p "$HOME/.claude" && f="$HOME/.claude/settings.json" && { [ ! -f "$f" ] || cp -p "$f" "$f.onism-bak"; } && cat > "$f.onism-tmp" && mv -f "$f.onism-tmp" "$f" && echo ONISM-OK`
		out, _, err := sshx.Exec(ctx, cl, write, merged, 4096, 15*time.Second)
		if err != nil || !strings.Contains(string(out), "ONISM-OK") {
			return nil, badReq("couldn't save Claude Code's settings: " + shorten(strings.TrimSpace(string(out)), 200))
		}
	}
	// Claude in tmux there too, so ONISM can answer it.
	tmux := installClaudeTmux(ctx, cl)
	if err := a.setServerField(c.id, entry.Field{K: "claude", V: "on"}); err != nil {
		return nil, err
	}
	// The watcher's news comes with the stats: make sure monitoring is on.
	var mon map[string]any
	if f, ok := c.item.Field("monitor"); !ok || f.V != "on" {
		if res, err := a.enableMonitor(ctx, c); err == nil {
			mon = res
		} else {
			return map[string]any{"ok": true, "hooks_added": changed, "tmux": tmux, "monitor_error": err.Error()}, nil
		}
	}
	return map[string]any{"ok": true, "hooks_added": changed, "tmux": tmux, "monitor": mon}, nil
}

// installClaudeTmux puts the claude-in-tmux wrapper and the claude()
// function in ~/.bashrc on a computer: "installed", "already" or
// "skipped:<why>" (a missing tmux, another shell: the watcher still works,
// only answering needs tmux).
func installClaudeTmux(ctx context.Context, cl *ssh.Client) string {
	out, _, err := sshx.Exec(ctx, cl, sshx.ClaudeTmuxInstallCommand, []byte(sshx.ClaudeTmuxScript), 4096, 20*time.Second)
	o := string(out)
	if err != nil {
		return "skipped:" + err.Error()
	}
	if i := strings.Index(o, "ONISM-TMUX-SKIP:"); i >= 0 {
		return "skipped:" + strings.TrimSpace(o[i+len("ONISM-TMUX-SKIP:"):])
	}
	fresh := strings.Contains(o, "ONISM-TMUX-NEW")
	if !fresh && !strings.Contains(o, "ONISM-TMUX-SAME") {
		return "skipped:couldn't install it: " + shorten(strings.TrimSpace(o), 160)
	}
	cur, _, err := sshx.Exec(ctx, cl, `cat "$HOME/.bashrc" 2>/dev/null || true`, nil, 1<<20, 15*time.Second)
	if err != nil {
		return "skipped:" + err.Error()
	}
	rc, changed := sshx.MergeBashrc(cur)
	if changed {
		if err := writeHomeFile(ctx, cl, ".bashrc", rc); err != nil {
			return "skipped:couldn't change ~/.bashrc: " + err.Error()
		}
	}
	if !fresh && !changed {
		return "already"
	}
	return "installed"
}

// claudeWatcherOff undoes Set up watcher: ONISM's hooks out of Claude
// Code's settings, the claude() function out of ~/.bashrc, the wrapper and
// the hook script deleted. Monitoring stays as it is.
func (a *App) claudeWatcherOff(ctx context.Context, cl *ssh.Client, c sshCred) (any, error) {
	cur, _, err := sshx.Exec(ctx, cl, `cat "$HOME/.claude/settings.json" 2>/dev/null || true`, nil, 4<<20, 15*time.Second)
	if err != nil {
		return nil, err
	}
	settings, hooksGone, err := sshx.RemoveClaudeHooks(cur)
	if err != nil {
		return nil, badReq("~/.claude/settings.json on that computer isn't valid JSON, so ONISM won't touch it. Fix it, then try again.")
	}
	if hooksGone {
		if err := writeHomeFile(ctx, cl, ".claude/settings.json", settings); err != nil {
			return nil, badReq("couldn't save Claude Code's settings: " + err.Error())
		}
	}
	rc, _, err := sshx.Exec(ctx, cl, `cat "$HOME/.bashrc" 2>/dev/null || true`, nil, 1<<20, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if out, changed := sshx.RemoveBashrc(rc); changed {
		if err := writeHomeFile(ctx, cl, ".bashrc", out); err != nil {
			return nil, badReq("couldn't change ~/.bashrc: " + err.Error())
		}
	}
	if _, _, err := sshx.Exec(ctx, cl, sshx.ClaudeTmuxRemoveCommand, nil, 4096, 15*time.Second); err != nil {
		return nil, err
	}
	if err := a.setServerField(c.id, entry.Field{K: "claude", V: "off"}); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "hooks_removed": hooksGone}, nil
}

// writeHomeFile replaces a file under $HOME with data (from stdin), keeping
// the old one as <file>.onism-bak. It writes through the file, so a
// symlinked dotfile stays a symlink and keeps its permissions.
func writeHomeFile(ctx context.Context, cl *ssh.Client, rel string, data []byte) error {
	f := sshx.ShellQuote(rel)
	cmd := `f="$HOME/"` + f + `; mkdir -p "$(dirname "$f")" && t="$f.onism-tmp" && cat > "$t" && ` +
		`{ [ ! -f "$f" ] || cp -p "$f" "$f.onism-bak"; } && cat "$t" > "$f" && rm -f "$t" && echo ONISM-OK`
	out, _, err := sshx.Exec(ctx, cl, cmd, data, 4096, 15*time.Second)
	if err != nil {
		return err
	}
	if !strings.Contains(string(out), "ONISM-OK") {
		return fmt.Errorf("%s", shorten(strings.TrimSpace(string(out)), 200))
	}
	return nil
}

// xClaudeSend types into a Claude session: a reply (text + Enter), or a key
// (allow = Enter on the highlighted "Yes", deny = Esc, interrupt = Ctrl-C).
func (a *App) xClaudeSend(r *http.Request) (any, error) {
	var b struct {
		ID, Pane, Tmux, Text, Key string
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	target := ""
	switch {
	case paneRe.MatchString(b.Pane):
		target = b.Pane
	case tmuxNameRe.MatchString(b.Tmux):
		target = "=" + b.Tmux + ":" // the session's current pane
	default:
		return nil, badReq("this Claude session isn't in tmux, so ONISM can't type into it: open it in the terminal")
	}
	q := sshx.ShellQuote(target)
	var cmd string
	var stdin []byte
	switch b.Key {
	case "":
		if strings.TrimSpace(b.Text) == "" || len(b.Text) > 8000 {
			return nil, badReq("nothing to send")
		}
		cmd = `t=$(cat) && tmux send-keys -t ` + q + ` -l -- "$t" && sleep 0.2 && tmux send-keys -t ` + q + ` Enter`
		stdin = []byte(b.Text)
	case "allow":
		cmd = "tmux send-keys -t " + q + " Enter"
	case "deny":
		cmd = "tmux send-keys -t " + q + " Escape"
	case "interrupt":
		cmd = "tmux send-keys -t " + q + " C-c"
	default:
		return nil, badReq("unknown key")
	}
	out, _, err := a.serverRun2(r, b.ID, cmd, stdin, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if strings.Contains(out, "can't find") || strings.Contains(out, "no server running") {
		return nil, badReq("that Claude session isn't running any more")
	}
	what := map[string]string{"": "replied", "allow": "allowed", "deny": "denied", "interrupt": "interrupted"}[b.Key]
	a.claudeLog(b.ID, target, what, b.Text)
	return map[string]any{"ok": true}, nil
}

// xTermLeaveScroll takes a tmux session out of its scroll mode (copy mode),
// if it is in it: the page asks before sending what's typed after swiping
// back through the output, so the first keys aren't taken as scroll-mode
// commands. Anything else on screen (vim, Claude Code) is left alone.
func (a *App) xTermLeaveScroll(r *http.Request) (any, error) {
	var b struct{ ID, Tmux string }
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	if !tmuxNameRe.MatchString(b.Tmux) {
		return nil, badReq("bad tmux session name")
	}
	t := sshx.ShellQuote("=" + b.Tmux + ":")
	cmd := "tmux if-shell -F -t " + t + " '#{pane_in_mode}' " + sshx.ShellQuote("send-keys -t "+t+" -X cancel") + " 2>/dev/null; true"
	if _, _, err := a.serverRun2(r, b.ID, cmd, nil, 8*time.Second); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// serverRun2 is serverRun with stdin.
func (a *App) serverRun2(r *http.Request, id, cmd string, stdin []byte, timeout time.Duration) (string, sshCred, error) {
	out, _, c, err := a.serverRun3(r, id, cmd, stdin, timeout)
	return out, c, err
}

// serverRun3 is serverRun2 with the command's exit code.
func (a *App) serverRun3(r *http.Request, id, cmd string, stdin []byte, timeout time.Duration) (string, int, sshCred, error) {
	c, err := a.sshCreds(id)
	if err != nil {
		return "", -1, c, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout+20*time.Second)
	defer cancel()
	cl, release, err := a.connect(ctx, c)
	if err != nil {
		return "", -1, c, err
	}
	defer release()
	out, code, err := sshx.Exec(ctx, cl, cmd, stdin, 1<<20, timeout)
	return string(out), code, c, err
}

// claudeLog keeps what was answered from ONISM (Settings shows it).
func (a *App) claudeLog(server, target, what, text string) {
	p := filepath.Join(a.Home, "claude-actions.json")
	var log []map[string]any
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &log)
	}
	log = append(log, map[string]any{"time": a.now().Format(time.RFC3339), "server": server, "target": target, "action": what, "text": shorten(text, 300)})
	if len(log) > 200 {
		log = log[len(log)-200:]
	}
	b, _ := json.Marshal(log)
	_ = fsutil.WriteAtomic(p, b, 0o600)
}

// xClaudeStart starts Claude on a task in a folder, in tmux, in the background.
func (a *App) xClaudeStart(r *http.Request) (any, error) {
	var b struct {
		ID, Dir, Prompt string
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	if strings.TrimSpace(b.Prompt) == "" || len(b.Prompt) > 20000 {
		return nil, badReq("write what Claude should do")
	}
	name, err := a.startClaudeTmux(r, b.ID, b.Dir, "", b.Prompt)
	if err != nil {
		return nil, err
	}
	a.claudeLog(b.ID, name, "started", b.Prompt)
	return map[string]any{"ok": true, "tmux": name}, nil
}

// xClaudeContinue carries on a Claude session that runs outside tmux (so
// ONISM can only watch it) in a new tmux session: claude --resume <id> in
// its folder. From then on it can be answered from the phone.
func (a *App) xClaudeContinue(r *http.Request) (any, error) {
	var b struct {
		ID, Session, Dir string
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	if !claudeSessionRe.MatchString(b.Session) {
		return nil, badReq("that session can't be continued (it has no Claude session id)")
	}
	name, err := a.startClaudeTmux(r, b.ID, b.Dir, "--resume "+b.Session, "")
	if err != nil {
		return nil, err
	}
	a.claudeLog(b.ID, name, "continued", b.Session)
	return map[string]any{"ok": true, "tmux": name}, nil
}

// startClaudeTmux starts `claude <args>` (or claude with a prompt) in a new
// tmux session named claude-<folder>-<date>, with -2, -3 … if that name is
// taken, and returns the name. args must already be safe for the shell.
func (a *App) startClaudeTmux(r *http.Request, id, dir, args, prompt string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" || strings.ContainsAny(dir, "\x00\n\r") || len(dir) > 1024 {
		return "", badReq("pick a project folder")
	}
	base := sshx.TmuxName("claude", filepath.Base(strings.TrimRight(dir, "/"))+"-"+a.now().Format("0102-1504"))
	q, qd := sshx.ShellQuote(base), sshx.ShellQuote(dir)
	// What gets typed into the session's shell: the prompt is read from a
	// file there, never typed or interpreted.
	keys := `k="claude ` + args + `"; `
	var stdin []byte
	if prompt != "" {
		keys = `mkdir -p "$HOME/.local/state/onism/prompts" && cat > "$HOME/.local/state/onism/prompts/$n.txt" && ` +
			`k="claude \"\$(cat \$HOME/.local/state/onism/prompts/$n.txt)\"; rm -f \$HOME/.local/state/onism/prompts/$n.txt" && `
		stdin = []byte(prompt)
	}
	cmd := sshx.UTF8Env + `command -v tmux >/dev/null 2>&1 || { echo ONISM-NO-TMUX; exit 0; }; [ -d ` + qd + ` ] || { echo ONISM-NO-DIR; exit 0; }; ` +
		`n=` + q + `; i=2; while tmux has-session -t "=$n" 2>/dev/null; do n=` + q + `-$i; i=$((i+1)); done; ` + keys +
		`tmux new-session -d -s "$n" -c ` + qd + ` && tmux set-option -q -t "=$n:" mouse on && tmux set-option -q -t "=$n:" status off && ` +
		`tmux send-keys -t "=$n:" "$k" Enter && echo "ONISM-OK:$n"`
	out, _, err := a.serverRun2(r, id, cmd, stdin, 20*time.Second)
	if err != nil {
		return "", err
	}
	switch {
	case strings.Contains(out, "ONISM-NO-TMUX"):
		return "", badReq("tmux isn't installed on that computer (it keeps Claude running when you disconnect): install it first")
	case strings.Contains(out, "ONISM-NO-DIR"):
		return "", badReq("that folder doesn't exist on that computer")
	}
	i := strings.Index(out, "ONISM-OK:")
	if i < 0 {
		return "", badReq("couldn't start Claude: " + shorten(strings.TrimSpace(out), 200))
	}
	name := strings.TrimSpace(out[i+len("ONISM-OK:"):])
	if j := strings.IndexByte(name, '\n'); j >= 0 {
		name = name[:j]
	}
	if !tmuxNameRe.MatchString(name) {
		return "", badReq("couldn't start Claude: odd session name")
	}
	return name, nil
}

// xClaudeRepos lists git projects on a computer (for picking a folder).
func (a *App) xClaudeRepos(r *http.Request) (any, error) {
	var b struct{ ID string }
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	cmd := `find "$HOME" -maxdepth 4 -name .git -not -path '*/node_modules/*' -not -path '*/.cache/*' -not -path '*/go/pkg/*' 2>/dev/null | head -n 300 | while IFS= read -r g; do d=${g%/.git}; ` +
		`b=$(git -C "$d" rev-parse --abbrev-ref HEAD 2>/dev/null); n=$(git -C "$d" status --porcelain 2>/dev/null | wc -l); t=$(git -C "$d" log -1 --format=%ct 2>/dev/null); printf '%s\t%s\t%s\t%s\n' "$d" "$b" "$n" "${t:-0}"; done`
	out, _, err := a.serverRun2(r, b.ID, cmd, nil, 40*time.Second)
	if err != nil {
		return nil, err
	}
	type repo struct {
		Dir     string `json:"dir"`
		Branch  string `json:"branch"`
		Changed int    `json:"changed"`
		Last    int64  `json:"last"`
	}
	repos := []repo{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(l, "\t")
		if len(f) != 4 || !strings.HasPrefix(f[0], "/") {
			continue
		}
		var n int
		var t int64
		fmt.Sscan(strings.TrimSpace(f[2]), &n)
		fmt.Sscan(strings.TrimSpace(f[3]), &t)
		repos = append(repos, repo{Dir: f[0], Branch: f[1], Changed: n, Last: t})
	}
	sort.Slice(repos, func(i, j int) bool { return repos[i].Last > repos[j].Last })
	return map[string]any{"repos": repos}, nil
}

// xClaudeDiff: what changed in a project (git status and diff).
func (a *App) xClaudeDiff(r *http.Request) (any, error) {
	var b struct{ ID, Dir string }
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	if strings.TrimSpace(b.Dir) == "" || strings.ContainsAny(b.Dir, "\x00\n\r") {
		return nil, badReq("no folder")
	}
	qd := sshx.ShellQuote(b.Dir)
	cmd := `cd ` + qd + ` 2>/dev/null || { echo ONISM-NO-DIR; exit 0; }; git rev-parse --git-dir >/dev/null 2>&1 || { echo ONISM-NO-GIT; exit 0; }; ` +
		`git status --porcelain=v1 -b 2>&1; echo ONISM-SPLIT; git diff HEAD --stat 2>/dev/null | tail -n 60; echo ONISM-SPLIT; ` +
		`git diff HEAD --no-color 2>/dev/null | head -c 600000; ` +
		`git ls-files --others --exclude-standard 2>/dev/null | head -n 40 | while IFS= read -r f; do if [ -f "$f" ] && [ $(wc -c < "$f") -lt 60000 ]; then echo "diff --git a/$f b/$f"; echo "new file"; echo "--- /dev/null"; echo "+++ b/$f"; sed 's/^/+/' "$f" | head -n 400; fi; done`
	out, _, err := a.serverRun2(r, b.ID, cmd, nil, 40*time.Second)
	if err != nil {
		return nil, err
	}
	switch {
	case strings.Contains(out, "ONISM-NO-DIR"):
		return nil, badReq("that folder doesn't exist")
	case strings.Contains(out, "ONISM-NO-GIT"):
		return nil, badReq("that folder isn't a git project")
	}
	parts := strings.SplitN(out, "ONISM-SPLIT\n", 3)
	for len(parts) < 3 {
		parts = append(parts, "")
	}
	return map[string]any{"status": strings.TrimSpace(parts[0]), "stat": strings.TrimSpace(parts[1]), "diff": parts[2]}, nil
}

// xClaudeGit: commit (and push), push, or discard Claude's changes.
func (a *App) xClaudeGit(r *http.Request) (any, error) {
	var b struct{ ID, Dir, Action, Message string }
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	if strings.TrimSpace(b.Dir) == "" || strings.ContainsAny(b.Dir, "\x00\n\r") {
		return nil, badReq("no folder")
	}
	qd := sshx.ShellQuote(b.Dir)
	var cmd string
	var stdin []byte
	switch b.Action {
	case "commit", "commit_push":
		if strings.TrimSpace(b.Message) == "" {
			return nil, badReq("write a commit message")
		}
		cmd = `cd ` + qd + ` && git add -A && git commit -q -F - 2>&1 && git log -1 --format='%h %s'`
		if b.Action == "commit_push" {
			cmd += ` && git push 2>&1`
		}
		stdin = []byte(b.Message)
	case "push":
		cmd = `cd ` + qd + ` && git push 2>&1`
	case "discard": // tracked changes only; new files stay
		cmd = `cd ` + qd + ` && git restore --staged --worktree -- . 2>&1 && echo ONISM-OK`
	default:
		return nil, badReq("unknown action")
	}
	out, code, c, err := a.serverRun3(r, b.ID, cmd, stdin, 90*time.Second)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		msg := strings.TrimSpace(out)
		if strings.Contains(msg, "Please tell me who you are") {
			msg = "git doesn't know your name on that computer: run git config --global user.name and user.email there"
		}
		return nil, badReq("git: " + shorten(msg, 300))
	}
	a.claudeLog(c.id, b.Dir, "git "+b.Action, b.Message)
	return map[string]any{"ok": true, "output": strings.TrimSpace(out)}, nil
}

// xClaudeUsage: Claude Code's token use on a computer, last 8 days.
func (a *App) xClaudeUsage(r *http.Request) (any, error) {
	var b struct{ ID string }
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	c, err := a.sshCreds(b.ID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	cl, release, err := a.connect(ctx, c)
	if err != nil {
		return nil, err
	}
	defer release()
	out, _, err := sshx.Exec(ctx, cl, sshx.ClaudeUsageCommand, nil, 40<<20, 60*time.Second)
	if err != nil {
		return nil, err
	}
	return sshx.ParseClaudeUsage(string(out), time.Local, a.now()), nil
}

// claudeSessions: every Claude session the monitor has seen, newest first.
func claudeSessions(cfg monitor.Config, st monitor.State) []map[string]any {
	out := []map[string]any{}
	for _, t := range cfg.Targets {
		s := st.Servers[t.ID]
		if s == nil || s.Stats == nil {
			continue
		}
		alive := map[string]bool{}
		for _, n := range s.Stats.Tmux {
			alive[n] = true
		}
		for _, c := range s.Stats.Claude {
			if c.Event == "end" && time.Since(time.Unix(c.Time, 0)) > 6*time.Hour {
				continue
			}
			inTmux := c.Tmux != "" || c.Pane != ""
			out = append(out, map[string]any{"server": t.ID, "server_title": t.Title, "session": c.Session, "state": c.State(), "time": c.Time,
				"tmux": c.Tmux, "pane": c.Pane, "cwd": c.Cwd, "message": c.Message, "last": c.Last, "alive": c.Tmux != "" && alive[c.Tmux],
				// Outside tmux ONISM can only watch; it can carry on in tmux with --resume.
				"in_tmux": inTmux, "resumable": !inTmux && c.Cwd != "" && claudeSessionRe.MatchString(c.Session)})
		}
		for _, n := range s.Stats.Tmux { // claude-* tmux sessions without hook news yet
			if !strings.HasPrefix(n, "claude-") {
				continue
			}
			seen := false
			for _, c := range s.Stats.Claude {
				if c.Tmux == n {
					seen = true
				}
			}
			if !seen {
				out = append(out, map[string]any{"server": t.ID, "server_title": t.Title, "session": n, "state": "running", "tmux": n, "alive": true, "in_tmux": true})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ti, _ := out[i]["time"].(int64)
		tj, _ := out[j]["time"].(int64)
		return ti > tj
	})
	return out
}

// saveClaudeDigest writes the day's Claude work as a note (once a day, in
// the evening, when the vault is unlocked).
func (a *App) saveClaudeDigest(st *monitor.State) bool {
	now := a.now()
	day := now.Format("2006-01-02")
	if now.Hour() < 21 || st.Digest == day {
		return false
	}
	var today []monitor.ClaudeEvent
	for _, e := range st.Claude {
		if time.Unix(e.Time, 0).In(now.Location()).Format("2006-01-02") == day {
			today = append(today, e)
		}
	}
	if len(today) == 0 {
		st.Digest = day
		return false
	}
	def := a.defaultGroup()
	gmk, err := a.cache.Peek(def)
	if err != nil {
		return false
	}
	a.gmks[def] = gmk
	var b strings.Builder
	type key struct{ server, dir string }
	groups := map[key][]monitor.ClaudeEvent{}
	var order []key
	for _, e := range today {
		k := key{e.Title, e.Cwd}
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], e)
	}
	for _, k := range order {
		es := groups[k]
		fmt.Fprintf(&b, "## %s · %s\n%d task(s) finished, last at %s\n\n", filepath.Base(k.dir), k.server, len(es), time.Unix(es[len(es)-1].Time, 0).Format("3:04 PM"))
		for _, e := range es[max(0, len(es)-3):] {
			if l := strings.TrimSpace(e.Last); l != "" {
				fmt.Fprintf(&b, "- %s\n", shorten(l, 280))
			}
		}
		b.WriteString("\n")
	}
	w, it, err := a.prepareForm(addForm{Type: "note", Title: "Claude digest · " + now.Format("2 Jan"), Body: b.String(), Tags: []string{"claude"}}, false)
	if err != nil {
		return false
	}
	if err := a.put(*w, store.NewItemID(), it, nil, nil); err != nil {
		return false
	}
	st.Digest = day
	return true
}
