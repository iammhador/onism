package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"vault/internal/entry"
	"vault/internal/store"
)

// style is deliberately quiet: bold, dim and one red accent for things that
// need attention (overdue, conflicts, secrets). The same tone carries to the
// phone later.
type style struct{ on bool }

func newStyle(w io.Writer) style {
	f, ok := w.(*os.File)
	return style{on: ok && term.IsTerminal(int(f.Fd())) && os.Getenv("NO_COLOR") == ""}
}

func (s style) wrap(code, x string) string {
	if !s.on || x == "" {
		return x
	}
	return "\x1b[" + code + "m" + x + "\x1b[0m"
}
func (s style) bold(x string) string { return s.wrap("1", x) }
func (s style) dim(x string) string  { return s.wrap("2", x) }
func (s style) red(x string) string  { return s.wrap("31", x) }

const mask = "••••••••"

// Menu glyphs (Nerd Font Material Design, as shipped with Omarchy).
var glyphs = map[string]string{
	"note":     "\U000f11d7",
	"meeting":  "\U000f000e",
	"login":    "\U000f0306",
	"server":   "\U000f048b",
	"env":      "\U000f0169",
	"reminder": "\U000f009c",
	"link":     "\U000f0339",
	"sshkey":   "\U000f0306",
	"snippet":  "\U000f018d",
	"copy":     "\U000f018f",
	"show":     "\U000f0208",
	"open":     "\U000f03cc",
	"edit":     "\U000f03eb",
	"done":     "\U000f012c",
	"append":   "\U000f039d",
	"lock":     "\U000f033e",
	"pin":      "\U000f0403",
	"archive":  "\U000f003c",
	"fill":     "\U000f030c",
	"share":    "\U000f0497",
}

func dueTime(v *store.View) (time.Time, bool) {
	if v.Due == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, v.Due)
	return t.Local(), err == nil
}

func where(v *store.View) string {
	if v.Project != "" {
		return v.WS.Name + "/" + v.Project
	}
	return v.WS.Name
}

// rel formats t relative to now: "in 2h", "3d ago".
func rel(t, now time.Time) string {
	d := t.Sub(now)
	past := d < 0
	if past {
		d = -d
	}
	var s string
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		s = fmt.Sprintf("%dm", int(d.Round(time.Minute).Minutes()))
	case d < 48*time.Hour:
		s = fmt.Sprintf("%dh", int(d.Round(time.Hour).Hours()))
	default:
		s = fmt.Sprintf("%dd", int(d.Round(24*time.Hour).Hours()/24))
	}
	if past {
		return s + " ago"
	}
	return "in " + s
}

func (a *App) dueLabel(v *store.View) string {
	t, ok := dueTime(v)
	if !ok {
		return ""
	}
	now := a.now()
	s := t.Format("Mon 02 Jan 3:04 PM") + " (" + rel(t, now) + ")"
	if isOverdue(v, now) {
		return a.sty.red(s)
	}
	return s
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// listLine is one compact row: id, type, title, place, tags, due.
func (a *App) listLine(v *store.View) string {
	title := truncate(v.Title, 48)
	if v.Done {
		title = a.sty.dim(title + " ✓")
	}
	parts := []string{
		a.sty.dim(v.ShortID()),
		fmt.Sprintf("%-8s", v.Type),
		fmt.Sprintf("%-48s", title),
		a.sty.dim(where(v)),
	}
	if len(v.Tags) > 0 {
		parts = append(parts, a.sty.dim("#"+strings.Join(v.Tags, " #")))
	}
	if d := a.dueLabel(v); d != "" {
		parts = append(parts, d)
	}
	if v.Pinned {
		parts = append(parts, a.sty.red("pinned"))
	}
	if v.Archived {
		parts = append(parts, a.sty.dim("archived"))
	}
	if v.Conflict {
		parts = append(parts, a.sty.red("[conflict]"))
	}
	return strings.Join(parts, "  ")
}

// fullBody is the body followed by appended lines.
func fullBody(v *store.View) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(v.Body, "\n"))
	isLog := hasTag(v.Tags, "log")
	for i, ap := range v.Appends {
		if i == 0 && b.Len() > 0 {
			b.WriteString("\n\n")
		} else if i > 0 {
			b.WriteString("\n")
		}
		t := time.UnixMilli(ap.TS).Local()
		stamp := t.Format("02 Jan 3:04 PM")
		if isLog {
			stamp = t.Format("3:04 PM")
		}
		b.WriteString("- " + stamp + " · " + ap.Text)
	}
	return b.String()
}

func hasTag(tags []string, t string) bool {
	for _, x := range tags {
		if x == t {
			return true
		}
	}
	return false
}

// renderMarkdown applies light terminal styling: headings bold, bullets as
// dots, fenced code dimmed. It never reflows text.
func (a *App) renderMarkdown(md string) string {
	var out []string
	inCode := false
	for _, line := range strings.Split(md, "\n") {
		trim := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trim, "```"):
			inCode = !inCode
			out = append(out, a.sty.dim(line))
		case inCode:
			out = append(out, a.sty.dim(line))
		case strings.HasPrefix(trim, "#"):
			out = append(out, a.sty.bold(strings.TrimSpace(strings.TrimLeft(trim, "#"))))
		case strings.HasPrefix(trim, "- [ ] "), strings.HasPrefix(trim, "- [x] "):
			out = append(out, line)
		case strings.HasPrefix(trim, "- "), strings.HasPrefix(trim, "* "):
			indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
			out = append(out, indent+"• "+trim[2:])
		default:
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// show prints one item as a readable page.
func (a *App) show(v *store.View, reveal bool) {
	w := a.out
	fmt.Fprintln(w, a.sty.bold(v.Title))
	meta := []string{v.Type, where(v), v.ShortID(), "updated " + rel(v.Updated, a.now())}
	fmt.Fprintln(w, a.sty.dim(strings.Join(meta, " · ")))
	if len(v.Tags) > 0 {
		fmt.Fprintln(w, a.sty.dim("#"+strings.Join(v.Tags, " #")))
	}
	if d := a.dueLabel(v); d != "" {
		status := ""
		if v.Done {
			status = " ✓ done"
		}
		fmt.Fprintln(w, "due "+d+status)
	}
	if v.Conflict {
		fmt.Fprintln(w, a.sty.red(fmt.Sprintf("conflict: %d versions from different devices; `onism resolve %s`", len(v.Heads), v.ShortID())))
	}
	if len(v.Fields) > 0 {
		fmt.Fprintln(w)
		width := 0
		for _, f := range v.Fields {
			if len(f.K) > width {
				width = len(f.K)
			}
		}
		for _, f := range v.Fields {
			val := f.V
			if f.Secret && !reveal {
				val = a.sty.red(mask) + a.sty.dim(fmt.Sprintf("  onism get %s %s", v.ShortID(), f.K))
			}
			fmt.Fprintf(w, "%s  %s\n", a.sty.dim(fmt.Sprintf("%-*s", width, f.K)), val)
		}
	}
	if body := fullBody(v); body != "" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, a.renderMarkdown(body))
	}
}

// ---- JSON ------------------------------------------------------------------

type jsonField struct {
	K      string `json:"k"`
	V      string `json:"v,omitempty"`
	Secret bool   `json:"secret,omitempty"`
}

type jsonItem struct {
	ID        string          `json:"id"`
	Short     string          `json:"short"`
	Where     string          `json:"where"`
	Overdue   bool            `json:"overdue,omitempty"`
	Workspace string          `json:"workspace"`
	Project   string          `json:"project,omitempty"`
	Type      string          `json:"type"`
	Title     string          `json:"title"`
	Body      string          `json:"body,omitempty"`
	Fields    []jsonField     `json:"fields,omitempty"`
	Tags      []string        `json:"tags,omitempty"`
	Due       string          `json:"due,omitempty"`
	Done      bool            `json:"done,omitempty"`
	Pinned    bool            `json:"pinned,omitempty"`
	Archived  bool            `json:"archived,omitempty"`
	Created   time.Time       `json:"created"`
	Updated   time.Time       `json:"updated"`
	Conflict  bool            `json:"conflict,omitempty"`
	Version   string          `json:"version"`
	Files     []entry.FileRef `json:"files,omitempty"`
	// Snippet is a one-line preview of the text (lists only, never secrets).
	Snippet string `json:"snippet,omitempty"`
	// Tasks counts Markdown tasks ("- [ ]" / "- [x]") in the text.
	TasksOpen int `json:"tasks_open,omitempty"`
	TasksDone int `json:"tasks_done,omitempty"`
}

// toJSON never includes secret values unless reveal is set.
func toJSON(v *store.View, withBody, reveal bool) jsonItem {
	j := jsonItem{
		ID: v.ID, Short: v.ShortID(), Where: where(v), Workspace: v.WS.Name, Project: v.Project, Type: v.Type, Title: v.Title,
		Tags: v.Tags, Due: v.Due, Done: v.Done, Pinned: v.Pinned, Archived: v.Archived, Created: v.Created, Updated: v.Updated, Conflict: v.Conflict, Version: v.Version(),
		Files: v.Files,
	}
	body := fullBody(v)
	if withBody {
		j.Body = body
	} else {
		j.Snippet = snippet(v, body)
	}
	j.TasksOpen, j.TasksDone = countTasks(body)
	j.Overdue = isOverdue(v, time.Now())
	for _, f := range v.Fields {
		jf := jsonField{K: f.K, Secret: f.Secret}
		if !f.Secret || reveal {
			jf.V = f.V
		}
		j.Fields = append(j.Fields, jf)
	}
	return j
}

func (a *App) writeJSON(x any) error {
	enc := json.NewEncoder(a.out)
	enc.SetIndent("", "  ")
	return enc.Encode(x)
}

// ---- menu rows ---------------------------------------------------------------

// menuRow is "<glyph>\t<label>\t<subtext>" for omarchy-menu-select. The menu
// returns "<label>\t<subtext>"; the id is the last " · " part of the subtext.
func (a *App) menuRow(v *store.View) string { return a.menuRowLabeled(v, "") }

// menuRowLabeled is menuRow with a prefix on the label (a day and time).
func (a *App) menuRowLabeled(v *store.View, prefix string) string {
	sub := []string{where(v), v.Type}
	if v.Pinned {
		sub = append([]string{"pinned"}, sub...)
	}
	if v.Archived {
		sub = append([]string{"archived"}, sub...)
	}
	if t, ok := dueTime(v); ok && !v.Done {
		sub = append(sub, t.Format("Mon 02 Jan 3:04 PM"))
	}
	sub = append(sub, v.ID[:8])
	label := prefix + strings.Join(strings.Fields(v.Title), " ") // one line: no tabs or newlines
	if v.Done {
		label += " ✓"
	}
	return glyphs[v.Type] + "\t" + label + "\t" + strings.Join(sub, " · ")
}
