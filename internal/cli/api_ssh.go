package cli

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"vault/internal/desktop"
	"vault/internal/store"
)

// One-tap SSH: "Connect" on a server item opens a terminal running
// ssh -p PORT USER@HOST. The command is built here from the item's host,
// user and port only, each checked strictly, so nothing in an item can
// become an ssh option (-oProxyCommand=…) or a shell command. A password is
// never put on the command line: it is copied to the clipboard instead
// (cleared after a while), ready to paste at ssh's prompt.

var (
	sshHostRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$|^\[?[0-9A-Fa-f:.]+\]?$`)
	sshUserRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)
)

// sshTarget is a checked ssh destination.
type sshTarget struct {
	Host, User string
	Port       int
}

// sshTargetOf reads host, user and port from a server item.
func sshTargetOf(v *store.View) (sshTarget, error) {
	var t sshTarget
	if v.Type != "server" {
		return t, badReq("only a server can be connected to")
	}
	get := func(k string) string {
		if f, ok := v.Field(k); ok && !f.Secret {
			return strings.TrimSpace(f.V)
		}
		return ""
	}
	t.Host = get("host")
	if u, h, ok := strings.Cut(t.Host, "@"); ok && get("user") == "" { // host "root@1.2.3.4"
		t.User, t.Host = u, h
	}
	if h, p, ok := strings.Cut(t.Host, ":"); ok && !strings.Contains(p, ":") && get("port") == "" { // host "1.2.3.4:2222"
		t.Host = h
		if n, err := strconv.Atoi(p); err == nil {
			t.Port = n
		}
	}
	if t.User == "" {
		t.User = get("user")
	}
	if t.User == "" {
		t.User = "root"
	}
	if p := get("port"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil {
			return t, badReq("the port must be a number, e.g. 22")
		}
		t.Port = n
	}
	if t.Port == 0 {
		t.Port = 22
	}
	switch {
	case t.Host == "":
		return t, badReq("this server has no host: edit it and add one")
	case !sshHostRe.MatchString(t.Host) || strings.HasPrefix(t.Host, "-"):
		return t, badReq("the host isn't a plain name or IP address, so ONISM won't pass it to ssh")
	case !sshUserRe.MatchString(t.User):
		return t, badReq("the user isn't a plain user name, so ONISM won't pass it to ssh")
	case t.Port < 1 || t.Port > 65535:
		return t, badReq("the port must be between 1 and 65535")
	}
	return t, nil
}

// argv: ssh -p PORT USER@HOST ("--" ends ssh's options before the destination).
func (t sshTarget) argv() []string {
	return []string{"ssh", "-p", strconv.Itoa(t.Port), "--", t.User + "@" + strings.Trim(t.Host, "[]")}
}

// URI for a phone ssh app: ssh://user@host:port.
func (t sshTarget) URI() string {
	h := t.Host
	if strings.Contains(h, ":") && !strings.HasPrefix(h, "[") {
		h = "[" + h + "]"
	}
	return fmt.Sprintf("ssh://%s@%s:%d", t.User, h, t.Port)
}

// openTerminal runs argv in a new terminal window on the desktop.
func openTerminal(title string, argv []string) error {
	env := desktop.Env()
	if desktop.Get(env, "WAYLAND_DISPLAY") == "" && desktop.Get(env, "DISPLAY") == "" {
		return errors.New("no desktop session to open a terminal in")
	}
	launch, err := desktop.Terminal(title, argv)
	if err != nil {
		return err
	}
	cmd := exec.Command(launch[0], launch[1:]...)
	cmd.Env = env
	cmd.SysProcAttr = desktop.OwnSession()
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func (a *App) apiSSH(r *http.Request, path string, post bool) (any, int, error, bool) {
	if path != "ssh" || !post {
		return nil, 0, nil, false
	}
	var b struct {
		ID string `json:"id"`
	}
	if err := decode(r, &b); err != nil {
		return nil, 0, err, true
	}
	vs, err := a.liveViews()
	if err != nil {
		return nil, 0, err, true
	}
	v, err := byID(vs, b.ID)
	if err != nil {
		return nil, 0, err, true
	}
	t, err := sshTargetOf(v)
	if err != nil {
		return nil, 0, err, true
	}
	out := map[string]any{"uri": t.URI(), "target": t.User + "@" + t.Host, "port": t.Port}
	if appMode() {
		// The phone opens ssh:// in an ssh app; the page copies the password.
		return out, 200, nil, true
	}
	copied := false
	if f, ok := v.Field("pass"); ok && f.Secret && f.V != "" {
		if err := a.copyValue(f.V, true); err == nil {
			copied = true
		}
	}
	if err := openTerminal("ssh "+v.Title, t.argv()); err != nil {
		return nil, 0, badReq("couldn't open a terminal: " + err.Error() + ". In a terminal run: " + strings.Join(t.argv(), " ")), true
	}
	out["password_copied"] = copied
	out["clears_in"] = a.Cfg.ClipSeconds
	return out, 200, nil, true
}

// cmdSSH is onism ssh <server>: ssh in this terminal (the password, if
// saved, is copied first).
func (a *App) cmdSSH(args []string) error {
	vs, _, _, err := a.views(true)
	if err != nil {
		return err
	}
	v, err := a.resolve(live(vs), strings.Join(args, " "))
	if err != nil {
		return err
	}
	t, err := sshTargetOf(v)
	if err != nil {
		return err
	}
	if f, ok := v.Field("pass"); ok && f.Secret && f.V != "" {
		if err := a.copyValue(f.V, true); err == nil {
			fmt.Fprintf(a.errw, "password copied: paste it at the prompt (clears in %ds)\n", a.Cfg.ClipSeconds)
		}
	}
	p, err := exec.LookPath("ssh")
	if err != nil {
		return errors.New(desktop.Missing("ssh"))
	}
	return execProgram(p, t.argv(), os.Environ())
}
