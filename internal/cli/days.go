package cli

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"vault/internal/capture"
	"vault/internal/store"
)

// A meeting is "on" from its start until meetingGrace later; after that it is
// simply past. Meetings are never overdue: only reminders are.
const meetingGrace = time.Hour

// isOverdue: a reminder (or any non-meeting item with a time) that is past
// and not done.
func isOverdue(v *store.View, now time.Time) bool {
	t, ok := dueTime(v)
	return ok && !v.Done && v.Type != "meeting" && t.Before(now)
}

// isPending: worth showing in "what's due" lists. Reminders until done;
// meetings until they are over.
func isPending(v *store.View, now time.Time) bool {
	t, ok := dueTime(v)
	if !ok || v.Done || v.Archived {
		return false
	}
	if v.Type == "meeting" {
		return t.Add(meetingGrace).After(now)
	}
	return true
}

var (
	taskRe    = regexp.MustCompile(`(?m)^\s*[-*+]\s+\[([ xX])\]\s*(.*)$`)
	logDateRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})\b`)
	// Markdown markers: emphasis pairs and code ticks, a quote or heading
	// mark at the start; "a > b" and "<b>" in plain text stay as written.
	mdNoise = regexp.MustCompile("(\\*\\*|__|`+)|(^|\\s)[*_](\\S)|(\\S)[*_]($|\\s)|^(>|#+)\\s*")
)

// countTasks counts Markdown tasks that have text.
func countTasks(body string) (open, done int) {
	for _, m := range taskRe.FindAllStringSubmatch(body, -1) {
		if strings.TrimSpace(m[2]) == "" {
			continue
		}
		if m[1] == " " {
			open++
		} else {
			done++
		}
	}
	return
}

// snippet is a short plain-text preview for lists. Logs show their latest
// line; other text items their first lines. Headings and empty template
// lines are skipped. Logins, servers and env items have none (their text is
// shown only when opened).
func snippet(v *store.View, body string) string {
	switch v.Type {
	case "note", "meeting", "reminder", "link":
	default:
		return ""
	}
	var lines []string
	for _, l := range strings.Split(body, "\n") {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "#") || t == "-" || t == "- [ ]" || t == "- [x]" || t == "```" {
			continue
		}
		t = strings.TrimSpace(strings.TrimLeft(t, "-*+ "))
		t = strings.TrimPrefix(strings.TrimPrefix(t, "[ ] "), "[x] ")
		t = strings.TrimSpace(mdNoise.ReplaceAllString(t, "$2$3$4$5"))
		if t != "" {
			lines = append(lines, t)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	if hasTag(v.Tags, "log") {
		return truncate(lines[len(lines)-1], 140)
	}
	if len(lines) > 3 {
		lines = lines[:3]
	}
	return truncate(strings.Join(lines, " · "), 140)
}

// ---- days ----------------------------------------------------------------------

// dayKey is the local calendar date of t.
func dayKey(t time.Time) string { return t.Local().Format("2006-01-02") }

// logDate is the date a work-log note is for ("2026-11-26 · …").
func logDate(v *store.View) (string, bool) {
	if !hasTag(v.Tags, "log") {
		return "", false
	}
	m := logDateRe.FindStringSubmatch(v.Title)
	if m == nil {
		return "", false
	}
	return m[1], true
}

type day struct {
	Date      string
	Scheduled []*store.View // meetings and reminders at a time that day
	Logs      []*store.View // that day's work-log notes
	Added     []*store.View // anything else created that day
}

func (d *day) empty() bool { return len(d.Scheduled)+len(d.Logs)+len(d.Added) == 0 }

// buildDays groups live items by local date from..to (inclusive dates):
// timed items under the day they happen, log notes under their date, other
// items under the day they were created. Every day in range is returned.
func buildDays(vs []*store.View, from, to time.Time) []*day {
	from = time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.Local)
	to = time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.Local)
	idx := map[string]*day{}
	var days []*day
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		x := &day{Date: d.Format("2006-01-02")}
		idx[x.Date] = x
		days = append(days, x)
	}
	for _, v := range vs {
		if v.Deleted || v.Archived {
			continue
		}
		if t, ok := dueTime(v); ok {
			if d := idx[dayKey(t)]; d != nil {
				d.Scheduled = append(d.Scheduled, v)
			}
			continue
		}
		if ld, ok := logDate(v); ok {
			if d := idx[ld]; d != nil {
				d.Logs = append(d.Logs, v)
			}
			continue
		}
		if d := idx[dayKey(v.Created)]; d != nil {
			d.Added = append(d.Added, v)
		}
	}
	for _, d := range days {
		sortDue(d.Scheduled)
		sort.SliceStable(d.Added, func(i, j int) bool { return d.Added[i].Created.Before(d.Added[j].Created) })
		sort.SliceStable(d.Logs, func(i, j int) bool { return where(d.Logs[i]) < where(d.Logs[j]) })
	}
	return days
}

// dayArg reads a day from words such as "today", "tomorrow", "mon",
// "2026-12-01", "25/12" or "+2d". No words means today.
func (a *App) dayArg(words []string) (time.Time, error) {
	now := a.now()
	if len(words) == 0 {
		return now, nil
	}
	switch strings.ToLower(words[0]) {
	case "yesterday", "yday":
		return now.AddDate(0, 0, -1), nil
	}
	t, _, err := capture.ParseWhen(strings.TrimPrefix(words[0], "!"), "", now)
	if err != nil {
		return now, fail(exitUsage, "%v", err)
	}
	// "mon" said on a Monday means today here, not next week.
	if strings.EqualFold(words[0], now.Weekday().String()[:3]) || strings.EqualFold(words[0], now.Weekday().String()) {
		return now, nil
	}
	return t, nil
}

func (a *App) dayHeading(d *day) string {
	t, _ := time.ParseInLocation("2006-01-02", d.Date, time.Local)
	label := t.Format("Mon 02 Jan")
	switch d.Date {
	case dayKey(a.now()):
		label += " · today"
	case dayKey(a.now().AddDate(0, 0, 1)):
		label += " · tomorrow"
	case dayKey(a.now().AddDate(0, 0, -1)):
		label += " · yesterday"
	}
	return strings.ToUpper(label)
}

func (a *App) printDay(d *day, verbose bool) {
	fmt.Fprintln(a.out, a.sty.bold(a.dayHeading(d)))
	if d.empty() {
		fmt.Fprintln(a.out, a.sty.dim("  nothing"))
		return
	}
	now := a.now()
	for _, v := range d.Scheduled {
		t, _ := dueTime(v)
		clock := fmt.Sprintf("%8s", t.Format("3:04 PM"))
		kind := "remind "
		if v.Type == "meeting" {
			kind = "meeting"
		}
		title := v.Title
		switch {
		case v.Done:
			title = a.sty.dim(title + " ✓")
		case isOverdue(v, now):
			clock = a.sty.red(clock)
		}
		extra := ""
		if f, ok := v.Field("with"); ok {
			extra = "  with " + f.V
		}
		fmt.Fprintf(a.out, "  %s  %s  %s%s  %s\n", clock, a.sty.dim(kind), title, a.sty.dim(extra), a.sty.dim("@"+where(v)+" "+v.ShortID()))
	}
	for _, v := range d.Logs {
		fmt.Fprintf(a.out, "  %s  %s  %s\n", a.sty.dim("log  "), a.sty.dim("@"+where(v)), a.sty.dim(v.ShortID()))
		if verbose {
			for _, ap := range v.Appends {
				fmt.Fprintf(a.out, "         %s  %s\n", a.sty.dim(fmt.Sprintf("%8s", time.UnixMilli(ap.TS).Local().Format("3:04 PM"))), ap.Text)
			}
			if len(v.Appends) == 0 && strings.TrimSpace(v.Body) != "" {
				for _, l := range strings.Split(strings.TrimSpace(v.Body), "\n") {
					fmt.Fprintf(a.out, "         %s\n", l)
				}
			}
		}
	}
	for _, v := range d.Added {
		fmt.Fprintf(a.out, "  %s  %-7s  %s  %s\n", a.sty.dim(fmt.Sprintf("%8s", v.Created.Local().Format("3:04 PM"))), v.Type, v.Title, a.sty.dim("@"+where(v)+" "+v.ShortID()))
	}
}

func (a *App) cmdDay(args []string) error {
	fs, err := parseFlags(args, []string{"json"}, nil, nil)
	if err != nil {
		return err
	}
	t, err := a.dayArg(fs.rest)
	if err != nil {
		return err
	}
	vs, _, _, err := a.views(true)
	if err != nil {
		return err
	}
	days := buildDays(live(vs), t, t)
	if fs.b["json"] {
		return a.writeJSON(daysJSON(days, true)[0])
	}
	a.printDay(days[0], true)
	return nil
}

func (a *App) cmdWeek(args []string) error {
	fs, err := parseFlags(args, []string{"json", "menu"}, nil, nil)
	if err != nil {
		return err
	}
	t, err := a.dayArg(fs.rest)
	if err != nil {
		return err
	}
	vs, _, _, err := a.views(!fs.b["menu"])
	if err != nil {
		return err
	}
	days := buildDays(live(vs), t, t.AddDate(0, 0, 6))
	switch {
	case fs.b["json"]:
		return a.writeJSON(daysJSON(days, false))
	case fs.b["menu"]:
		// Rows for omarchy-menu-select: the day leads the label so the list
		// reads like a diary; the id stays last in the subtext.
		for _, d := range days {
			t, _ := time.ParseInLocation("2006-01-02", d.Date, time.Local)
			day := t.Format("Mon 02")
			for _, v := range d.Scheduled {
				due, _ := dueTime(v)
				fmt.Fprintln(a.out, a.menuRowLabeled(v, day+"  "+fmt.Sprintf("%8s", due.Format("3:04 PM"))+"  "))
			}
			for _, v := range d.Logs {
				fmt.Fprintln(a.out, a.menuRowLabeled(v, day+"  log    "))
			}
			for _, v := range d.Added {
				fmt.Fprintln(a.out, a.menuRowLabeled(v, day+"  added  "))
			}
		}
		return nil
	}
	for i, d := range days {
		if i > 0 {
			fmt.Fprintln(a.out)
		}
		a.printDay(d, false)
	}
	return nil
}

func (a *App) cmdMeetings(args []string) error {
	fs, err := parseFlags(args, []string{"past", "json", "menu"}, nil, nil)
	if err != nil {
		return err
	}
	vs, _, _, err := a.views(!fs.b["menu"])
	if err != nil {
		return err
	}
	now := a.now()
	var out []*store.View
	for _, v := range active(live(vs)) {
		t, ok := dueTime(v)
		if v.Type != "meeting" || !ok {
			continue
		}
		over := !t.Add(meetingGrace).After(now)
		if over == fs.b["past"] {
			out = append(out, v)
		}
	}
	sortDue(out)
	if fs.b["past"] {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return a.output(out, fs, false)
}

// ---- JSON ------------------------------------------------------------------------

type dayJSON struct {
	Date      string     `json:"date"`
	Scheduled []jsonItem `json:"scheduled"`
	Logs      []jsonItem `json:"logs"`
	Added     []jsonItem `json:"added"`
}

func daysJSON(days []*day, withBody bool) []dayJSON {
	out := make([]dayJSON, 0, len(days))
	for _, d := range days {
		j := dayJSON{Date: d.Date, Scheduled: []jsonItem{}, Logs: []jsonItem{}, Added: []jsonItem{}}
		for _, v := range d.Scheduled {
			j.Scheduled = append(j.Scheduled, toJSON(v, false, false))
		}
		for _, v := range d.Logs {
			j.Logs = append(j.Logs, toJSON(v, withBody, false))
		}
		for _, v := range d.Added {
			j.Added = append(j.Added, toJSON(v, false, false))
		}
		out = append(out, j)
	}
	return out
}
