package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"vault/internal/monitor"
)

func TestMorningSummary(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.Local)
	a := &App{Home: t.TempDir(), now: func() time.Time { return now }}

	if s := a.buildSummary(now, nil); !s.Empty || len(s.Lines) != 0 {
		t.Fatalf("empty: %+v", s)
	}

	night := now.Add(-5 * time.Hour)
	st := monitor.State{
		Servers: map[string]*monitor.ServerStatus{"a": {ID: "a", Title: "Box", Up: false}, "b": {ID: "b", Title: "Desktop", Up: true}},
		Sites:   map[string]*monitor.SiteStatus{},
		Claude: []monitor.ClaudeEvent{
			{Server: "b", Title: "Desktop", Time: night.Unix(), Cwd: "/home/u/shop"},
			{Server: "b", Title: "Desktop", Time: night.Add(time.Hour).Unix(), Cwd: "/home/u/shop"},
			{Server: "b", Title: "Desktop", Time: now.Add(-30 * time.Hour).Unix(), Cwd: "/home/u/old"}, // before 6 PM yesterday
		},
	}
	monitor.KeepRecent(&st, []monitor.Alert{{Key: "down:old", Title: "Old is down"}}, now.Add(-72*time.Hour)) // dropped
	monitor.KeepRecent(&st, []monitor.Alert{{Key: "down:b", Title: "Desktop is down"}}, night)
	monitor.KeepRecent(&st, []monitor.Alert{{Key: "up:b", Title: "Desktop is back up"}}, night.Add(10*time.Minute))
	monitor.KeepRecent(&st, []monitor.Alert{{Key: "cert:s", Title: "shop.com: SSL certificate in 5 days"}}, night)
	if err := monitor.SaveState(a.Home, st); err != nil {
		t.Fatal(err)
	}
	ag, _ := json.Marshal(agendaFile{Generated: now, Items: []agendaItem{
		{ID: "m", Type: "meeting", Title: "Standup", Due: now.Add(2 * time.Hour).Format(time.RFC3339)},
		{ID: "r", Type: "reminder", Title: "Pay rent", Due: now.Add(4 * time.Hour).Format(time.RFC3339)},
		{ID: "x", Type: "reminder", Title: "Tomorrow thing", Due: now.Add(30 * time.Hour).Format(time.RFC3339)},
	}})
	_ = os.MkdirAll(a.runtimeDir(), 0o700)
	if err := os.WriteFile(a.agendaPath(), ag, 0o600); err != nil {
		t.Fatal(err)
	}

	s := a.buildSummary(now, []renewalJSON{{Title: "Spotify", Days: 1}, {Title: "Domain", Days: 20}})
	body := s.Body
	for _, want := range []string{"Claude finished 2 tasks: shop (2)", "Desktop was down overnight, back up now", "Down now: Box",
		"SSL certificate in 5 days", "1 meeting: 10:00 AM Standup", "1 due today: Pay rent", "Renewing: Spotify tomorrow"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in:\n%s", want, body)
		}
	}
	for _, bad := range []string{"old", "Old", "Tomorrow thing", "Domain"} {
		if strings.Contains(body, bad) {
			t.Errorf("%q should not be in:\n%s", bad, body)
		}
	}
	if s.Empty || !strings.Contains(s.Title, "Box is down") {
		t.Errorf("title %q", s.Title)
	}
	if got := monitor.LoadState(a.Home).Recent; len(got) != 3 {
		t.Errorf("recent kept %d, want 3 (48 hours)", len(got))
	}
}
