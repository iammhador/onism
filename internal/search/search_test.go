package search

import (
	"testing"
	"time"

	"vault/internal/entry"
	"vault/internal/keys"
	"vault/internal/store"
)

func TestRank(t *testing.T) {
	w := &keys.Workspace{Name: "studio"}
	mk := func(id, title, body string, f ...entry.Field) *store.View {
		return &store.View{ID: id, WS: w, Item: entry.Item{Type: "login", Title: title, Project: "acme", Body: body, Fields: f}, Updated: time.Now()}
	}
	vs := []*store.View{
		mk("1", "Hosting notes", "the cpanel lives on cloud"),
		mk("2", "cPanel", ""),
		mk("3", "Database", "", entry.Field{K: "pass", V: "cpanel123", Secret: true}),
	}
	got := Rank("cpanel", vs)
	if len(got) != 2 || got[0].ID != "2" {
		t.Fatalf("got %d, first %v", len(got), got)
	}
	if len(Rank("cpnl", vs)) != 1 {
		t.Fatal("subsequence did not match")
	}
	if len(Rank("cpanel123", vs)) != 0 {
		t.Fatal("secret value was searchable")
	}
	if len(Rank("acme cpanel", vs)) != 2 {
		t.Fatal("multi-term with project failed")
	}
}

// A word that only matches as scattered letters of the title is never
// enough to act on: `onism rm -y bank` must not delete "Bob's annual check".
func TestBestNeedsARealMatch(t *testing.T) {
	w := &keys.Workspace{Name: "personal"}
	mk := func(title string) *store.View {
		return &store.View{ID: title, WS: w, Item: entry.Item{Type: "note", Title: title}, Updated: time.Now()}
	}
	loose := []*store.View{mk("Bob's annual check")}
	if v := Best(Hits("bank", loose)); v != nil {
		t.Fatalf("a scattered-letters match was picked: %q", v.Title)
	}
	if len(Hits("bank", loose)) != 1 {
		t.Fatal("the loose match should still be listed")
	}
	real := []*store.View{mk("Bob's annual check"), mk("City Bank login")}
	if v := Best(Hits("bank", real)); v == nil || v.Title != "City Bank login" {
		t.Fatalf("a real match should still win: %v", v)
	}
}
