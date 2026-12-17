package sshx

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
)

// Claude Code watcher: a small hook script on each computer records what
// Claude is doing (working, finished, waiting for you) in
// ~/.local/state/onism/claude/<session>.json; the stats command reads them.

// ClaudeHookPath is where the hook script goes (relative to $HOME).
const ClaudeHookPath = ".local/share/onism/claude-hook.sh"

// ClaudeHookScript is the hook. Claude Code passes the event as JSON on
// stdin; the script adds the tmux session and pane (so ONISM can answer in
// the right place) and the end of the transcript (Claude's last words).
const ClaudeHookScript = `#!/bin/sh
# ONISM: tells the ONISM app what Claude Code is doing (installed from ONISM → Servers → Claude).
ev=${1:-event}
d="$HOME/.local/state/onism/claude"
mkdir -p "$d" 2>/dev/null || exit 0
payload=$(head -c 65536)
case "$payload" in "{"*) ;; *) payload=null ;; esac
t=""; p=""
if [ -n "$TMUX" ]; then
  t=$(tmux display-message -p '#S' 2>/dev/null | tr -cd 'A-Za-z0-9._-')
  p=$(tmux display-message -p '#{pane_id}' 2>/dev/null | tr -cd '%0-9')
fi
sid=$(printf '%s' "$payload" | sed -n 's/.*"session_id" *: *"\([A-Za-z0-9-]*\)".*/\1/p' | head -n1)
key=${sid:-${t:-unknown}}
tail64=""
if [ "$ev" = stop ] || [ "$ev" = notify ]; then
  tp=$(printf '%s' "$payload" | sed -n 's/.*"transcript_path" *: *"\([^"]*\)".*/\1/p' | head -n1)
  # Only Claude's last words: a whole transcript's end is mostly tool output, and every check would send it.
  if [ -n "$tp" ] && [ -f "$tp" ]; then tail64=$(tail -n 40 "$tp" | grep '"type" *: *"assistant"' | grep '"type" *: *"text"' | tail -n 1 | tail -c 40000 | base64 | tr -d '\n'); fi
fi
printf '{"event":"%s","time":%s,"tmux":"%s","pane":"%s","tail":"%s","payload":%s}\n' "$ev" "$(date +%s)" "$t" "$p" "$tail64" "$payload" > "$d/$key.tmp" && mv -f "$d/$key.tmp" "$d/$key.json"
ls -t "$d"/*.json 2>/dev/null | tail -n +31 | xargs rm -f 2>/dev/null
exit 0
`

// ClaudeHookEvents: Claude Code hook event → what the script records.
var ClaudeHookEvents = map[string]string{
	"UserPromptSubmit": "working",
	"Stop":             "stop",
	"Notification":     "notify",
	"SessionEnd":       "end",
}

// ClaudeState is one Claude Code session.
type ClaudeState struct {
	Session string `json:"session"`
	Event   string `json:"event"` // working, stop, notify, end
	Time    int64  `json:"time"`
	Tmux    string `json:"tmux,omitempty"`
	Pane    string `json:"pane,omitempty"`
	Cwd     string `json:"cwd,omitempty"`
	Message string `json:"message,omitempty"` // a Notification's text ("Claude needs your permission…")
	Last    string `json:"last,omitempty"`    // Claude's last words
}

// State in plain words.
func (c ClaudeState) State() string {
	switch c.Event {
	case "working":
		return "working"
	case "notify":
		return "waiting"
	case "stop":
		return "done"
	case "end":
		return "ended"
	}
	return c.Event
}

// ParseClaudeState reads one state file.
func ParseClaudeState(blob string) (ClaudeState, bool) {
	blob = strings.TrimSpace(blob)
	if !strings.HasPrefix(blob, "{") {
		return ClaudeState{}, false
	}
	var raw struct {
		Event   string          `json:"event"`
		Time    int64           `json:"time"`
		Tmux    string          `json:"tmux"`
		Pane    string          `json:"pane"`
		Tail    string          `json:"tail"`
		Payload json.RawMessage `json:"payload"`
	}
	if json.Unmarshal([]byte(blob), &raw) != nil || raw.Event == "" {
		return ClaudeState{}, false
	}
	c := ClaudeState{Event: raw.Event, Time: raw.Time, Tmux: raw.Tmux, Pane: raw.Pane}
	var p struct {
		SessionID string `json:"session_id"`
		Cwd       string `json:"cwd"`
		Message   string `json:"message"`
	}
	_ = json.Unmarshal(raw.Payload, &p)
	c.Session, c.Cwd, c.Message = p.SessionID, p.Cwd, p.Message
	if c.Session == "" {
		c.Session = c.Tmux
	}
	if raw.Tail != "" {
		if b, err := base64.StdEncoding.DecodeString(raw.Tail); err == nil {
			c.Last = LastAssistantText(string(b))
		}
	}
	return c, true
}

// LastAssistantText: the last thing Claude said, from transcript lines.
func LastAssistantText(jsonl string) string {
	last := ""
	sc := bufio.NewScanner(strings.NewReader(jsonl))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var l struct {
			Type    string `json:"type"`
			Message struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil || (l.Type != "assistant" && l.Message.Role != "assistant") {
			continue
		}
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(l.Message.Content, &parts) == nil {
			var txt []string
			for _, p := range parts {
				if p.Type == "text" && strings.TrimSpace(p.Text) != "" {
					txt = append(txt, strings.TrimSpace(p.Text))
				}
			}
			if len(txt) > 0 {
				last = strings.Join(txt, "\n")
			}
			continue
		}
		var s string
		if json.Unmarshal(l.Message.Content, &s) == nil && strings.TrimSpace(s) != "" {
			last = strings.TrimSpace(s)
		}
	}
	if r := []rune(last); len(r) > 1200 {
		last = string(r[:1200]) + "…"
	}
	return last
}

// MergeClaudeHooks adds ONISM's hook to a Claude Code settings.json (kept
// as is otherwise). changed=false when it was already there.
func MergeClaudeHooks(settings []byte, hookPath string) ([]byte, bool, error) {
	cfg := map[string]any{}
	if len(strings.TrimSpace(string(settings))) > 0 {
		if err := json.Unmarshal(settings, &cfg); err != nil {
			return nil, false, err
		}
	}
	hooks, _ := cfg["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	changed := false
	for event, word := range ClaudeHookEvents {
		cmd := hookPath + " " + word
		list, _ := hooks[event].([]any)
		found := false
		for _, m := range list {
			mm, _ := m.(map[string]any)
			hs, _ := mm["hooks"].([]any)
			for _, h := range hs {
				hm, _ := h.(map[string]any)
				if c, _ := hm["command"].(string); strings.Contains(c, ClaudeHookPath) {
					found = true
				}
			}
		}
		if !found {
			list = append(list, map[string]any{"hooks": []any{map[string]any{"type": "command", "command": cmd}}})
			hooks[event] = list
			changed = true
		}
	}
	cfg["hooks"] = hooks
	out, err := json.MarshalIndent(cfg, "", "  ")
	return append(out, '\n'), changed, err
}

// ClaudeUsage totals Claude Code's token use from its logs.
type ClaudeUsage struct {
	Days     []UsageDay     `json:"days"`
	Projects []UsageProject `json:"projects"`
	Window   *UsageWindow   `json:"window,omitempty"`
	Messages int            `json:"messages"`
}

type UsageDay struct {
	Date       string `json:"date"`
	Input      int64  `json:"input"`
	Output     int64  `json:"output"`
	CacheRead  int64  `json:"cache_read"`
	CacheWrite int64  `json:"cache_write"`
	Messages   int    `json:"messages"`
}

type UsageProject struct {
	Project  string `json:"project"`
	Output   int64  `json:"output"`
	Input    int64  `json:"input"`
	Messages int    `json:"messages"`
}

// UsageWindow is the current 5-hour usage window (when the limit resets).
type UsageWindow struct {
	Start time.Time `json:"start"`
	Reset time.Time `json:"reset"`
}

// ClaudeUsageCommand prints the usage lines of the last 8 days of logs.
const ClaudeUsageCommand = `find "$HOME/.claude/projects" -name '*.jsonl' -mtime -8 2>/dev/null | head -n 500 | while IFS= read -r f; do grep -h '"output_tokens"' "$f" 2>/dev/null; done`

// ParseClaudeUsage adds up usage lines (dedupes repeated messages).
func ParseClaudeUsage(out string, loc *time.Location, now time.Time) ClaudeUsage {
	type row struct {
		t               time.Time
		project         string
		in, o, crd, cwr int64
	}
	seen := map[string]bool{}
	var rows []row
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 256<<10), 8<<20)
	for sc.Scan() {
		var l struct {
			Timestamp string `json:"timestamp"`
			Cwd       string `json:"cwd"`
			RequestID string `json:"requestId"`
			Message   struct {
				ID    string `json:"id"`
				Usage struct {
					In  int64 `json:"input_tokens"`
					Out int64 `json:"output_tokens"`
					CR  int64 `json:"cache_read_input_tokens"`
					CW  int64 `json:"cache_creation_input_tokens"`
				} `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		k := l.Message.ID + "|" + l.RequestID
		if k != "|" {
			if seen[k] {
				continue
			}
			seen[k] = true
		}
		t, err := time.Parse(time.RFC3339Nano, l.Timestamp)
		if err != nil {
			continue
		}
		p := l.Cwd
		if i := strings.LastIndex(strings.TrimRight(p, "/"), "/"); i >= 0 {
			p = strings.TrimRight(p, "/")[i+1:]
		}
		rows = append(rows, row{t: t, project: p, in: l.Message.Usage.In, o: l.Message.Usage.Out, crd: l.Message.Usage.CR, cwr: l.Message.Usage.CW})
	}
	u := ClaudeUsage{Days: []UsageDay{}, Projects: []UsageProject{}, Messages: len(rows)}
	days := map[string]*UsageDay{}
	projs := map[string]*UsageProject{}
	for _, r := range rows {
		d := r.t.In(loc).Format("2006-01-02")
		if days[d] == nil {
			days[d] = &UsageDay{Date: d}
		}
		x := days[d]
		x.Input += r.in
		x.Output += r.o
		x.CacheRead += r.crd
		x.CacheWrite += r.cwr
		x.Messages++
		if projs[r.project] == nil {
			projs[r.project] = &UsageProject{Project: r.project}
		}
		pp := projs[r.project]
		pp.Output += r.o
		pp.Input += r.in + r.cwr
		pp.Messages++
	}
	for i := 7; i >= 0; i-- {
		d := now.In(loc).AddDate(0, 0, -i).Format("2006-01-02")
		if x := days[d]; x != nil {
			u.Days = append(u.Days, *x)
		} else {
			u.Days = append(u.Days, UsageDay{Date: d})
		}
	}
	for _, p := range projs {
		u.Projects = append(u.Projects, *p)
	}
	sortProjects(u.Projects)
	// 5-hour windows: a window starts with the first message after the last one ended.
	sortTimes := make([]time.Time, 0, len(rows))
	for _, r := range rows {
		sortTimes = append(sortTimes, r.t)
	}
	sortTimesAsc(sortTimes)
	var start, end time.Time
	for _, t := range sortTimes {
		if start.IsZero() || !t.Before(end) {
			start = t.Truncate(time.Hour)
			end = start.Add(5 * time.Hour)
		}
	}
	if !start.IsZero() && end.After(now) {
		u.Window = &UsageWindow{Start: start, Reset: end}
	}
	return u
}
