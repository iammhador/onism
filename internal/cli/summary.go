package cli

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"vault/internal/monitor"
)

// The morning summary: what happened overnight and what today holds, in a
// few lines. Built from the agenda file and the monitor state, so it works
// while the vault is locked (the phone's 8 AM notification, onism summary).

type summaryLine struct {
	Kind string `json:"kind"` // claude, trouble, down, expiry, meeting, due, late, renewal
	Text string `json:"text"`
	ID   string `json:"id,omitempty"` // an item to open
}

type morningSummary struct {
	Date  string        `json:"date"`
	Since int64         `json:"since"` // overnight starts here (6 PM yesterday)
	Title string        `json:"title"` // one line for a notification
	Body  string        `json:"body"`  // a few lines for a notification
	Lines []summaryLine `json:"lines"`
	Empty bool          `json:"empty"`
}

// buildSummary: overnight = since 6 PM yesterday. renewals is nil when the
// vault is locked (then the agenda's renewal notices stand in).
func (a *App) buildSummary(now time.Time, renewals []renewalJSON) morningSummary {
	y := now.AddDate(0, 0, -1)
	since := time.Date(y.Year(), y.Month(), y.Day(), 18, 0, 0, 0, now.Location())
	end := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, now.Location())
	s := morningSummary{Date: now.Format("2006-01-02"), Since: since.Unix(), Lines: []summaryLine{}}
	add := func(kind, text, id string) { s.Lines = append(s.Lines, summaryLine{Kind: kind, Text: text, ID: id}) }
	st := monitor.LoadState(a.Home)

	// Claude: finished work, by project.
	done := map[string]int{}
	var order []string
	for _, e := range st.Claude {
		if e.Time < since.Unix() {
			continue
		}
		p := filepath.Base(e.Cwd)
		if e.Cwd == "" {
			p = e.Title
		}
		if done[p] == 0 {
			order = append(order, p)
		}
		done[p]++
	}
	if len(order) > 0 {
		parts := make([]string, 0, len(order))
		for _, p := range order {
			if done[p] > 1 {
				parts = append(parts, fmt.Sprintf("%s (%d)", p, done[p]))
			} else {
				parts = append(parts, p)
			}
		}
		n := 0
		for _, c := range done {
			n += c
		}
		add("claude", fmt.Sprintf("Claude finished %d task%s: %s", n, plural(n), strings.Join(parts, ", ")), "")
	}

	// Overnight trouble: what went down (and whether it came back).
	type trouble struct {
		title string
		downs int
		back  bool
	}
	seen := map[string]*trouble{}
	var tOrder []string
	expiry := map[string]string{}
	for _, r := range st.Recent {
		if r.T < since.Unix() {
			continue
		}
		kind, id, _ := strings.Cut(r.Key, ":")
		switch kind {
		case "down", "sitedown", "up", "siteup":
			t := seen[id]
			if t == nil {
				t = &trouble{title: strings.TrimSuffix(strings.TrimSuffix(r.Title, " is down"), " is back up")}
				seen[id] = t
				tOrder = append(tOrder, id)
			}
			if kind == "down" || kind == "sitedown" {
				t.downs++
				t.back = false
			} else {
				t.back = true
			}
		case "cert", "domain", "disk", "battery":
			expiry[r.Key] = r.Title
		}
	}
	for _, id := range tOrder {
		t := seen[id]
		if t.downs == 0 {
			continue
		}
		times := ""
		if t.downs > 1 {
			times = fmt.Sprintf(" %d times", t.downs)
		}
		if t.back {
			add("trouble", t.title+" was down"+times+" overnight, back up now", "")
		}
	}
	// Down right now.
	var down []string
	for _, r := range st.Servers {
		if r != nil && !r.Up && r.Title != "" {
			down = append(down, r.Title)
		}
	}
	for _, r := range st.Sites {
		if r != nil && !r.Up && r.Title != "" {
			down = append(down, r.Title)
		}
	}
	sort.Strings(down)
	if len(down) > 0 {
		add("down", "Down now: "+strings.Join(down, ", "), "")
	}
	var ex []string
	for _, v := range expiry {
		ex = append(ex, v)
	}
	sort.Strings(ex)
	for _, v := range ex {
		add("expiry", v, "")
	}

	// Today: meetings, reminders, late ones.
	f := a.readAgenda()
	var meet, due []string
	late := 0
	for _, it := range f.Items {
		t, err := time.Parse(time.RFC3339, it.Due)
		if err != nil || t.After(end) {
			continue
		}
		switch {
		case it.Type == "meeting":
			meet = append(meet, clock12(t.In(now.Location()))+" "+it.Title)
		case it.Overdue && t.Before(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())):
			late++
		default:
			due = append(due, it.Title)
		}
	}
	if len(meet) > 0 {
		add("meeting", fmt.Sprintf("%d meeting%s: %s", len(meet), plural(len(meet)), strings.Join(firstN(meet, 3), ", ")), "")
	}
	if len(due) > 0 {
		add("due", fmt.Sprintf("%d due today: %s", len(due), strings.Join(firstN(due, 3), ", ")), "")
	}
	if late > 0 {
		add("late", fmt.Sprintf("%d reminder%s from before today still open", late, plural(late)), "")
	}

	// Renewals in the next 7 days.
	var ren []string
	if renewals != nil {
		for _, r := range renewals {
			if r.Days >= 0 && r.Days <= 7 {
				w := "today"
				switch {
				case r.Days == 1:
					w = "tomorrow"
				case r.Days > 1:
					w = fmt.Sprintf("in %d days", r.Days)
				}
				ren = append(ren, r.Title+" "+w)
			}
		}
	} else {
		for _, it := range f.Ahead {
			if t, err := time.Parse(time.RFC3339, it.Due); err == nil && !t.After(end) && t.After(now.AddDate(0, 0, -7)) {
				ren = append(ren, it.Title)
			}
		}
	}
	if len(ren) > 0 {
		add("renewal", "Renewing: "+strings.Join(firstN(ren, 3), ", "), "")
	}

	s.Empty = len(s.Lines) == 0
	switch {
	case s.Empty:
		s.Title = "Good morning: nothing needs you"
	case len(down) > 0:
		s.Title = "Good morning: " + strings.Join(firstN(down, 2), ", ") + " is down"
	case len(order) > 0:
		s.Title = "Good morning: Claude finished overnight"
	default:
		s.Title = "Good morning"
	}
	var body []string
	for _, l := range s.Lines {
		body = append(body, l.Text)
	}
	s.Body = strings.Join(body, "\n")
	return s
}

func firstN(s []string, n int) []string {
	if len(s) <= n {
		return s
	}
	return append(append([]string{}, s[:n]...), fmt.Sprintf("%d more", len(s)-n))
}

func clock12(t time.Time) string { return t.Format("3:04 PM") }

// cmdSummary: onism summary [--json]. Never unlocks.
func (a *App) cmdSummary(args []string) error {
	fs, err := parseFlags(args, []string{"json"}, nil, nil)
	if err != nil {
		return err
	}
	s := a.buildSummary(a.now(), nil)
	if fs.b["json"] {
		return a.writeJSON(s)
	}
	fmt.Fprintln(a.out, s.Title)
	for _, l := range s.Lines {
		fmt.Fprintln(a.out, "  "+l.Text)
	}
	return nil
}
