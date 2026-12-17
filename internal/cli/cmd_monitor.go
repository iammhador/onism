package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"vault/internal/entry"
	"vault/internal/keys"
	"vault/internal/monitor"
	"vault/internal/remote"
	"vault/internal/sshx"
	"vault/internal/store"
)

// Monitoring (Servers tab, `onism monitor`). Which servers and websites to
// check comes from the vault (a server's monitor field, a login or link's
// watch field) and is copied to monitor.json whenever ONISM is unlocked, so
// the checks (a timer on the laptop, a job on the phone) work while locked.

const monitorKeyTag = "onism-monitor"

// peekViews: the items, if the default group is unlocked, without
// extending its timeout (for timers and background checks).
func (a *App) peekViews() ([]*store.View, bool) {
	def := a.defaultGroup()
	gmk, err := a.cache.Peek(def)
	if err != nil {
		return nil, false
	}
	wss, err := keys.LoadWorkspaces(a.Home, def, gmk)
	if err != nil {
		return nil, false
	}
	st, err := a.store()
	if err != nil {
		return nil, false
	}
	ents, _, err := st.Load(wss)
	if err != nil {
		return nil, false
	}
	return live(store.Materialize(ents)), true
}

func fieldVal(v *store.View, k string) string {
	if f, ok := v.Field(k); ok {
		return strings.TrimSpace(f.V)
	}
	return ""
}

// watchURL: the address a login or link is watched at.
func watchURL(v *store.View) string {
	for _, k := range []string{"url", "uri", "link", "website"} {
		if u := fieldVal(v, k); u != "" {
			if !strings.Contains(u, "://") {
				u = "https://" + u
			}
			if p, err := url.Parse(u); err == nil && (p.Scheme == "https" || p.Scheme == "http") && p.Host != "" {
				return u
			}
		}
	}
	return ""
}

// alertAt reads an alert limit field: a percentage, "off" (-1), or
// anything else for the usual limit (0).
func alertAt(v string) int {
	v = strings.TrimSpace(v)
	if v == "off" {
		return -1
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 100 {
		return n
	}
	return 0
}

// monitorConfigFrom: what to check, from the items.
func monitorConfigFrom(vs []*store.View) monitor.Config {
	cfg := monitor.Config{Targets: []monitor.Target{}, Sites: []monitor.Site{}}
	for _, v := range active(vs) {
		switch {
		case v.Type == "server" && fieldVal(v, "monitor") != "off":
			t, err := sshTargetOf(v)
			if err != nil {
				continue
			}
			cfg.Targets = append(cfg.Targets, monitor.Target{ID: v.ID, Title: v.Title, Host: strings.Trim(t.Host, "[]"), Port: t.Port, User: t.User,
				HostKey: fieldVal(v, "hostkey"), Keyed: fieldVal(v, "monitor") == "on", Claude: fieldVal(v, "claude") == "on",
				DiskAt: alertAt(fieldVal(v, "alert_disk")), MemAt: alertAt(fieldVal(v, "alert_mem")), CPUAt: alertAt(fieldVal(v, "alert_cpu"))})
		case (v.Type == "login" || v.Type == "link") && fieldVal(v, "watch") == "on":
			if u := watchURL(v); u != "" {
				cfg.Sites = append(cfg.Sites, monitor.Site{ID: v.ID, Title: v.Title, URL: u})
			}
		}
	}
	return cfg
}

// claudeServers: the servers watched for Claude (from monitor.json's
// companion list, kept while unlocked).
func (a *App) claudeServers() []string {
	cfg := monitor.LoadConfig(a.Home)
	out := []string{}
	for _, t := range cfg.Targets {
		if t.Claude {
			out = append(out, t.ID)
		}
	}
	return out
}

// monitorKeyItem: the vault's shared monitor key (oldest wins if two
// devices made one at once).
func monitorKeyItem(vs []*store.View) *store.View {
	var best *store.View
	for _, v := range active(vs) {
		if v.Type != "sshkey" {
			continue
		}
		for _, t := range v.Tags {
			if t == monitorKeyTag && (best == nil || v.ID < best.ID) {
				best = v
			}
		}
	}
	return best
}

// refreshMonitor copies the check list (and the shared monitor key) out of
// the unlocked vault.
func (a *App) refreshMonitor(vs []*store.View) {
	cfg := monitorConfigFrom(vs)
	cfg.Updated = a.now()
	old := monitor.LoadConfig(a.Home)
	ob, _ := json.Marshal(old.Targets)
	nb, _ := json.Marshal(cfg.Targets)
	os1, _ := json.Marshal(old.Sites)
	ns1, _ := json.Marshal(cfg.Sites)
	if string(ob) != string(nb) || string(os1) != string(ns1) {
		_ = monitor.SaveConfig(a.Home, cfg)
	}
	if k := monitorKeyItem(vs); k != nil {
		if f, ok := k.Field("private_key"); ok && f.V != "" {
			_ = monitor.SetKey(a.Home, normalizePEM(f.V))
		}
	}
}

// ensureMonitorKey: the vault's monitor key, made (and saved in the vault)
// the first time. Needs the vault unlocked. Returns its public line.
func (a *App) ensureMonitorKey() (string, error) {
	var pub string
	err := a.withVault(func() error {
		vs, err := a.liveViews()
		if err != nil {
			return err
		}
		if k := monitorKeyItem(vs); k != nil {
			if f, ok := k.Field("private_key"); ok {
				priv := normalizePEM(f.V)
				if err := monitor.SetKey(a.Home, priv); err != nil {
					return badReq("the saved monitor key can't be read")
				}
				kp, err := sshx.PublicOf(priv)
				if err != nil {
					return err
				}
				pub = kp.Public
				return nil
			}
		}
		priv, p, err := monitor.EnsureKey(a.Home)
		if err != nil {
			return err
		}
		w, it, err := a.prepareForm(addForm{Type: "sshkey", Title: "ONISM monitor key", Tags: []string{monitorKeyTag},
			Body: "Lets ONISM read server stats (CPU, memory, disk) and nothing else. Servers allow it to run only the stats command."}, false)
		if err != nil {
			return err
		}
		kp, _ := sshx.PublicOf(string(priv))
		it.SetField(entry.Field{K: "public_key", V: p})
		it.SetField(entry.Field{K: "fingerprint", V: kp.Fingerprint})
		it.SetField(entry.Field{K: "private_key", V: string(priv), Secret: true})
		if err := a.put(*w, store.NewItemID(), it, nil, nil); err != nil {
			return err
		}
		a.pushInBackground()
		pub = p
		return nil
	})
	return pub, err
}

// isSelf: is host this computer? (Its stats are read directly.)
func isSelf(host string) bool {
	if runtime.GOOS == "js" { // the demo's servers are all made up
		return false
	}
	host = strings.ToLower(strings.Trim(host, "[]."))
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	if hn, err := os.Hostname(); err == nil {
		hn = strings.ToLower(hn)
		if host == hn || strings.HasPrefix(host, hn+".") {
			return true
		}
	}
	ips := []string{host}
	if net.ParseIP(host) == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		got, err := net.DefaultResolver.LookupHost(ctx, host)
		if err != nil {
			return false
		}
		ips = got
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, ad := range addrs {
		ipn, ok := ad.(*net.IPNet)
		if !ok {
			continue
		}
		for _, ip := range ips {
			if p := net.ParseIP(ip); p != nil && p.Equal(ipn.IP) && !p.IsLoopback() {
				return true
			}
		}
	}
	return false
}

func (a *App) monitorRunner() *monitor.Runner {
	key, _ := os.ReadFile(monitor.KeyPath(a.Home))
	var ro []string
	if !appMode() {
		if h, err := os.UserHomeDir(); err == nil {
			ro = append(ro, h+"/.ssh/known_hosts")
		}
	}
	r := &monitor.Runner{Home: a.Home, Key: key, Dial: remote.Dial, HTTP: remote.HTTPClient(),
		HostKeys: sshx.NewHostKeys(a.Home+"/known_hosts", ro...), RDAP: "https://rdap.org/domain/"}
	if !appMode() { // the phone isn't a server anyone monitors
		r.IsSelf = isSelf
	}
	return r
}

// cmdMonitor: `onism monitor` shows the last results; --once checks now
// (and notifies); --json for the phone app.
func (a *App) cmdMonitor(args []string) error {
	fs, err := parseFlags(args, []string{"once", "json", "quiet"}, nil, nil)
	if err != nil {
		return err
	}
	vs, unlocked := a.peekViews()
	if unlocked {
		a.refreshMonitor(vs)
	}
	var alerts []monitor.Alert
	st := monitor.LoadState(a.Home)
	if fs.b["once"] {
		st, alerts, err = a.monitorRunner().Run(context.Background())
		if err != nil {
			return err
		}
		if a.saveClaudeDigest(&st) {
			_ = monitor.SaveState(a.Home, st)
		}
		if !fs.b["json"] {
			a.maybeCheckUpdate() // a newer ONISM? (laptops, every 6 hours)
		}
		if !fs.b["json"] {
			for _, al := range alerts {
				notify(al.Title, al.Body, al.Urgent)
			}
		}
	}
	if fs.b["json"] {
		if alerts == nil {
			alerts = []monitor.Alert{}
		}
		return a.writeJSON(map[string]any{"alerts": alerts, "ran": st.Ran})
	}
	if fs.b["quiet"] {
		return nil
	}
	cfg := monitor.LoadConfig(a.Home)
	srv, sites := monitor.Sorted(cfg, st)
	if len(srv)+len(sites) == 0 {
		fmt.Fprintln(a.out, "nothing monitored yet: open the app → Servers")
		return nil
	}
	for _, s := range srv {
		line := fmt.Sprintf("%-4s %s", upWord(s.Up), s.Title)
		if s.Stats != nil {
			line += a.sty.dim(fmt.Sprintf("  cpu %.0f%%  mem %.0f%%  disk %.0f%%  load %.2f", s.Stats.CPU, s.Stats.MemPct, s.Stats.DiskPct, s.Stats.Load1))
		}
		if s.Error != "" {
			line += "  " + a.sty.dim(s.Error)
		}
		fmt.Fprintln(a.out, line)
	}
	for _, s := range sites {
		line := fmt.Sprintf("%-4s %s", upWord(s.Up), s.Title)
		line += a.sty.dim(fmt.Sprintf("  %dms", s.Ms))
		if !s.CertExpires.IsZero() {
			line += a.sty.dim("  ssl " + s.CertExpires.Local().Format("2 Jan"))
		}
		if !s.DomainExpires.IsZero() {
			line += a.sty.dim("  domain " + s.DomainExpires.Local().Format("2 Jan 2006"))
		}
		if s.Error != "" {
			line += "  " + a.sty.dim(s.Error)
		}
		fmt.Fprintln(a.out, line)
	}
	return nil
}

func upWord(up bool) string {
	if up {
		return "up"
	}
	return "DOWN"
}

// ---------- web API ----------

type histPoint struct {
	T    int64   `json:"t"`
	Up   bool    `json:"up"`
	CPU  float64 `json:"cpu"`
	Mem  float64 `json:"mem"`
	Disk float64 `json:"disk"`
	Load float64 `json:"load"`
	Ms   int     `json:"ms"`
}

// downsample to at most n points (max of each bucket, down wins).
func downsample(h []monitor.Sample, n int) []histPoint {
	out := []histPoint{}
	if len(h) == 0 {
		return out
	}
	per := (len(h) + n - 1) / n
	for i := 0; i < len(h); i += per {
		end := i + per
		if end > len(h) {
			end = len(h)
		}
		p := histPoint{T: h[end-1].T, Up: true}
		for _, s := range h[i:end] {
			p.Up = p.Up && s.Up
			p.CPU = max(p.CPU, s.CPU)
			p.Mem = max(p.Mem, s.Mem)
			p.Disk = max(p.Disk, s.Disk)
			p.Load = max(p.Load, s.Load)
			p.Ms = max(p.Ms, s.Ms)
		}
		out = append(out, p)
	}
	return out
}

func (a *App) apiMonitor(r *http.Request, path string, post bool) (any, int, error, bool) {
	switch {
	case path == "monitor/status" && !post:
		if vs, err := a.liveViews(); err == nil {
			a.refreshMonitor(vs)
		}
		cfg := monitor.LoadConfig(a.Home)
		st := monitor.LoadState(a.Home)
		servers := []map[string]any{}
		for _, t := range cfg.Targets {
			m := map[string]any{"id": t.ID, "title": t.Title, "keyed": t.Keyed, "host": t.Host, "status": st.Servers[t.ID], "history": downsample(st.History[t.ID], 288), "limits": t.Limits()}
			servers = append(servers, m)
		}
		sites := []map[string]any{}
		for _, s := range cfg.Sites {
			sites = append(sites, map[string]any{"id": s.ID, "title": s.Title, "url": s.URL, "status": st.Sites[s.ID], "history": downsample(st.History["site:"+s.ID], 288)})
		}
		_, haveKey := os.Stat(monitor.KeyPath(a.Home))
		return map[string]any{"servers": servers, "sites": sites, "ran": st.Ran, "has_key": haveKey == nil, "app": appMode(),
			"claude": claudeSessions(cfg, st), "claude_servers": a.claudeServers()}, 200, nil, true

	case path == "monitor/watch" && post: // watch (or stop watching) a login or link's website
		var b struct {
			ID  string `json:"id"`
			On  bool   `json:"on"`
			URL string `json:"url"`
		}
		if err := decode(r, &b); err != nil {
			return nil, 0, err, true
		}
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		if b.ID == "" { // a new website to watch
			u := strings.TrimSpace(b.URL)
			if !strings.Contains(u, "://") {
				u = "https://" + u
			}
			p, err := url.Parse(u)
			if err != nil || p.Host == "" || (p.Scheme != "https" && p.Scheme != "http") || strings.ContainsAny(p.Host, " ") {
				return nil, 0, badReq("that isn't a web address"), true
			}
			title := strings.TrimPrefix(p.Hostname(), "www.")
			w, it, err := a.prepareForm(addForm{Type: "link", Title: title, Fields: []struct {
				K string `json:"k"`
				V string `json:"v"`
			}{{"url", u}, {"watch", "on"}}}, false)
			if err != nil {
				return nil, 0, err, true
			}
			id := store.NewItemID()
			if err := a.put(*w, id, it, nil, nil); err != nil {
				return nil, 0, err, true
			}
			a.pushInBackground()
		} else {
			v, err := byID(vs, b.ID)
			if err != nil {
				return nil, 0, err, true
			}
			if (v.Type != "login" && v.Type != "link") || watchURL(v) == "" {
				return nil, 0, badReq("only a login or link with a web address can be watched"), true
			}
			it := v.Item
			it.Fields = append([]entry.Field(nil), v.Fields...)
			val := "off"
			if b.On {
				val = "on"
			}
			it.SetField(entry.Field{K: "watch", V: val})
			if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), nil); err != nil {
				return nil, 0, err, true
			}
			a.pushInBackground()
		}
		vs, err = a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		a.refreshMonitor(vs)
		return map[string]any{"ok": true}, 200, nil, true
	}
	return nil, 0, nil, false
}

// xMonitorRun checks everything now.
func (a *App) xMonitorRun(r *http.Request) (any, error) {
	var b struct {
		Claude bool `json:"claude"` // only computers watched for Claude (quick)
	}
	_ = decode(r, &b)
	if !b.Claude {
		a.ssh.rest.Clear("") // asked for by hand: the live view looks at everything again too
	}
	_ = a.withVault(func() error { // the latest servers, when unlocked
		vs, err := a.liveViews()
		if err == nil {
			a.refreshMonitor(vs)
		}
		return nil
	})
	run := a.monitorRunner()
	if b.Claude {
		run.Only = map[string]bool{}
		for _, id := range a.claudeServers() {
			run.Only[id] = true
		}
	}
	_, alerts, err := run.Run(r.Context())
	if err != nil {
		return nil, err
	}
	if !appMode() {
		for _, al := range alerts {
			notify(al.Title, al.Body, al.Urgent)
		}
	}
	return map[string]any{"ok": true, "alerts": alerts}, nil
}

// xMonitorLive checks the servers right now (ids: only these) for the
// page, which asks every few seconds while the overview is open. It works
// while locked, keeps its connections open between calls, and leaves the
// history and alerts to the regular check.
func (a *App) xMonitorLive(r *http.Request) (any, error) {
	var b struct {
		IDs []string `json:"ids"`
	}
	_ = decode(r, &b)
	var ids map[string]bool
	if len(b.IDs) > 0 {
		ids = map[string]bool{}
		for _, id := range b.IDs {
			ids[id] = true
		}
	}
	run := a.monitorRunner()
	run.Pool = a.ssh.mon
	run.Rest = a.ssh.rest
	res := run.Live(r.Context(), ids)
	if res == nil {
		res = []*monitor.ServerStatus{}
	}
	return map[string]any{"servers": res, "at": a.now()}, nil
}

// xMonitorEnable puts the monitor key on a server (logging in as the
// server is set up now), so ONISM can read its stats.
func (a *App) xMonitorEnable(r *http.Request) (any, error) {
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
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	defer a.ssh.rest.Clear(c.id)
	if b.Off {
		if cl, release, err := a.connect(ctx, c); err == nil {
			_, _, _ = sshx.Exec(ctx, cl, sshx.RemoveMonitorKeyCommand, nil, 4096, 15*time.Second)
			release()
		}
		if err := a.setServerField(c.id, entry.Field{K: "monitor", V: "off"}); err != nil {
			return nil, err
		}
	} else {
		return a.enableMonitor(ctx, c)
	}
	if err := a.withVault(func() error {
		vs, err := a.liveViews()
		if err == nil {
			a.refreshMonitor(vs)
		}
		return err
	}); err != nil {
		return nil, err
	}
	st, _, err := a.monitorRunner().Run(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "status": st.Servers[c.id]}, nil
}

// enableMonitor puts the monitor key on a server and checks it once.
func (a *App) enableMonitor(ctx context.Context, c sshCred) (map[string]any, error) {
	pub, err := a.ensureMonitorKey()
	if err != nil {
		return nil, err
	}
	line, err := sshx.MonitorKeyLine(pub)
	if err != nil {
		return nil, err
	}
	cl, release, err := a.connect(ctx, c)
	if err != nil {
		return nil, err
	}
	out, code, err := sshx.Exec(ctx, cl, sshx.InstallMonitorKeyCommand, []byte(line+"\n"), 4096, 20*time.Second)
	release()
	if err != nil {
		return nil, err
	}
	if code != 0 || !strings.Contains(string(out), "ONISM-KEY-OK") {
		return nil, badReq("the server didn't accept the monitor key: " + shorten(strings.TrimSpace(string(out)), 200))
	}
	if err := a.setServerField(c.id, entry.Field{K: "monitor", V: "on"}); err != nil {
		return nil, err
	}
	if err := a.withVault(func() error {
		vs, err := a.liveViews()
		if err == nil {
			a.refreshMonitor(vs)
		}
		return err
	}); err != nil {
		return nil, err
	}
	r := a.monitorRunner()
	r.Only = map[string]bool{c.id: true}
	st, _, err := r.Run(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "status": st.Servers[c.id]}, nil
}
