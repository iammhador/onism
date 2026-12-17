package cli

import (
	"encoding/json"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	"vault/internal/capture"
	"vault/internal/entry"
	"vault/internal/keys"
)

// addForm is a new item filled in field by field (the app's form and the
// launcher's step-by-step menus), so nothing has to be written in the
// one-line syntax and no word of the title is ever read as @where, #tag or
// k=v.
type addForm struct {
	Type   string `json:"type"`
	Where  string `json:"where"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	When   string `json:"when"` // "tomorrow 10:00", "+2h", or 2026-11-28T10:00
	Tags   []string
	Fields []struct {
		K string `json:"k"`
		V string `json:"v"`
	} `json:"fields"`
}

func (f *addForm) UnmarshalJSON(b []byte) error {
	type plain addForm
	var x struct {
		plain
		Tags any `json:"tags"` // ["a","b"] or "a, #b c"
	}
	if err := json.Unmarshal(b, &x); err != nil {
		return err
	}
	*f = addForm(x.plain)
	switch t := x.Tags.(type) {
	case string:
		f.Tags = strings.FieldsFunc(t, func(r rune) bool { return r == ',' || r == ' ' })
	case []any:
		for _, v := range t {
			if s, ok := v.(string); ok {
				f.Tags = append(f.Tags, s)
			}
		}
	}
	return nil
}

var (
	tagCleanRe = regexp.MustCompile(`[^\p{L}\p{M}\p{N}_-]+`)
	placeRe    = regexp.MustCompile(`^[\p{L}\p{M}\p{N}_-]+(/[\p{L}\p{M}\p{N}_.-]+)?$`)
)

func cleanTags(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.ToLower(strings.TrimLeft(strings.TrimSpace(t), "#+"))
		t = strings.Trim(tagCleanRe.ReplaceAllString(t, "-"), "-")
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

func readForm(r io.Reader) (addForm, error) {
	var f addForm
	b, err := io.ReadAll(io.LimitReader(r, 256<<10))
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, fail(exitUsage, "--form: %v", err)
	}
	return f, nil
}

// prepareForm turns a form into an item, the same as prepareAdd does for a
// line. Secret fields are refused here; they come separately.
func (a *App) prepareForm(f addForm, prompt bool) (*keys.Workspace, entry.Item, error) {
	var it entry.Item
	typ := strings.ToLower(strings.TrimSpace(f.Type))
	if typ == "" {
		typ = "note"
	}
	if !entry.IsType(typ) {
		return nil, it, badReq("unknown type " + `"` + typ + `"`)
	}
	title := strings.Join(strings.Fields(f.Title), " ")
	body := strings.TrimRight(strings.ReplaceAll(f.Body, "\r\n", "\n"), " \n")
	if title == "" {
		// A note may be just text: its first line becomes the title.
		first, rest, _ := strings.Cut(strings.TrimSpace(body), "\n")
		title, body = strings.TrimSpace(first), strings.TrimSpace(rest)
		if len([]rune(title)) > 90 {
			title, body = string([]rune(title)[:80])+"…", strings.TrimSpace(f.Body)
		}
	}
	if title == "" {
		return nil, it, badReq("a title is needed")
	}
	if len([]rune(title)) > 300 {
		return nil, it, badReq("the title is too long (300 characters at most); put the rest in the text")
	}
	place := strings.TrimPrefix(strings.TrimSpace(f.Where), "@")
	if place != "" && !placeRe.MatchString(place) {
		return nil, it, badReq("a place is a workspace or workspace/project of letters, digits, - and _ (e.g. agency/webshop)")
	}
	wss, locked, err := a.workspaces(prompt)
	if err != nil {
		return nil, it, err
	}
	w, project, err := a.target(place, wss, locked)
	if err != nil {
		return nil, it, err
	}
	it = entry.Item{Type: typ, Project: project, Title: title, Body: body, Tags: cleanTags(f.Tags)}
	for _, fl := range f.Fields {
		k := strings.ToLower(strings.TrimSpace(fl.K))
		v := strings.TrimSpace(fl.V)
		if v == "" {
			continue
		}
		if !fieldKeyRe.MatchString(k) {
			return nil, it, badReq("field names are letters, digits, - and _: " + `"` + fl.K + `"`)
		}
		if capture.IsSecretKey(k) {
			return nil, it, badReq(k + " is a secret: it is sent on its own, never as a plain field")
		}
		v = normalizeURLField(typ, k, v) // meet.google.com/abc → https://…; a login's "gmail" → its sign-in page
		it.SetField(entry.Field{K: k, V: v})
	}
	if w := strings.TrimSpace(f.When); w != "" {
		t, err := parseWhenText(w, a.now())
		if err != nil {
			return nil, it, err
		}
		it.Due = t.Format(time.RFC3339)
		if it.Type == "note" {
			it.Type = "reminder"
		}
	} else if it.Type == "reminder" || it.Type == "meeting" {
		return nil, it, badReq("when is it? pick a day and time")
	}
	if it.Type == "meeting" && strings.TrimSpace(it.Body) == "" {
		it.Body = meetingTemplate
	}
	return w, it, nil
}

// places lists where things can go: every workspace, the projects that
// already have items (most used first), and the configured aliases.
// archivedPlaces lists projects whose items are all archived.
func (a *App) archivedPlaces() []string {
	vs, err := a.liveViews()
	if err != nil {
		return nil
	}
	arch, act := map[string]bool{}, map[string]bool{}
	for _, v := range vs {
		if v.Project == "" {
			continue
		}
		if v.Archived {
			arch[where(v)] = true
		} else {
			act[where(v)] = true
		}
	}
	out := []string{}
	for p := range arch {
		if !act[p] {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func (a *App) places() ([]map[string]any, error) {
	wss, _, err := a.workspaces(false)
	if err != nil {
		return nil, err
	}
	vs, err := a.liveViews()
	if err != nil {
		return nil, err
	}
	count := map[string]int{}
	last := map[string]time.Time{}
	for _, v := range active(vs) {
		k := where(v)
		count[k]++
		if v.Updated.After(last[k]) {
			last[k] = v.Updated
		}
	}
	alias := map[string]string{} // "agency/webshop" → "webshop"
	for n, t := range a.Cfg.Alias {
		alias[t] = n
	}
	seen := map[string]bool{}
	var out []map[string]any
	add := func(path string) {
		if seen[path] {
			return
		}
		seen[path] = true
		short := path
		if n, ok := alias[path]; ok {
			short = n
		} else if ws, p, ok := strings.Cut(path, "/"); ok && a.projectOwner(p) == ws {
			short = p
		}
		ts := ""
		if t := last[path]; !t.IsZero() {
			ts = t.Format(time.RFC3339)
		}
		out = append(out, map[string]any{"path": path, "short": short, "count": count[path], "last": ts, "project": strings.Contains(path, "/"), "color": a.Cfg.Colors[path]})
	}
	for p := range count {
		if strings.Contains(p, "/") {
			add(p)
		}
	}
	hidden := map[string]bool{}
	for _, p := range a.archivedPlaces() {
		hidden[p] = true
	}
	for _, t := range a.Cfg.Alias {
		ws, _, _ := strings.Cut(t, "/")
		if findWS(wss, ws) != nil && !hidden[t] {
			add(t)
		}
	}
	for _, w := range wss {
		add(w.Name)
	}
	// Most recently used first; places never used keep their order (projects,
	// aliases, workspaces) after them.
	sort.SliceStable(out, func(i, j int) bool { return out[i]["last"].(string) > out[j]["last"].(string) })
	return out, nil
}
