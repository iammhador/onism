package sshx

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Shutting down your own computers (server items marked personal): what
// could be lost first, then shutdown +1 with a cancel.

// PowerCheckCommand looks at what's going on before a shutdown. Sections:
// @os, @claude (hook state files, @@@ between), @tmux, @users, @repos
// (dir, branch, uncommitted, unpushed, last commit), @sched (logind's
// scheduled shutdown), @end.
const PowerCheckCommand = `echo @os; uname -s; ` +
	`echo @claude; for f in "$HOME/.local/state/onism/claude"/*.json; do [ -f "$f" ] || continue; head -c 120000 "$f"; echo; echo @@@; done; ` +
	`echo @tmux; tmux ls -F '#S' 2>/dev/null; ` +
	`echo @users; who 2>/dev/null | awk '{print $1" "$2}'; ` +
	`echo @repos; now=$(date +%s); find "$HOME" -maxdepth 4 -name .git -not -path '*/node_modules/*' -not -path '*/.cache/*' -not -path '*/go/pkg/*' 2>/dev/null | head -n 300 | ` +
	`while IFS= read -r g; do d=${g%/.git}; t=$(git -C "$d" log -1 --format=%ct 2>/dev/null); ` +
	`n=$(git -C "$d" status --porcelain 2>/dev/null | wc -l | tr -d ' '); a=$(git -C "$d" rev-list --count '@{u}..HEAD' 2>/dev/null || echo 0); ` +
	`if [ "$n" -gt 0 ] || [ "$a" -gt 0 ]; then b=$(git -C "$d" rev-parse --abbrev-ref HEAD 2>/dev/null); printf '%s\t%s\t%s\t%s\t%s\n' "$d" "$b" "$n" "$a" "${t:-0}"; fi; done; ` +
	`echo @sched; busctl get-property org.freedesktop.login1 /org/freedesktop/login1 org.freedesktop.login1.Manager ScheduledShutdown 2>/dev/null; ` +
	`echo @end`

// PowerRepo is a git project with work that isn't saved anywhere else yet.
type PowerRepo struct {
	Dir        string `json:"dir"`
	Branch     string `json:"branch"`
	Changed    int    `json:"changed"`  // uncommitted files
	Unpushed   int    `json:"unpushed"` // commits not on the remote
	LastCommit int64  `json:"last_commit"`
}

// PowerCheck is what PowerCheckCommand found.
type PowerCheck struct {
	OS        string        `json:"os"`
	Claude    []ClaudeState `json:"-"`
	Tmux      []string      `json:"tmux"`
	Users     []string      `json:"users"` // "name tty"
	Repos     []PowerRepo   `json:"repos"`
	Scheduled int64         `json:"scheduled,omitempty"` // unix seconds of a pending shutdown
	SchedKind string        `json:"sched_kind,omitempty"`
}

var schedRe = regexp.MustCompile(`^\(st\) "([a-z-]*)" ([0-9]+)$`)

// ParsePowerCheck reads PowerCheckCommand's output.
func ParsePowerCheck(out string) PowerCheck {
	var p PowerCheck
	sec := ""
	var blob strings.Builder
	for _, line := range strings.Split(out, "\n") {
		t := strings.TrimRight(line, "\r")
		if strings.HasPrefix(t, "@") && !strings.HasPrefix(t, "@@@") {
			sec = t
			continue
		}
		switch sec {
		case "@os":
			if t != "" {
				p.OS = t
			}
		case "@claude":
			if t == "@@@" {
				if c, ok := ParseClaudeState(blob.String()); ok {
					p.Claude = append(p.Claude, c)
				}
				blob.Reset()
				continue
			}
			blob.WriteString(t + "\n")
		case "@tmux":
			if t != "" {
				p.Tmux = append(p.Tmux, t)
			}
		case "@users":
			if t != "" {
				p.Users = append(p.Users, t)
			}
		case "@repos":
			f := strings.Split(t, "\t")
			if len(f) != 5 {
				continue
			}
			n, _ := strconv.Atoi(f[2])
			a, _ := strconv.Atoi(f[3])
			lc, _ := strconv.ParseInt(f[4], 10, 64)
			p.Repos = append(p.Repos, PowerRepo{Dir: f[0], Branch: f[1], Changed: n, Unpushed: a, LastCommit: lc})
		case "@sched":
			if m := schedRe.FindStringSubmatch(strings.TrimSpace(t)); m != nil && m[1] != "" {
				if us, err := strconv.ParseUint(m[2], 10, 64); err == nil && us > 0 && us < 1<<62 {
					p.Scheduled = int64(us / 1e6)
					p.SchedKind = m[1]
				}
			}
		}
	}
	return p
}

// BusyClaude are the Claude sessions still working or waiting for an
// answer (news from the last 6 hours; older ones are taken as gone).
func (p PowerCheck) BusyClaude(now time.Time) []ClaudeState {
	var out []ClaudeState
	for _, c := range p.Claude {
		if s := c.State(); (s == "working" || s == "waiting") && now.Sub(time.Unix(c.Time, 0)) < 6*time.Hour {
			out = append(out, c)
		}
	}
	return out
}

// PowerOffCommand schedules a shutdown in a minute and tells whoever sits at
// that computer (a desktop notification, if there is a desktop).
const PowerOffCommand = `[ "$(uname -s)" = Linux ] || { echo ONISM-NOT-LINUX; exit 0; }; ` +
	`out=$(shutdown -h +1 "ONISM: shutting down in a minute" 2>&1); c=$?; printf '%s\n' "$out"; ` +
	`if [ $c -eq 0 ]; then echo ONISM-OK; ` +
	`DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/$(id -u)/bus" notify-send -u critical -a ONISM "Shutting down in 1 minute" "Asked from ONISM. To stop it: shutdown -c" >/dev/null 2>&1 || true; fi`

// PowerCancelCommand cancels a pending shutdown.
const PowerCancelCommand = `out=$(shutdown -c 2>&1); c=$?; printf '%s\n' "$out"; ` +
	`if [ $c -eq 0 ]; then echo ONISM-OK; DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/$(id -u)/bus" notify-send -a ONISM "Shutdown cancelled" "From ONISM" >/dev/null 2>&1 || true; fi`

// PowerNeedsPermission: logind refused because this login isn't the one at
// the desk (polkit wants an admin password over SSH).
func PowerNeedsPermission(out string) bool {
	o := strings.ToLower(out)
	return strings.Contains(o, "interactive authentication required") || strings.Contains(o, "access denied") ||
		strings.Contains(o, "not authorized") || strings.Contains(o, "permission denied")
}

// PowerRuleFile is where ONISM leaves the polkit rule for the person to
// install with sudo (relative to $HOME), and PowerRuleDest where it goes.
const (
	PowerRuleFile = ".local/share/onism/49-onism-power.rules"
	PowerRuleDest = "/etc/polkit-1/rules.d/49-onism-power.rules"
)

var unixUserRe = regexp.MustCompile(`^[a-z_][a-z0-9_.-]{0,31}$`)

// PowerRule lets one user shut the computer down over SSH without a password
// (only power-off: not reboot, suspend or anything else).
func PowerRule(user string) (string, bool) {
	if !unixUserRe.MatchString(user) {
		return "", false
	}
	return `// Added with ONISM: lets "` + user + `" shut this computer down from ONISM
// (over SSH) without a password. Remove this file to take that back.
polkit.addRule(function (action, subject) {
    if (subject.user == "` + user + `" &&
        (action.id == "org.freedesktop.login1.power-off" ||
         action.id == "org.freedesktop.login1.power-off-multiple-sessions")) {
        return polkit.Result.YES;
    }
});
`, true
}
