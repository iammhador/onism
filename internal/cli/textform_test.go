package cli

import (
	"strings"
	"testing"
	"time"

	"vault/internal/entry"
)

func TestFormRoundTrip(t *testing.T) {
	old := entry.Item{Type: "login", Project: "acme", Title: "cPanel", Tags: []string{"hosting"},
		Fields: []entry.Field{{K: "user", V: "admin"}, {K: "pass", V: "s3cret", Secret: true}}}
	text := formFor(old, "some notes")
	if want := "pass: <unchanged>"; !strings.Contains(text, want) || strings.Contains(text, "s3cret") {
		t.Fatalf("secret leaked into form:\n%s", text)
	}
	got, err := parseForm(text, old, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "cPanel" || got.Body != "some notes" || len(got.Fields) != 2 || got.Fields[1].V != "s3cret" || !got.Fields[1].Secret {
		t.Fatalf("%+v", got)
	}
	edited := "title: cPanel\ntype: login\nproject: acme\ntags: hosting, prod\nuser: root\npass: newpass\n!pin: 1234\n---\nbody\n\n---\nrule above\n"
	got, err = parseForm(edited, old, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got.Fields[0].V != "root" || got.Fields[1].V != "newpass" || !got.Fields[2].Secret || len(got.Tags) != 2 || got.Body != "body\n\n---\nrule above" {
		t.Fatalf("%+v", got)
	}
	got, _ = parseForm("title: \ntype: note\n---\n# Meeting notes\nstuff", entry.Item{Type: "note"}, time.Now())
	if got.Title != "Meeting notes" {
		t.Fatalf("title from body: %q", got.Title)
	}
}
