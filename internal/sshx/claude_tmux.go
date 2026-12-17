package sshx

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// Claude Code in tmux on every computer the watcher is set up on: ONISM can
// only answer a Claude (Reply, Allow, Deny) that runs in tmux, so "Set up
// watcher" also installs a small wrapper and a claude() function in ~/.bashrc
// that sends every `claude` typed in a terminal through it.

// ClaudeTmuxScript is the wrapper (bash 4.4+).
//
//go:embed claude-in-tmux.sh
var ClaudeTmuxScript string

// ClaudeTmuxPath is where the wrapper goes (relative to $HOME).
const ClaudeTmuxPath = ".local/bin/claude-in-tmux"

const (
	bashrcBegin = "# >>> onism claude-in-tmux >>>"
	bashrcEnd   = "# <<< onism claude-in-tmux <<<"
)

// BashrcBlock is what goes into ~/.bashrc. It calls the wrapper by its full
// path (~/.local/bin may not be on PATH) and falls back to plain claude.
const BashrcBlock = bashrcBegin + `
# Claude Code runs inside tmux, so ONISM can answer it from the phone and it
# keeps running when the window closes. Added by ONISM (Set up watcher);
# "Turn off watcher" removes it. One run without tmux: CLAUDE_NO_TMUX=1 claude
claude() { if [ -x "$HOME/` + ClaudeTmuxPath + `" ]; then "$HOME/` + ClaudeTmuxPath + `" "$@"; else command claude "$@"; fi; }
` + bashrcEnd + "\n"

// legacyBashrc are lines of an earlier hand-made version of the block, so
// setting up replaces them instead of adding a second claude().
var legacyBashrc = []string{
	"# Claude Code always runs inside tmux, so ONISM's Claude watcher can answer it",
	"# from the phone (Reply, Allow, Deny) and it keeps running if the window closes.",
	"# One run without tmux: CLAUDE_NO_TMUX=1 claude     Details: ~/.local/bin/claude-in-tmux",
	`claude() { if command -v claude-in-tmux >/dev/null 2>&1; then claude-in-tmux "$@"; else command claude "$@"; fi; }`,
}

// stripBashrc removes ONISM's block and the legacy lines, and the blank line
// that was put before them.
func stripBashrc(cur string) string {
	lines := strings.SplitAfter(cur, "\n")
	var out []string
	in := false
	legacy := map[string]bool{}
	for _, l := range legacyBashrc {
		legacy[l] = true
	}
	for _, l := range lines {
		t := strings.TrimRight(l, "\r\n")
		switch {
		case t == bashrcBegin:
			in = true
		case t == bashrcEnd && in:
			in = false
		case in, legacy[t]:
		default:
			out = append(out, l)
			continue
		}
		// a line was dropped: drop a blank line left just before it
		if n := len(out); n > 0 && strings.TrimSpace(out[n-1]) == "" {
			out = out[:n-1]
		}
	}
	if in { // a begin marker without its end: keep the file as it was
		return cur
	}
	return strings.Join(out, "")
}

// MergeBashrc returns ~/.bashrc with ONISM's block at the end (once).
func MergeBashrc(cur []byte) ([]byte, bool) {
	s := stripBashrc(string(cur))
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	if s != "" {
		s += "\n"
	}
	s += BashrcBlock
	return []byte(s), s != string(cur)
}

// RemoveBashrc returns ~/.bashrc without ONISM's block.
func RemoveBashrc(cur []byte) ([]byte, bool) {
	s := stripBashrc(string(cur))
	return []byte(s), s != string(cur)
}

// RemoveClaudeHooks takes ONISM's hooks out of Claude Code's settings and
// keeps everything else.
func RemoveClaudeHooks(settings []byte) ([]byte, bool, error) {
	if len(strings.TrimSpace(string(settings))) == 0 {
		return settings, false, nil
	}
	cfg := map[string]any{}
	if err := json.Unmarshal(settings, &cfg); err != nil {
		return nil, false, err
	}
	hooks, _ := cfg["hooks"].(map[string]any)
	changed := false
	for event, v := range hooks {
		list, _ := v.([]any)
		var keep []any
		for _, m := range list {
			mm, _ := m.(map[string]any)
			hs, _ := mm["hooks"].([]any)
			var hk []any
			for _, h := range hs {
				hm, _ := h.(map[string]any)
				if c, _ := hm["command"].(string); strings.Contains(c, ClaudeHookPath) {
					changed = true
					continue
				}
				hk = append(hk, h)
			}
			if len(hk) == 0 && len(hs) > 0 {
				continue
			}
			if len(hk) != len(hs) {
				mm["hooks"] = hk
			}
			keep = append(keep, m)
		}
		if len(keep) == 0 {
			delete(hooks, event)
		} else {
			hooks[event] = keep
		}
	}
	if !changed {
		return settings, false, nil
	}
	if len(hooks) == 0 {
		delete(cfg, "hooks")
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	return append(out, '\n'), true, err
}

// ClaudeTmuxInstallCommand checks the computer can run the wrapper (login
// shell bash 4.4+, tmux) and installs it from stdin when it differs. It
// prints ONISM-TMUX-SKIP:<reason>, or ONISM-TMUX-NEW / ONISM-TMUX-SAME.
const ClaudeTmuxInstallCommand = `s=$(basename -- "${SHELL:-sh}"); ` +
	`[ "$s" = bash ] || { echo "ONISM-TMUX-SKIP:your login shell is $s, not bash"; exit 0; }; ` +
	`v=$(bash -c 'echo $((BASH_VERSINFO[0]*100+BASH_VERSINFO[1]))' 2>/dev/null); ` +
	`[ "${v:-0}" -ge 404 ] 2>/dev/null || { echo "ONISM-TMUX-SKIP:bash is older than 4.4"; exit 0; }; ` +
	`command -v tmux >/dev/null 2>&1 || { echo "ONISM-TMUX-SKIP:tmux isn't installed"; exit 0; }; ` +
	`f="$HOME/` + ClaudeTmuxPath + `"; mkdir -p "$(dirname "$f")" && cat > "$f.onism-tmp" && chmod 755 "$f.onism-tmp" && ` +
	`if [ -f "$f" ] && cmp -s "$f" "$f.onism-tmp"; then rm -f "$f.onism-tmp"; echo ONISM-TMUX-SAME; else mv -f "$f.onism-tmp" "$f" && echo ONISM-TMUX-NEW; fi`

// ClaudeTmuxRemoveCommand deletes the wrapper if it is ONISM's.
const ClaudeTmuxRemoveCommand = `f="$HOME/` + ClaudeTmuxPath + `"; ` +
	`if [ -f "$f" ] && grep -q 'Installed by ONISM' "$f"; then rm -f "$f" && echo ONISM-TMUX-REMOVED; fi; ` +
	`rm -f "$HOME/` + ClaudeHookPath + `"; true`
