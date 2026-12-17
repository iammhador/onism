package cli

import (
	"testing"
	"time"

	"vault/internal/entry"
	"vault/internal/keys"
	"vault/internal/store"
)

func view(id, typ, title string, created time.Time, due string, tags ...string) *store.View {
	w := &keys.Workspace{Name: "agency"}
	return &store.View{ID: id + "xxxxxxxxxx", WS: w, Item: entry.Item{Type: typ, Title: title, Due: due, Tags: tags, Project: "mobileapp"}, Created: created, Updated: created}
}

func TestBuildDays(t *testing.T) {
	d0 := time.Date(2026, 11, 26, 0, 0, 0, 0, time.Local)
	at := func(day, h int) time.Time { return d0.AddDate(0, 0, day).Add(time.Duration(h) * time.Hour) }
	vs := []*store.View{
		view("meet01", "meeting", "Sprint review", at(-3, 9), at(1, 15).Format(time.RFC3339)),
		view("rem001", "reminder", "Invoice", at(0, 8), at(0, 18).Format(time.RFC3339)),
		view("rem002", "reminder", "Call", at(0, 8), at(0, 10).Format(time.RFC3339)),
		view("log001", "note", "2026-11-26 · mobileapp log", at(0, 9), "", "log"),
		view("note01", "note", "Idea", at(0, 11), ""),
		view("old001", "note", "Old", at(-30, 11), ""),
		view("login1", "login", "cPanel", at(1, 12), ""),
	}
	days := buildDays(vs, d0, d0.AddDate(0, 0, 1))
	if len(days) != 2 {
		t.Fatalf("days: %d", len(days))
	}
	today, tmrw := days[0], days[1]
	if len(today.Scheduled) != 2 || today.Scheduled[0].Title != "Call" || today.Scheduled[1].Title != "Invoice" {
		t.Fatalf("today scheduled: %+v", today.Scheduled)
	}
	if len(today.Logs) != 1 || len(today.Added) != 1 || today.Added[0].Title != "Idea" {
		t.Fatalf("today logs/added: %d %+v", len(today.Logs), today.Added)
	}
	if len(tmrw.Scheduled) != 1 || tmrw.Scheduled[0].Type != "meeting" || len(tmrw.Added) != 1 {
		t.Fatalf("tomorrow: %+v %+v", tmrw.Scheduled, tmrw.Added)
	}
}

func TestMeetingNeverOverdue(t *testing.T) {
	now := time.Now()
	past := now.Add(-30 * time.Minute).Format(time.RFC3339)
	longAgo := now.Add(-3 * time.Hour).Format(time.RFC3339)
	m := view("m", "meeting", "Standup", now, past)
	r := view("r", "reminder", "Pay", now, past)
	if isOverdue(m, now) || !isOverdue(r, now) {
		t.Fatal("overdue rules")
	}
	if !isPending(m, now) {
		t.Fatal("a meeting that started 30 min ago is still on")
	}
	if isPending(view("m2", "meeting", "Old", now, longAgo), now) {
		t.Fatal("a meeting 3h ago is over")
	}
}

func TestSnippetAndTasks(t *testing.T) {
	v := view("m", "meeting", "Sprint", time.Now(), "")
	body := meetingTemplate
	if s := snippet(v, body); s != "" {
		t.Fatalf("empty template snippet: %q", s)
	}
	if o, d := countTasks(body); o != 0 || d != 0 {
		t.Fatalf("empty template tasks: %d %d", o, d)
	}
	body = "## Agenda\n- **Roadmap** review\n\n## Action items\n- [ ] Send deck\n- [x] Book room\n"
	if s := snippet(v, body); s != "Roadmap review · Send deck · Book room" {
		t.Fatalf("snippet: %q", s)
	}
	if o, d := countTasks(body); o != 1 || d != 1 {
		t.Fatalf("tasks: %d %d", o, d)
	}
	l := view("l", "note", "2026-11-26 · log", time.Now(), "", "log")
	if s := snippet(l, "- 10:00 · first\n- 15:40 · deployed staging"); s != "15:40 · deployed staging" {
		t.Fatalf("log snippet: %q", s)
	}
	if snippet(view("x", "login", "cPanel", time.Now(), ""), "secret-ish notes") != "" {
		t.Fatal("login snippet")
	}
}

func TestParseWhenText(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.Local)
	got, err := parseWhenText("2026-11-28T15:30", now)
	if err != nil || got.Format("2006-01-02 15:04") != "2026-11-28 15:30" {
		t.Fatalf("local: %v %v", got, err)
	}
	// A moment with its zone is that moment, wherever this computer is.
	if z, err := parseWhenText("2026-12-10T03:00:00.000Z", now); err != nil || !z.Equal(time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("zoned: %v %v", z, err)
	}
	got, err = parseWhenText("tomorrow 10:00", now)
	if err != nil || got.Format("2006-01-02 15:04") != "2026-11-27 10:00" {
		t.Fatalf("words: %v %v", got, err)
	}
	if _, err := parseWhenText("someday maybe", now); err == nil {
		t.Fatal("garbage accepted")
	}
}
