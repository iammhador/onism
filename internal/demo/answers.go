package demo

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// exec answers a command that ONISM sends without a terminal: its own checks
// by their marks, and anything else like the shell.
func (h *Host) exec(cmd string, stdin func() []byte) (string, int) {
	has := func(s string) bool { return strings.Contains(cmd, s) }
	switch {
	case cmd == "stats" || has("ONISM-STATS-BEGIN"):
		return h.stats(), 0
	case has("ONISM-PROCS-BEGIN"):
		return h.procs(), 0
	case has("ONISM-NO-DOCKER"):
		return h.boxes(), 0
	case has("ONISM-NO-SYSTEMD"):
		var b strings.Builder
		for _, u := range h.Units {
			fmt.Fprintf(&b, "%s loaded %s %s %s\n", u.Name, u.Active, u.Sub, u.Desc)
		}
		return b.String(), 0
	case has("ONISM-SEC-BEGIN"):
		return h.security(), 0
	case has("echo @have"):
		out := "@os\nLinux\n@way\n@desk\n@have\napt-get\n@ports\n0.0.0.0:22\n"
		if h.Desktop {
			out += "127.0.0.1:5900\n"
		}
		return out + "@end\n", 0
	case has("echo @repos"):
		out := "@os\nLinux\n@claude\n@tmux\n@users\ndeploy pts/0\n@repos\n"
		if h.Claude {
			out += fmt.Sprintf("%s/booking\tmain\t1\t2\t%d\n", h.Home, time.Now().Add(-2*time.Hour).Unix())
		}
		return out + "@sched\n@end\n", 0
	case has("ONISM-NOT-LINUX"):
		return "This is a made-up computer: it can't be shut down.", 1
	case has("ONISM-KEY-OK"):
		_ = stdin()
		return "ONISM-KEY-OK\n", 0
	case has("ONISM-GONE"):
		return h.kill(cmd)
	case has("ONISM-SPLIT"):
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.clean {
			return "## main...origin/main\nONISM-SPLIT\nONISM-SPLIT\n", 0
		}
		return gitDiff, 0
	case has("&& git commit") || has("&& git push") || has("&& git restore"):
		_ = stdin()
		h.mu.Lock()
		h.clean = h.clean || has("git commit") || has("git restore")
		h.mu.Unlock()
		return "Done, in the demo\n", 0
	case has("ONISM-SND"):
		return "", 1 // no sound
	case has(".claude/projects"):
		return h.usage(), 0
	case has("send-keys") && has("%1") && !has("new-session"): // Allow, or an answer
		_ = stdin()
		h.mu.Lock()
		h.answered = time.Now()
		h.mu.Unlock()
		return "", 0
	case has("claude") || has("tmux"):
		_ = stdin()
		return "Claude Code isn't in this demo.", 1
	}
	s := &shell{h: h, cwd: h.Home}
	if i := strings.Index(cmd, " || sudo"); i > 0 {
		cmd = cmd[:i]
	}
	return s.run(cmd)
}

func (h *Host) stats() string {
	up := h.up().Seconds()
	cpu := wave(h.CPU, 6, 7)
	memKB := int64(h.MemGB * 1024 * 1024)
	avail := int64(float64(memKB) * (100 - wave(h.Mem, 1.2, 40)) / 100)
	diskKB := int64(h.DiskGB * 1024 * 1024)
	used := int64(float64(diskKB) * h.Disk / 100)
	load := cpu / 100 * float64(h.Cores)
	busy := int64(cpu * 100)
	rx, tx := wave(h.CPU*7000, h.CPU*2500, 5), wave(h.CPU*17000, h.CPU*6000, 6)
	rx, tx = h.CPU*7000+(rx-50)*300, h.CPU*17000+(tx-50)*700
	net := func(at float64) string {
		return fmt.Sprintf("eth0: %d 0 0 0 0 0 0 0 %d 0 0 0 0 0 0 0\n%.2f 1.0\n", int64(at*h.CPU*7000+(at-up)*(rx-h.CPU*7000)), int64(at*h.CPU*17000+(at-up)*(tx-h.CPU*17000)), at)
	}
	part := []string{
		fmt.Sprintf("%.2f %.2f %.2f 1/200 999", load, load*.94, load*.9),
		fmt.Sprintf("MemTotal: %d kB\nMemAvailable: %d kB\nSwapTotal: 2097152 kB\nSwapFree: 1974272 kB", memKB, avail),
		fmt.Sprintf("%.2f 1.0", up),
		fmt.Sprintf("cpu 0 0 0 0 0 0 0 0 0 0\ncpu %d 0 0 %d 0 0 0 0 0 0", busy, 10000-busy),
		fmt.Sprintf("Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/vda1 %d %d %d %d%% /", diskKB, used, diskKB-used, int(h.Disk)),
		fmt.Sprint(h.Cores), "", h.Name, h.claudeStates(), h.tmux(),
		h.OS + "\n@@@\nLinux " + h.Kernel, "1", net(up), net(up + 1), h.listening(),
	}
	return "ONISM-STATS-BEGIN\n" + strings.Join(part, "\n---\n") + "\nONISM-STATS-END\n"
}

func (h *Host) listening() string {
	var ls, dirs strings.Builder
	for i, w := range h.Web {
		f := strings.Fields(w)
		pid := 9000 + i
		fmt.Fprintf(&ls, "LISTEN 0 511 0.0.0.0:%s 0.0.0.0:* users:((\"%s\",pid=%d,fd=6))\n", f[0], f[1], pid)
		fmt.Fprintf(&dirs, "%d %s\n", pid, f[2])
	}
	return ls.String() + "@@@\n" + dirs.String() + "@@@\n" + h.Home
}

func (h *Host) tmux() string {
	if h.Claude {
		return "claude-booking\nclaude-menu"
	}
	return ""
}

func (h *Host) claudeStates() string {
	if !h.Claude {
		return ""
	}
	type session struct {
		id, event, tmux, dir, msg, last string
		ago                             time.Duration
	}
	booking := session{"demo-booking", "notify", "claude-booking", "booking", "Claude needs your permission to use Bash", "The form now shows the opening hours. Shall I also add it to the Greek menu page?", 3 * time.Minute}
	h.mu.Lock()
	if !h.answered.IsZero() {
		booking.event, booking.msg, booking.last, booking.ago = "stop", "", "Done: the opening hours are on both pages.", time.Since(h.answered)
	}
	h.mu.Unlock()
	var out []string
	for _, c := range []session{
		booking,
		{"demo-menu", "stop", "claude-menu", "harbour-cafe", "", "Both menu pages are done: 24 dishes in English and Greek.", 50 * time.Minute},
	} {
		line, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]string{"type": "text", "text": c.last}}}})
		b, _ := json.Marshal(map[string]any{"event": c.event, "time": time.Now().Add(-c.ago).Unix(), "tmux": c.tmux, "pane": map[bool]string{true: "%1", false: "%2"}[c.id == booking.id], "tail": string(line) + "\n",
			"payload": map[string]string{"session_id": c.id, "cwd": h.Home + "/" + c.dir, "message": c.msg}})
		out = append(out, string(b))
	}
	return strings.Join(out, "\n@@@\n")
}

func (h *Host) procs() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	up := h.up().Seconds()
	var a, b, names, full strings.Builder
	for _, p := range h.Procs {
		age := int64(up) - int64(p.PID)
		fmt.Fprintf(&a, "%d 1000 %d\n", p.PID, p.PID*100)
		fmt.Fprintf(&b, "%d %d %d\n", p.PID, 1000+int64(wave(p.CPU, p.CPU/4, 5)), p.PID*100)
		fmt.Fprintf(&names, "%d %s\n", p.PID, p.Name)
		fmt.Fprintf(&full, "%d %s %d %d %s\n", p.PID, p.User, p.MB*1024, age, p.Cmd)
	}
	return fmt.Sprintf("ONISM-PROCS-BEGIN\n%.2f 1\n%s---\n%.2f 1\n%s---\n100\n---\n%d\n---\nMemTotal: %d kB\n---\n%s---\n%sONISM-PROCS-END\n",
		up, a.String(), up+1, b.String(), h.Cores, int64(h.MemGB*1024*1024), names.String(), full.String())
}

var pidRe = regexp.MustCompile(`/proc/(\d+)/stat`)

func (h *Host) kill(cmd string) (string, int) {
	m := pidRe.FindStringSubmatch(cmd)
	if m == nil {
		return "", 1
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, p := range h.Procs {
		if fmt.Sprint(p.PID) == m[1] {
			if p.User != h.User {
				return "Operation not permitted", 1
			}
			h.Procs = append(h.Procs[:i:i], h.Procs[i+1:]...)
			return "", 0
		}
	}
	return "ONISM-GONE", 0
}

func (b Box) state() string {
	if strings.HasPrefix(b.Up, "Up") {
		return "running"
	}
	return "exited"
}

func (h *Host) boxes() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.Docker) == 0 {
		return "ONISM-NO-DOCKER\n"
	}
	var out strings.Builder
	for _, b := range h.Docker {
		j, _ := json.Marshal(map[string]string{"ID": b.ID, "Names": b.Name, "Image": b.Image, "State": b.state(), "Status": b.Up, "Ports": b.Ports, "RunningFor": "6 weeks ago"})
		out.Write(append(j, '\n'))
	}
	return out.String()
}

func (h *Host) docker(a []string) (string, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.Docker) == 0 {
		return "bash: docker: command not found", 127
	}
	if len(a) == 0 || a[0] == "ps" {
		out := fmt.Sprintf("%-14s %-22s %-24s %s\n", "CONTAINER ID", "IMAGE", "STATUS", "NAMES")
		for _, b := range h.Docker {
			if b.state() == "running" || len(a) > 1 {
				out += fmt.Sprintf("%-14s %-22s %-24s %s\n", b.ID, b.Image, b.Up, b.Name)
			}
		}
		return out, 0
	}
	name := a[len(a)-1]
	for i := range h.Docker {
		b := &h.Docker[i]
		if b.Name != name {
			continue
		}
		switch a[0] {
		case "start", "restart":
			b.Up = "Up 1 second"
		case "stop":
			b.Up = "Exited (0) 1 second ago"
		case "logs":
			t := time.Now()
			return fmt.Sprintf("%s  %s is ready\n%s  listening\n%s  200 GET /health", t.Add(-3*time.Hour).Format("15:04:05"), b.Name, t.Add(-3*time.Hour).Format("15:04:05"), t.Add(-time.Minute).Format("15:04:05")), 0
		default:
			return notHere("docker " + a[0]), 1
		}
		return name, 0
	}
	return "Error: No such container: " + name, 1
}

func (h *Host) systemd(c string, a []string) (string, int) {
	name := ""
	for _, x := range a {
		for _, u := range h.Units {
			if x == u.Name || x+".service" == u.Name {
				name = u.Name
			}
		}
	}
	if name == "" {
		return c + ": name one of this server's services, for example: " + c + " status " + h.Units[len(h.Units)-1].Name, 1
	}
	for i := range h.Units {
		u := &h.Units[i]
		if u.Name != name {
			continue
		}
		now := time.Now()
		log := fmt.Sprintf("%s %s systemd[1]: Started %s - %s.", now.Add(-5*time.Hour).Format("Jan _2 15:04:05"), h.Name, u.Name, u.Desc)
		if u.Active == "failed" {
			log += fmt.Sprintf("\n%s %s feed[4112]: The product list has no prices\n%s %s systemd[1]: %s: Failed with result 'exit-code'.", now.Add(-2*time.Hour).Format("Jan _2 15:04:05"), h.Name, now.Add(-2*time.Hour).Format("Jan _2 15:04:05"), h.Name, u.Name)
		}
		if c == "journalctl" {
			return log, 0
		}
		switch {
		case len(a) > 0 && (a[0] == "restart" || a[0] == "start"):
			u.Active, u.Sub = "active", "running"
			return "", 0
		case len(a) > 0 && a[0] == "stop":
			u.Active, u.Sub = "inactive", "dead"
			return "", 0
		}
		return fmt.Sprintf("● %s - %s\n     Loaded: loaded (/usr/lib/systemd/system/%s; enabled)\n     Active: %s (%s)\n\n%s", u.Name, u.Desc, u.Name, u.Active, u.Sub, log), 0
	}
	return "", 1
}

func (h *Host) security() string {
	updates, sec, fail, pass := 3, 0, 14, "no"
	if h.Name == "shop1" {
		updates, sec, fail, pass = 21, 4, 388, "yes"
	}
	ports := "0.0.0.0:22\n"
	for _, w := range h.Web {
		p := strings.Fields(w)[0]
		if p == "80" || p == "443" {
			ports += "0.0.0.0:" + p + "\n"
		} else {
			ports += "127.0.0.1:" + p + "\n"
		}
	}
	return fmt.Sprintf("ONISM-SEC-BEGIN\n## pm\napt\n## updates\n%d\n## secupdates\n%d\n## reboot\nno\n## failed\n%d\n## ports\n%s## sshd\npasswordauthentication %s\npermitrootlogin no\npubkeyauthentication yes\n## fail2ban\n%s\n## firewall\nStatus: active\n## os\n%s\n## whoami\n1000\nONISM-SEC-END\n",
		updates, sec, fail, ports, pass, map[bool]string{true: "yes", false: "no"}[pass == "no"], h.OS)
}

func (h *Host) usage() string {
	if !h.Claude {
		return ""
	}
	var b strings.Builder
	for d := range 8 {
		for m := range 6 + d*3%7 {
			j, _ := json.Marshal(map[string]any{"timestamp": time.Now().Add(-time.Duration(d)*day - time.Duration(m)*11*time.Minute).UTC().Format(time.RFC3339), "cwd": h.Home + "/booking", "requestId": fmt.Sprint(d, "-", m),
				"message": map[string]any{"id": fmt.Sprint(d, "-", m), "usage": map[string]int{"input_tokens": 900 + m*40, "output_tokens": 600 + m*210, "cache_read_input_tokens": 21000, "cache_creation_input_tokens": 1500}}})
			b.Write(append(j, '\n'))
		}
	}
	return b.String()
}

func (h *Host) git(cwd string, a []string) (string, int) {
	if _, err := h.disk.get(cwd + "/server.js"); err != nil {
		return "fatal: not a git repository (or any of the parent directories): .git", 128
	}
	sub := "status"
	if len(a) > 0 {
		sub = a[0]
	}
	switch sub {
	case "status":
		return "On branch main\nYour branch is ahead of 'origin/main' by 2 commits.\n\nChanges not staged for commit:\n\t\x1b[31mmodified:   index.html\x1b[0m", 0
	case "log":
		return yellow + "21b46c7" + off + " Booking form answers with the table\n" + yellow + "3439d65" + off + " Photos of the terrace\n" + yellow + "b849065" + off + " Menu in two languages\n" + yellow + "4f470e8" + off + " Opening hours in the footer\n" + yellow + "aae56f5" + off + " First page", 0
	case "diff":
		return gitDiff[strings.Index(gitDiff, "diff --git"):], 0
	case "branch":
		return "* main", 0
	}
	return notHere("git " + sub), 1
}

const gitDiff = `## main...origin/main [ahead 2]
 M index.html
ONISM-SPLIT
 index.html | 4 +++-
 1 file changed, 3 insertions(+), 1 deletion(-)
ONISM-SPLIT
diff --git a/index.html b/index.html
index 4f470e8..21b46c7 100644
--- a/index.html
+++ b/index.html
@@ -5,4 +5,6 @@
 <h1>Table bookings</h1>
-<p>Open every day, 8 to 18.</p>
+<p>Open Monday to Saturday, 8 to 18.</p>
+<p>Sunday, 10 to 16.</p>
+<p class="note">Bookings end one hour before closing.</p>
 </html>
`
