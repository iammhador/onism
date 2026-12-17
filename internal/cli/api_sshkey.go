package cli

import (
	"context"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"vault/internal/entry"
	"vault/internal/sshx"
	"vault/internal/store"
)

// SSH keys (Servers → Keys): an "sshkey" item holds a private key (secret)
// and its public half. A server uses one through its identity field.

func (a *App) apiSSHKey(r *http.Request, path string, post bool) (any, int, error, bool) {
	switch {
	case path == "sshkey/list" && !post:
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		return map[string]any{"keys": sshKeyList(vs)}, 200, nil, true

	case (path == "sshkey/generate" || path == "sshkey/import") && post:
		var b struct {
			Title      string `json:"title"`
			Where      string `json:"where"`
			Key        string `json:"key"`
			Passphrase string `json:"passphrase"`
		}
		if err := decode(r, &b); err != nil {
			return nil, 0, err, true
		}
		title := strings.TrimSpace(b.Title)
		if title == "" {
			title = "SSH key"
		}
		comment := "onism-" + strings.Trim(sshx.TmuxName("", title), "-")
		var kp sshx.KeyPair
		var err error
		if path == "sshkey/generate" {
			kp, err = sshx.GenerateKey(comment)
		} else {
			kp, err = sshx.ImportKey(b.Key, b.Passphrase, comment)
			if err != nil {
				err = badReq(err.Error())
			}
		}
		if err != nil {
			return nil, 0, err, true
		}
		f := addForm{Type: "sshkey", Title: title, Where: b.Where}
		w, it, err := a.prepareForm(f, false)
		if err != nil {
			return nil, 0, err, true
		}
		it.SetField(entry.Field{K: "public_key", V: kp.Public})
		it.SetField(entry.Field{K: "fingerprint", V: kp.Fingerprint})
		it.SetField(entry.Field{K: "private_key", V: kp.Private, Secret: true})
		id := store.NewItemID()
		if err := a.put(*w, id, it, nil, nil); err != nil {
			return nil, 0, err, true
		}
		a.pushInBackground()
		item, err := a.reload(id)
		if err != nil {
			return nil, 0, err, true
		}
		return map[string]any{"item": item, "public_key": kp.Public, "fingerprint": kp.Fingerprint}, 200, nil, true

	case path == "sshkey/use" && post: // set (or clear) a server's key
		var b struct {
			Server string `json:"server"`
			Key    string `json:"key"`
		}
		if err := decode(r, &b); err != nil {
			return nil, 0, err, true
		}
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		srv, err := byID(vs, b.Server)
		if err != nil {
			return nil, 0, err, true
		}
		if srv.Type != "server" {
			return nil, 0, badReq("only a server uses an SSH key"), true
		}
		val := ""
		if b.Key != "" {
			k, err := byID(vs, b.Key)
			if err != nil {
				return nil, 0, err, true
			}
			if k.Type != "sshkey" {
				return nil, 0, badReq("that isn't an SSH key"), true
			}
			if isMonitorKey(k) {
				return nil, 0, errMonitorKey, true
			}
			val = k.ID
		}
		it := srv.Item
		it.Fields = append([]entry.Field(nil), srv.Fields...)
		it.SetField(entry.Field{K: "identity", V: val})
		if err := a.put(*srv.WS, srv.ID, it, srv.HeadIDs(), nil); err != nil {
			return nil, 0, err, true
		}
		a.pushInBackground()
		item, err := a.reload(srv.ID)
		if err != nil {
			return nil, 0, err, true
		}
		return map[string]any{"item": item}, 200, nil, true
	}
	return nil, 0, nil, false
}

type sshKeyInfo struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Public      string   `json:"public_key"`
	Fingerprint string   `json:"fingerprint"`
	Servers     []string `json:"servers"` // titles of servers using it
	Monitor     bool     `json:"monitor,omitempty"`
}

// isMonitorKey: ONISM's own key for reading stats. Servers allow it one
// fixed command, and its private half is kept on each device outside the
// vault so checks work while locked: it must never become a login key.
func isMonitorKey(v *store.View) bool {
	for _, t := range v.Tags {
		if t == monitorKeyTag {
			return true
		}
	}
	return false
}

var errMonitorKey = badReq("that is ONISM's monitor key: it only reads stats and can't be used to log in")

func sshKeyList(vs []*store.View) []sshKeyInfo {
	out := []sshKeyInfo{}
	vs = active(vs)
	for _, v := range vs {
		if v.Type != "sshkey" {
			continue
		}
		k := sshKeyInfo{ID: v.ID, Title: v.Title, Servers: []string{}, Monitor: isMonitorKey(v)}
		if f, ok := v.Field("public_key"); ok {
			k.Public = f.V
		}
		if f, ok := v.Field("fingerprint"); ok {
			k.Fingerprint = f.V
		}
		for _, s := range vs {
			if s.Type == "server" {
				if f, ok := s.Field("identity"); ok && strings.TrimSpace(f.V) == v.ID {
					k.Servers = append(k.Servers, s.Title)
				}
			}
		}
		out = append(out, k)
	}
	return out
}

// xKeyInstall puts an SSH key on a server (logging in the way the server
// is set up now, usually with its password), then makes the server use it.
func (a *App) xKeyInstall(r *http.Request) (any, error) {
	var b struct {
		Server string `json:"server"`
		Key    string `json:"key"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	c, err := a.sshCreds(b.Server)
	if err != nil {
		return nil, err
	}
	var pub, keyID string
	err = a.withVault(func() error {
		vs, err := a.liveViews()
		if err != nil {
			return err
		}
		k, err := byID(vs, b.Key)
		if err != nil {
			return err
		}
		if k.Type != "sshkey" {
			return badReq("that isn't an SSH key")
		}
		if isMonitorKey(k) {
			return errMonitorKey
		}
		keyID = k.ID
		if f, ok := k.Field("public_key"); ok && f.V != "" {
			pub = f.V
		} else if f, ok := k.Field("private_key"); ok {
			kp, err := sshx.PublicOf(normalizePEM(f.V))
			if err != nil {
				return badReq(err.Error())
			}
			pub = kp.Public
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	line, err := sshx.CheckPublicLine(pub)
	if err != nil {
		return nil, badReq("the key's public half is damaged: " + err.Error())
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	cl, release, err := a.connect(ctx, c)
	if err != nil {
		return nil, err
	}
	defer release()
	out, code, err := sshx.Exec(ctx, cl, sshx.InstallKeyCommand, []byte(line+"\n"), 4096, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if code != 0 || !strings.Contains(string(out), "ONISM-KEY-OK") {
		return nil, badReq("the server didn't accept the key: " + strings.TrimSpace(shorten(string(out), 200)))
	}
	if err := a.setServerField(c.id, entry.Field{K: "identity", V: keyID}); err != nil {
		return nil, err
	}
	// Prove it: log in with only the key.
	c2, err := a.sshCreds(b.Server)
	if err != nil {
		return nil, err
	}
	c2.auth.Password = ""
	cl2, err := sshx.Dial(ctx, c2.target, c2.auth, sshx.Options{Dial: a.ssh.dial, HostKeys: a.ssh.hostKeys, Pinned: c2.pinned, Keepalive: -1})
	if err != nil {
		return map[string]any{"ok": true, "verified": false, "note": "The key was added, but logging in with it didn't work yet: " + err.Error()}, nil
	}
	cl2.Close()
	return map[string]any{"ok": true, "verified": true}, nil
}

// xFwdStart opens a port forward (rule like "5432:localhost:5432").
func (a *App) xFwdStart(r *http.Request) (any, error) {
	var b struct {
		ID   string `json:"id"`
		Rule string `json:"rule"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	rule, err := sshx.ParseRule(b.Rule)
	if err != nil {
		return nil, badReq(err.Error())
	}
	for _, f := range a.ssh.fwds.List() {
		switch {
		case f.ItemID == "" || f.Rule.Reverse != rule.Reverse:
		case !rule.Reverse && f.Rule.Local == rule.Local:
			return nil, badReq("local port " + strconv.Itoa(rule.Local) + " is already forwarded (" + f.Title + ")")
		case rule.Reverse && f.ItemID == b.ID && f.Rule.RemotePort == rule.RemotePort:
			return nil, badReq("the server's port " + strconv.Itoa(rule.RemotePort) + " is already forwarded")
		}
	}
	c, err := a.sshCreds(b.ID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	cl, release, err := a.connect(ctx, c)
	if err != nil {
		return nil, err
	}
	f, err := a.ssh.fwds.Start(cl, release, c.id, c.title, rule)
	if err != nil {
		return nil, badReq(err.Error())
	}
	url := ""
	if !rule.Reverse {
		url = "http://127.0.0.1:" + strconv.Itoa(rule.Local) + "/"
	}
	return map[string]any{"forward": f.Snapshot(), "url": url, "forwards": a.ssh.fwds.List()}, nil
}

// xWebOpen opens a website a server runs only for itself (it listens on
// localhost, so Tailscale can't reach it): through an SSH tunnel to a port
// on this device, kept for the next tap. Answers the address to open.
func (a *App) xWebOpen(r *http.Request) (any, error) {
	var b struct {
		ID   string `json:"id"`
		Port int    `json:"port"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	if b.Port < 1 || b.Port > 65535 {
		return nil, badReq("no such port")
	}
	for _, f := range a.ssh.fwds.List() { // already open: the same tunnel
		if f.ItemID == b.ID && !f.Rule.Reverse && f.Rule.RemotePort == b.Port && (f.Rule.RemoteHost == "localhost" || f.Rule.RemoteHost == "127.0.0.1") {
			return map[string]any{"url": "http://127.0.0.1:" + strconv.Itoa(f.Rule.Local) + "/", "forwards": a.ssh.fwds.List()}, nil
		}
	}
	local := freeLocalPort(b.Port, a.ssh.fwds.List())
	if local == 0 {
		return nil, badReq("no free port on this device for the tunnel")
	}
	c, err := a.sshCreds(b.ID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	cl, release, err := a.connect(ctx, c)
	if err != nil {
		return nil, err
	}
	// "localhost", not 127.0.0.1: a dev server may listen on ::1 only, and
	// the server's SSH tries every address the name has.
	rule := sshx.Rule{Local: local, RemoteHost: "localhost", RemotePort: b.Port}
	if _, err := a.ssh.fwds.Start(cl, release, c.id, c.title, rule); err != nil {
		return nil, badReq(err.Error())
	}
	return map[string]any{"url": "http://127.0.0.1:" + strconv.Itoa(local) + "/", "forwards": a.ssh.fwds.List()}, nil
}

// freeLocalPort: the same port number when it's free here (the address
// looks like the server's), else one the system picks.
func freeLocalPort(want int, fwds []sshx.ForwardInfo) int {
	taken := map[int]bool{}
	for _, f := range fwds {
		if !f.Rule.Reverse {
			taken[f.Rule.Local] = true
		}
	}
	try := func(p int) int {
		ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
		if err != nil {
			return 0
		}
		got := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		return got
	}
	if want >= 1024 && !sshx.Reserved[want] && !taken[want] {
		if p := try(want); p != 0 {
			return p
		}
	}
	for i := 0; i < 5; i++ {
		if p := try(0); p != 0 && !sshx.Reserved[p] && !taken[p] {
			return p
		}
	}
	return 0
}

var iconName = regexp.MustCompile(`^[a-z0-9-]{0,24}$`)

// apiServerField sets one of a server's ONISM settings: forwards (rules,
// comma separated), claude_dir (Claude's default folder), monitor (off),
// alert_disk, alert_mem and alert_cpu (a percentage, off, or empty),
// term_theme and term_font (the terminal's colours and font),
// vnc_port, vnc_user and vnc_pass (its screen, when a VNC server runs there);
// and, on any item, its icon and color (empty = chosen automatically).
func (a *App) apiServerField(r *http.Request, path string, post bool) (any, int, error, bool) {
	if path != "server/field" || !post {
		return nil, 0, nil, false
	}
	var b struct {
		ID string `json:"id"`
		K  string `json:"k"`
		V  string `json:"v"`
	}
	if err := decode(r, &b); err != nil {
		return nil, 0, err, true
	}
	v, secret := strings.TrimSpace(b.V), false
	switch b.K {
	case "forwards":
		var rules []string
		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part == "" {
				continue
			}
			rule, err := sshx.ParseRule(part)
			if err != nil {
				return nil, 0, badReq(part + ": " + err.Error()), true
			}
			rules = append(rules, rule.String())
		}
		v = strings.Join(rules, ", ")
	case "claude_dir":
		if strings.ContainsAny(v, "\x00\n\r") || len(v) > 1024 {
			return nil, 0, badReq("that folder name can't be used"), true
		}
	case "vnc_port": // the screen's VNC port there (empty: found by itself)
		if v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 65535 {
				return nil, 0, badReq("the VNC port is a number from 1 to 65535"), true
			}
			v = strconv.Itoa(n)
		}
	case "vnc_user":
		if strings.ContainsAny(v, "\x00\n\r") || len(v) > 256 {
			return nil, 0, badReq("that user name can't be used"), true
		}
	case "vnc_pass": // kept exactly as typed
		if v = b.V; strings.ContainsAny(v, "\x00\n\r") || len(v) > 1024 {
			return nil, 0, badReq("that password can't be used"), true
		}
		secret = v != ""
	case "personal": // your own computer: ONISM may shut it down
		if v != "on" && v != "" {
			return nil, 0, badReq("personal is on or empty"), true
		}
	case "monitor":
		if v != "off" && v != "" {
			return nil, 0, badReq("monitoring is turned on with its button"), true
		}
	case "alert_disk", "alert_mem", "alert_cpu": // when to alert, in percent: empty is the usual limit, off never
		if v != "" && v != "off" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 100 {
				return nil, 0, badReq("an alert limit is a percentage from 1 to 100, or off"), true
			}
			v = strconv.Itoa(n)
		}
	case "term_theme", "term_font": // the terminal's look for this server (empty: the usual one)
		if !iconName.MatchString(v) {
			return nil, 0, badReq("that look can't be used"), true
		}
	case "icon", "color": // the picture and colour shown beside an item's name (any type)
		if !iconName.MatchString(v) {
			return nil, 0, badReq("that icon can't be used"), true
		}
	default:
		return nil, 0, badReq("that setting can't be changed here"), true
	}
	vs, err := a.liveViews()
	if err != nil {
		return nil, 0, err, true
	}
	srv, err := byID(vs, b.ID)
	if err != nil {
		return nil, 0, err, true
	}
	if srv.Type != "server" && b.K != "icon" && b.K != "color" {
		return nil, 0, badReq("not a server"), true
	}
	it := srv.Item
	it.Fields = append([]entry.Field(nil), srv.Fields...)
	it.SetField(entry.Field{K: b.K, V: v, Secret: secret})
	if err := a.put(*srv.WS, srv.ID, it, srv.HeadIDs(), nil); err != nil {
		return nil, 0, err, true
	}
	a.pushInBackground()
	if vs, err := a.liveViews(); err == nil {
		a.refreshMonitor(vs)
	}
	item, err := a.reload(srv.ID)
	if err != nil {
		return nil, 0, err, true
	}
	return map[string]any{"item": item}, 200, nil, true
}
