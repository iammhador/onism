package cli

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"vault/internal/clip"
	"vault/internal/entry"
	"vault/internal/search"
	"vault/internal/store"
	"vault/internal/totp"
)

// splitTarget pulls a leading @target and an optional type word from args.
func splitTarget(args []string) (target, typ string, rest []string) {
	for i, a := range args {
		switch {
		case i == 0 && strings.HasPrefix(a, "@") && len(a) > 1:
			target = a[1:]
		case typ == "" && entry.IsType(a) && len(rest) == 0:
			typ = a
		default:
			rest = append(rest, a)
		}
	}
	return
}

func filterType(vs []*store.View, typ string) []*store.View {
	if typ == "" {
		return vs
	}
	var out []*store.View
	for _, v := range vs {
		if v.Type == typ {
			out = append(out, v)
		}
	}
	return out
}

func hideDone(vs []*store.View) []*store.View {
	var out []*store.View
	for _, v := range vs {
		if !v.Done && !v.Archived {
			out = append(out, v)
		}
	}
	return out
}

// output prints views as text grouped by type, as JSON, or as menu rows.
func (a *App) output(vs []*store.View, fs *flagSet, grouped bool) error {
	switch {
	case fs.b["json"]:
		out := make([]jsonItem, 0, len(vs))
		for _, v := range vs {
			out = append(out, toJSON(v, fs.b["body"], false))
		}
		return a.writeJSON(out)
	case fs.b["menu"]:
		for _, v := range vs {
			fmt.Fprintln(a.out, a.menuRow(v))
		}
		return nil
	}
	if len(vs) == 0 {
		fmt.Fprintln(a.out, a.sty.dim("nothing here"))
		return nil
	}
	if !grouped {
		for _, v := range vs {
			fmt.Fprintln(a.out, a.listLine(v))
		}
		return nil
	}
	byType := map[string][]*store.View{}
	for _, v := range vs {
		byType[v.Type] = append(byType[v.Type], v)
	}
	first := true
	for _, t := range []string{"meeting", "reminder", "note", "login", "server", "env", "link", "sshkey", "snippet"} {
		group := byType[t]
		if len(group) == 0 {
			continue
		}
		if t == "reminder" || t == "meeting" {
			sortDue(group)
			pinnedFirst(group)
		}
		if !first {
			fmt.Fprintln(a.out)
		}
		first = false
		fmt.Fprintln(a.out, a.sty.dim(strings.ToUpper(t)+"S · "+strconv.Itoa(len(group))))
		for _, v := range group {
			fmt.Fprintln(a.out, a.listLine(v))
		}
	}
	return nil
}

func sortDue(vs []*store.View) {
	sort.SliceStable(vs, func(i, j int) bool {
		ti, _ := dueTime(vs[i])
		tj, _ := dueTime(vs[j])
		return ti.Before(tj)
	})
}

var listFlags = []string{"json", "menu", "all", "body"}

func (a *App) cmdLs(args []string) error {
	fs, err := parseFlags(args, listFlags, []string{"type"}, nil)
	if err != nil {
		return err
	}
	target, typ, rest := splitTarget(fs.rest)
	if t := fs.v["type"]; t != "" {
		typ = t
	}
	if len(rest) > 0 {
		return a.cmdFind(args)
	}
	vs, wss, locked, err := a.views(true)
	if err != nil {
		return err
	}
	if target != "" {
		if _, _, err := a.target(target, wss, locked); err != nil {
			return err
		}
	}
	vs = filterType(a.filterTarget(live(vs), target), typ)
	if !fs.b["all"] {
		vs = hideDone(vs)
	}
	pinnedFirst(vs)
	return a.output(vs, fs, true)
}

func (a *App) cmdFind(args []string) error {
	fs, err := parseFlags(args, listFlags, []string{"type"}, nil)
	if err != nil {
		return err
	}
	target, typ, rest := splitTarget(fs.rest)
	if t := fs.v["type"]; t != "" {
		typ = t
	}
	vs, wss, locked, err := a.views(true)
	if err != nil {
		return err
	}
	if target != "" {
		if _, _, err := a.target(target, wss, locked); err != nil {
			return err
		}
	}
	vs = filterType(a.filterTarget(live(vs), target), typ)
	if !fs.b["all"] {
		vs = hideDone(vs)
	}
	return a.output(search.Rank(strings.Join(rest, " "), vs), fs, false)
}

func (a *App) cmdShow(args []string) error {
	fs, err := parseFlags(args, []string{"reveal", "json"}, nil, nil)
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
	if fs.b["json"] {
		return a.writeJSON(toJSON(v, true, fs.b["reveal"]))
	}
	a.show(v, fs.b["reveal"])
	return nil
}

// pickField chooses what `get` copies. With no name: the first secret, else
// the url, else the text.
func pickField(v *store.View, name string) (val string, secret bool, label string, err error) {
	switch strings.ToLower(name) {
	case "":
		for _, f := range v.Fields {
			if f.Secret {
				return f.V, true, f.K, nil
			}
		}
		if f, ok := v.Field("url"); ok {
			return f.V, false, "url", nil
		}
		return fullBody(v), false, "text", nil
	case "body", "text":
		return fullBody(v), false, "text", nil
	case "title":
		return v.Title, false, "title", nil
	}
	for _, f := range v.Fields {
		if strings.EqualFold(f.K, name) {
			return f.V, f.Secret, f.K, nil
		}
	}
	var have []string
	for _, f := range v.Fields {
		have = append(have, f.K)
	}
	return "", false, "", fail(exitUsage, "%q has no field %q (has: %s)", v.Title, name, strings.Join(append(have, "title", "body"), ", "))
}

func (a *App) copyValue(val string, secret bool) error {
	return clip.Copy(val, secret, time.Duration(a.Cfg.ClipSeconds)*time.Second, a.self)
}

func (a *App) cmdGet(args []string) error {
	fs, err := parseFlags(args, []string{"print"}, nil, map[string]string{"-p": "print"})
	if err != nil {
		return err
	}
	if len(fs.rest) == 0 {
		return fail(exitUsage, "usage: onism get <ref> [field]")
	}
	vs, _, _, err := a.views(true)
	if err != nil {
		return err
	}
	all := live(vs)
	ref, field := strings.Join(fs.rest, " "), ""
	// "onism get cpanel user": treat a trailing word as the field when the
	// whole phrase doesn't name an item but the rest does.
	if len(fs.rest) > 1 {
		head := strings.Join(fs.rest[:len(fs.rest)-1], " ")
		last := fs.rest[len(fs.rest)-1]
		if v, err := a.quietResolve(all, head); err == nil {
			if _, _, _, ferr := pickField(v, last); ferr == nil {
				ref, field = head, last
			}
		}
	}
	v, err := a.resolve(all, ref)
	if err != nil {
		return err
	}
	val, secret, label, err := pickField(v, field)
	if err != nil {
		return err
	}
	if fs.b["print"] {
		fmt.Fprintln(a.out, val)
		return nil
	}
	if err := a.copyValue(val, secret); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "copied %s · %s · clears in %ds\n", label, v.Title, a.Cfg.ClipSeconds)
	return nil
}

// quietResolve is resolve without prompting: an exact id prefix or a single
// search hit.
func (a *App) quietResolve(vs []*store.View, ref string) (*store.View, error) {
	for _, v := range vs {
		if len(ref) >= 3 && strings.HasPrefix(v.ID, ref) {
			return v, nil
		}
	}
	if v := search.Best(search.Hits(ref, vs)); v != nil {
		return v, nil
	}
	return nil, fail(exitAmbiguous, "ambiguous")
}

func (a *App) cmdDue(args []string) error {
	fs, err := parseFlags(args, []string{"json", "menu"}, []string{"within"}, nil)
	if err != nil {
		return err
	}
	within := 24 * time.Hour
	if s := fs.v["within"]; s != "" {
		if strings.HasSuffix(s, "d") {
			n, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
			if err != nil {
				return fail(exitUsage, "bad --within %q", s)
			}
			within = time.Duration(n) * 24 * time.Hour
		} else if within, err = time.ParseDuration(s); err != nil {
			return fail(exitUsage, "bad --within %q (e.g. 2h, 3d)", s)
		}
	}
	vs, _, _, err := a.views(true)
	if err != nil {
		return err
	}
	now := a.now()
	limit := now.Add(within)
	var due []*store.View
	for _, v := range live(vs) {
		if t, ok := dueTime(v); ok && isPending(v, now) && t.Before(limit) {
			due = append(due, v)
		}
	}
	sortDue(due)
	return a.output(due, fs, false)
}

// cmdActions lists what can be done with an item, as menu rows whose
// subtext is the action key the menu script dispatches on.
func (a *App) cmdActions(args []string) error {
	fs, err := parseFlags(args, []string{"menu"}, nil, nil)
	if err != nil {
		return err
	}
	vs, _, _, err := a.views(false)
	if err != nil {
		return err
	}
	v, err := a.resolve(live(vs), strings.Join(fs.rest, " "))
	if err != nil {
		return err
	}
	type act struct{ glyph, label, key string }
	var acts []act
	if v.Type == "server" {
		if _, err := sshTargetOf(v); err == nil {
			acts = append(acts, act{glyphs["server"], "Connect (ssh in a terminal)", "ssh"})
		}
	}
	if v.Type == "login" {
		if _, ok := v.Field("pass"); ok {
			acts = append(acts, act{glyphs["fill"], "Type into the page (user, Tab, password)", "fill"})
		}
	}
	for _, f := range v.Fields {
		switch {
		case f.Secret && totp.IsField(f.K):
			// The code, not the key: the key is only for setting up.
			acts = append(acts, act{glyphs["copy"], "Copy 2FA code", "otp"})
		case f.Secret:
			acts = append(acts, act{glyphs["copy"], "Copy " + f.K, "get:" + f.K})
		}
	}
	for _, f := range v.Fields {
		if f.Secret {
			continue
		}
		if f.K == "url" {
			acts = append(acts, act{glyphs["open"], "Open URL", "open:url"})
		}
		acts = append(acts, act{glyphs["copy"], "Copy " + f.K, "get:" + f.K})
	}
	if v.Type == "note" || v.Type == "meeting" || strings.TrimSpace(fullBody(v)) != "" {
		acts = append(acts, act{glyphs["copy"], "Copy text", "get:body"})
	}
	acts = append(acts, act{glyphs["show"], "Show", "show"})
	if v.Type == "note" || v.Type == "meeting" {
		acts = append(acts, act{glyphs["append"], "Add a line", "append"})
	}
	if v.Due != "" && !v.Done && v.Type != "meeting" {
		acts = append(acts, act{glyphs["done"], "Mark done", "done"})
	}
	acts = append(acts, act{glyphs["edit"], "Edit", "edit"})
	acts = append(acts, act{glyphs["share"], "Send with LocalSend (no passwords)", "share"})
	if v.Pinned {
		acts = append(acts, act{glyphs["pin"], "Unpin", "unpin"})
	} else if !v.Archived {
		acts = append(acts, act{glyphs["pin"], "Pin to top", "pin"})
	}
	if v.Archived {
		acts = append(acts, act{glyphs["archive"], "Bring back from archive", "unarchive"})
	} else {
		acts = append(acts, act{glyphs["archive"], "Archive", "archive"})
	}
	for _, x := range acts {
		if fs.b["menu"] {
			fmt.Fprintf(a.out, "%s\t%s\t%s\n", x.glyph, x.label, x.key)
		} else {
			fmt.Fprintf(a.out, "%-16s %s\n", x.key, x.label)
		}
	}
	return nil
}

func runClipClear(args []string) int {
	n := 20
	if len(args) > 0 {
		if v, err := strconv.Atoi(args[0]); err == nil && v > 0 && v <= 3600 {
			n = v
		}
	}
	if err := clip.RunClearer(n, os.Stdin); err != nil {
		return 1
	}
	return 0
}
