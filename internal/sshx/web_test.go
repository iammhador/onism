package sshx

import (
	"os/exec"
	"strings"
	"testing"
)

func TestParsePorts(t *testing.T) {
	sec := strings.Join([]string{
		`LISTEN 0 511 *:3000 *:* users:(("next-server (v1",pid=168058,fd=22))`,
		`LISTEN 0 511 0.0.0.0:5000 0.0.0.0:* users:(("node-MainThread",pid=167595,fd=30))`,
		`LISTEN 0 511 [::]:5000 [::]:* users:(("node-MainThread",pid=167595,fd=31))`,
		`LISTEN 0 511 127.0.0.1:5173 0.0.0.0:* users:(("node",pid=900,fd=20))`,
		`LISTEN 0 511 [::1]:5173 [::]:*`,
		`LISTEN 0 128 0.0.0.0:22 0.0.0.0:*`,
		`LISTEN 0 4096 127.0.0.53%lo:53 0.0.0.0:*`,
		`LISTEN 0 244 127.0.0.1:5432 0.0.0.0:* users:(("postgres",pid=77,fd=6))`,
		`LISTEN 0 511 127.0.0.1:39679 0.0.0.0:* users:(("claude",pid=77929,fd=40))`,
		`LISTEN 0 50 172.20.0.1:22962 0.0.0.0:* users:(("qbittorrent-nox",pid=1428,fd=9))`,
		`LISTEN 0 50 127.0.0.1:22962 0.0.0.0:* users:(("qbittorrent-nox",pid=1428,fd=10))`,
		`LISTEN 0 50 100.64.0.10:22962 0.0.0.0:* users:(("qbittorrent-nox",pid=1428,fd=11))`,
		`LISTEN 0 4096 100.64.0.10:443 0.0.0.0:*`,
		`LISTEN 0 4096 0.0.0.0:8080 0.0.0.0:*`,
		`LISTEN 0 4096 0.0.0.0:6379 0.0.0.0:*`,
		"@@@",
		"168058 /home/me/projects/shop/frontend",
		"167595 /home/me/projects/shop/backend",
		"900 /srv/site (deleted)",
		"@@@",
		"/home/me",
	}, "\n")
	got := parsePorts(sec)
	type row struct {
		port      int
		proc, dir string
		public    bool
		addr      string
	}
	want := []row{
		{443, "", "", true, "100.64.0.10"},                          // a root program on the Tailscale address, usual web port
		{3000, "next-server", "~/projects/shop/frontend", true, ""}, // dev server on every address
		{5000, "node", "~/projects/shop/backend", true, ""},         // IPv4 + IPv6 lines are one
		{5173, "node", "/srv/site", false, ""},                      // only on loopback: through SSH
		{8080, "", "", true, ""},                                    // a container's published port
	}
	if len(got) != len(want) {
		t.Fatalf("got %d ports, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Port != w.port || g.Proc != w.proc || g.Dir != w.dir || g.Public != w.public || g.Addr != w.addr {
			t.Errorf("port %d: got %+v, want %+v", w.port, g, w)
		}
	}
}

func TestParseStatsWebKnown(t *testing.T) {
	// An older monitor key: no ports section, so "not known" (not "none").
	old := "ONISM-STATS-BEGIN\n" + strings.Repeat("x\n---\n", 13) + "x\nONISM-STATS-END"
	s, err := ParseStats(old)
	if err != nil {
		t.Fatal(err)
	}
	if s.WebKnown || !s.Old {
		t.Fatalf("old command: web_known=%v old=%v", s.WebKnown, s.Old)
	}
	cur := "ONISM-STATS-BEGIN\n" + strings.Repeat("x\n---\n", 14) + "LISTEN 0 511 *:3000 *:* users:((\"node\",pid=1,fd=2))\n@@@\n@@@\n/h\nONISM-STATS-END"
	s, err = ParseStats(cur)
	if err != nil {
		t.Fatal(err)
	}
	if !s.WebKnown || s.Old || len(s.Web) != 1 || s.Web[0].Port != 3000 {
		t.Fatalf("current command: %+v", s)
	}
}

// A terminal started from SSH has no LANG (no login profile): tmux then
// draws every non-ASCII character as "_". utf8Env sets one when needed and
// leaves a UTF-8 one alone.
func TestUTF8Env(t *testing.T) {
	for _, c := range []struct{ env, want string }{
		{"", "C.UTF-8"}, {"LANG=C", "C.UTF-8"}, {"LANG=POSIX", "C.UTF-8"},
		{"LANG=en_US.UTF-8", "en_US.UTF-8"}, {"LANG=bn_BD.utf8", "bn_BD.utf8"}, {"LC_ALL=de_DE.UTF-8", ""},
	} {
		env := []string{"PATH=/usr/bin:/bin", "HOME=/nonexistent"}
		if c.env != "" {
			env = append(env, c.env)
		}
		cmd := exec.Command("sh", "-c", utf8Env+`printf %s "$LANG"`)
		cmd.Env = env
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		got := string(out)
		// No locale set: the system's own (if this machine has one) or C.UTF-8.
		if c.want == "C.UTF-8" && got != "C.UTF-8" && !strings.Contains(strings.ToLower(got), "utf") {
			t.Errorf("%q: LANG=%q, want a UTF-8 one", c.env, got)
		} else if c.want != "C.UTF-8" && got != c.want {
			t.Errorf("%q: LANG=%q, want %q", c.env, got, c.want)
		}
	}
}
