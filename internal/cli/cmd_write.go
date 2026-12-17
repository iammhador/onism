package cli

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strconv"
	"strings"
	"time"

	"vault/internal/capture"
	"vault/internal/editor"
	"vault/internal/entry"
	"vault/internal/keys"
	"vault/internal/store"
)

// lineTokens returns capture tokens from args, or from stdin when --stdin is
// set (the launcher pipes text in so it never shows up in argv).
func (a *App) lineTokens(fs *flagSet) ([]string, error) {
	if !fs.b["stdin"] {
		return fs.rest, nil
	}
	b, err := io.ReadAll(io.LimitReader(a.in, 64<<10))
	if err != nil {
		return nil, err
	}
	toks, err := capture.Split(strings.TrimSpace(string(b)))
	if err != nil {
		return nil, fail(exitUsage, "%v", err)
	}
	return append(toks, fs.rest...), nil
}

// meetingTemplate is the body a new meeting starts with. Action items are
// Markdown tasks, which the app can tick.
const meetingTemplate = "## Agenda\n- \n\n## Notes\n\n## Action items\n- [ ] \n"

// sigilFreeWhen lets `onism remind tomorrow 10:00 …` work without "!", which
// bash would try to expand from history. The first word after @where is read
// as the date when it parses as one.
func sigilFreeWhen(toks []string, now time.Time) []string {
	i := 0
	if len(toks) > 0 && strings.HasPrefix(toks[0], "@") {
		i = 1
	}
	if i >= len(toks) || strings.HasPrefix(toks[i], "!") {
		return toks
	}
	next := ""
	if i+1 < len(toks) {
		next = toks[i+1]
	}
	if _, _, err := capture.ParseWhen(toks[i], next, now); err != nil {
		return toks
	}
	out := append([]string{}, toks...)
	out[i] = "!" + out[i]
	return out
}

const pwChars = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789-_.!@#%+="

func generatePassword(n int) string {
	b := make([]byte, n)
	max := big.NewInt(int64(len(pwChars)))
	for i := range b {
		x, err := rand.Int(rand.Reader, max)
		if err != nil {
			panic(err)
		}
		b[i] = pwChars[x.Int64()]
	}
	return string(b)
}

func (a *App) put(w keys.Workspace, id string, it entry.Item, prev, absorb []string) error {
	_, err := a.st.Append(w, &entry.Payload{Op: entry.OpPut, ItemID: id, Item: &it, Prev: prev, Absorb: absorb, TS: a.now().UnixMilli()})
	return err
}

// editLoop opens the editor until the form parses or the user gives up.
func (a *App) editLoop(it entry.Item, body string) (entry.Item, bool, error) {
	text := formFor(it, body)
	for attempt := 0; ; attempt++ {
		edited, err := editor.Edit(a.Cfg.Editor, text)
		if editor.Warning != "" {
			a.warn("%s", editor.Warning)
		}
		if err != nil {
			return it, false, fail(exitNeedsTerminal, "%v", err)
		}
		if edited == text {
			return it, false, nil
		}
		out, perr := parseForm(edited, it, a.now())
		if perr == nil {
			return out, true, nil
		}
		if attempt >= 2 {
			return it, false, perr
		}
		text = "# error: " + perr.Error() + "\n" + stripErrors(edited)
	}
}

func stripErrors(s string) string {
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		if !strings.HasPrefix(l, "# error: ") {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

// prepareAdd parses a capture line into an item and its workspace.
func (a *App) prepareAdd(toks []string, forceType string, prompt bool) (*capture.Parsed, *keys.Workspace, entry.Item, error) {
	var it entry.Item
	if forceType == "reminder" || forceType == "meeting" {
		toks = sigilFreeWhen(toks, a.now())
	}
	if forceType == "meeting" {
		// Say the type up front so k=v words (with=, url=) become fields.
		i := 0
		if len(toks) > 0 && strings.HasPrefix(toks[0], "@") {
			i = 1
		}
		if i >= len(toks) || !strings.EqualFold(toks[i], "meeting") {
			toks = append(append(append([]string{}, toks[:i]...), "meeting"), toks[i:]...)
		}
	}
	p, err := capture.Parse(toks, a.now())
	if err != nil {
		return nil, nil, it, fail(exitUsage, "%v", err)
	}
	if forceType == "reminder" && p.Due == nil {
		return nil, nil, it, fail(exitUsage, "when? e.g. onism remind tomorrow 10:00 call Rahim")
	}
	if forceType != "" && p.Type != forceType {
		if p.TypeSet {
			p.Title = strings.TrimSpace(p.Type + " " + p.Title) // "onism note login page broken"
		}
		p.Type = forceType
	}
	wss, locked, err := a.workspaces(prompt)
	if err != nil {
		return nil, nil, it, err
	}
	w, project, err := a.target(p.Target, wss, locked)
	if err != nil {
		return nil, nil, it, err
	}
	for i := range p.Fields { // url=gmail → the sign-in page, url=x.com/y → https://x.com/y
		p.Fields[i].V = normalizeURLField(p.Type, p.Fields[i].K, p.Fields[i].V)
	}
	it = entry.Item{Type: p.Type, Project: project, Title: p.Title, Body: p.Body, Fields: p.Fields, Tags: p.Tags}
	if it.Type == "meeting" && strings.TrimSpace(it.Body) == "" {
		it.Body = meetingTemplate
	}
	if p.Due != nil {
		it.Due = p.Due.Format(time.RFC3339)
	}
	return p, w, it, nil
}

// secretSpec says which secret an item type needs: the field key, a label
// for the prompt, whether it may be skipped, and whether it is still missing.
func secretSpec(it *entry.Item) (key, label string, optional, missing bool) {
	switch it.Type {
	case "login":
		key, label = "pass", "Password"
	case "server":
		key, label, optional = "pass", "Password", true
	case "env":
		key, label = "value", "Value"
	default:
		return "", "", false, false
	}
	for _, f := range it.Fields {
		if f.Secret {
			return key, label, optional, false
		}
	}
	return key, label, optional, true
}

func (a *App) cmdAdd(args []string, forceType string) error {
	fs, err := parseFlags(args, []string{"stdin", "form", "gen", "secret-stdin", "no-secret", "edit", "json"}, nil, map[string]string{"-e": "edit"})
	if err != nil {
		return err
	}
	var p *capture.Parsed
	var w *keys.Workspace
	var it entry.Item
	if fs.b["form"] {
		// One JSON object on stdin (the launcher's step-by-step menus).
		if fs.b["secret-stdin"] {
			return fail(exitUsage, "--form reads stdin; it cannot be combined with --secret-stdin")
		}
		f, err := readForm(a.in)
		if err != nil {
			return err
		}
		if forceType != "" {
			f.Type = forceType
		}
		if w, it, err = a.prepareForm(f, true); err != nil {
			return err
		}
		p = &capture.Parsed{HasInput: true}
	} else {
		toks, err := a.lineTokens(fs)
		if err != nil {
			return err
		}
		if p, w, it, err = a.prepareAdd(toks, forceType, true); err != nil {
			return err
		}
	}

	if fs.b["edit"] || (!p.HasInput && it.Type == "note") {
		edited, changed, err := a.editLoop(it, it.Body)
		if err != nil {
			return err
		}
		if !changed && !p.HasInput {
			fmt.Fprintln(a.out, "nothing saved")
			return nil
		}
		it = edited
	}
	if strings.TrimSpace(it.Title) == "" {
		return fail(exitUsage, "a title is needed, e.g. onism add @acme login cPanel")
	}

	generated := ""
	if !fs.b["no-secret"] {
		if generated, err = a.askSecret(&it, fs); err != nil {
			return err
		}
	}

	if err := a.put(*w, store.NewItemID(), it, nil, nil); err != nil {
		return err
	}
	if generated != "" {
		if err := a.copyValue(generated, true); err == nil {
			defer fmt.Fprintf(a.out, "generated password copied; clipboard clears in %ds\n", a.Cfg.ClipSeconds)
		}
	}
	msg := []string{"saved", where(&store.View{WS: w, Item: it}), it.Type, it.Title}
	if it.Due != "" {
		t, _ := time.Parse(time.RFC3339, it.Due)
		msg = append(msg, t.Local().Format("Mon 02 Jan 3:04 PM"))
	}
	if fs.b["json"] {
		return a.writeJSON(map[string]any{"saved": true, "workspace": w.Name, "project": it.Project, "type": it.Type, "title": it.Title, "due": it.Due})
	}
	fmt.Fprintln(a.out, strings.Join(msg, " · "))
	return nil
}

// askSecret fills in the secret a login, server or env item needs. It
// returns a generated password, if one was made.
func (a *App) askSecret(it *entry.Item, fs *flagSet) (string, error) {
	key, label, optional, missing := secretSpec(it)
	if !missing {
		return "", nil
	}
	prompt := fmt.Sprintf("%s for %s (Enter to generate): ", label, it.Title)
	if optional {
		prompt = fmt.Sprintf("%s for %s (Enter to skip): ", label, it.Title)
	} else if it.Type == "env" {
		prompt = fmt.Sprintf("Value of %s: ", it.Title)
	}
	var val string
	switch {
	case fs.b["gen"]:
		val = generatePassword(24)
	case fs.b["secret-stdin"]:
		if fs.b["stdin"] {
			return "", fail(exitUsage, "--secret-stdin and --stdin cannot both read stdin")
		}
		b, err := io.ReadAll(io.LimitReader(a.in, 64<<10))
		if err != nil {
			return "", err
		}
		val = strings.TrimRight(string(b), "\r\n")
	default:
		b, err := a.readSecret(prompt)
		if errors.Is(err, errNoTTY) {
			return "", fail(exitNeedsTerminal, "%s needs its secret typed in a terminal (or use --gen, --secret-stdin, --no-secret)", it.Type)
		}
		if err != nil {
			return "", err
		}
		val = string(b)
	}
	return setSecret(it, key, val, optional, fs.b["gen"])
}

// setSecret stores val as the item's secret. An empty value is skipped when
// optional, generated for logins, and refused for env values. It returns the
// generated password, if any.
func setSecret(it *entry.Item, key, val string, optional, generatedFlag bool) (string, error) {
	generated := ""
	if val == "" {
		if optional {
			return "", nil
		}
		if it.Type == "env" {
			return "", fail(exitUsage, "empty value")
		}
		val = generatePassword(24)
		generated = val
	} else if generatedFlag {
		generated = val
	}
	it.SetField(entry.Field{K: key, V: val, Secret: true})
	return generated, nil
}

// cmdLog appends a line to the project's note for today. The note's id is
// derived from workspace, project and date, so a laptop and the phone logging
// on the same day add to the same note.
func (a *App) cmdLog(args []string) error {
	fs, err := parseFlags(args, []string{"stdin"}, nil, nil)
	if err != nil {
		return err
	}
	var toks []string
	tgt := ""
	if fs.b["stdin"] {
		// A log line is plain text: "didn't" must not be read as a quote.
		// The place may be an argument (onism log --stdin @webshop), or the
		// first word of the text when it names a known place, so a line
		// like "@sam called" stays text.
		rest := fs.rest
		if len(rest) > 0 && strings.HasPrefix(rest[0], "@") {
			tgt, rest = rest[0][1:], rest[1:]
		}
		b, err := io.ReadAll(io.LimitReader(a.in, 64<<10))
		if err != nil {
			return err
		}
		toks = append(strings.Fields(string(b)), rest...)
		if tgt == "" && len(toks) > 0 && strings.HasPrefix(toks[0], "@") && a.isPlace(toks[0][1:]) {
			tgt, toks = toks[0][1:], toks[1:]
		}
	} else {
		toks = fs.rest
		if len(toks) > 0 && strings.HasPrefix(toks[0], "@") {
			tgt, toks = toks[0][1:], toks[1:]
		}
	}
	text := strings.TrimSpace(strings.Join(toks, " "))
	if text == "" {
		return fail(exitUsage, "usage: onism log [@where] text")
	}
	_, title, err := a.logLine(tgt, text, true)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "logged · %s\n", title)
	return nil
}

// logLine appends text to today's log note for tgt, creating the note if
// needed. It returns the note id and title.
func (a *App) logLine(tgt, text string, prompt bool) (string, string, error) {
	vs, wss, locked, err := a.views(prompt)
	if err != nil {
		return "", "", err
	}
	w, project, err := a.target(tgt, wss, locked)
	if err != nil {
		return "", "", err
	}
	now := a.now()
	date := now.Format("2006-01-02")
	label := project
	if label == "" {
		label = w.Name
	}
	// Derived from the workspace name, not its id, so the note keeps its id
	// when the workspace is re-keyed (onism rekey).
	id := store.DerivedItemID("log", w.Name, strings.ToLower(project), date)
	var cur *store.View
	for _, v := range vs {
		if v.ID == id && v.WS.ID == w.ID {
			cur = v
		}
	}
	title := fmt.Sprintf("%s · %s log", date, label)
	if cur == nil || cur.Deleted {
		var prev []string
		if cur != nil {
			prev = cur.HeadIDs()
		}
		// TS is pinned to the start of the day so every device writes a
		// byte-identical first version of the note.
		day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		it := entry.Item{Type: "note", Project: project, Title: title, Tags: []string{"log"}}
		if _, err := a.st.Append(*w, &entry.Payload{Op: entry.OpPut, ItemID: id, Item: &it, Prev: prev, TS: day.UnixMilli()}); err != nil {
			return "", "", err
		}
	} else if cur.Archived {
		// Writing to the day's log brings an archived log note back.
		it := cur.Item
		it.Archived = false
		if err := a.put(*w, id, it, cur.HeadIDs(), nil); err != nil {
			return "", "", err
		}
	}
	if _, err := a.st.Append(*w, &entry.Payload{Op: entry.OpAppend, ItemID: id, Text: text, TS: now.UnixMilli()}); err != nil {
		return "", "", err
	}
	return id, title, nil
}

func (a *App) cmdAppend(args []string) error {
	fs, err := parseFlags(args, []string{"stdin"}, nil, nil)
	if err != nil {
		return err
	}
	if len(fs.rest) < 1 {
		return fail(exitUsage, "usage: onism append <ref> text   (or --stdin)")
	}
	ref, words := fs.rest[0], fs.rest[1:]
	text := strings.Join(words, " ")
	if fs.b["stdin"] || text == "-" {
		b, err := io.ReadAll(io.LimitReader(a.in, 64<<10))
		if err != nil {
			return err
		}
		text = string(b)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return fail(exitUsage, "nothing to append")
	}
	vs, _, _, err := a.views(true)
	if err != nil {
		return err
	}
	v, err := a.resolve(live(vs), ref)
	if err != nil {
		return err
	}
	if _, err := a.st.Append(*v.WS, &entry.Payload{Op: entry.OpAppend, ItemID: v.ID, Text: text, TS: a.now().UnixMilli()}); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "appended · %s\n", v.Title)
	return nil
}

func (a *App) cmdEdit(args []string) error {
	if len(args) < 1 {
		return fail(exitUsage, "usage: onism edit <ref>")
	}
	vs, _, _, err := a.views(true)
	if err != nil {
		return err
	}
	v, err := a.resolve(live(vs), strings.Join(args, " "))
	if err != nil {
		return err
	}
	it, changed, err := a.editLoop(v.Item, fullBody(v))
	if err != nil {
		return err
	}
	if !changed {
		fmt.Fprintln(a.out, "no changes")
		return nil
	}
	// Something may have arrived while the editor was open (a sync, a line
	// added from the phone): saving over it would drop it without a word.
	if vs2, _, _, err := a.views(true); err == nil {
		if now, err := byID(vs2, v.ID); err == nil && now.Version() != v.Version() {
			return fail(exitErr, "%s changed while you were editing (another device or a new line): nothing saved. Your text:\n\n%s", v.Title, it.Body)
		}
	}
	// The edited body already contains the appended lines, so they are
	// absorbed into this version.
	if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), v.AppendIDs()); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "saved · %s\n", it.Title)
	return nil
}

func (a *App) cmdRm(args []string) error {
	fs, err := parseFlags(args, []string{"yes"}, nil, map[string]string{"-y": "yes"})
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
	if !fs.b["yes"] {
		if !a.interactive() {
			return fail(exitNeedsTerminal, "add --yes to delete without a terminal")
		}
		if !a.confirm(fmt.Sprintf("Delete %q (%s)?", v.Title, where(v))) {
			return fail(exitErr, "cancelled")
		}
	}
	if _, err := a.st.Append(*v.WS, &entry.Payload{Op: entry.OpDel, ItemID: v.ID, Prev: v.AllHeadIDs(), TS: a.now().UnixMilli()}); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "deleted · %s\n", v.Title)
	return nil
}

func (a *App) cmdDone(args []string) error {
	fs, err := parseFlags(args, []string{"undo"}, nil, nil)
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
	it := v.Item
	// A renewal that comes back moves to its next date instead of closing.
	if next, ok := renewForward(v, a.now()); ok && !fs.b["undo"] {
		it.Due, it.Done = next, false
		if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), nil); err != nil {
			return err
		}
		if t, err := time.Parse(time.RFC3339, next); err == nil {
			next = t.Local().Format("Mon 2 Jan 2006")
		}
		fmt.Fprintf(a.out, "paid · %s · next %s\n", v.Title, next)
		return nil
	}
	it.Done = !fs.b["undo"]
	if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), nil); err != nil {
		return err
	}
	state := "done"
	if !it.Done {
		state = "not done"
	}
	fmt.Fprintf(a.out, "%s · %s\n", state, v.Title)
	return nil
}

func (a *App) cmdResolve(args []string) error {
	fs, err := parseFlags(args, nil, []string{"keep"}, nil)
	if err != nil {
		return err
	}
	vs, _, _, err := a.views(true)
	if err != nil {
		return err
	}
	v, err := a.resolve(vs, strings.Join(fs.rest, " "))
	if err != nil {
		return err
	}
	if !v.Conflict {
		fmt.Fprintln(a.out, "no conflict")
		return nil
	}
	for i, h := range v.Heads {
		desc := "deleted"
		if h.Op == entry.OpPut {
			desc = fmt.Sprintf("%q, %d fields, %d chars of body", h.Item.Title, len(h.Item.Fields), len(h.Item.Body))
		}
		fmt.Fprintf(a.out, "  %d) %s  %s  %s\n", i+1, time.UnixMilli(h.TS).Local().Format("02 Jan 3:04 PM"), a.sty.dim(h.EntryID), desc)
	}
	choice := fs.v["keep"]
	if choice == "" {
		if choice, err = a.readLine(fmt.Sprintf("Keep which version? [1-%d] ", len(v.Heads))); err != nil {
			return fail(exitNeedsTerminal, "pass --keep N without a terminal")
		}
	}
	n, err := strconv.Atoi(choice)
	if err != nil || n < 1 || n > len(v.Heads) {
		return fail(exitUsage, "pick 1-%d", len(v.Heads))
	}
	h := v.Heads[n-1]
	if h.Op == entry.OpDel {
		_, err = a.st.Append(*v.WS, &entry.Payload{Op: entry.OpDel, ItemID: v.ID, Prev: v.AllHeadIDs(), TS: a.now().UnixMilli()})
	} else {
		err = a.put(*v.WS, v.ID, *h.Item, v.AllHeadIDs(), nil)
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(a.out, "resolved")
	return nil
}
