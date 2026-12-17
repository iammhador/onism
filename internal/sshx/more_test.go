package sshx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vault/internal/sshx/sshtest"
)

// The real hook script, run with a fake Claude event and transcript, makes a
// state file the stats command's parser understands.
func TestClaudeHookScriptEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("base64"); err != nil {
		t.Skip("no base64")
	}
	home := t.TempDir()
	hook := filepath.Join(home, "hook.sh")
	if err := os.WriteFile(hook, []byte(ClaudeHookScript), 0o755); err != nil {
		t.Fatal(err)
	}
	tr := filepath.Join(home, "t.jsonl")
	lines := []string{
		`{"type":"user","message":{"role":"user","content":"fix the login bug"}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Looking at it."}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Edit"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Fixed: the session cookie now survives a reload. Tests pass."}]}}`,
	}
	_ = os.WriteFile(tr, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	payload := fmt.Sprintf(`{"session_id":"abc-123","transcript_path":%q,"cwd":"/home/me/shop","hook_event_name":"Stop"}`, tr)
	cmd := exec.Command("sh", hook, "stop")
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
	cmd.Stdin = strings.NewReader(payload)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(home, ".local/state/onism/claude/abc-123.json"))
	if err != nil {
		t.Fatal(err)
	}
	c, ok := ParseClaudeState(string(b))
	if !ok || c.Session != "abc-123" || c.Event != "stop" || c.Cwd != "/home/me/shop" || c.State() != "done" {
		t.Fatalf("%+v", c)
	}
	if c.Last != "Fixed: the session cookie now survives a reload. Tests pass." {
		t.Fatalf("last: %q", c.Last)
	}
	// A notification without a transcript, and junk on stdin.
	cmd = exec.Command("sh", hook, "notify")
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
	cmd.Stdin = strings.NewReader(`{"session_id":"abc-123","message":"Claude needs your permission to use Bash"}`)
	_ = cmd.Run()
	b, _ = os.ReadFile(filepath.Join(home, ".local/state/onism/claude/abc-123.json"))
	c, _ = ParseClaudeState(string(b))
	if c.State() != "waiting" || c.Message != "Claude needs your permission to use Bash" {
		t.Fatalf("notify: %+v", c)
	}
	cmd = exec.Command("sh", hook, "working")
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
	cmd.Stdin = strings.NewReader("not json at all")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(home, ".local/state/onism/claude/unknown.json"))
	if c, ok := ParseClaudeState(string(b)); !ok || c.Event != "working" {
		t.Fatalf("junk payload: %q", b)
	}
}

func TestStatsWithClaudeAndTmux(t *testing.T) {
	st := `ONISM-STATS-BEGIN
0.1 0.1 0.1 1/1 1
---
MemTotal: 1000 kB
MemAvailable: 500 kB
---
10 10
---
cpu 1 0 1 8 0 0 0 0
cpu 2 0 2 16 0 0 0 0
---
---
2
---
55
Discharging
---
desktop
---
{"event":"notify","time":1700000000,"tmux":"claude-shop","pane":"%3","tail":"","payload":{"session_id":"s1","cwd":"/x/shop","message":"Claude is waiting for your input"}}
@@@
---
claude-shop
onism-web
ONISM-STATS-END`
	s, err := ParseStats(st)
	if err != nil {
		t.Fatal(err)
	}
	if s.Battery != 55 || s.Charging || len(s.Claude) != 1 || s.Claude[0].Pane != "%3" || len(s.Tmux) != 2 {
		t.Fatalf("%+v", s)
	}
	// A monitor key from before the OS, users and network sections.
	if !s.Old || s.Users != -1 || s.NetRx != -1 || s.OS != "" {
		t.Fatalf("an older command's output: %+v", s)
	}

	// The same with the newer sections. The first network reading has lost
	// its line breaks (it went through a shell variable).
	newer := strings.Replace(st, "\nONISM-STATS-END", `
---
Ubuntu 24.04.5 LTS
@@@
Linux 6.8.0-45-generic
---
3
---
Inter-| Receive | Transmit face |bytes packets errs drop fifo frame compressed multicast|bytes packets errs drop fifo colls carrier compressed lo: 900 9 0 0 0 0 0 0 900 9 0 0 0 0 0 0 eth0: 1000 10 0 0 0 0 0 0 5000 20 0 0 0 0 0 0 wlan0:2000 10 0 0 0 0 0 0 100 2 0 0 0 0 0 0 100.00 90.00
---
Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo:     950       9    0    0    0     0          0         0      950       9    0    0    0     0       0          0
  eth0:    3000      12    0    0    0     0          0         0     6000      22    0    0    0     0       0          0
 wlan0:2000 10 0 0 0 0 0 0 100 2 0 0 0 0 0 0
102.00 91.00
---
LISTEN 0 511 *:3000 *:* users:(("node",pid=5,fd=1))
@@@
5 /home/me/shop
@@@
/home/me
ONISM-STATS-END`, 1)
	n, err := ParseStats(newer)
	if err != nil {
		t.Fatal(err)
	}
	if n.Old || n.OS != "Ubuntu 24.04.5 LTS" || n.Kernel != "Linux 6.8.0-45-generic" || n.Users != 3 ||
		!n.WebKnown || len(n.Web) != 1 || n.Web[0].Dir != "~/shop" || n.Home != "/home/me" {
		t.Fatalf("%+v", n)
	}
	if n.NetRx != 1000 || n.NetTx != 500 || n.NetRxSum != 5000 || n.NetTxSum != 6100 { // 2000 and 1000 bytes in 2 s
		t.Fatalf("network: rx %v tx %v sums %d/%d", n.NetRx, n.NetTx, n.NetRxSum, n.NetTxSum)
	}
	if len(n.Tmux) != 2 || n.Battery != 55 {
		t.Fatalf("earlier sections changed: %+v", n)
	}
}

func TestMergeClaudeHooks(t *testing.T) {
	in := `{"model":"opus","hooks":{"Stop":[{"hooks":[{"type":"command","command":"say done"}]}]}}`
	out, changed, err := MergeClaudeHooks([]byte(in), "/home/me/"+ClaudeHookPath)
	if err != nil || !changed {
		t.Fatal(err, changed)
	}
	var m map[string]any
	_ = json.Unmarshal(out, &m)
	if m["model"] != "opus" {
		t.Fatal("other settings lost")
	}
	stop := m["hooks"].(map[string]any)["Stop"].([]any)
	if len(stop) != 2 || !strings.Contains(string(out), "say done") || !strings.Contains(string(out), "claude-hook.sh stop") {
		t.Fatalf("%s", out)
	}
	out2, changed, _ := MergeClaudeHooks(out, "/home/me/"+ClaudeHookPath)
	if changed || string(out2) != string(out) {
		t.Fatal("second merge changed something")
	}
	if _, _, err := MergeClaudeHooks([]byte("{oops"), "x"); err == nil {
		t.Fatal("bad JSON accepted")
	}
	if out, _, _ := MergeClaudeHooks(nil, "/h/x"); !strings.Contains(string(out), "UserPromptSubmit") {
		t.Fatal("empty settings")
	}
}

func TestClaudeUsage(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	line := func(ts, id, cwd string, in, out int) string {
		return fmt.Sprintf(`{"timestamp":%q,"cwd":%q,"requestId":"r%s","message":{"id":%q,"usage":{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":100,"cache_creation_input_tokens":10}}}`, ts, cwd, id, id, in, out)
	}
	data := strings.Join([]string{
		line("2026-12-07T13:10:00Z", "a", "/w/shop", 5, 50),
		line("2026-12-07T13:10:00Z", "a", "/w/shop", 5, 50), // repeated in another file
		line("2026-12-07T14:00:00Z", "b", "/w/blog", 1, 10),
		line("2026-12-06T09:00:00Z", "c", "/w/shop", 2, 20),
		"garbage",
	}, "\n")
	u := ParseClaudeUsage(data, time.UTC, now)
	if u.Messages != 3 || len(u.Days) != 8 || u.Days[7].Output != 60 || u.Days[6].Output != 20 {
		t.Fatalf("%+v", u)
	}
	if u.Projects[0].Project != "shop" || u.Projects[0].Output != 70 {
		t.Fatalf("projects %+v", u.Projects)
	}
	if u.Window == nil || u.Window.Reset.Format("15:04") != "18:00" {
		t.Fatalf("window %+v", u.Window)
	}
}

func TestSecurityParse(t *testing.T) {
	out := `ONISM-SEC-BEGIN
## pm
apt
## updates
12
## secupdates
3
## reboot
yes
## failed
240
## ports
0.0.0.0:22
127.0.0.1:5432
[::]:80
## sshd
PasswordAuthentication yes
PermitRootLogin yes
## fail2ban
no
## firewall
Status: inactive
## os
Ubuntu 24.04 LTS
## whoami
1000
ONISM-SEC-END`
	s, ok := ParseSecurity(out, true)
	if !ok || s.Updates != 12 || s.SecurityUpdates != 3 || !s.Reboot || s.FailedLogins != 240 || s.PasswordAuth != "yes" || s.Root {
		t.Fatalf("%+v", s)
	}
	text := ""
	for _, f := range s.Findings {
		text += f.Level + ":" + f.Text + "|" + f.Fix + "\n"
	}
	for _, want := range []string{"bad:3 security updates", "sudo apt update", "turn them off", "PasswordAuthentication no", "PermitRootLogin prohibit-password", "fail2ban", "firewall is off", "2 ports open"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	s2, _ := ParseSecurity(out, false) // no working key: never offer to turn passwords off
	for _, f := range s2.Findings {
		if strings.Contains(f.Fix, "PasswordAuthentication no") {
			t.Fatal("offered to disable passwords without a working key")
		}
	}
}

func TestDockerAndServicesParse(t *testing.T) {
	cs, msg := ParseDocker(`{"ID":"abc","Names":"web","Image":"nginx","State":"running","Status":"Up 2 hours","Ports":"0.0.0.0:80->80/tcp","RunningFor":"2 days ago"}
{"ID":"def","Names":"db","Image":"postgres","State":"exited","Status":"Exited (1) 3 minutes ago"}`)
	if msg != "" || len(cs) != 2 || cs[1].State != "exited" {
		t.Fatalf("%+v %q", cs, msg)
	}
	if _, msg := ParseDocker("ONISM-NO-DOCKER"); msg == "" {
		t.Fatal("no docker")
	}
	if _, msg := ParseDocker("permission denied while trying to connect to the Docker daemon socket"); !strings.Contains(msg, "docker group") {
		t.Fatal(msg)
	}
	ss, _ := ParseServices("nginx.service loaded active running A high performance web server\n● bad.service loaded failed failed Broken thing\nghost.service not-found inactive dead ghost\n")
	if len(ss) != 2 || ss[1].Active != "failed" || ss[0].Desc != "A high performance web server" {
		t.Fatalf("%+v", ss)
	}
	for s, ok := range map[string]bool{"nginx.service": true, "web-1": true, "a;rm -rf": false, "-x": false, "": false, "x y": false} {
		if UnitNameOK(s) != ok {
			t.Errorf("%q", s)
		}
	}
}

func TestSFTPOps(t *testing.T) {
	s := sshtest.New(t)
	s.SFTPRoot = t.TempDir()
	_ = os.WriteFile(filepath.Join(s.SFTPRoot, "hello.txt"), []byte("hi"), 0o644)
	_ = os.Mkdir(filepath.Join(s.SFTPRoot, "sub"), 0o755)
	c, err := Dial(context.Background(), target(s), Auth{Password: "secret"}, Options{HostKeys: trusted(t, s)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fc, err := SFTP(c)
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	home, _ := CleanRemote(fc, "")
	if home != s.SFTPRoot {
		t.Fatalf("home %q", home)
	}
	if p, _ := CleanRemote(fc, "~/sub/../x"); p != filepath.Join(s.SFTPRoot, "x") {
		t.Fatal(p)
	}
	es, err := List(fc, home)
	if err != nil || len(es) != 2 || !es[0].Dir || es[1].Name != "hello.txt" || es[1].Size != 2 {
		t.Fatalf("%+v %v", es, err)
	}
	_ = fc.MkdirAll(filepath.Join(home, "a/b"))
	if err := Remove(fc, filepath.Join(home, "a"), false); err == nil {
		t.Fatal("non-empty folder removed without recursive")
	}
	if err := Remove(fc, filepath.Join(home, "a"), true); err != nil {
		t.Fatal(err)
	}
	if err := Remove(fc, "/", true); err == nil {
		t.Fatal("removed /")
	}
	if _, err := List(fc, filepath.Join(home, "nope")); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("friendly error: %v", err)
	}
}

func TestForwardLoopbackOnly(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "through the tunnel") }))
	defer backend.Close()
	_, bport, _ := net.SplitHostPort(strings.TrimPrefix(backend.URL, "http://"))
	s := sshtest.New(t)
	c, err := Dial(context.Background(), target(s), Auth{Password: "secret"}, Options{HostKeys: trusted(t, s)})
	if err != nil {
		t.Fatal(err)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	local := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	rule, err := ParseRule(fmt.Sprintf("%d:127.0.0.1:%s", local, bport))
	if err != nil {
		t.Fatal(err)
	}
	fs := NewForwards()
	released := false
	f, err := fs.Start(c, func() { released = true }, "srv", "Web", rule)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", local))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "through the tunnel" {
		t.Fatalf("%q", body)
	}
	if fs.List()[0].Conns != 1 {
		t.Fatal("conn count")
	}
	// Bound to loopback only.
	if addr := f.ln.Addr().(*net.TCPAddr); !addr.IP.IsLoopback() {
		t.Fatalf("listening on %v", addr)
	}
	fs.StopAll()
	if !released || len(fs.List()) != 0 {
		t.Fatal("not stopped")
	}
	if _, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", local)); err == nil {
		t.Fatal("still listening after stop")
	}
	for _, bad := range []string{"80:localhost:80", "8787:localhost:80", "5000", "5000:-oProxy:22", "5000:h:99999", "abc:h:1"} {
		if _, err := ParseRule(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if r, err := ParseRule("5432:5432"); err != nil || r.RemoteHost != "localhost" {
		t.Fatal(r, err)
	}
}

func TestKeysImportGenerate(t *testing.T) {
	kp, err := GenerateKey("my laptop")
	if err != nil || !strings.HasSuffix(kp.Public, " my-laptop") || !strings.HasPrefix(kp.Fingerprint, "SHA256:") {
		t.Fatal(kp, err)
	}
	back, err := ImportKey(kp.Private, "", "x")
	if err != nil || back.Fingerprint != kp.Fingerprint {
		t.Fatal(err)
	}
	if _, err := ImportKey("nonsense", "", ""); err == nil {
		t.Fatal("nonsense imported")
	}
	if _, err := CheckPublicLine("command=\"x\" " + kp.Public); err == nil {
		t.Fatal("options allowed")
	}
	if _, err := CheckPublicLine(kp.Public + "\nssh-rsa AAAA"); err == nil {
		t.Fatal("two keys allowed")
	}
}

// Installing a key twice leaves one line (runs the real script with sh).
func TestInstallKeyScriptIdempotent(t *testing.T) {
	home := t.TempDir()
	kp, _ := GenerateKey("k")
	run := func(script, in string) string {
		cmd := exec.Command("sh", "-c", script)
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
		cmd.Stdin = strings.NewReader(in)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v %s", err, out)
		}
		return string(out)
	}
	ak := filepath.Join(home, ".ssh", "authorized_keys")
	_ = os.MkdirAll(filepath.Dir(ak), 0o700)
	_ = os.WriteFile(ak, []byte("ssh-ed25519 AAAAexisting other"), 0o600) // no newline at the end
	for i := 0; i < 2; i++ {
		if out := run(InstallKeyCommand, kp.Public+"\n"); !strings.Contains(out, "ONISM-KEY-OK") {
			t.Fatal(out)
		}
	}
	b, _ := os.ReadFile(ak)
	if strings.Count(string(b), kp.Public) != 1 || !strings.HasPrefix(string(b), "ssh-ed25519 AAAAexisting other\n") {
		t.Fatalf("%q", b)
	}
	// The monitor key replaces an older monitor line and leaves the rest.
	line, _ := MonitorKeyLine(kp.Public)
	run(InstallMonitorKeyCommand, "old-line onism-monitor\n")
	run(InstallMonitorKeyCommand, line+"\n")
	b, _ = os.ReadFile(ak)
	if strings.Contains(string(b), "old-line") || strings.Count(string(b), "onism-monitor") != 1 || !strings.Contains(string(b), "AAAAexisting") {
		t.Fatalf("%q", b)
	}
	run(RemoveMonitorKeyCommand, "")
	b, _ = os.ReadFile(ak)
	if strings.Contains(string(b), "onism-monitor") || !strings.Contains(string(b), kp.Public) {
		t.Fatalf("%q", b)
	}
	if st, _ := os.Stat(ak); st.Mode().Perm() != 0o600 {
		t.Fatalf("perm %v", st.Mode())
	}
}

func TestParseProcesses(t *testing.T) {
	out := "noise from a login script\nONISM-PROCS-BEGIN\n100.00 5.0\n1 50 10\n200 1000 300\n300 10 400\n" +
		"---\n101.00 5.0\n1 50 10\n200 1050 300\n300 110 400\n400 5 9000\n" +
		"---\n100\n---\n4\n---\nMemTotal:       8000000 kB\n---\n" +
		"      1 systemd\n    200 Web Content\n    300 node\n    400 sh\n---\n" +
		"      1 root                             12000    5000 /sbin/init splash\n" +
		"    200 deploy                         2000000     900 /usr/lib/firefox/firefox -contentproc\n" +
		"    300 deploy                          400000      60 node server.js --port 3000\n" +
		"    400 deploy                            1000       1 sh -c echo ONISM-PROCS-BEGIN; cat\n" +
		"ONISM-PROCS-END\n"
	pl, err := ParseProcesses(out, 2)
	if err != nil {
		t.Fatal(err)
	}
	if pl.Cores != 4 || pl.Total != 3 || len(pl.Procs) != 2 {
		t.Fatalf("got %+v", pl)
	}
	p := pl.Procs[0]
	if p.PID != 300 || p.Name != "node" || p.CPU < 99 || p.CPU > 101 || p.Start != "400" || p.User != "deploy" || p.Cmd != "node server.js --port 3000" {
		t.Fatalf("first: %+v", p)
	}
	q := pl.Procs[1]
	if q.PID != 200 || q.Name != "Web Content" || q.CPU < 49 || q.CPU > 51 || q.Mem != 25 || q.RSS != 2000000*1024 {
		t.Fatalf("second: %+v", q)
	}
	if _, err := ParseProcesses("nothing useful", 5); err == nil {
		t.Fatal("no error for junk")
	}
}

func TestKillCommand(t *testing.T) {
	c, err := KillCommand(4242, "98765", false)
	if err != nil || !strings.Contains(c, "kill -TERM 4242") || !strings.Contains(c, `!= "98765"`) || !strings.Contains(c, "/proc/4242/stat") {
		t.Fatalf("got %q, %v", c, err)
	}
	if c, _ := KillCommand(4242, "98765", true); !strings.Contains(c, "kill -KILL 4242") {
		t.Fatalf("got %q", c)
	}
	for _, bad := range []struct {
		pid   int
		start string
	}{{1, "5"}, {0, "5"}, {-3, "5"}, {50, ""}, {50, "5; rm -rf /"}, {50, "$(id)"}} {
		if _, err := KillCommand(bad.pid, bad.start, false); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestParseReverseRule(t *testing.T) {
	r, err := ParseRule("R:8080:localhost:3000")
	if err != nil || !r.Reverse || r.RemotePort != 8080 || r.LocalHost != "localhost" || r.Local != 3000 || r.String() != "R:8080:localhost:3000" {
		t.Fatalf("got %+v, %v", r, err)
	}
	if r, err := ParseRule("r:9000:3000"); err != nil || r.LocalHost != "localhost" || r.String() != "R:9000:localhost:3000" {
		t.Fatalf("short form: %+v, %v", r, err)
	}
	if r, err := ParseRule("R:9000:192.168.1.20:80"); err != nil || r.LocalHost != "192.168.1.20" || r.Local != 80 {
		t.Fatalf("lan target: %+v, %v", r, err)
	}
	for _, bad := range []string{"R:80:localhost:3000", "R:8080:localhost:8787", "R:8080:127.0.0.1:8797", "R:8080:localhost:0", "R:x:localhost:1", "R:8080:-oProxy:1", "R:8080", "R:70000:localhost:1", "R:8080:a b:1"} {
		if _, err := ParseRule(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	// ONISM's own ports stay out of reach under every spelling of "this device"...
	for _, bad := range []string{"R:9000:0.0.0.0:8787", "R:9000:LOCALHOST:8787", "R:9000:localhost.:8787", "R:9000:[::ffff:127.0.0.1]:8787", "R:9000:[::]:8797", "R:9000:127.0.0.2:8787"} {
		if _, err := ParseRule(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	// ...and when a name only turns out to be this device as it connects.
	for addr, refused := range map[string]bool{"127.0.0.1:8787": true, "[::1]:8797": true, "0.0.0.0:8787": true, "127.0.0.1:3000": false, "192.168.1.20:8787": false} {
		if err := guardDial("tcp", addr, nil); (err != nil) != refused {
			t.Errorf("guardDial(%s) = %v, want refused=%v", addr, err, refused)
		}
	}
	// A local rule still reads and prints as before.
	if r, _ := ParseRule("5432:db.internal:5432"); r.Reverse || r.String() != "5432:db.internal:5432" {
		t.Fatalf("local: %+v", r)
	}
}

// Tailscale SSH holds a login until it is approved in a browser, and says
// so in its banner: Dial gives the link instead of a bare timeout.
func TestDialTellsATailscaleCheck(t *testing.T) {
	s := sshtest.New(t)
	s.HoldLogin = "# Tailscale SSH requires an additional check.\n# To authenticate, visit: https://login.tailscale.com/a/1a2b3c4d5e\n"
	hk := NewHostKeys(filepath.Join(t.TempDir(), "known_hosts"))
	tg := Target{Host: s.Host, Port: s.Port, User: s.User}
	start := time.Now()
	_, err := Dial(context.Background(), tg, Auth{Password: s.Password}, Options{HostKeys: hk, Pinned: KeyLine(s.HostKey), Timeout: 1500 * time.Millisecond})
	var ce *CheckError
	if !errors.As(err, &ce) {
		t.Fatalf("want a CheckError, got %v", err)
	}
	if ce.URL != "https://login.tailscale.com/a/1a2b3c4d5e" {
		t.Fatalf("link = %q", ce.URL)
	}
	if d := time.Since(start); d > time.Second { // told at once, not after the timeout
		t.Fatalf("took %s", d)
	}
	// A link to anywhere else in a banner is not offered.
	for _, b := range []string{"Tailscale check: https://evil.example/login.tailscale.com/a/x", "visit https://login.tailscale.com.evil.example/a/x (Tailscale)", "welcome, see https://login.tailscale.com/a/x"} {
		if u := tailscaleCheckURL(b); u != "" && b != "" && !strings.HasPrefix(b[strings.Index(b, u):], "https://login.tailscale.com/") {
			t.Fatalf("banner %q gave %q", b, u)
		}
	}
	if u := tailscaleCheckURL("Tailscale: https://login.tailscale.com.evil.example/a/x"); u != "" {
		t.Fatalf("a look-alike host was accepted: %q", u)
	}
	if u := tailscaleCheckURL("welcome, see https://login.tailscale.com/a/x"); u != "" {
		t.Fatalf("a banner that isn't Tailscale's gave a link: %q", u)
	}
}
