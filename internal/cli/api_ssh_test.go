package cli

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"vault/internal/entry"
	"vault/internal/store"
)

func serverView(fields ...entry.Field) *store.View {
	v := view("srv1", "server", "acme production", time.Now(), "")
	v.Fields = fields
	return v
}

func TestSSHTarget(t *testing.T) {
	f := func(k, v string) entry.Field { return entry.Field{K: k, V: v} }
	ok := []struct {
		fields []entry.Field
		argv   []string
		uri    string
	}{
		{[]entry.Field{f("host", "203.0.113.10")}, []string{"ssh", "-p", "22", "--", "root@203.0.113.10"}, "ssh://root@203.0.113.10:22"},
		{[]entry.Field{f("host", "cp.acme.example"), f("user", "deploy"), f("port", "2222")}, []string{"ssh", "-p", "2222", "--", "deploy@cp.acme.example"}, "ssh://deploy@cp.acme.example:2222"},
		{[]entry.Field{f("host", "admin@1.2.3.4:2200")}, []string{"ssh", "-p", "2200", "--", "admin@1.2.3.4"}, "ssh://admin@1.2.3.4:2200"},
		{[]entry.Field{f("host", "2001:db8::1"), f("user", "me")}, []string{"ssh", "-p", "22", "--", "me@2001:db8::1"}, "ssh://me@[2001:db8::1]:22"},
	}
	for _, c := range ok {
		tg, err := sshTargetOf(serverView(c.fields...))
		if err != nil {
			t.Fatalf("%v: %v", c.fields, err)
		}
		if !reflect.DeepEqual(tg.argv(), c.argv) || tg.URI() != c.uri {
			t.Errorf("%v: argv %v uri %s", c.fields, tg.argv(), tg.URI())
		}
	}
	// Anything that could become an ssh option or a shell command is refused.
	for _, bad := range [][]entry.Field{
		{f("host", "-oProxyCommand=touch /tmp/x")},
		{f("host", "-oProxyCommand=x")},
		{f("host", "a.com; rm -rf ~")},
		{f("host", "a.com"), f("user", "-oProxyCommand=x")},
		{f("host", "a.com"), f("user", "me x")},
		{f("host", "a.com"), f("user", "$(id)")},
		{f("host", "a.com"), f("port", "22; id")},
		{f("host", "a.com"), f("port", "70000")},
		{f("host", "")},
		{f("host", "a.com\nb")},
	} {
		if tg, err := sshTargetOf(serverView(bad...)); err == nil {
			t.Errorf("%v accepted as %v", bad, tg.argv())
		}
	}
	login := serverView(f("host", "a.com"))
	login.Type = "login"
	if _, err := sshTargetOf(login); err == nil {
		t.Error("a login was connected to")
	}
	// The password never reaches the command line.
	tg, _ := sshTargetOf(serverView(f("host", "a.com"), entry.Field{K: "pass", V: "s3cret", Secret: true}))
	if strings.Contains(strings.Join(tg.argv(), " "), "s3cret") {
		t.Error("password in argv")
	}
}

func TestNormalizeAndAutoFix(t *testing.T) {
	for _, c := range []struct{ typ, k, v, want string }{
		{"login", "url", "gmail", "https://accounts.google.com/"},
		{"login", "url", "namecheap.com/myaccount", "https://namecheap.com/myaccount"},
		{"login", "url2", "facebook", "https://www.facebook.com/login/"},
		{"login", "url", "https://cp.acme.example", "https://cp.acme.example"},
		{"login", "url", "my server", "my server"},
		{"login", "url", "cpanel", "cpanel"}, // a well-known name without a fixed address stays
		{"meeting", "url", "zoom", "zoom"},   // only logins get a sign-in page
		{"meeting", "url", "meet.google.com/abc", "https://meet.google.com/abc"},
		{"login", "user", "gmail", "gmail"}, // not an address field
	} {
		if got := normalizeURLField(c.typ, c.k, c.v); got != c.want {
			t.Errorf("%s %s=%q: got %q want %q", c.typ, c.k, c.v, got, c.want)
		}
	}
	pass := entry.Field{K: "pass", V: "x", Secret: true}
	cases := []struct {
		title  string
		fields []entry.Field
		want   []string // "key:after"
	}{
		{"Mail", []entry.Field{{K: "url", V: "gmail"}, pass}, []string{"url:https://accounts.google.com/"}},
		{"Facebook", []entry.Field{pass}, []string{"url:https://www.facebook.com/login/"}},
		{"Facebook (work)", []entry.Field{pass}, nil}, // not exactly a site name: only suggested
		{"Work mail", []entry.Field{pass}, nil},
		{"GitHub", []entry.Field{{K: "url", V: "https://github.com/login"}, pass}, nil},
		{"cPanel", []entry.Field{pass}, nil},
		{"Shop", []entry.Field{{K: "url", V: "shop.example.com"}, pass}, []string{"url:https://shop.example.com"}},
		{"Twitter", []entry.Field{{K: "app", V: "com.twitter.android"}, pass}, []string{"url:https://x.com/i/flow/login"}},
	}
	for _, c := range cases {
		v := titled(c.title, c.fields...)
		var got []string
		for _, fx := range autoURLFixes(v) {
			got = append(got, fx.Key+":"+fx.After)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q %v: fixes %v want %v", c.title, c.fields, got, c.want)
		}
	}
	conflicted := titled("Facebook", pass)
	conflicted.Conflict = true
	if len(autoURLFixes(conflicted)) != 0 {
		t.Error("a conflicted login was changed")
	}
}

func TestWebsiteIssuesIntranet(t *testing.T) {
	pass := entry.Field{K: "pass", V: "x", Secret: true}
	for _, c := range []struct {
		title string
		url   string
		issue bool
	}{
		{"NAS", "http://nas:5000", false},
		{"Router", "router", false}, // a plain name that isn't a known site is an address
		{"Dev", "http://localhost:8831", false},
		{"Shop", "https://shop.example.com", false},
		{"Bank", "", true},
	} {
		fs := []entry.Field{pass}
		if c.url != "" {
			fs = append(fs, entry.Field{K: "url", V: c.url})
		}
		v := titled(c.title, fs...)
		v.ID = c.title + "xxxxxxxxxx"
		if got := len(websiteIssues([]*store.View{v})) > 0; got != c.issue {
			t.Errorf("%s url %q: issue %v, want %v", c.title, c.url, got, c.issue)
		}
	}
}
