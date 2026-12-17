package cli

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"vault/internal/desktop"
	"vault/internal/entry"
	"vault/internal/store"
)

// active drops archived items.
func active(vs []*store.View) []*store.View {
	var out []*store.View
	for _, v := range vs {
		if !v.Archived {
			out = append(out, v)
		}
	}
	return out
}

// pinnedFirst keeps the order but moves pinned items to the front.
func pinnedFirst(vs []*store.View) {
	sort.SliceStable(vs, func(i, j int) bool { return vs[i].Pinned && !vs[j].Pinned })
}

// setFlag pins/unpins or archives/unarchives one item.
func (a *App) setFlag(v *store.View, flag string, on bool) (bool, error) {
	it := v.Item
	switch flag {
	case "pin":
		if it.Pinned == on {
			return false, nil
		}
		it.Pinned = on
	case "archive":
		if it.Archived == on {
			return false, nil
		}
		it.Archived = on
		if on {
			it.Pinned = false
		}
	}
	return true, a.put(*v.WS, v.ID, it, v.HeadIDs(), nil)
}

// archivePlace archives (or brings back) every item in a workspace or
// project. Items added there later are not archived.
func (a *App) archivePlace(place string, on bool) (int, error) {
	vs, _, _, err := a.views(false)
	if err != nil {
		return 0, err
	}
	in := a.filterTarget(live(vs), place)
	if len(in) == 0 {
		return 0, fail(exitUsage, "nothing in @%s", place)
	}
	n := 0
	for _, v := range in {
		changed, err := a.setFlag(v, "archive", on)
		if err != nil {
			return n, err
		}
		if changed {
			n++
		}
	}
	return n, nil
}

// cmdFlag is onism pin | unpin | archive | unarchive <ref or @place>.
func (a *App) cmdFlag(cmd string, args []string) error {
	fs, err := parseFlags(args, nil, nil, nil)
	if err != nil {
		return err
	}
	flag, on := strings.TrimPrefix(cmd, "un"), !strings.HasPrefix(cmd, "un")
	ref := strings.TrimSpace(strings.Join(fs.rest, " "))
	if flag == "archive" && strings.HasPrefix(ref, "@") && !strings.Contains(ref, " ") {
		if _, _, _, err := a.views(true); err != nil {
			return err
		}
		n, err := a.archivePlace(ref[1:], on)
		if err != nil {
			return err
		}
		verb := "archived"
		if !on {
			verb = "brought back"
		}
		fmt.Fprintf(a.out, "%s %d item%s in %s\n", verb, n, plural(n), ref)
		return nil
	}
	if strings.HasPrefix(ref, "@") && !strings.Contains(ref, " ") {
		return fail(exitUsage, "%s takes one item (an id or words); only archive works on a whole @place", cmd)
	}
	vs, _, _, err := a.views(true)
	if err != nil {
		return err
	}
	v, err := a.resolve(live(vs), ref)
	if err != nil {
		return err
	}
	if _, err := a.setFlag(v, flag, on); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%sed · %s\n", map[string]string{"pin": "pinn", "unpin": "unpinn", "archive": "archiv", "unarchive": "unarchiv"}[cmd], v.Title)
	return nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// cmdFill types a login's user, Tab and password into the focused window
// (Wayland, wtype). The values go to wtype on stdin, never in argv.
func (a *App) cmdFill(args []string) error {
	fs, err := parseFlags(args, []string{"pass-only", "enter"}, []string{"delay"}, nil)
	if err != nil {
		return err
	}
	vs, _, _, err := a.views(true)
	if err != nil {
		return err
	}
	v, err := a.resolve(live(vs), strings.Join(fs.rest, " "))
	if err != nil {
		return err
	}
	var pass entry.Field
	ok := false
	for _, k := range []string{"pass", "password", "passwd", "pw"} {
		if f, found := v.Field(k); found && f.Secret {
			pass, ok = f, true
			break
		}
	}
	if !ok {
		// Never type some other secret (an API key, a PIN) into a page.
		return fail(exitUsage, "%s has no password to fill", v.Title)
	}
	user := ""
	for _, k := range []string{"user", "username", "email", "login"} {
		if f, ok := v.Field(k); ok && !f.Secret {
			user = f.V
			break
		}
	}
	if os.Getenv("WAYLAND_DISPLAY") == "" {
		return fail(exitErr, "fill types into the page only on a Wayland desktop. Copy the password instead: onism get %s", v.ShortID())
	}
	if _, err := exec.LookPath("wtype"); err != nil {
		return fail(exitErr, "%s", desktop.Missing("wtype"))
	}
	typing := func(err error) error {
		return fmt.Errorf("couldn't type into the page (%w). Some desktops (GNOME, for one) don't let programs type. Copy the password instead: onism get %s", err, v.ShortID())
	}
	delay := 350 * time.Millisecond
	if d, err := time.ParseDuration(fs.v["delay"]); err == nil && d >= 0 && d < 10*time.Second {
		delay = d
	}
	time.Sleep(delay) // let the launcher close and the page get focus back
	typeText := func(s string) error {
		c := exec.Command("wtype", "-")
		c.Stdin = strings.NewReader(s)
		return c.Run()
	}
	key := func(k string) error { return exec.Command("wtype", "-k", k).Run() }
	if user != "" && !fs.b["pass-only"] {
		if err := typeText(user); err != nil {
			return typing(err)
		}
		if err := key("Tab"); err != nil {
			return typing(err)
		}
	}
	if err := typeText(pass.V); err != nil {
		return typing(err)
	}
	if fs.b["enter"] {
		_ = key("Return")
	}
	fmt.Fprintf(a.out, "filled · %s\n", v.Title)
	return nil
}

// shareText is an item as plain text for sending elsewhere (LocalSend, a
// chat). Secret fields are never included.
func shareText(v *store.View) string {
	var b strings.Builder
	b.WriteString(v.Title + "\n")
	if t, ok := dueTime(v); ok {
		b.WriteString(t.Format("Mon 02 Jan 2006 3:04 PM") + "\n")
	}
	for _, f := range v.Fields {
		if !f.Secret {
			b.WriteString(f.K + ": " + f.V + "\n")
		}
	}
	if body := strings.TrimSpace(fullBody(v)); body != "" {
		b.WriteString("\n" + body + "\n")
	}
	return b.String()
}

// cmdShare prints an item's shareable text (no secrets).
func (a *App) cmdShare(args []string) error {
	fs, err := parseFlags(args, []string{"print"}, nil, nil)
	if err != nil {
		return err
	}
	vs, _, _, err := a.views(true)
	if err != nil {
		return err
	}
	v, err := a.resolve(live(vs), strings.Join(fs.rest, " "))
	if err != nil {
		return err
	}
	_, err = fmt.Fprint(a.out, shareText(v))
	return err
}
