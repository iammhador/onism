package cli

import (
	"testing"
	"time"

	"vault/internal/entry"
	"vault/internal/store"
)

func renewal(id, title, due string, fields ...string) *store.View {
	v := view(id, "reminder", title, time.Date(2026, 11, 1, 9, 0, 0, 0, time.Local), due)
	for i := 0; i+1 < len(fields); i += 2 {
		v.Item.SetField(entry.Field{K: fields[i], V: fields[i+1]})
	}
	return v
}

func TestNextRenewal(t *testing.T) {
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 9, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		from   time.Time
		period string
		day    int
		now    time.Time
		want   time.Time
	}{
		{d(2026, 12, 5), "month", 5, d(2026, 12, 8), d(2027, 1, 5)},    // paid a little late
		{d(2026, 12, 10), "month", 10, d(2026, 12, 8), d(2027, 1, 10)}, // paid early: still one step
		{d(2026, 12, 5), "month", 5, d(2027, 2, 10), d(2027, 3, 5)},    // forgotten for two months
		{d(2027, 1, 31), "month", 31, d(2027, 1, 31), d(2027, 2, 28)},  // a short month
		{d(2027, 2, 28), "month", 31, d(2027, 2, 28), d(2027, 3, 31)},  // and back on the 31st
		{d(2028, 2, 29), "year", 29, d(2028, 3, 1), d(2029, 2, 28)},    // a leap day
		{d(2026, 12, 8), "week", 0, d(2026, 12, 8), d(2026, 12, 15)},
		{d(2026, 11, 30), "quarter", 30, d(2026, 12, 1), d(2027, 2, 28)},
	} {
		if got := nextRenewal(c.from, c.period, c.day, c.now); !got.Equal(c.want) {
			t.Errorf("%s from %s (now %s): got %s want %s", c.period, c.from.Format("2006-01-02"), c.now.Format("2006-01-02"), got.Format("2006-01-02"), c.want.Format("2006-01-02"))
		}
	}
}

func TestParseAmount(t *testing.T) {
	for in, want := range map[string]struct {
		n   float64
		cur string
	}{"9.99 USD": {9.99, "USD"}, "$9.99": {9.99, "$"}, "৳1,200": {1200, "৳"}, "1200": {1200, ""}, "12 eur": {12, "EUR"},
		"9,99 EUR": {9.99, "EUR"}, "1,5 €": {1.5, "€"}, "1,200.50 USD": {1200.5, "USD"}, "usd 5": {5, "USD"}, "12,345": {12345, ""}} {
		n, cur, ok := parseAmount(in)
		if !ok || n != want.n || cur != want.cur {
			t.Errorf("%q: got %v %q %v", in, n, cur, ok)
		}
	}
	for _, bad := range []string{"", "free", "about 10", "10 to 20"} {
		if _, _, ok := parseAmount(bad); ok {
			t.Errorf("%q was read as an amount", bad)
		}
	}
}

func TestRenewalsListAndAhead(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)
	at := func(days int) string { return now.AddDate(0, 0, days).Format(time.RFC3339) }
	done := renewal("done01", "Old plan", at(2), "renew", "month")
	done.Item.Done = true
	vs := []*store.View{
		renewal("spot01", "Spotify", at(2), "renew", "month", "amount", "$9.99"),
		renewal("net001", "Internet bill", at(-1), "renew", "month", "amount", "1,200 BDT", "remind", "5"),
		renewal("dom001", "example.com", at(200), "renew", "year", "amount", "$12", "domain", "example.com"),
		renewal("vps001", "VPS", at(20), "renew", "quarter", "amount", "$30", "remind", "0"),
		renewal("once01", "Car papers", at(1), "renew", "once", "remind", "1"),
		view("plain1", "reminder", "Call mum", now, at(1)),
		renewal("bad001", "Typo", at(3), "renew", "fortnightly"),
		done,
	}
	list := renewals(vs, now)
	if len(list) != 5 || list[0].Title != "Internet bill" || !list[0].Overdue || list[0].Days != -1 || list[1].Title != "Car papers" || list[2].Days != 2 || list[2].Remind != 3 || list[4].Domain != "example.com" {
		t.Fatalf("list: %+v", list)
	}
	tot := renewalTotals(list)
	if len(tot) != 2 || tot[0]["currency"] != "BDT" || tot[0]["month"] != 1200.0 || tot[1]["currency"] != "$" || tot[1]["month"] != 20.99 || tot[1]["year"] != 251.88 {
		t.Fatalf("totals: %+v", tot)
	}
	// Notices: Spotify (3 days before, already passed: still listed so the
	// laptop can say it within a day), the one-off tomorrow; not the late
	// bill, not the far domain, not the one with notices off.
	ahead := aheadItems(vs, "", now)
	if len(ahead) != 2 || ahead[0].Title != "Spotify renews in 3 days · $9.99" || ahead[0].Type != "renewal" || ahead[1].Title != "Car papers is due tomorrow" {
		t.Fatalf("ahead: %+v", ahead)
	}
	// Marking one done moves it on; a one-off and a plain reminder close.
	if next, ok := renewForward(vs[0], now.AddDate(0, 0, 2)); !ok || next != now.AddDate(0, 1, 2).Format(time.RFC3339) {
		t.Fatalf("forward: %s %v", next, ok)
	}
	if _, ok := renewForward(vs[4], now); ok {
		t.Fatal("a one-off moved forward")
	}
	if _, ok := renewForward(vs[5], now); ok {
		t.Fatal("a plain reminder moved forward")
	}
}
