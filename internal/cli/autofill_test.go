package cli

import (
	"testing"
	"time"

	"vault/internal/entry"
	"vault/internal/store"
)

func loginView(fields ...entry.Field) *store.View {
	v := view("login1", "login", "cPanel", time.Now(), "")
	v.Fields = fields
	return v
}

func TestMatchLoginDomains(t *testing.T) {
	v := loginView(entry.Field{K: "user", V: "me"}, entry.Field{K: "url", V: "https://cp.acme.example:2083/login"}, entry.Field{K: "pass", V: "x", Secret: true})
	for page, want := range map[string]bool{
		"cp.acme.example":           true,
		"CP.ACME.EXAMPLE":           true,
		"www.cp.acme.example":       true,
		"a.cp.acme.example":         true,
		"cp.acme.example:8443":      true,
		"acme.example":              false, // a parent domain isn't the saved site
		"evilcp.acme.example":       false,
		"cp.acme.example.evil.com":  false,
		"cp-acme.example":           false,
		"":                          false,
		"cp.acme.example.":          true,
		"xn--cp-acme-org.evil":      false,
		"cp.acme.organization":      false,
		"other.example.com":         false,
		"cp.acme.example.evil.com.": false,
	} {
		if got := matchLogin(v, page, ""); got != want {
			t.Errorf("page %q: got %v want %v", page, got, want)
		}
	}
	bare := loginView(entry.Field{K: "url", V: "www.acme.example"}, entry.Field{K: "url2", V: "https://mail.example.com"})
	for page, want := range map[string]bool{"acme.example": true, "app.acme.example": true, "evilacme.example": false, "mail.example.com": true, "example.com": false} {
		if got := matchLogin(bare, page, ""); got != want {
			t.Errorf("bare, page %q: got %v want %v", page, got, want)
		}
	}
	ip := loginView(entry.Field{K: "url", V: "http://203.0.113.10:8080"})
	if !matchLogin(ip, "203.0.113.10", "") || matchLogin(ip, "1.203.0.113.10", "") {
		t.Error("ip matching")
	}
}

func TestMatchLoginApps(t *testing.T) {
	v := loginView(entry.Field{K: "app", V: "com.bank.app com.bank.business"}, entry.Field{K: "url", V: "androidapp://com.wallet"})
	for app, want := range map[string]bool{"com.bank.app": true, "com.bank.business": true, "com.wallet": true, "com.bank": false, "com.bank.app.evil": false, "": false} {
		if got := matchLogin(v, "", app); got != want {
			t.Errorf("app %q: got %v want %v", app, got, want)
		}
	}
	chrome := loginView(entry.Field{K: "app", V: "com.android.chrome"})
	if matchLogin(chrome, "", "com.android.chrome") {
		t.Error("a browser package matched")
	}
	// In a browser the page's domain decides, never the browser's package.
	if matchLogin(v, "bank.com", "com.bank.app") {
		t.Error("app matched although a domain was given")
	}
	// Servers and env values are never offered.
	srv := loginView(entry.Field{K: "url", V: "https://cp.acme.example"}, entry.Field{K: "pass", V: "x", Secret: true})
	srv.Type = "server"
	if matchLogin(srv, "cp.acme.example", "") {
		t.Error("server offered for autofill")
	}
}

func TestFreeURLKeyAndUser(t *testing.T) {
	it := entry.Item{Fields: []entry.Field{{K: "url", V: "a"}, {K: "url2", V: "b"}}}
	if k := freeURLKey(&it); k != "url3" {
		t.Fatalf("got %q", k)
	}
	v := loginView(entry.Field{K: "email", V: "me@x.com"})
	if loginUser(v) != "me@x.com" {
		t.Fatal("email as user")
	}
}

func TestItemCode(t *testing.T) {
	a := &App{now: func() time.Time { return time.Unix(59, 0) }}
	v := loginView(entry.Field{K: "totp", V: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", Secret: true})
	code, rem, period, err := a.itemCode(v)
	if err != nil || code != "287082" || rem != 1 || period != 30 {
		t.Fatalf("got %s %d %d %v", code, rem, period, err)
	}
	if _, _, _, err := a.itemCode(loginView()); err == nil {
		t.Fatal("no key accepted")
	}
	if checkSecretValue("totp", "not a key!") == nil || checkSecretValue("pass", "anything") != nil {
		t.Fatal("checkSecretValue")
	}
}

func TestSaveCandidate(t *testing.T) {
	gh := func(id, user string) *store.View {
		v := loginView(entry.Field{K: "user", V: user}, entry.Field{K: "url", V: "https://github.com"}, entry.Field{K: "pass", V: "p", Secret: true})
		v.ID = id
		return v
	}
	a, b := gh("a", "octo"), gh("b", "work")
	site, _ := newSaveTarget("www.GitHub.com", "com.android.chrome")
	if c := saveCandidate([]*store.View{a, b}, site, "WORK"); c == nil || c.ID != "b" {
		t.Fatalf("same user: got %v", c)
	}
	if c := saveCandidate([]*store.View{a, b}, site, "someone"); c != nil {
		t.Fatalf("a new user is a new login, got %s", c.ID)
	}
	if c := saveCandidate([]*store.View{a, b}, site, ""); c != nil {
		t.Fatalf("no user and two logins: ambiguous, got %s", c.ID)
	}
	if c := saveCandidate([]*store.View{a}, site, ""); c == nil {
		t.Fatal("no user and one login: that login")
	}
	other, _ := newSaveTarget("gist.example.com", "")
	if c := saveCandidate([]*store.View{a, b}, other, "octo"); c != nil {
		t.Fatal("another site never updates github")
	}
	if _, err := newSaveTarget("", "com.android.chrome"); err == nil {
		t.Fatal("a browser without a domain must be refused")
	}
	if _, err := newSaveTarget("", "not a package"); err == nil {
		t.Fatal("no target must be refused")
	}
	if tg, err := newSaveTarget("", "com.bank.app"); err != nil || tg.app != "com.bank.app" {
		t.Fatalf("app target: %v %v", tg, err)
	}
}

func titled(title string, fields ...entry.Field) *store.View {
	v := loginView(fields...)
	v.Title = title
	return v
}

// Well-known sites (package sites) match across their own domains and apps.
func TestMatchLoginKnownSites(t *testing.T) {
	pass := entry.Field{K: "pass", V: "x", Secret: true}
	gmailWord := titled("Mail", entry.Field{K: "url", V: "gmail"}, pass)                        // a bare word as the address
	googleURL := titled("Work", entry.Field{K: "url", V: "https://accounts.google.com/"}, pass) // a related host
	facebookTitle := titled("Facebook (personal)", pass)                                        // no address at all
	other := titled("Gmail", entry.Field{K: "url", V: "https://cp.acme.example"}, pass)         // address wins over title
	for _, c := range []struct {
		v           *store.View
		domain, app string
		want        int
	}{
		{gmailWord, "gmail.com", "", matchSite},
		{gmailWord, "youtube.com", "", matchSite},
		{gmailWord, "", "com.google.android.gm", matchSite},
		{googleURL, "mail.google.com", "", matchSite}, // a sibling subdomain: through the site, not exactly
		{googleURL, "gmail.com", "", matchSite},
		{facebookTitle, "m.facebook.com", "", matchTitle},
		{facebookTitle, "", "com.facebook.katana", matchTitle},
		{facebookTitle, "messenger.com", "", matchTitle},
		{other, "gmail.com", "", matchNone},
		{gmailWord, "faceb00k.com", "", matchNone},
		{facebookTitle, "facebook.com.evil.io", "", matchNone},
		{facebookTitle, "", "com.android.chrome", matchNone},
		{facebookTitle, "", "com.example.unknown", matchNone},
		{titled("Work mail", pass), "gmail.com", "", matchNone},
	} {
		if got := matchScore(c.v, c.domain, c.app); got != c.want {
			t.Errorf("%q %v domain=%q app=%q: got %d want %d", c.v.Title, c.v.Fields[0], c.domain, c.app, matchScore(c.v, c.domain, c.app), c.want)
		}
	}
	// A server item is never offered, even with a known site's name.
	srv := titled("GitHub", pass)
	srv.Type = "server"
	if matchLogin(srv, "github.com", "") {
		t.Error("server offered")
	}
}
