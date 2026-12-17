package monitor

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"vault/internal/sshx"
	"vault/internal/sshx/sshtest"
)

const fakeStats = `Welcome to the server!
ONISM-STATS-BEGIN
0.50 0.40 0.30 1/200 1234
---
MemTotal:        2000000 kB
MemFree:          100000 kB
MemAvailable:     500000 kB
SwapTotal:       1000000 kB
SwapFree:         900000 kB
---
3600.50 7000.00
---
cpu  100 0 100 800 0 0 0 0 0 0
cpu  150 0 150 850 0 0 0 0 0 0
---
Filesystem     1024-blocks     Used Available Capacity Mounted on
/dev/sda1         10000000  9500000    500000      95% /
tmpfs               100000        0    100000       0% /run
---
4
---
---
web-1
ONISM-STATS-END
`

func TestParseStatsIgnoresNoise(t *testing.T) {
	s, err := sshx.ParseStats(fakeStats)
	if err != nil {
		t.Fatal(err)
	}
	if s.Host != "web-1" || s.Cores != 4 || s.Load1 != 0.5 || s.MemPct != 75 || s.DiskPct != 95 || s.CPU != 66.7 || s.Uptime != 3600 || s.Battery != -1 {
		t.Fatalf("%+v", s)
	}
	if len(s.Disks) != 1 {
		t.Fatalf("tmpfs should be skipped: %+v", s.Disks)
	}
	if _, err := sshx.ParseStats("Permission denied"); err == nil {
		t.Fatal("garbage parsed")
	}
}

func TestMonitorKeyLine(t *testing.T) {
	kp, _ := sshx.GenerateKey("x")
	line, err := sshx.MonitorKeyLine(kp.Public)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(line, `no-port-forwarding,no-X11-forwarding,no-agent-forwarding,no-pty,no-user-rc,command="`) || !strings.HasSuffix(line, " onism-monitor") {
		t.Fatal(line)
	}
	if strings.Count(line, `"`) != 2 {
		t.Fatal("the stats command must not contain double quotes")
	}
	if _, err := sshx.MonitorKeyLine(`command="rm -rf /" ` + kp.Public); err == nil {
		t.Fatal("options accepted")
	}
}

func TestRunServersAlertsAndHistory(t *testing.T) {
	srv := sshtest.New(t)
	home := t.TempDir()
	priv, pub, err := EnsureKey(home)
	if err != nil {
		t.Fatal(err)
	}
	kp, _ := sshx.PublicOf(string(priv))
	if kp.Public == "" || !strings.HasSuffix(pub, "onism-monitor") {
		t.Fatalf("public %q", pub)
	}
	srv.AuthorizedKey = parsePub(t, pub)
	srv.Exec = func(cmd string, _ []byte) (string, int) { return fakeStats, 0 }
	hk := sshx.NewHostKeys(filepath.Join(home, "known_hosts"))
	down := sshtest.New(t)
	downAddr := down.Port
	down.Close()
	cfg := Config{Targets: []Target{
		{ID: "a", Title: "Web", Host: srv.Host, Port: srv.Port, User: srv.User, HostKey: sshx.KeyLine(srv.HostKey), Keyed: true},
		{ID: "b", Title: "Gone", Host: "127.0.0.1", Port: downAddr, User: "x"},
	}}
	if err := SaveConfig(home, cfg); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	r := &Runner{Home: home, Key: priv, HostKeys: hk, Now: func() time.Time { return now }}
	st, alerts, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a := st.Servers["a"]
	if !a.Up || a.Mode != "stats" || a.Stats == nil || a.Stats.DiskPct != 95 {
		t.Fatalf("a: %+v", a)
	}
	if b := st.Servers["b"]; b.Up || b.Fails != 1 || !strings.Contains(b.Error, "refused") {
		t.Fatalf("b: %+v", b)
	}
	if keys(alerts) != "disk:a" { // down needs two failures in a row
		t.Fatalf("alerts 1: %s", keys(alerts))
	}
	now = now.Add(2 * time.Minute)
	st, alerts, _ = r.Run(context.Background())
	if keys(alerts) != "down:b" { // disk only once a day
		t.Fatalf("alerts 2: %s", keys(alerts))
	}
	now = now.Add(2 * time.Minute)
	_, alerts, _ = r.Run(context.Background())
	if keys(alerts) != "" {
		t.Fatalf("down alerted twice: %s", keys(alerts))
	}
	if h := LoadState(home).History["a"]; len(h) != 3 || h[0].Disk != 95 {
		t.Fatalf("history: %+v", h)
	}
	// Removing a server forgets it.
	cfg.Targets = cfg.Targets[:1]
	_ = SaveConfig(home, cfg)
	st, _, _ = r.Run(context.Background())
	if _, ok := st.Servers["b"]; ok {
		t.Fatal("removed server kept")
	}
	// A wrong pinned key: identity-changed alert, not stats.
	cfg.Targets[0].HostKey = sshx.KeyLine(parsePub(t, pub))
	_ = SaveConfig(home, cfg)
	now = now.Add(time.Minute)
	st, alerts, _ = r.Run(context.Background())
	if !strings.Contains(st.Servers["a"].Error, "identity changed") || !strings.Contains(keys(alerts), "hostkey:a") {
		t.Fatalf("changed key: %+v %s", st.Servers["a"], keys(alerts))
	}
}

func TestPingOnly(t *testing.T) {
	srv := sshtest.New(t)
	home := t.TempDir()
	_ = SaveConfig(home, Config{Targets: []Target{{ID: "p", Title: "P", Host: srv.Host, Port: srv.Port, User: "x"}}})
	st, _, err := (&Runner{Home: home}).Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if p := st.Servers["p"]; !p.Up || p.Mode != "ping" || p.Stats != nil {
		t.Fatalf("%+v", p)
	}
}

func TestSitesAndDomainExpiry(t *testing.T) {
	var fail bool
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			w.WriteHeader(503)
		}
	}))
	defer site.Close()
	exp := time.Now().Add(10 * 24 * time.Hour).UTC().Format(time.RFC3339)
	rdapHits := 0
	rdap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rdapHits++
		if !strings.HasSuffix(r.URL.Path, "/example.com") {
			w.WriteHeader(404)
			return
		}
		fmt.Fprintf(w, `{"events":[{"eventAction":"registration","eventDate":"2020-01-01T00:00:00Z"},{"eventAction":"expiration","eventDate":%q}]}`, exp)
	}))
	defer rdap.Close()
	home := t.TempDir()
	// The test TLS server's certificate is for example.com; ask for it by that name.
	_ = SaveConfig(home, Config{Sites: []Site{{ID: "s", Title: "Shop", URL: site.URL}}})
	cl := site.Client()
	now := time.Now()
	r := &Runner{Home: home, HTTP: cl, RDAP: rdap.URL + "/domain/", Now: func() time.Time { return now }}
	st, alerts, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	s := st.Sites["s"]
	if !s.Up || s.Code != 200 || s.CertExpires.IsZero() {
		t.Fatalf("%+v", s)
	}
	if !s.DomainExpires.IsZero() { // 127.0.0.1 has no domain
		t.Fatalf("ip got a domain: %+v", s)
	}
	_ = alerts
	fail = true
	now = now.Add(time.Minute)
	_, _, _ = r.Run(context.Background())
	now = now.Add(time.Minute)
	st, alerts, _ = r.Run(context.Background())
	if !strings.Contains(keys(alerts), "sitedown:s") || st.Sites["s"].Error == "" {
		t.Fatalf("site down: %s %+v", keys(alerts), st.Sites["s"])
	}
	fail = false
	now = now.Add(time.Minute)
	_, alerts, _ = r.Run(context.Background())
	if !strings.Contains(keys(alerts), "siteup:s") {
		t.Fatalf("site up: %s", keys(alerts))
	}

	// Domain expiry from RDAP, with an alert under 30 days, checked once a day.
	got, err := domainExpiry(context.Background(), http.DefaultClient, rdap.URL+"/domain/", "www.example.com")
	if err != nil || got.Format(time.RFC3339) != exp {
		t.Fatalf("rdap: %v %v", got, err)
	}
	st2 := &State{Alerted: map[string]time.Time{}}
	al := siteAlerts(st2, &SiteStatus{ID: "x", Title: "X", Up: true, DomainExpires: got, CertExpires: time.Now().Add(48 * time.Hour)}, time.Now())
	if keys(al) != "cert:x,domain:x" || !al[0].Urgent {
		t.Fatalf("expiry alerts: %+v", al)
	}
}

func TestRegistrableDomain(t *testing.T) {
	for in, want := range map[string]string{"www.shop.acme.example": "acme.example", "acme.example": "acme.example", "x.example.com.bd": "example.com.bd",
		"sms.example": "sms.example", "localhost": "", "1.2.3.4": "", "a.b.co.uk": "b.co.uk", "foo.io": "foo.io"} {
		if got := RegistrableDomain(in); got != want {
			t.Errorf("%s: %q want %q", in, got, want)
		}
	}
}

func keys(as []Alert) string {
	var k []string
	for _, a := range as {
		k = append(k, a.Key)
	}
	return strings.Join(k, ",")
}

func parsePub(t *testing.T, line string) ssh.PublicKey {
	t.Helper()
	pk, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		t.Fatal(err)
	}
	return pk
}

func TestClaudeAlerts(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	st := &State{Alerted: map[string]time.Time{}}
	res := &ServerStatus{ID: "desktop", Title: "desktop", Up: true, Stats: &sshx.Stats{Claude: []sshx.ClaudeState{
		{Session: "s1", Event: "stop", Time: now.Unix() - 60, Cwd: "/w/shop", Last: "All tests pass.", Tmux: "claude-shop", Pane: "%1"},
		{Session: "s2", Event: "notify", Time: now.Unix() - 30, Cwd: "/w/blog", Message: "Claude needs your permission to use Bash", Pane: "%2"},
		{Session: "s3", Event: "working", Time: now.Unix()},
		{Session: "old", Event: "stop", Time: now.Unix() - 3600},
	}}}
	al := serverAlerts(st, res, Target{}.Limits(), nil, now)
	if keys(al) != "claude:desktop:s1,claude:desktop:s2" {
		t.Fatalf("%s", keys(al))
	}
	if al[0].Kind != "claude_done" || al[0].Body != "All tests pass." || al[0].Pane != "%1" || !strings.Contains(al[0].Title, "shop") {
		t.Fatalf("%+v", al[0])
	}
	if al[1].Kind != "claude_wait" || !al[1].Urgent || !strings.Contains(al[1].Body, "permission") {
		t.Fatalf("%+v", al[1])
	}
	if len(st.Claude) != 2 { // s1 and the old one go in the digest log
		t.Fatalf("log %+v", st.Claude)
	}
	if again := serverAlerts(st, res, Target{}.Limits(), nil, now.Add(time.Minute)); len(again) != 0 {
		t.Fatalf("alerted twice: %s", keys(again))
	}
	res.Stats.Claude[0].Time = now.Unix() + 100 // finished again
	if again := serverAlerts(st, res, Target{}.Limits(), nil, now.Add(2*time.Minute)); keys(again) != "claude:desktop:s1" {
		t.Fatalf("new event: %s", keys(again))
	}
}

func TestOwnAlertLimits(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	st := &State{Alerted: map[string]time.Time{}}
	res := func(cpu, mem, disk float64) *ServerStatus {
		return &ServerStatus{ID: "a", Title: "a", Up: true, Stats: &sshx.Stats{CPU: cpu, MemPct: mem, DiskPct: disk}}
	}
	// The usual limits: 85% disk and 80% memory are fine, and CPU never alerts.
	busy := []Sample{{Up: true, CPU: 99}, {Up: true, CPU: 99}, {Up: true, CPU: 99}}
	if al := serverAlerts(st, res(99, 80, 85), Target{}.Limits(), busy, now); len(al) != 0 {
		t.Fatalf("usual limits alerted: %s", keys(al))
	}
	// This server's own limits.
	own := Target{DiskAt: 80, MemAt: 75, CPUAt: 90}.Limits()
	if al := serverAlerts(st, res(99, 80, 85), own, busy, now); keys(al) != "disk:a,mem:a,cpu:a" {
		t.Fatalf("own limits: %s", keys(al))
	}
	// Not again the same day.
	if al := serverAlerts(st, res(99, 80, 85), own, busy, now.Add(time.Hour)); len(al) != 0 {
		t.Fatalf("alerted twice: %s", keys(al))
	}
	// A lower limit is a new alert at once.
	if al := serverAlerts(st, res(10, 10, 85), Target{DiskAt: 70, MemAt: 75}.Limits(), nil, now.Add(2*time.Hour)); keys(al) != "disk:a" {
		t.Fatalf("changed limit: %s", keys(al))
	}
	// One busy check, or a gap, isn't an alert.
	st2 := &State{Alerted: map[string]time.Time{}}
	for _, h := range [][]Sample{{{Up: true, CPU: 99}}, {{Up: true, CPU: 99}, {Up: true, CPU: 20}, {Up: true, CPU: 99}}, {{Up: true, CPU: 99}, {Up: false}, {Up: true, CPU: 99}}} {
		if al := serverAlerts(st2, res(99, 1, 1), own, h, now); len(al) != 0 {
			t.Fatalf("cpu alert for %v: %s", h, keys(al))
		}
	}
	// Turned off.
	off := Target{DiskAt: -1, MemAt: -1, CPUAt: -1}.Limits()
	if off != (Limits{}) {
		t.Fatalf("off: %+v", off)
	}
	if al := serverAlerts(st2, res(100, 100, 100), off, busy, now); len(al) != 0 {
		t.Fatalf("off alerted: %s", keys(al))
	}
	if d := (Target{}).Limits(); d.Disk != 90 || d.Mem != 92 || d.CPU != 0 {
		t.Fatalf("defaults: %+v", d)
	}
}

func TestLiveKeepsOneConnectionAndNoState(t *testing.T) {
	srv := sshtest.New(t)
	home := t.TempDir()
	priv, pub, err := EnsureKey(home)
	if err != nil {
		t.Fatal(err)
	}
	srv.AuthorizedKey = parsePub(t, pub)
	srv.Exec = func(cmd string, _ []byte) (string, int) { return fakeStats, 0 }
	cfg := Config{Targets: []Target{
		{ID: "a", Title: "Web", Host: srv.Host, Port: srv.Port, User: srv.User, HostKey: sshx.KeyLine(srv.HostKey), Keyed: true},
		{ID: "b", Title: "Other", Host: srv.Host, Port: srv.Port, User: srv.User, HostKey: sshx.KeyLine(srv.HostKey), Keyed: true},
	}}
	if err := SaveConfig(home, cfg); err != nil {
		t.Fatal(err)
	}
	pool := sshx.NewPool()
	defer pool.CloseAll()
	r := &Runner{Home: home, Key: priv, HostKeys: sshx.NewHostKeys(filepath.Join(home, "known_hosts")), Pool: pool}
	for i := 0; i < 3; i++ {
		res := r.Live(context.Background(), map[string]bool{"a": true})
		if len(res) != 1 || res[0].ID != "a" || !res[0].Up || res[0].Stats == nil || res[0].Stats.DiskPct != 95 || res[0].Checked.IsZero() {
			t.Fatalf("live %d: %+v", i, res)
		}
	}
	if n := srv.Logins.Load(); n != 1 {
		t.Fatalf("logged in %d times for three checks", n)
	}
	if all := r.Live(context.Background(), nil); len(all) != 2 || !all[1].Up {
		t.Fatalf("all: %+v", all)
	}
	if _, err := os.Stat(StatePath(home)); err == nil {
		t.Fatal("the live check wrote the state file")
	}
	// The server drops the connection: the next check logs in again.
	srv.Kick()
	time.Sleep(50 * time.Millisecond)
	if res := r.Live(context.Background(), map[string]bool{"a": true}); !res[0].Up || res[0].Stats == nil {
		t.Fatalf("after a dropped connection: %+v", res[0])
	}
}

// A server that refuses the monitor key is not asked again every few seconds
// (sshd would ban this address), until the user turns monitoring on again.
func TestLiveLeavesARefusingServerAlone(t *testing.T) {
	srv := sshtest.New(t)
	home := t.TempDir()
	priv, _, err := EnsureKey(home)
	if err != nil {
		t.Fatal(err)
	}
	// The server knows no key: every login fails.
	cfg := Config{Targets: []Target{{ID: "a", Title: "Web", Host: srv.Host, Port: srv.Port, User: srv.User, HostKey: sshx.KeyLine(srv.HostKey), Keyed: true}}}
	if err := SaveConfig(home, cfg); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	rest := &Rest{}
	r := &Runner{Home: home, Key: priv, HostKeys: sshx.NewHostKeys(filepath.Join(home, "known_hosts")), Pool: sshx.NewPool(), Rest: rest, Now: func() time.Time { return now }}
	defer r.Pool.CloseAll()
	first := r.Live(context.Background(), nil)
	if len(first) != 1 || !first[0].Up || first[0].Stats != nil || first[0].Error == "" {
		t.Fatalf("first: %+v", first[0])
	}
	tries := srv.Tries.Load()
	if tries == 0 {
		t.Fatal("the first check didn't try to log in")
	}
	for i := 0; i < 5; i++ {
		now = now.Add(4 * time.Second)
		if res := r.Live(context.Background(), nil); res[0].Error != first[0].Error || !res[0].Checked.Equal(first[0].Checked) {
			t.Fatalf("while resting: %+v", res[0])
		}
	}
	if n := srv.Tries.Load(); n != tries {
		t.Fatalf("knocked again while resting: %d tries, was %d", n, tries)
	}
	now = now.Add(3 * time.Minute)
	r.Live(context.Background(), nil)
	if n := srv.Tries.Load(); n == tries {
		t.Fatal("never tried again after the rest")
	}
	tries = srv.Tries.Load()
	rest.Clear("a") // monitoring turned on again
	r.Live(context.Background(), nil)
	if n := srv.Tries.Load(); n == tries {
		t.Fatal("Clear didn't end the rest")
	}
}

// A server that went quiet must not hold up the others, and isn't checked
// twice at once.
func TestLiveDoesNotWaitForAQuietServer(t *testing.T) {
	good, quiet := sshtest.New(t), sshtest.New(t)
	home := t.TempDir()
	priv, pub, err := EnsureKey(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []*sshtest.Server{good, quiet} {
		s.AuthorizedKey = parsePub(t, pub)
		s.Exec = func(cmd string, _ []byte) (string, int) { return fakeStats, 0 }
	}
	quiet.HoldChannels.Store(true)
	cfg := Config{Targets: []Target{
		{ID: "a", Title: "Good", Host: good.Host, Port: good.Port, User: good.User, HostKey: sshx.KeyLine(good.HostKey), Keyed: true},
		{ID: "b", Title: "Quiet", Host: quiet.Host, Port: quiet.Port, User: quiet.User, HostKey: sshx.KeyLine(quiet.HostKey), Keyed: true},
	}}
	if err := SaveConfig(home, cfg); err != nil {
		t.Fatal(err)
	}
	pool := sshx.NewPool()
	defer pool.CloseAll()
	r := &Runner{Home: home, Key: priv, HostKeys: sshx.NewHostKeys(filepath.Join(home, "known_hosts")), Pool: pool, Rest: &Rest{}, LiveWait: 400 * time.Millisecond}
	for i := 0; i < 2; i++ {
		start := time.Now()
		res := r.Live(context.Background(), nil)
		if d := time.Since(start); d > 3*time.Second {
			t.Fatalf("call %d waited %s for the quiet server", i, d)
		}
		if len(res) != 1 || res[0].ID != "a" || res[0].Stats == nil {
			t.Fatalf("call %d: want only the good server with stats, got %d results", i, len(res))
		}
	}
	if n := quiet.Tries.Load(); n != 1 {
		t.Fatalf("the quiet server was checked %d times at once, want 1", n)
	}
}

// A kept connection that died without a word (the phone slept, the network
// changed) is replaced at once: the server still gives its numbers and is
// not called down.
func TestLiveReplacesADeadKeptConnection(t *testing.T) {
	s := sshtest.New(t)
	home := t.TempDir()
	priv, pub, err := EnsureKey(home)
	if err != nil {
		t.Fatal(err)
	}
	s.AuthorizedKey = parsePub(t, pub)
	s.Exec = func(cmd string, _ []byte) (string, int) { return fakeStats, 0 }
	if err := SaveConfig(home, Config{Targets: []Target{{ID: "a", Title: "Box", Host: s.Host, Port: s.Port, User: s.User, HostKey: sshx.KeyLine(s.HostKey), Keyed: true}}}); err != nil {
		t.Fatal(err)
	}
	old := keptWait
	keptWait = 400 * time.Millisecond
	defer func() { keptWait = old }()
	pool := sshx.NewPool()
	defer pool.CloseAll()
	r := &Runner{Home: home, Key: priv, HostKeys: sshx.NewHostKeys(filepath.Join(home, "known_hosts")), Pool: pool, Rest: &Rest{}, LiveWait: 20 * time.Second}
	if res := r.Live(context.Background(), nil); len(res) != 1 || res[0].Stats == nil {
		t.Fatalf("first check: want stats, got %+v", res)
	}
	// The kept connection goes quiet; a new one would be answered.
	s.HoldChannels.Store(true)
	go func() { time.Sleep(200 * time.Millisecond); s.HoldChannels.Store(false) }()
	res := r.Live(context.Background(), nil)
	if len(res) != 1 || !res[0].Up || res[0].Stats == nil {
		t.Fatalf("after the kept connection died: want up with stats, got %+v", res)
	}
	if n := s.Logins.Load(); n != 2 {
		t.Fatalf("want one new connection (2 logins), got %d", n)
	}
}

// An answer that comes after Live has replied is given by the next call,
// without asking the server again.
func TestLiveKeepsALateAnswer(t *testing.T) {
	s := sshtest.New(t)
	home := t.TempDir()
	priv, pub, err := EnsureKey(home)
	if err != nil {
		t.Fatal(err)
	}
	s.AuthorizedKey = parsePub(t, pub)
	var asked atomic.Int32
	s.Exec = func(cmd string, _ []byte) (string, int) {
		asked.Add(1)
		time.Sleep(300 * time.Millisecond)
		return fakeStats, 0
	}
	if err := SaveConfig(home, Config{Targets: []Target{{ID: "a", Title: "Slow", Host: s.Host, Port: s.Port, User: s.User, HostKey: sshx.KeyLine(s.HostKey), Keyed: true}}}); err != nil {
		t.Fatal(err)
	}
	pool := sshx.NewPool()
	defer pool.CloseAll()
	r := &Runner{Home: home, Key: priv, HostKeys: sshx.NewHostKeys(filepath.Join(home, "known_hosts")), Pool: pool, Rest: &Rest{}, LiveWait: 50 * time.Millisecond}
	if res := r.Live(context.Background(), nil); len(res) != 0 {
		t.Fatalf("the slow server answered in time? %+v", res)
	}
	time.Sleep(800 * time.Millisecond)
	res := r.Live(context.Background(), nil)
	if len(res) != 1 || res[0].Stats == nil {
		t.Fatalf("want the late answer with stats, got %+v", res)
	}
	if n := asked.Load(); n != 1 {
		t.Fatalf("the server was asked %d times, want 1", n)
	}
}

// A server that answers but gives no numbers says why.
func TestNoStatsSaysWhy(t *testing.T) {
	s := sshtest.New(t)
	home := t.TempDir()
	priv, _, err := EnsureKey(home)
	if err != nil {
		t.Fatal(err)
	}
	// The key isn't on the server: refused.
	r := &Runner{Home: home, Key: priv, HostKeys: sshx.NewHostKeys(filepath.Join(home, "known_hosts"))}
	res := r.checkServer(context.Background(), Target{ID: "a", Host: s.Host, Port: s.Port, User: s.User, HostKey: sshx.KeyLine(s.HostKey), Keyed: true})
	if !res.Up || res.Stats != nil || res.NoStats == "" || res.Error == "" {
		t.Fatalf("refused key: want up, no stats, a reason and an error, got %+v", res)
	}
}

// Stats that fail once without the key being refused rest for seconds, not minutes.
func TestRestTellsAHiccupFromARefusal(t *testing.T) {
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	tg := Target{ID: "a", Host: "h", Port: 22, User: "u", Keyed: true}
	rs := &Rest{}
	rs.note(tg, &ServerStatus{ID: "a", Up: true, Mode: "stats"}, now) // no stats, no error
	if rs.held(tg, now.Add(9*time.Second)) == nil || rs.held(tg, now.Add(11*time.Second)) != nil {
		t.Fatal("a hiccup should rest for 10 s")
	}
	rs = &Rest{}
	rs.note(tg, &ServerStatus{ID: "a", Up: true, Mode: "stats", Error: "the monitor key isn't accepted any more"}, now)
	if rs.held(tg, now.Add(119*time.Second)) == nil || rs.held(tg, now.Add(121*time.Second)) != nil {
		t.Fatal("a refused key should rest for 2 minutes")
	}
}

func TestWebAlerts(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	st := &State{Alerted: map[string]time.Time{}}
	tg := Target{ID: "desktop", Title: "BIG DESKTOP", Host: "100.64.0.10"}
	stats := func(ws ...sshx.WebPort) *ServerStatus {
		return &ServerStatus{ID: "desktop", Title: "BIG DESKTOP", Up: true, Mode: "stats", Stats: &sshx.Stats{WebKnown: true, Web: ws}}
	}
	sys := sshx.WebPort{Port: 8080, Public: true}                                // a container: never
	front := sshx.WebPort{Port: 3000, Proc: "node", Dir: "~/shop", Public: true} // over Tailscale
	back := sshx.WebPort{Port: 5173, Proc: "node", Dir: "~/blog", Public: false} // through SSH
	if al := webAlerts(st, tg, stats(sys, front), now); len(al) != 0 {
		t.Fatalf("the first report alerted: %+v", al)
	}
	if al := webAlerts(st, tg, &ServerStatus{ID: "desktop", Mode: "stats"}, now); len(al) != 0 {
		t.Fatal("a check without numbers alerted")
	}
	al := webAlerts(st, tg, stats(sys, front, back), now.Add(time.Minute))
	if len(al) != 1 || al[0].Kind != "web_start" || al[0].Port != 5173 || al[0].URL != "" || !strings.Contains(al[0].Title, "blog :5173") {
		t.Fatalf("new localhost site: %+v", al)
	}
	webAlerts(st, tg, stats(sys), now.Add(2*time.Minute)) // both stop
	al = webAlerts(st, tg, stats(sys, front, back), now.Add(3*time.Minute))
	if len(al) != 1 || al[0].Port != 3000 || al[0].URL != "http://100.64.0.10:3000/" {
		t.Fatalf("restarted: only the one not alerted in six hours, with its address: %+v", al)
	}
	if al := webAlerts(st, tg, &ServerStatus{ID: "desktop", Mode: "self", Stats: &sshx.Stats{WebKnown: true, Web: []sshx.WebPort{{Port: 4000, Proc: "node", Dir: "~/x"}}}}, now.Add(4*time.Minute)); len(al) != 0 {
		t.Fatal("this computer's own sites alerted")
	}
}

// Claude Code sessions waiting for the user each carry up to 53 KB of their
// transcript, so a busy computer's answer is far over 64 KB. It must still be
// read, the websites at its end included; an answer that really is cut off
// is a hiccup, not a refused key.
func TestBigStatsAnswer(t *testing.T) {
	srv := sshtest.New(t)
	home := t.TempDir()
	priv, pub, err := EnsureKey(home)
	if err != nil {
		t.Fatal(err)
	}
	srv.AuthorizedKey = parsePub(t, pub)
	var big strings.Builder
	big.WriteString(strings.TrimSuffix(fakeStats, "ONISM-STATS-END\n") + "---\n")
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&big, `{"event":"notify","time":1,"tmux":"s%d","pane":"%%1","tail":"%s","payload":{"session_id":"s%d","cwd":"/w"}}`+"\n@@@\n", i, strings.Repeat("QUFB", 13334), i)
	}
	big.WriteString("---\n---\nArch\n@@@\nLinux 7\n---\n1\n---\n---\n---\n" +
		`LISTEN 0 511 0.0.0.0:3000 0.0.0.0:* users:(("node",pid=42,fd=20))` + "\n@@@\n42 /home/me/shop\n@@@\n/home/me\nONISM-STATS-END\n")
	answer := big.String()
	srv.Exec = func(string, []byte) (string, int) { return answer, 0 }
	tg := Target{ID: "a", Title: "Laptop", Host: srv.Host, Port: srv.Port, User: srv.User, HostKey: sshx.KeyLine(srv.HostKey), Keyed: true}
	r := &Runner{Home: home, Key: priv, HostKeys: sshx.NewHostKeys(filepath.Join(home, "known_hosts"))}
	pool := sshx.NewPool()
	defer pool.CloseAll()
	for _, p := range []*sshx.Pool{nil, pool} { // the timer's check, and the open page's
		r.Pool = p
		res := r.checkServer(context.Background(), tg)
		if res.Stats == nil || len(res.Stats.Claude) != 30 || len(res.Stats.Web) != 1 || res.Stats.Web[0].Port != 3000 {
			t.Fatalf("pool %v: a %d KB answer wasn't read: error %q, stats %v", p != nil, len(answer)>>10, res.Error, res.Stats != nil)
		}
	}
	answer = answer[:len(answer)/2]
	if res := r.checkServer(context.Background(), tg); !res.Up || res.Stats != nil || res.Error != "" || !strings.Contains(res.NoStats, "cut off") {
		t.Fatalf("a cut answer: %+v", res)
	}
	answer = "sh: stats: not found\n"
	if res := r.checkServer(context.Background(), tg); !res.Up || res.Stats != nil || res.Error == "" {
		t.Fatalf("no stats at all: %+v", res)
	}
}
