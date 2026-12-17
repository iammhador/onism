package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"vault/internal/entry"
	"vault/internal/sshx"
)

// apiX serves /api/x/…: SSH work that can take a while, outside the API lock.
func (a *App) apiX(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/x/")
	post := r.Method == http.MethodPost
	if post == (r.Method == http.MethodGet) {
		writeAPIErr(w, &apiErr{405, "bad_request", "method not allowed", nil})
		return
	}
	var res any
	var err error
	handled := true
	switch {
	case path == "ssh/test" && post:
		res, err = a.xSSHTest(r)
	case path == "ssh/trust" && post:
		res, err = a.xSSHTrust(r)
	case path == "ssh/known" && !post:
		res = map[string]any{"known": a.ssh.hostKeys.List()}
	case path == "ssh/forget" && post:
		res, err = a.xSSHForget(r)
	case path == "term/open" && post:
		res, err = a.xTermOpen(r)
	case path == "term/list" && !post:
		res = map[string]any{"sessions": a.ssh.terms.List(), "forwards": a.ssh.fwds.List()}
	case path == "term/ticket" && post:
		res, err = a.xTermTicket(r)
	case path == "term/close" && post:
		res, err = a.xTermClose(r)
	default:
		res, err, handled = a.apiXMore(w, r, path, post)
	}
	if !handled {
		writeAPIErr(w, &apiErr{404, "not_found", "no such endpoint", nil})
		return
	}
	if err != nil {
		writeAPIErr(w, toAPIErr(sshErr(err)))
		return
	}
	if res == nil { // the handler wrote the response itself
		return
	}
	writeJSONResp(w, 200, res)
}

// xSSHTest connects once: ok, or why not (unknown_host with the fingerprint).
func (a *App) xSSHTest(r *http.Request) (any, error) {
	var b struct {
		ID string `json:"id"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	c, err := a.sshCreds(b.ID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	cl, release, err := a.connect(ctx, c)
	if err != nil {
		return nil, err
	}
	defer release()
	return map[string]any{"ok": true, "target": c.target.String(), "server": string(cl.ServerVersion())}, nil
}

// xSSHTrust: the person checked the fingerprint. Trust it on this device and
// save it on the server item, so the other devices know it too.
func (a *App) xSSHTrust(r *http.Request) (any, error) {
	var b struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	c, err := a.sshCreds(b.ID)
	if err != nil {
		return nil, err
	}
	if err := a.ssh.hostKeys.Trust(c.target, b.Key); err != nil {
		return nil, badReq(err.Error())
	}
	if err := a.setServerField(c.id, entry.Field{K: "hostkey", V: strings.TrimSpace(b.Key)}); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *App) xSSHForget(r *http.Request) (any, error) {
	var b struct {
		ID   string `json:"id"`
		Host string `json:"host"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	if b.ID != "" { // a server item: forget here and clear its synced key
		c, err := a.sshCreds(b.ID)
		if err != nil {
			return nil, err
		}
		_ = a.ssh.hostKeys.Forget(c.target)
		a.ssh.pool.Drop(c.poolKey())
		if c.pinned != "" {
			if err := a.setServerField(c.id, entry.Field{K: "hostkey", V: ""}); err != nil {
				return nil, err
			}
		}
		return map[string]any{"ok": true}, nil
	}
	if err := a.ssh.hostKeys.ForgetHost(b.Host); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "known": a.ssh.hostKeys.List()}, nil
}

// xTermOpen starts a terminal: kind shell (plain), tmux (survives
// disconnects), claude (tmux running Claude Code in dir) or cmd (one command).
func (a *App) xTermOpen(r *http.Request) (any, error) {
	var b struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
		Dir  string `json:"dir"`
		Cmd  string `json:"cmd"`
		Name string `json:"name"`
		Cols int    `json:"cols"`
		Rows int    `json:"rows"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	c, err := a.sshCreds(b.ID)
	if err != nil {
		return nil, err
	}
	o := sshx.StartOpts{ItemID: c.id, Title: c.title, Kind: b.Kind, Cols: b.Cols, Rows: b.Rows}
	if b.Dir == "" {
		if f, ok := c.item.Field("claude_dir"); ok && b.Kind == "claude" {
			b.Dir = strings.TrimSpace(f.V)
		}
	}
	if len(b.Dir) > 1024 || strings.ContainsAny(b.Dir, "\x00\n\r") {
		return nil, badReq("that folder name can't be used")
	}
	switch b.Kind {
	case "", "shell":
		o.Kind = "shell"
	case "tmux":
		o.Tmux = sshx.TmuxName("onism", firstNonEmpty(b.Name, c.title))
		o.Command = sshx.TmuxCommand(o.Tmux, b.Dir)
	case "claude":
		base := b.Dir
		if i := strings.LastIndex(strings.TrimRight(base, "/"), "/"); i >= 0 {
			base = strings.TrimRight(base, "/")[i+1:]
		}
		o.Tmux = sshx.TmuxName("claude", firstNonEmpty(b.Name, base, c.title))
		o.Command = sshx.ClaudeCommand(o.Tmux, b.Dir)
		o.Title = c.title + " · Claude"
	case "attach": // an existing tmux session by its exact name (a Claude session, say)
		if !tmuxNameRe.MatchString(b.Name) {
			return nil, badReq("bad tmux session name")
		}
		o.Tmux = b.Name
		o.Command = sshx.TmuxCommand(b.Name, b.Dir)
		if strings.HasPrefix(b.Name, "claude-") {
			o.Kind = "claude"
			o.Title = c.title + " · Claude"
		}
	case "cmd":
		if strings.TrimSpace(b.Cmd) == "" || len(b.Cmd) > 8192 {
			return nil, badReq("no command to run")
		}
		o.Command = "COLORTERM=truecolor; export COLORTERM; " + b.Cmd
		o.Title = c.title + " · " + shorten(b.Cmd, 32)
	default:
		return nil, badReq("unknown terminal kind")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	cl, release, err := a.connect(ctx, c)
	if err != nil {
		return nil, err
	}
	s, err := a.ssh.terms.Start(cl, release, o)
	if err != nil {
		return nil, err
	}
	return map[string]any{"sid": s.ID, "ticket": a.ssh.newTicket(s.ID), "title": s.Title, "kind": s.Kind, "tmux": s.Tmux}, nil
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func (a *App) xTermTicket(r *http.Request) (any, error) {
	var b struct {
		SID string `json:"sid"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	if a.ssh.terms.Get(b.SID) == nil {
		return nil, &apiErr{404, "not_found", "that terminal is closed", nil}
	}
	return map[string]any{"ticket": a.ssh.newTicket(b.SID)}, nil
}

func (a *App) xTermClose(r *http.Request) (any, error) {
	var b struct {
		SID string `json:"sid"`
		All bool   `json:"all"`
		// End also ends the tmux session on the server (closing a tab alone
		// leaves it running). With id and tmux: a session that has no tab here.
		End  bool   `json:"end"`
		ID   string `json:"id"`
		Tmux string `json:"tmux"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	if b.End {
		item, name := b.ID, b.Tmux
		if s := a.ssh.terms.Get(b.SID); s != nil {
			item, name = s.ItemID, s.Tmux
		}
		if name != "" && item != "" {
			if !tmuxNameRe.MatchString(name) {
				return nil, badReq("bad tmux session name")
			}
			// A server that can't be reached can't be told to end the session:
			// the tab still closes (b.SID), and the page hears why it wasn't ended.
			ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
			defer cancel()
			c, err := a.sshCreds(item)
			if err == nil {
				cl, release, cerr := a.connect(ctx, c)
				if err = cerr; err == nil {
					_, _, err = sshx.Exec(ctx, cl, "tmux kill-session -t '="+name+"' 2>/dev/null; true", nil, 4096, 10*time.Second)
					release()
				}
			}
			if err != nil {
				if a.ssh.terms.Get(b.SID) == nil {
					return nil, err
				}
				a.ssh.terms.Remove(b.SID)
				return map[string]any{"sessions": a.ssh.terms.List(), "not_ended": err.Error()}, nil
			}
		}
	}
	if b.All {
		a.ssh.terms.CloseAll()
	} else {
		a.ssh.terms.Remove(b.SID)
	}
	return map[string]any{"sessions": a.ssh.terms.List()}, nil
}

// termCtl is a control message on the terminal socket.
type termCtl struct {
	T    string `json:"t"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
	Msg  string `json:"msg,omitempty"`
	Tmux bool   `json:"tmux,omitempty"`
}

// termSocket: /term/ws?t=<ticket>. Binary messages are terminal bytes both
// ways; text messages are JSON control (resize from the page; ready and
// exit from here).
func (a *App) termSocket(w http.ResponseWriter, r *http.Request) {
	sid := a.ssh.useTicket(r.URL.Query().Get("t"))
	s := a.ssh.terms.Get(sid)
	if sid == "" || s == nil {
		http.Error(w, "bad or used ticket", http.StatusUnauthorized)
		return
	}
	// Default Accept options reject a cross-origin page (Origin must match Host).
	conn, err := acceptSocket(w, r)
	if err != nil {
		return
	}
	conn.SetReadLimit(64 << 10)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	snap, out, detach := s.Attach()
	defer detach()
	ctlMsg := func(c termCtl) error {
		b, _ := json.Marshal(c)
		wctx, wc := context.WithTimeout(ctx, 10*time.Second)
		defer wc()
		return conn.Write(wctx, websocket.MessageText, b)
	}
	if err := ctlMsg(termCtl{T: "ready", Tmux: s.Tmux != ""}); err != nil {
		return
	}
	// A tmux session redraws itself after a resize; anything else gets its
	// recent output again.
	if s.Tmux == "" && len(snap) > 0 {
		wctx, wc := context.WithTimeout(ctx, 10*time.Second)
		err := conn.Write(wctx, websocket.MessageBinary, snap)
		wc()
		if err != nil {
			return
		}
	}
	go func() { // keystrokes and resizes from the page
		defer cancel()
		nudged := false
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if typ == websocket.MessageBinary {
				if s.Write(data) != nil {
					return
				}
				continue
			}
			var c termCtl
			if json.Unmarshal(data, &c) == nil && c.T == "resize" {
				if s.Tmux != "" && !nudged && len(snap) > 0 { // reattached: make tmux redraw
					nudged = true
					_ = s.Resize(c.Cols-1, c.Rows)
					time.Sleep(60 * time.Millisecond)
				}
				_ = s.Resize(c.Cols, c.Rows)
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			conn.Close(websocket.StatusNormalClosure, "")
			return
		case b, ok := <-out:
			if !ok {
				msg := s.Exit()
				if msg == "" { // fell behind: the page reconnects and catches up
					conn.Close(websocket.StatusTryAgainLater, "catch up")
					return
				}
				_ = ctlMsg(termCtl{T: "exit", Msg: msg})
				conn.Close(websocket.StatusNormalClosure, msg)
				return
			}
			wctx, wc := context.WithTimeout(ctx, 20*time.Second)
			err := conn.Write(wctx, websocket.MessageBinary, b)
			wc()
			if err != nil {
				return
			}
		}
	}
}
