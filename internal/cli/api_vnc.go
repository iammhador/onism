package cli

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"vault/internal/sshx"
)

// The screen of a server or computer (VNC) on this device, over its SSH
// connection (sshx/vnc.go). The page draws it with noVNC.

// xVNCOpen reaches a server's screen. The answer has a one-time ticket for
// /vnc/ws, or needs_setup with what's missing there.
func (a *App) xVNCOpen(r *http.Request) (any, error) {
	var b struct {
		ID string `json:"id"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	c, err := a.sshCreds(b.ID)
	if err != nil {
		return nil, toAPIErr(err) // locked is 423 here: the page shows its lock screen
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	cl, release, err := a.connect(ctx, c)
	if err != nil {
		return nil, err
	}
	var plan sshx.VNCPlan
	var ports []int
	if p, _ := strconv.Atoi(strings.TrimSpace(fieldVal(c.item, "vnc_port"))); p > 0 && p < 65536 {
		plan.Port = p
	} else {
		out, _, err := sshx.Exec(ctx, cl, "exec sh -c "+sshx.ShellQuote(sshx.VNCProbeCommand), nil, 64<<10, 15*time.Second)
		if err != nil {
			release()
			return nil, err
		}
		pr := sshx.ParseVNCProbe(string(out))
		plan, ports = pr.Plan(), pr.Ports
	}
	if plan.Why != "" {
		release()
		return map[string]any{"ok": false, "needs_setup": true, "message": plan.Why, "command": plan.Command}, nil
	}
	v, err := a.ssh.vncs.Open(ctx, cl, release, c.id, plan) // releases the connection itself
	if err != nil {
		return nil, err
	}
	res := map[string]any{"ok": true, "sid": v.ID, "ticket": a.ssh.newTicket("vnc:" + v.ID), "title": c.title, "wayvnc": plan.Wayvnc, "port": plan.Port, "ports": ports}
	if !plan.Wayvnc { // the viewer logs in to the VNC server itself
		res["user"] = fieldVal(c.item, "vnc_user")
		if f, ok := c.item.Field("vnc_pass"); ok && f.Secret {
			res["pass"] = f.V
		}
	}
	return res, nil
}

// xVNCOutput: the computer's next monitor.
func (a *App) xVNCOutput(r *http.Request) (any, error) {
	var b struct {
		SID string `json:"sid"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	v := a.ssh.vncs.Get(b.SID)
	if v == nil {
		return nil, &apiErr{404, "not_found", "that screen is closed", nil}
	}
	if err := v.NextOutput(r.Context()); err != nil {
		if errors.Is(err, sshx.ErrTimeout) {
			return nil, err
		}
		return nil, badReq(err.Error())
	}
	return map[string]any{"ok": true}, nil
}

// xVNCSound starts playing the computer's sound: a one-time ticket for
// /vnc/sound, or needs_setup. opus: the page can play Opus.
func (a *App) xVNCSound(r *http.Request) (any, error) {
	var b struct {
		SID  string `json:"sid"`
		Opus bool   `json:"opus"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	v := a.ssh.vncs.Get(b.SID)
	if v == nil {
		return nil, &apiErr{404, "not_found", "that screen is closed", nil}
	}
	snd, err := v.StartSound(r.Context(), b.Opus)
	if err != nil {
		var n *sshx.SoundNeeds
		if errors.As(err, &n) {
			return map[string]any{"ok": false, "needs_setup": true, "message": n.Message, "command": n.Command}, nil
		}
		if errors.Is(err, sshx.ErrTimeout) {
			return nil, err
		}
		return nil, badReq(err.Error())
	}
	return map[string]any{"ok": true, "ticket": a.ssh.newTicket("snd:" + strconv.Itoa(snd.N) + ":" + v.ID), "opus": snd.Opus}, nil
}

// soundSocket: /vnc/sound?t=<ticket>. Each binary message is one Opus packet,
// or 20 ms of 16-bit stereo samples, 48 kHz.
func (a *App) soundSocket(w http.ResponseWriter, r *http.Request) {
	ref, ok := strings.CutPrefix(a.ssh.useTicket(r.URL.Query().Get("t")), "snd:")
	if !ok {
		http.Error(w, "bad or used ticket", http.StatusUnauthorized)
		return
	}
	var snd *sshx.Sound
	num, id, _ := strings.Cut(ref, ":")
	if n, err := strconv.Atoi(num); err == nil {
		if v := a.ssh.vncs.Get(id); v != nil {
			snd = v.TakeSound(n)
		}
	}
	if snd == nil {
		http.Error(w, "that screen is closed", http.StatusGone)
		return
	}
	conn, err := acceptSocket(w, r) // same origin only, as above
	if err != nil {
		snd.Close()
		return
	}
	defer conn.CloseNow()
	ctx := conn.CloseRead(r.Context()) // ends when the page closes it
	snd.Play(ctx, func(b []byte) error {
		wctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return conn.Write(wctx, websocket.MessageBinary, b)
	})
	_ = conn.Close(websocket.StatusNormalClosure, "")
}

// vncSocket: /vnc/ws?t=<ticket>. Binary messages carry the VNC stream both
// ways. The screen closes with the socket.
func (a *App) vncSocket(w http.ResponseWriter, r *http.Request) {
	id, ok := strings.CutPrefix(a.ssh.useTicket(r.URL.Query().Get("t")), "vnc:")
	if !ok {
		http.Error(w, "bad or used ticket", http.StatusUnauthorized)
		return
	}
	v := a.ssh.vncs.Take(id)
	if v == nil {
		http.Error(w, "that screen is closed", http.StatusGone)
		return
	}
	// Default Accept options reject a cross-origin page (Origin must match Host).
	conn, err := acceptSocket(w, r)
	if err != nil {
		v.Close()
		return
	}
	v.Bridge(websocket.NetConn(r.Context(), conn, websocket.MessageBinary))
}
