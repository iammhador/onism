package capture

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var dhaka = time.FixedZone("Asia/Dhaka", 6*3600)

// Wednesday 25 Nov 2026, 14:30 in Dhaka.
var now = time.Date(2026, 11, 25, 14, 30, 0, 0, dhaka)

func TestWhen(t *testing.T) {
	cases := []struct{ expr, next, want string }{
		{"tomorrow", "10:00", "2026-11-26 10:00"},
		{"tomorrow", "", "2026-11-26 09:00"},
		{"tomorrow@6pm", "", "2026-11-26 18:00"},
		{"today", "17:00", "2026-11-25 17:00"},
		{"tonight", "", "2026-11-25 20:00"},
		{"20:00", "", "2026-11-25 20:00"},
		{"10:00", "", "2026-11-26 10:00"}, // already past today
		{"9pm", "", "2026-11-25 21:00"},
		{"12am", "", "2026-11-26 00:00"},
		{"+2h", "", "2026-11-25 16:30"},
		{"+30m", "", "2026-11-25 15:00"},
		{"+3d", "", "2026-11-28 14:30"},
		{"mon", "", "2026-11-30 09:00"},
		{"wed", "", "2026-12-02 09:00"},      // today is Wednesday: next week
		{"wed", "16:00", "2026-11-25 16:00"}, // ...unless a later time today
		{"fri", "", "2026-11-27 09:00"},
		{"2026-12-25", "", "2026-12-25 09:00"},
		{"25/12", "", "2026-12-25 09:00"},
		{"5/1", "", "2027-01-05 09:00"}, // day-first, rolls to next year
		{"1/12/2026", "11:30", "2026-12-01 11:30"},
	}
	for _, c := range cases {
		got, _, err := ParseWhen(c.expr, c.next, now)
		if err != nil {
			t.Errorf("%s %s: %v", c.expr, c.next, err)
			continue
		}
		if s := got.Format("2006-01-02 15:04"); s != c.want {
			t.Errorf("%s %s = %s, want %s", c.expr, c.next, s, c.want)
		}
	}
	for _, bad := range []string{"someday", "31/2", "13pm", "25:00"} {
		if _, _, err := ParseWhen(bad, "", now); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func parse(t *testing.T, line string) *Parsed {
	t.Helper()
	toks, err := Split(line)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(toks, now)
	if err != nil {
		t.Fatalf("%s: %v", line, err)
	}
	return p
}

func TestParse(t *testing.T) {
	p := parse(t, `@mobileapp client wants dark mode #ui #Design`)
	if p.Target != "mobileapp" || p.Type != "note" || p.Title != "client wants dark mode" || strings.Join(p.Tags, ",") != "ui,design" {
		t.Fatalf("%+v", p)
	}
	p = parse(t, `@personal !tomorrow 10:00 dentist appointment`)
	if p.Type != "reminder" || p.Title != "dentist appointment" || p.Due.Format("02 15:04") != "26 10:00" {
		t.Fatalf("%+v", p)
	}
	p = parse(t, `@acme login cPanel user=acmeadmin url=https://cp.example.com:2083`)
	if p.Type != "login" || p.Title != "cPanel" || len(p.Fields) != 2 || p.Fields[0].K != "user" {
		t.Fatalf("%+v", p)
	}
	p = parse(t, `@acme server "Cloud VPS" host=1.2.3.4 user=root`)
	if p.Type != "server" || p.Title != "Cloud VPS" || len(p.Fields) != 2 {
		t.Fatalf("%+v", p)
	}
	p = parse(t, `https://figma.com/file/abc #design`)
	if p.Type != "link" || p.Title != "figma.com/file/abc" {
		t.Fatalf("%+v", p)
	}
	p = parse(t, `note padding=4px looks off -- longer body here`)
	if p.Type != "note" || p.Title != "padding=4px looks off" || p.Body != "longer body here" || len(p.Fields) != 0 {
		t.Fatalf("%+v", p)
	}
	toks, _ := Split(`@acme login cPanel pass=hunter2`)
	if _, err := Parse(toks, now); !errors.Is(err, ErrInlineSecret) {
		t.Fatalf("inline secret accepted: %v", err)
	}
	toks, _ = Split(`!someday call`)
	if _, err := Parse(toks, now); err == nil {
		t.Fatal("bad date accepted")
	}
}

func TestPlusTag(t *testing.T) {
	p := parse(t, `fix header +ui +2h`)
	if len(p.Tags) != 1 || p.Tags[0] != "ui" || p.Title != "fix header +2h" {
		t.Fatalf("%+v", p)
	}
}

func TestMeeting(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.Local)
	toks, _ := Split(`@mobileapp meeting "Sprint review" !fri 15:00 with=Rahim url=https://meet.example.com/x #sprint`)
	p, err := Parse(toks, now)
	if err != nil {
		t.Fatal(err)
	}
	if p.Type != "meeting" || p.Title != "Sprint review" || p.Due == nil || p.Due.Format("Mon 15:04") != "Fri 15:00" {
		t.Fatalf("%+v", p)
	}
	if len(p.Fields) != 2 || p.Fields[0].K != "with" || p.Fields[1].K != "url" || len(p.Tags) != 1 {
		t.Fatalf("fields %+v tags %v", p.Fields, p.Tags)
	}
}
