// Package monitor checks servers and websites without anything installed
// on them, and decides when to alert.
//
// Servers: a per-person "monitor key" that the server only lets run a fixed
// read-only stats command (sshx.MonitorKeyLine), so checks keep working
// while ONISM is locked. A server without it gets an up/down check (does
// SSH answer?). This computer reads its own stats directly.
//
// Websites: HTTP status and response time, the TLS certificate's expiry, and
// the domain's expiry (RDAP, once a day).
//
// Files in the vault home (0600): monitor.json (what to check; written by
// the app while unlocked) and monitor-state.json (results, 24 h history,
// what was already alerted).
package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"vault/internal/fsutil"
	"vault/internal/sshx"
)

// Target is a server to check.
type Target struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
	User    string `json:"user"`
	HostKey string `json:"hostkey,omitempty"`
	Keyed   bool   `json:"keyed"`            // the monitor key is on this server
	Claude  bool   `json:"claude,omitempty"` // watched for Claude Code
	// When to alert, in percent: 0 is the usual limit, -1 never.
	DiskAt int `json:"disk_at,omitempty"`
	MemAt  int `json:"mem_at,omitempty"`
	CPUAt  int `json:"cpu_at,omitempty"`
}

// Site is a website to check.
type Site struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Config is monitor.json.
type Config struct {
	Targets []Target  `json:"targets"`
	Sites   []Site    `json:"sites"`
	Updated time.Time `json:"updated"`
}

// Sample is one point of a server's history.
type Sample struct {
	T    int64   `json:"t"` // unix seconds
	Up   bool    `json:"up"`
	CPU  float64 `json:"cpu,omitempty"`
	Mem  float64 `json:"mem,omitempty"`
	Disk float64 `json:"disk,omitempty"`
	Load float64 `json:"load,omitempty"`
	Ms   int     `json:"ms,omitempty"`
}

// ServerStatus is a server's latest result.
type ServerStatus struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Up      bool      `json:"up"`
	Mode    string    `json:"mode"` // stats, ping, self
	Checked time.Time `json:"checked"`
	Since   time.Time `json:"since"` // when Up last changed
	Ms      int       `json:"ms"`
	Error   string    `json:"error,omitempty"`
	// NoStats: why a server that answers gave no numbers this time.
	NoStats string      `json:"no_stats,omitempty"`
	Stats   *sshx.Stats `json:"stats,omitempty"`
	Fails   int         `json:"fails"`
	Down    bool        `json:"down_alerted,omitempty"`
}

// SiteStatus is a website's latest result.
type SiteStatus struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	URL           string    `json:"url"`
	Up            bool      `json:"up"`
	Code          int       `json:"code"`
	Ms            int       `json:"ms"`
	Error         string    `json:"error,omitempty"`
	Checked       time.Time `json:"checked"`
	Since         time.Time `json:"since"`
	CertExpires   time.Time `json:"cert_expires,omitempty"`
	DomainExpires time.Time `json:"domain_expires,omitempty"`
	DomainChecked time.Time `json:"domain_checked,omitempty"`
	Fails         int       `json:"fails"`
	Down          bool      `json:"down_alerted,omitempty"`
}

// State is monitor-state.json.
type State struct {
	Servers map[string]*ServerStatus `json:"servers"`
	Sites   map[string]*SiteStatus   `json:"sites"`
	History map[string][]Sample      `json:"history"`
	Alerted map[string]time.Time     `json:"alerted"`
	Ran     time.Time                `json:"ran"`
	Claude  []ClaudeEvent            `json:"claude_log,omitempty"`
	// The website ports each server was last seen serving (for "started"
	// alerts); a server not in it hasn't reported websites yet.
	Web    map[string][]int `json:"web_seen,omitempty"`
	Digest string           `json:"digest_day,omitempty"` // the last day a digest was saved
	// What was alerted in the last 48 hours (the morning summary).
	Recent []Recent `json:"recent,omitempty"`
}

// Recent is one alert that went out, and when.
type Recent struct {
	Alert
	T int64 `json:"t"`
}

// KeepRecent adds alerts to st.Recent and drops those older than 48 hours.
func KeepRecent(st *State, alerts []Alert, now time.Time) {
	cut := now.Add(-48 * time.Hour).Unix()
	out := st.Recent[:0]
	for _, r := range st.Recent {
		if r.T >= cut {
			out = append(out, r)
		}
	}
	for _, a := range alerts {
		out = append(out, Recent{Alert: a, T: now.Unix()})
	}
	if len(out) > 400 {
		out = out[len(out)-400:]
	}
	st.Recent = out
}

// Alert is something to notify about.
type Alert struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Urgent bool   `json:"urgent"`
	// Claude alerts: where to answer (the phone's Reply / Allow / Deny).
	Kind   string `json:"kind,omitempty"` // claude_done, claude_wait
	Server string `json:"server,omitempty"`
	Tmux   string `json:"tmux,omitempty"`
	Pane   string `json:"pane,omitempty"`
	Cwd    string `json:"cwd,omitempty"`
	// web_start: the site's port, and its address when it opens straight
	// over the network (the phone's Open button); empty: through SSH.
	Port int    `json:"port,omitempty"`
	URL  string `json:"url,omitempty"`
}

// ClaudeEvent is a finished Claude task, kept two days for the digest.
type ClaudeEvent struct {
	Server string `json:"server"`
	Title  string `json:"title"`
	Time   int64  `json:"time"`
	Cwd    string `json:"cwd"`
	Last   string `json:"last"`
}

// The usual limits. The CPU alert is off unless a limit is chosen.
const (
	DefaultDiskAt = 90
	DefaultMemAt  = 92
)

// Limits are the percentages a server alerts at (0: no alert).
type Limits struct {
	Disk int `json:"disk"`
	Mem  int `json:"mem"`
	CPU  int `json:"cpu"`
}

// Limits: the target's own limits, or the usual ones.
func (t Target) Limits() Limits {
	pick := func(v, def int) int {
		switch {
		case v < 0:
			return 0
		case v == 0:
			return def
		case v > 100:
			return 100
		}
		return v
	}
	return Limits{Disk: pick(t.DiskAt, DefaultDiskAt), Mem: pick(t.MemAt, DefaultMemAt), CPU: pick(t.CPUAt, 0)}
}

func ConfigPath(home string) string { return filepath.Join(home, "monitor.json") }
func StatePath(home string) string  { return filepath.Join(home, "monitor-state.json") }
func KeyPath(home string) string    { return filepath.Join(home, "monitor_ed25519") }

func LoadConfig(home string) Config {
	var c Config
	if b, err := os.ReadFile(ConfigPath(home)); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

func SaveConfig(home string, c Config) error {
	b, _ := json.MarshalIndent(c, "", " ")
	return fsutil.WriteAtomic(ConfigPath(home), b, 0o600)
}

func LoadState(home string) State {
	s := State{}
	if b, err := os.ReadFile(StatePath(home)); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	if s.Servers == nil {
		s.Servers = map[string]*ServerStatus{}
	}
	if s.Sites == nil {
		s.Sites = map[string]*SiteStatus{}
	}
	if s.History == nil {
		s.History = map[string][]Sample{}
	}
	if s.Alerted == nil {
		s.Alerted = map[string]time.Time{}
	}
	return s
}

func SaveState(home string, s State) error {
	b, _ := json.Marshal(s)
	return fsutil.WriteAtomic(StatePath(home), b, 0o600)
}

// Runner checks everything once.
type Runner struct {
	Home     string
	Key      []byte // the monitor key (private, PEM); nil = up/down only
	Dial     sshx.DialFunc
	HTTP     *http.Client
	HostKeys *sshx.HostKeys
	Now      func() time.Time
	// IsSelf: is host this computer? Its stats are read directly.
	IsSelf func(host string) bool
	// RDAP base ("https://rdap.org/domain/"); "" skips domain checks.
	RDAP string
	// Only, if set, checks just these servers (and no websites): the
	// phone's quick Claude check.
	Only map[string]bool
	// Pool, if set, keeps the monitoring connections open between checks
	// (the live view asks every few seconds).
	Pool *sshx.Pool
	// Rest, if set, makes Live leave failing servers alone for a while.
	Rest *Rest
	// LiveWait: how long Live waits for slow servers before it answers
	// with the ones it has (4 s if not set).
	LiveWait time.Duration
}

// Run checks every server and site in parallel, updates the state file and
// returns what to alert about.
func (r *Runner) Run(ctx context.Context) (State, []Alert, error) {
	if r.Now == nil {
		r.Now = time.Now
	}
	cfg := LoadConfig(r.Home)
	st := LoadState(r.Home)
	now := r.Now()
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()

	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	srvRes := map[string]*ServerStatus{}
	siteRes := map[string]*SiteStatus{}
	if r.Only != nil {
		var ts []Target
		for _, t := range cfg.Targets {
			if r.Only[t.ID] {
				ts = append(ts, t)
			}
		}
		cfg.Targets, cfg.Sites = ts, nil
	}
	for _, t := range cfg.Targets {
		t := t
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res := r.checkServer(ctx, t)
			mu.Lock()
			srvRes[t.ID] = res
			mu.Unlock()
		}()
	}
	for _, s := range cfg.Sites {
		s := s
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			prev := st.Sites[s.ID]
			res := r.checkSite(ctx, s, prev)
			mu.Lock()
			siteRes[s.ID] = res
			mu.Unlock()
		}()
	}
	wg.Wait()

	var alerts []Alert
	keep := map[string]bool{}
	for _, t := range cfg.Targets {
		keep[t.ID] = true
		res := srvRes[t.ID]
		prev := st.Servers[t.ID]
		res.Checked = now
		res.Since = now
		if prev != nil {
			res.Down = prev.Down
			if prev.Up == res.Up && !prev.Since.IsZero() {
				res.Since = prev.Since
			}
			if !res.Up {
				res.Fails = prev.Fails + 1
			}
		} else if !res.Up {
			res.Fails = 1
		}
		smp := Sample{T: now.Unix(), Up: res.Up, Ms: res.Ms}
		if res.Stats != nil {
			smp.CPU, smp.Mem, smp.Disk, smp.Load = res.Stats.CPU, res.Stats.MemPct, res.Stats.DiskPct, res.Stats.Load1
		}
		st.History[t.ID] = trim(append(st.History[t.ID], smp), now)
		alerts = append(alerts, serverAlerts(&st, res, t.Limits(), st.History[t.ID], now)...)
		alerts = append(alerts, webAlerts(&st, t, res, now)...)
		st.Servers[t.ID] = res
	}
	for _, s := range cfg.Sites {
		keep["site:"+s.ID] = true
		res := siteRes[s.ID]
		prev := st.Sites[s.ID]
		res.Checked = now
		res.Since = now
		if prev != nil {
			res.Down = prev.Down
			if prev.Up == res.Up && !prev.Since.IsZero() {
				res.Since = prev.Since
			}
			if !res.Up {
				res.Fails = prev.Fails + 1
			}
		} else if !res.Up {
			res.Fails = 1
		}
		alerts = append(alerts, siteAlerts(&st, res, now)...)
		st.Sites[s.ID] = res
		st.History["site:"+s.ID] = trim(append(st.History["site:"+s.ID], Sample{T: now.Unix(), Up: res.Up, Ms: res.Ms}), now)
	}
	for id := range st.Servers { // removed from the list
		if !keep[id] && r.Only == nil {
			delete(st.Servers, id)
			delete(st.History, id)
			delete(st.Web, id)
		}
	}
	for id := range st.Sites {
		if !keep["site:"+id] && r.Only == nil {
			delete(st.Sites, id)
			delete(st.History, "site:"+id)
		}
	}
	for k, t := range st.Alerted {
		if now.Sub(t) > 7*24*time.Hour {
			delete(st.Alerted, k)
		}
	}
	st.Ran = now
	KeepRecent(&st, alerts, now)
	return st, alerts, SaveState(r.Home, st)
}

func trim(h []Sample, now time.Time) []Sample {
	cut := now.Add(-24 * time.Hour).Unix()
	i := 0
	for i < len(h) && h[i].T < cut {
		i++
	}
	h = h[i:]
	if len(h) > 1500 {
		h = h[len(h)-1500:]
	}
	return h
}

// once: alert about key at most every d.
func once(st *State, key string, d time.Duration, now time.Time) bool {
	if t, ok := st.Alerted[key]; ok && now.Sub(t) < d {
		return false
	}
	st.Alerted[key] = now
	return true
}

// limitKey: the once-a-day key of a limit alert. A changed limit is a new
// key, so it alerts again at once.
func limitKey(what, id string, limit, def int) string {
	if limit == def {
		return what + ":" + id
	}
	return what + ":" + id + ":" + fmt.Sprint(limit)
}

// busyFor: has the CPU been at or over limit for the last n checks?
func busyFor(hist []Sample, limit float64, n int) bool {
	if len(hist) < n {
		return false
	}
	for _, s := range hist[len(hist)-n:] {
		if !s.Up || s.CPU < limit {
			return false
		}
	}
	return true
}

func serverAlerts(st *State, res *ServerStatus, lim Limits, hist []Sample, now time.Time) []Alert {
	var out []Alert
	switch {
	case !res.Up && res.Fails >= 2 && !res.Down:
		res.Down = true
		out = append(out, Alert{Key: "down:" + res.ID, Title: res.Title + " is down", Body: firstLine(res.Error), Urgent: true})
	case res.Up && res.Down:
		res.Down = false
		out = append(out, Alert{Key: "up:" + res.ID, Title: res.Title + " is back up", Body: "It answers again."})
	}
	if strings.Contains(res.Error, "identity changed") && once(st, "hostkey:"+res.ID, 24*time.Hour, now) {
		out = append(out, Alert{Key: "hostkey:" + res.ID, Title: res.Title + ": identity changed", Body: "ONISM stopped checking it. Someone may be intercepting the connection.", Urgent: true})
	}
	if s := res.Stats; s != nil {
		if lim.Disk > 0 && s.DiskPct >= float64(lim.Disk) && once(st, limitKey("disk", res.ID, lim.Disk, DefaultDiskAt), 24*time.Hour, now) {
			out = append(out, Alert{Key: "disk:" + res.ID, Title: res.Title + ": disk " + pct(s.DiskPct) + " full", Body: "Free some space before it fills up."})
		}
		if lim.Mem > 0 && s.MemPct >= float64(lim.Mem) && once(st, limitKey("mem", res.ID, lim.Mem, DefaultMemAt), 24*time.Hour, now) {
			out = append(out, Alert{Key: "mem:" + res.ID, Title: res.Title + ": memory " + pct(s.MemPct) + " used", Body: "Something may be using too much memory."})
		}
		// A busy moment is normal: only three checks in a row count.
		if lim.CPU > 0 && busyFor(hist, float64(lim.CPU), 3) && once(st, limitKey("cpu", res.ID, lim.CPU, 0), 6*time.Hour, now) {
			out = append(out, Alert{Key: "cpu:" + res.ID, Title: res.Title + ": CPU " + pct(s.CPU) + " busy", Body: "It has been this busy for the last three checks."})
		}
		if s.Battery > 0 && s.Battery <= 15 && !s.Charging && once(st, "battery:"+res.ID, 3*time.Hour, now) {
			out = append(out, Alert{Key: "battery:" + res.ID, Title: res.Title + ": battery " + fmt.Sprint(s.Battery) + "%", Body: "Plug it in, or what's running on it will stop.", Urgent: true})
		}
	}
	if res.Stats != nil {
		out = append(out, claudeAlerts(st, res, now)...)
	}
	return out
}

// claudeAlerts: a Claude session finished or is waiting for you, since the
// last check. Old news (over 20 minutes) is recorded without alerting.
func claudeAlerts(st *State, res *ServerStatus, now time.Time) []Alert {
	var out []Alert
	for _, c := range res.Stats.Claude {
		if c.Event != "stop" && c.Event != "notify" {
			continue
		}
		key := "claude:" + res.ID + ":" + c.Session
		at := time.Unix(c.Time, 0)
		if prev, ok := st.Alerted[key]; ok && !at.After(prev) {
			continue
		}
		st.Alerted[key] = at
		where := baseName(c.Cwd)
		if c.Event == "stop" {
			st.Claude = append(st.Claude, ClaudeEvent{Server: res.ID, Title: res.Title, Time: c.Time, Cwd: c.Cwd, Last: c.Last})
		}
		if now.Sub(at) > 20*time.Minute {
			continue
		}
		a := Alert{Key: key, Server: res.ID, Tmux: c.Tmux, Pane: c.Pane, Cwd: c.Cwd}
		if c.Event == "stop" {
			a.Kind, a.Title, a.Body = "claude_done", "Claude finished · "+where+" · "+res.Title, firstNonEmpty(c.Last, "Done.")
		} else {
			a.Kind, a.Title, a.Body, a.Urgent = "claude_wait", "Claude needs you · "+where+" · "+res.Title, firstNonEmpty(c.Message, c.Last, "Waiting for your answer."), true
		}
		if r := []rune(a.Body); len(r) > 400 {
			a.Body = string(r[:400]) + "…"
		}
		out = append(out, a)
	}
	cut := now.Add(-48 * time.Hour).Unix()
	i := 0
	for i < len(st.Claude) && st.Claude[i].Time < cut {
		i++
	}
	st.Claude = st.Claude[i:]
	return out
}

// webAlerts: a website started on a server since the last check (a dev
// server someone, or Claude, ran in a project folder). Only the user's own
// programs in a folder under home count: not a container or a system
// service. The first report from a server is recorded without alerting, a
// check without numbers changes nothing, and the same site alerts at most
// every six hours (a dev server that restarts).
func webAlerts(st *State, t Target, res *ServerStatus, now time.Time) []Alert {
	s := res.Stats
	if s == nil || !s.WebKnown || res.Mode == "self" {
		return nil
	}
	if st.Web == nil {
		st.Web = map[string][]int{}
	}
	seen, known := st.Web[t.ID]
	ports := make([]int, 0, len(s.Web))
	for _, w := range s.Web {
		ports = append(ports, w.Port)
	}
	st.Web[t.ID] = ports
	if !known {
		return nil
	}
	was := map[int]bool{}
	for _, p := range seen {
		was[p] = true
	}
	var out []Alert
	for _, w := range s.Web {
		if was[w.Port] || w.Proc == "" || !strings.HasPrefix(w.Dir, "~/") {
			continue
		}
		key := "web:" + t.ID + ":" + strconv.Itoa(w.Port)
		if !once(st, key, 6*time.Hour, now) {
			continue
		}
		a := Alert{Key: key, Kind: "web_start", Server: t.ID, Port: w.Port, Cwd: w.Dir,
			Title: res.Title + " is serving " + baseName(w.Dir) + " :" + strconv.Itoa(w.Port)}
		if w.Public {
			host := w.Addr
			if host == "" {
				host = t.Host
			}
			if strings.Contains(host, ":") {
				host = "[" + host + "]"
			}
			scheme := "http"
			if w.Port == 443 || w.Port == 8443 {
				scheme = "https"
			}
			a.URL = scheme + "://" + host + ":" + strconv.Itoa(w.Port) + "/"
			a.Body = w.Proc + " in " + w.Dir + " · " + a.URL
		} else {
			a.Body = w.Proc + " in " + w.Dir + ", on localhost only: open it from its page in ONISM (through SSH)."
		}
		out = append(out, a)
	}
	return out
}

func baseName(p string) string {
	p = strings.TrimRight(p, "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	if p == "" {
		return "Claude"
	}
	return p
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func siteAlerts(st *State, res *SiteStatus, now time.Time) []Alert {
	var out []Alert
	switch {
	case !res.Up && res.Fails >= 2 && !res.Down:
		res.Down = true
		out = append(out, Alert{Key: "sitedown:" + res.ID, Title: res.Title + " is down", Body: firstLine(res.Error), Urgent: true})
	case res.Up && res.Down:
		res.Down = false
		out = append(out, Alert{Key: "siteup:" + res.ID, Title: res.Title + " is back up", Body: "The website answers again."})
	}
	if !res.CertExpires.IsZero() {
		if d := res.CertExpires.Sub(now); d < 14*24*time.Hour && once(st, "cert:"+res.ID, 24*time.Hour, now) {
			out = append(out, Alert{Key: "cert:" + res.ID, Title: res.Title + ": SSL certificate " + inDays(d), Body: "Renew it, or visitors will see a security warning.", Urgent: d < 3*24*time.Hour})
		}
	}
	if !res.DomainExpires.IsZero() {
		if d := res.DomainExpires.Sub(now); d < 30*24*time.Hour && once(st, "domain:"+res.ID, 24*time.Hour, now) {
			out = append(out, Alert{Key: "domain:" + res.ID, Title: res.Title + ": domain " + inDays(d), Body: "Renew the domain, or the website and email stop working.", Urgent: d < 7*24*time.Hour})
		}
	}
	return out
}

func inDays(d time.Duration) string {
	days := int(d.Hours() / 24)
	switch {
	case d < 0:
		return "has expired"
	case days == 0:
		return "expires today"
	case days == 1:
		return "expires tomorrow"
	}
	return fmt.Sprintf("expires in %d days", days)
}

func pct(f float64) string { return fmt.Sprintf("%.0f%%", f) }

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

// ---------- servers ----------

// keptWait: how long a kept connection gets to give the stats before a new
// one is made (the stats take about a second).
var keptWait = 6 * time.Second

// statsMax is the longest stats answer read. Most of it is Claude Code's
// sessions: up to 30 files of up to 120 KB (claude.go, stats.go).
const statsMax = 4 << 20

func (r *Runner) checkServer(ctx context.Context, t Target) *ServerStatus {
	res := &ServerStatus{ID: t.ID, Title: t.Title}
	start := time.Now()
	// This computer: its own sshd port (a forwarded port on localhost is a VM or container).
	if r.IsSelf != nil && (t.Port == 0 || t.Port == 22) && r.IsSelf(t.Host) {
		res.Mode = "self"
		out, err := exec.CommandContext(ctx, "sh", "-c", sshx.StatsCommand).Output()
		if err == nil {
			if s, err := sshx.ParseStats(string(out)); err == nil {
				res.Up, res.Stats = true, &s
			}
		}
		if !res.Up {
			res.Error = "couldn't read this computer's stats"
		}
		res.Ms = int(time.Since(start).Milliseconds())
		return res
	}
	target := sshx.Target{Host: t.Host, Port: t.Port, User: t.User}
	if t.Keyed && len(r.Key) > 0 && r.HostKeys != nil {
		res.Mode = "stats"
		// A connection made for one check needs no keepalives; one kept in
		// the pool does, or a link that died silently is never noticed.
		keep := time.Duration(-1)
		if r.Pool != nil {
			keep = 0
		}
		dial := func(ctx context.Context) (*ssh.Client, error) {
			return sshx.Dial(ctx, target, sshx.Auth{Keys: [][]byte{r.Key}}, sshx.Options{Dial: r.Dial, HostKeys: r.HostKeys, Pinned: t.HostKey, Keepalive: keep, Timeout: 15 * time.Second})
		}
		var out []byte
		var err error
		ver := "" // the server's SSH software, once connected
		if r.Pool != nil {
			// Key and address in the name: a changed server gets a new connection.
			name := "mon:" + t.ID + ":" + t.User + "@" + t.Host + ":" + fmt.Sprint(t.Port)
			ask := func(limit time.Duration) ([]byte, error) {
				c, release, err := r.Pool.Get(ctx, name, dial)
				if err != nil {
					return nil, err
				}
				ver = string(c.ServerVersion())
				out, _, err := sshx.Exec(ctx, c, "stats", nil, statsMax, limit)
				release()
				if err != nil {
					r.Pool.Drop(name) // a broken connection isn't kept
				}
				return out, err
			}
			if r.Pool.Has(name) {
				// A kept connection may have died without a word (the phone
				// slept, the network changed): it gets a short time, and
				// then a new connection is made at once. The server isn't
				// called down or left without numbers for that.
				if out, err = ask(keptWait); err != nil {
					start = time.Now()
					out, err = ask(12 * time.Second)
				}
			} else {
				out, err = ask(20 * time.Second)
			}
			defer func() {
				if !res.Up || res.Stats == nil {
					r.Pool.Drop(name)
				}
			}()
		} else {
			var c *ssh.Client
			if c, err = dial(ctx); err == nil {
				ver = string(c.ServerVersion())
				out, _, err = sshx.Exec(ctx, c, "stats", nil, statsMax, 20*time.Second)
				c.Close()
			}
		}
		if err == nil {
			res.Ms = int(time.Since(start).Milliseconds())
			if s, perr := sshx.ParseStats(string(out)); perr == nil {
				res.Up, res.Stats = true, &s
				return res
			}
			if strings.Contains(string(out), "ONISM-STATS-BEGIN") {
				// The key works; this answer just didn't come whole.
				res.Up, res.NoStats = true, "its answer was cut off"
				return res
			}
			res.Up, res.Error = true, "it answers, but the monitor key doesn't give stats any more: turn monitoring on again"
			if strings.Contains(strings.ToLower(ver), "tailscale") {
				// Tailscale SSH answers on this address instead of the
				// computer's own SSH server, and it ignores the
				// read-only key's fixed command.
				res.Error = "it answers with Tailscale SSH, which doesn't keep ONISM's monitor key to its stats: turn Tailscale SSH off on that computer (tailscale set --ssh=false), then turn monitoring on again"
			}
			res.NoStats = res.Error
			return res
		}
		var ch *sshx.ChangedHostError
		var ae *sshx.AuthError
		switch {
		case errors.As(err, &ch):
			res.Error = ch.Error()
			return res
		case errors.As(err, &ae):
			// The key was removed from the server: it still answers.
			res.Up, res.Error = true, "the monitor key isn't accepted any more: turn monitoring on again"
			res.NoStats = res.Error
			return res
		}
		res.Error = err.Error()
		// fall through to a plain check, which tells down from refused
	}
	if res.Mode == "" {
		res.Mode = "ping"
	}
	// The plain check gets its own time: the stats try may have used up ctx.
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	ms, err := pingSSH(pctx, r.Dial, target)
	res.Ms = ms
	if err != nil {
		res.Up, res.Error = false, err.Error()
		return res
	}
	res.Up = true
	if res.Mode == "stats" {
		// It answers; only the numbers didn't come this time. Why is kept.
		res.NoStats, res.Error = firstLine(res.Error), ""
	}
	return res
}

// Rest remembers the servers whose last live check failed, so a page that
// asks every few seconds doesn't knock on a dead or refusing server each
// time: sshd bans an address after repeated failed logins, which would lock
// the user's own terminals out too. A failed server is left alone for 10 s,
// then twice as long each time up to 5 minutes; one that refuses the monitor
// key starts at 2 minutes. Until then Live gives the last answer again.
type Rest struct {
	mu   sync.Mutex
	m    map[string]*rested
	busy map[string]bool // being checked right now
	late map[string]*ServerStatus
}

// keep holds an answer that came after Live had already replied (a slow
// link, a first connection), so the next call gives it instead of asking
// the server again and perhaps being too late again.
func (rs *Rest) keep(t Target, res *ServerStatus) {
	if rs == nil {
		return
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.late == nil {
		rs.late = map[string]*ServerStatus{}
	}
	cp := *res
	rs.late[restKey(t)] = &cp
}

// kept gives such an answer once, while it is still fresh.
func (rs *Rest) kept(t Target, now time.Time) *ServerStatus {
	if rs == nil {
		return nil
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	k := restKey(t)
	res := rs.late[k]
	delete(rs.late, k)
	if res == nil || now.Sub(res.Checked) > 15*time.Second {
		return nil
	}
	return res
}

// begin marks a server as being checked; false: a check is already going.
func (rs *Rest) begin(t Target) bool {
	if rs == nil {
		return true
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	k := restKey(t)
	if rs.busy[k] {
		return false
	}
	if rs.busy == nil {
		rs.busy = map[string]bool{}
	}
	rs.busy[k] = true
	return true
}

func (rs *Rest) end(t Target) {
	if rs == nil {
		return
	}
	rs.mu.Lock()
	delete(rs.busy, restKey(t))
	rs.mu.Unlock()
}

type rested struct {
	until time.Time
	wait  time.Duration
	last  ServerStatus
}

func restKey(t Target) string {
	return t.ID + "|" + t.User + "@" + t.Host + ":" + fmt.Sprint(t.Port)
}

// held gives the last answer of a server that is being left alone, or nil.
func (rs *Rest) held(t Target, now time.Time) *ServerStatus {
	if rs == nil {
		return nil
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	e := rs.m[restKey(t)]
	if e == nil || !now.Before(e.until) {
		return nil
	}
	cp := e.last
	return &cp
}

// note records a live check: a failure starts or lengthens the rest.
func (rs *Rest) note(t Target, res *ServerStatus, now time.Time) {
	if rs == nil {
		return
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	k := restKey(t)
	// Up but without stats: the key was refused (an error says so), or the
	// stats didn't come this once (a timeout, a dropped connection) and only
	// the plain check answered. Both rest; only a refusal rests long.
	noStats := res.Up && t.Keyed && res.Mode == "stats" && res.Stats == nil
	refused := noStats && res.Error != ""
	if res.Up && !noStats {
		delete(rs.m, k)
		return
	}
	if rs.m == nil {
		rs.m = map[string]*rested{}
	}
	e := rs.m[k]
	if e == nil {
		e = &rested{wait: 5 * time.Second}
		rs.m[k] = e
	}
	e.wait *= 2
	if refused && e.wait < 2*time.Minute {
		e.wait = 2 * time.Minute
	}
	if e.wait > 5*time.Minute {
		e.wait = 5 * time.Minute
	}
	e.until, e.last = now.Add(e.wait), *res
}

// Clear forgets every rest (id empty) or one server's: after the user asks
// for a check, or turns monitoring on again.
func (rs *Rest) Clear(id string) {
	if rs == nil {
		return
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	for k := range rs.m {
		if id == "" || strings.HasPrefix(k, id+"|") {
			delete(rs.m, k)
		}
	}
	for k := range rs.late {
		if id == "" || strings.HasPrefix(k, id+"|") {
			delete(rs.late, k)
		}
	}
}

// Live checks the servers now (ids: only these; nil: all) and returns what
// it finds, without touching the saved state: no history, no alerts. The
// page asks this every few seconds while the overview is open.
func (r *Runner) Live(ctx context.Context, ids map[string]bool) []*ServerStatus {
	if r.Now == nil {
		r.Now = time.Now
	}
	cfg := LoadConfig(r.Home)
	st := LoadState(r.Home)
	wait := r.LiveWait
	if wait <= 0 {
		wait = 4 * time.Second
	}
	var ts []Target
	for _, t := range cfg.Targets {
		if ids == nil || ids[t.ID] {
			ts = append(ts, t)
		}
	}
	// One slow or dead server must not hold up the others: Live answers
	// after a few seconds with the servers it has, and a check still going
	// finishes on its own (its answer is there for the next call; until
	// then that server isn't checked a second time).
	var mu sync.Mutex
	closed := false
	out := make([]*ServerStatus, len(ts))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, t := range ts {
		if late := r.Rest.kept(t, r.Now()); late != nil {
			out[i] = late
			continue
		}
		if last := r.Rest.held(t, r.Now()); last != nil {
			out[i] = last
			continue
		}
		if !r.Rest.begin(t) {
			continue
		}
		i, t := i, t
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer r.Rest.end(t)
			sem <- struct{}{}
			defer func() { <-sem }()
			cctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			res := r.checkServer(cctx, t)
			res.Checked = r.Now()
			res.Since = res.Checked
			r.Rest.note(t, res, res.Checked)
			if prev := st.Servers[t.ID]; prev != nil {
				res.Fails, res.Down = prev.Fails, prev.Down
				if prev.Up == res.Up && !prev.Since.IsZero() {
					res.Since = prev.Since
				}
			}
			mu.Lock()
			if !closed {
				out[i] = res
			} else {
				r.Rest.keep(t, res)
			}
			mu.Unlock()
		}()
	}
	all := make(chan struct{})
	go func() { wg.Wait(); close(all) }()
	limit := time.NewTimer(wait)
	defer limit.Stop()
	select {
	case <-all:
	case <-limit.C:
	case <-ctx.Done():
	}
	mu.Lock()
	defer mu.Unlock()
	closed = true
	res := make([]*ServerStatus, 0, len(out))
	for _, s := range out {
		if s != nil {
			res = append(res, s)
		}
	}
	return res
}

// pingSSH: does an SSH server answer at target? (Connect and read its banner.)
func pingSSH(ctx context.Context, dial sshx.DialFunc, t sshx.Target) (int, error) {
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	start := time.Now()
	c, err := dial(ctx, "tcp", t.Addr())
	if err != nil {
		var dnsErr *net.DNSError
		switch {
		case errors.As(err, &dnsErr):
			return 0, fmt.Errorf("can't find %s", t.Host)
		case strings.Contains(err.Error(), "refused"):
			return 0, fmt.Errorf("%s refused the connection (SSH not running?)", t.Addr())
		}
		return 0, fmt.Errorf("%s doesn't answer", t.Addr())
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(8 * time.Second))
	buf := make([]byte, 64)
	n, _ := c.Read(buf)
	ms := int(time.Since(start).Milliseconds())
	if !strings.HasPrefix(string(buf[:n]), "SSH-") {
		return ms, fmt.Errorf("%s answers, but not with SSH", t.Addr())
	}
	return ms, nil
}

// ---------- websites ----------

func (r *Runner) checkSite(ctx context.Context, s Site, prev *SiteStatus) *SiteStatus {
	res := &SiteStatus{ID: s.ID, Title: s.Title, URL: s.URL}
	if prev != nil {
		res.DomainExpires, res.DomainChecked = prev.DomainExpires, prev.DomainChecked
	}
	u, err := url.Parse(s.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		res.Error = "not a web address"
		return res
	}
	cl := r.HTTP
	if cl == nil {
		cl = &http.Client{Timeout: 20 * time.Second}
	}
	rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(rctx, http.MethodGet, s.URL, nil)
	req.Header.Set("User-Agent", "onism-uptime-check")
	start := time.Now()
	resp, err := cl.Do(req)
	res.Ms = int(time.Since(start).Milliseconds())
	if err != nil {
		res.Error = siteErr(err)
	} else {
		resp.Body.Close()
		res.Code = resp.StatusCode
		res.Up = resp.StatusCode < 500
		if !res.Up {
			res.Error = fmt.Sprintf("the website answers with error %d", resp.StatusCode)
		}
		if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
			res.CertExpires = resp.TLS.PeerCertificates[0].NotAfter
		}
	}
	if r.RDAP != "" && time.Since(res.DomainChecked) > 24*time.Hour {
		if exp, err := domainExpiry(ctx, cl, r.RDAP, u.Hostname()); err == nil {
			res.DomainExpires = exp
			res.DomainChecked = time.Now()
		} else if errors.Is(err, errNoRDAP) {
			res.DomainChecked = time.Now() // try again tomorrow
		}
	}
	return res
}

func siteErr(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "certificate"):
		return "SSL problem: " + lastPart(s)
	case strings.Contains(s, "no such host"):
		return "the domain doesn't resolve"
	case strings.Contains(s, "deadline") || strings.Contains(s, "timeout"):
		return "no answer within 20 seconds"
	case strings.Contains(s, "refused"):
		return "the server refused the connection"
	}
	return lastPart(s)
}

func lastPart(s string) string {
	if i := strings.LastIndex(s, ": "); i >= 0 {
		return s[i+2:]
	}
	return s
}

var errNoRDAP = errors.New("no RDAP data")

// RegistrableDomain: "www.shop.acme.example" → "acme.example"; "x.example.com.bd" → "example.com.bd".
func RegistrableDomain(host string) string {
	labels := strings.Split(strings.Trim(strings.ToLower(host), "."), ".")
	if len(labels) < 2 || net.ParseIP(host) != nil {
		return ""
	}
	n := 2
	if len(labels) >= 3 && len(labels[len(labels)-1]) == 2 {
		switch labels[len(labels)-2] {
		case "com", "co", "org", "net", "ac", "gov", "edu", "or", "ne", "go", "mil":
			n = 3
		}
	}
	return strings.Join(labels[len(labels)-n:], ".")
}

// DomainExpiry asks the registry data (RDAP at base) when host's domain ends.
func DomainExpiry(ctx context.Context, cl *http.Client, base, host string) (time.Time, error) {
	if cl == nil {
		cl = &http.Client{Timeout: 20 * time.Second}
	}
	return domainExpiry(ctx, cl, base, host)
}

func domainExpiry(ctx context.Context, cl *http.Client, base, host string) (time.Time, error) {
	d := RegistrableDomain(host)
	if d == "" {
		return time.Time{}, errNoRDAP
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+url.PathEscape(d), nil)
	req.Header.Set("Accept", "application/rdap+json")
	resp, err := cl.Do(req)
	if err != nil {
		return time.Time{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return time.Time{}, errNoRDAP
	}
	if resp.StatusCode != 200 {
		return time.Time{}, fmt.Errorf("rdap %d", resp.StatusCode)
	}
	var body struct {
		Events []struct {
			Action string `json:"eventAction"`
			Date   string `json:"eventDate"`
		} `json:"events"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(&body); err != nil {
		return time.Time{}, errNoRDAP
	}
	for _, e := range body.Events {
		if e.Action == "expiration" {
			if t, err := time.Parse(time.RFC3339, e.Date); err == nil {
				return t, nil
			}
		}
	}
	return time.Time{}, errNoRDAP
}

// ---------- the monitor key ----------

// EnsureKey returns this vault's monitor key, creating it if needed.
// Private: written to monitor_ed25519 (0600) so checks work while locked.
func EnsureKey(home string) (private []byte, public string, err error) {
	p := KeyPath(home)
	if b, err := os.ReadFile(p); err == nil {
		if kp, err := sshx.PublicOf(string(b)); err == nil {
			return b, kp.Public, nil
		}
	}
	kp, err := sshx.GenerateKey(sshx.MonitorKeyComment)
	if err != nil {
		return nil, "", err
	}
	if err := fsutil.WriteAtomic(p, []byte(kp.Private), 0o600); err != nil {
		return nil, "", err
	}
	return []byte(kp.Private), kp.Public, nil
}

// SetKey writes a monitor key shared from another device (it lives in the
// vault so one key works from every device).
func SetKey(home string, private string) error {
	if _, err := ssh.ParsePrivateKey([]byte(private)); err != nil {
		return err
	}
	if b, err := os.ReadFile(KeyPath(home)); err == nil && string(b) == private {
		return nil
	}
	return fsutil.WriteAtomic(KeyPath(home), []byte(private), 0o600)
}

// Sorted returns the statuses in config order.
func Sorted(cfg Config, st State) ([]*ServerStatus, []*SiteStatus) {
	var srv []*ServerStatus
	for _, t := range cfg.Targets {
		if s := st.Servers[t.ID]; s != nil {
			srv = append(srv, s)
		}
	}
	var sites []*SiteStatus
	for _, s := range cfg.Sites {
		if x := st.Sites[s.ID]; x != nil {
			sites = append(sites, x)
		}
	}
	sort.SliceStable(srv, func(i, j int) bool { return !srv[i].Up && srv[j].Up })
	return srv, sites
}
