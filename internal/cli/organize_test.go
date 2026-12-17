package cli

import (
	"strings"
	"testing"
	"time"

	"vault/internal/entry"
	"vault/internal/store"
)

func TestArchivedHiddenPinnedFirst(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.Local)
	soon := now.Add(time.Hour).Format(time.RFC3339)
	a := view("aaaaaa", "note", "A", now, "")
	b := view("bbbbbb", "note", "B", now, "")
	b.Pinned = true
	c := view("cccccc", "reminder", "C", now, soon)
	c.Archived = true
	vs := []*store.View{a, b, c}

	if got := hideDone(vs); len(got) != 2 {
		t.Fatalf("hideDone kept the archived item: %d", len(got))
	}
	if isPending(c, now) {
		t.Fatal("an archived reminder must not notify")
	}
	if d := buildDays(vs, now, now); len(d[0].Scheduled) != 0 {
		t.Fatal("an archived reminder must not show in the calendar")
	}
	pinnedFirst(vs)
	if vs[0].Title != "B" {
		t.Fatalf("pinned item not first: %s", vs[0].Title)
	}
}

func TestShareTextHasNoSecrets(t *testing.T) {
	v := view("dddddd", "login", "cPanel", time.Now(), "")
	v.Fields = []entry.Field{{K: "user", V: "admin"}, {K: "pass", V: "hunter2", Secret: true}}
	s := shareText(v)
	if strings.Contains(s, "hunter2") || !strings.Contains(s, "user: admin") {
		t.Fatalf("share text: %q", s)
	}
}
