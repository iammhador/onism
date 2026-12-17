package cli

import (
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vault/internal/entry"
	"vault/internal/remote"
	"vault/internal/store"
)

// ---- auto-pull when the bucket can't be reached --------------------------------

func TestRegress_AutoPullBlocksEveryReadWhenOffline(t *testing.T) {
	base := zzEnv(t)
	z := zzNew(t, base, "v", time.Hour)
	z.init()
	z.must("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "personal/alpha", "title": "a"}})
	z.must("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "personal/beta", "title": "b"}})
	z.must("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "work/gamma", "title": "c"}})

	// A bucket endpoint that accepts connections and never answers (a captive
	// portal, a dead mobile link).
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	creds, _ := json.Marshal(remote.Creds{Endpoint: "http://" + ln.Addr().String(), Bucket: "b", AccessKey: "k", SecretKey: "s"})
	if err := z.a.cache.PutPersistent("remote", creds); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(z.a.credsPath(), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Unsetenv("VAULT_NO_AUTOSYNC")
	defer os.Setenv("VAULT_NO_AUTOSYNC", "1")

	for _, p := range []string{"/api/today", "/api/today", "/api/places"} {
		start := time.Now()
		code, _, _ := z.do("GET", p, nil)
		t.Logf("GET %s: HTTP %d in %v", p, code, time.Since(start).Round(100*time.Millisecond))
	}
	start := time.Now()
	id := zzItem(z.must("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "personal", "title": "typed offline"}}))["id"]
	t.Logf("POST /api/add: %v (id %v)", time.Since(start).Round(100*time.Millisecond), id)
	st := remote.LoadState(z.home)
	t.Logf("sync.json: last_pull=%v last_error=%q", st.LastPull, st.LastErr)
	if !st.LastPull.IsZero() {
		t.Fatal("expected no successful pull")
	}
}

// ---- the auto-lock ---------------------------------------------------------------

func TestRegress_AutoLockNeverFiresWhileTodayIsOpen(t *testing.T) {
	base := zzEnv(t)
	z := zzNew(t, base, "v", 2*time.Second) // "lock_minutes" scaled down to 2 s
	z.init()
	locked := func() bool { return z.must("GET", "/api/state", nil)["locked"] == true }

	// Control: nobody touches it; only /api/state is polled.
	time.Sleep(3500 * time.Millisecond)
	if !locked() {
		t.Fatal("control failed: should have locked after 2 s of no use")
	}
	z.must("POST", "/api/unlock", map[string]any{"passphrase": zzPass})

	// The page left open on TODAY (app.js: setInterval 60 s → /api/today), or
	// a calendar app refreshing /calendar/<token>.ics. No human input at all.
	cal := "/calendar/" + calendarToken(z.tok) + ".ics"
	z.bg = true
	for i := 0; i < 8; i++ {
		time.Sleep(900 * time.Millisecond)
		if i%2 == 0 {
			z.do("GET", "/api/today", nil)
		} else {
			z.do("GET", cal, nil)
		}
	}
	if !locked() {
		t.Errorf("after 7 s without any use (TTL 2 s) the vault is still unlocked: background polling extends the auto-lock")
	}
}

// ---- key files from the bucket ----------------------------------------------------

func zzSyncVia(t *testing.T, z *zzApp, cl *remote.Client) (remote.Result, error) {
	t.Helper()
	z.a.gmks = map[string][]byte{}
	st, err := z.a.store()
	if err != nil {
		t.Fatal(err)
	}
	return z.a.newSyncer(st.DeviceHex(), cl).Run(context.Background(), remote.Both)
}

func TestRegress_ForgedWorkspaceKeyFileBricksTheVault(t *testing.T) {
	base := zzEnv(t)
	z := zzNew(t, base, "v", time.Hour)
	z.init()
	z.must("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "personal", "title": "my note"}})
	fake := remote.NewFakeS3()
	srv := httptest.NewServer(fake)
	defer srv.Close()
	cl, _ := remote.NewClient(remote.Creds{Endpoint: srv.URL, Bucket: "b", AccessKey: "k", SecretKey: "s"})
	if _, err := zzSyncVia(t, z, cl); err != nil {
		t.Fatal(err)
	}
	// Someone with the (leaked) bucket token drops one small file.
	fake.Objects["b/v1/keys/daily/ws-00000000000000000000000000000000.json"] = []byte(`{}`)
	res, err := zzSyncVia(t, z, cl)
	t.Logf("sync: %+v err=%v", res, err)
	code, _, raw := z.do("GET", "/api/today", nil)
	t.Logf("GET /api/today: HTTP %d %s", code, raw)
	code2, _, raw2 := z.do("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "personal", "title": "x"}})
	t.Logf("POST /api/add: HTTP %d %s", code2, raw2)
	if code != 200 {
		t.Errorf("one undecryptable ws-*.json pulled from the bucket makes every read and write fail")
	}
}

func TestRegress_TwoSeparateVaultsOneBucket(t *testing.T) {
	base := zzEnv(t)
	x := zzNew(t, base, "x", time.Hour)
	x.init()
	x.must("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "personal", "title": "laptop note"}})
	y := zzNew(t, base, "y", time.Hour)
	y.init() // the phone was set up with "create" instead of "join"
	y.must("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "personal", "title": "phone note"}})
	fake := remote.NewFakeS3()
	srv := httptest.NewServer(fake)
	defer srv.Close()
	cl, _ := remote.NewClient(remote.Creds{Endpoint: srv.URL, Bucket: "b", AccessKey: "k", SecretKey: "s"})
	for i, z := range []*zzApp{x, y, x, y} {
		res, err := zzSyncVia(t, z, cl)
		t.Logf("sync %d: %+v err=%v", i, res, err)
	}
	for name, z := range map[string]*zzApp{"laptop": x, "phone": y} {
		code, _, raw := z.do("GET", "/api/today", nil)
		t.Logf("%s GET /api/today: HTTP %d %.200s", name, code, raw)
		if code != 200 {
			t.Errorf("%s: vault unusable after syncing with a bucket that holds another vault", name)
		}
	}
}

// ---- Bitwarden import ---------------------------------------------------------------

func TestRegress_BitwardenImportDropsSameNameLogins(t *testing.T) {
	base := zzEnv(t)
	z := zzNew(t, base, "v", time.Hour)
	z.init()
	export := `{"encrypted":false,"folders":[],"items":[
	 {"type":1,"name":"Google","login":{"username":"me.personal@example.com","password":"personal-pw-1","uris":[{"uri":"https://accounts.google.com"}]}},
	 {"type":1,"name":"Google","login":{"username":"me@work.example","password":"work-pw-2","uris":[{"uri":"https://accounts.google.com"}]}},
	 {"type":1,"name":"Google","login":{"username":"mum@example.com","password":"mums-pw-3","uris":[{"uri":"https://accounts.google.com"}]}},
	 {"type":1,"name":"Router","login":{"username":"admin","password":"home-router","uris":[{"uri":"http://192.168.0.1"}]}},
	 {"type":1,"name":"Router","login":{"username":"admin","password":"office-router","uris":[{"uri":"http://10.0.0.1"}]}}
	]}`
	code, res, raw := z.do("POST", "/api/import?kind=bitwarden&where=personal&name=bw.json", export)
	t.Logf("import: HTTP %d %s", code, raw)
	items := z.must("GET", "/api/items?type=login", nil)["items"].([]any)
	var users []string
	for _, it := range items {
		for _, f := range it.(map[string]any)["fields"].([]any) {
			if f.(map[string]any)["k"] == "user" {
				users = append(users, f.(map[string]any)["v"].(string))
			}
		}
	}
	t.Logf("logins in the vault: %d %v", len(items), users)
	if res["added"].(float64) != 5 {
		t.Errorf("5 different logins exported, %v imported, %v skipped as 'already here'", res["added"], res["skipped"])
	}
}

// ---- autofill ---------------------------------------------------------------------

func TestRegress_AutofillOffersLoginsOnUserContentHosts(t *testing.T) {
	ws := zzWS()
	mk := func(title, url string) *store.View {
		return &store.View{ID: "aaaaaaaaaaaaaaaa", WS: ws, Item: entry.Item{Type: "login", Title: title, Fields: []entry.Field{
			{K: "user", V: "me"}, {K: "url", V: url}, {K: "pass", V: "s3cret", Secret: true}}}}
	}
	for _, c := range []struct{ title, url, page string }{
		{"Google", "https://accounts.google.com/", "203.0.113.20.bc.googleusercontent.com"}, // any Compute Engine VM
		{"Google", "https://accounts.google.com/", "script.googleusercontent.com"},          // Apps Script web apps
		{"Shopify", "https://accounts.shopify.com/", "free-gift-cards.myshopify.com"},       // anyone's store
		{"WordPress", "https://wordpress.com/log-in", "totally-not-phishing.wordpress.com"}, // anyone's blog
		{"Atlassian", "https://id.atlassian.com/login", "some-other-company.atlassian.net"}, // another tenant
		{"My blog", "https://myname.github.io", "evil.github.io"},                           // control: must not match
	} {
		v := mk(c.title, c.url)
		if s, _ := loginSite(v); s == nil && c.title != "My blog" {
			t.Logf("(%s is not a known site here; skipped)", c.title)
			continue
		}
		n := matchScore(v, c.page, "")
		t.Logf("login %-10s saved for %-32s offered on %-45s score=%d", c.title, c.url, c.page, n)
		if n > 0 && c.title != "My blog" {
			t.Errorf("%s login is offered (matched) on %s", c.title, c.page)
		}
	}
}

// ---- the day's log -------------------------------------------------------------------

func TestRegress_DailyLogFalseConflict(t *testing.T) {
	base := zzEnv(t)
	lap := zzNew(t, base, "lap", time.Hour)
	lap.init()
	phone := zzJoin(t, base, lap, "phone")
	zzClock(lap, "2026-12-01 09:00")
	id := zzItem(lap.must("POST", "/api/log", map[string]any{"where": "personal", "text": "started the migration"}))["id"].(string)
	zzClock(phone, "2026-12-01 09:30")
	phone.must("POST", "/api/log", map[string]any{"where": "personal", "text": "client called"})
	// The laptop tidies today's log before the phone's lines arrive.
	zzClock(lap, "2026-12-01 10:00")
	cur := lap.must("GET", "/api/item?id="+id, nil)
	lap.must("POST", "/api/edit", map[string]any{"id": id, "updated": cur["updated"], "body": "started the migration (done by 9:40)\n"})
	zzSync(t, lap, phone)
	for name, z := range map[string]*zzApp{"laptop": lap, "phone": phone} {
		got := z.must("GET", "/api/item?id="+id, nil)
		t.Logf("%s: conflict=%v body=%q", name, got["conflict"], got["body"])
		if got["conflict"] == true {
			t.Errorf("%s: today's log shows a Conflict banner although nobody edited the same text twice", name)
		}
	}
}

// ---- rename a workspace ---------------------------------------------------------------

func TestRegress_RenameWorkspaceKeepsEverything(t *testing.T) {
	base := zzEnv(t)
	z := zzNew(t, base, "v", time.Hour)
	z.init()
	zzClock(z, "2026-03-01 10:00")
	id := zzItem(z.must("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "work", "title": "Old note", "body": "v1"}}))["id"].(string)
	gone := zzItem(z.must("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "work", "title": "Binned"}}))["id"].(string)
	zzClock(z, "2026-11-20 10:00")
	z.must("POST", "/api/append", map[string]any{"id": id, "text": "appended line"})
	z.must("POST", "/api/edit", map[string]any{"id": id, "pinned": true})
	z.must("POST", "/api/rm", map[string]any{"id": gone})
	code, _, raw := z.do("POST", "/api/attach?id="+id+"&name=scan.txt", "attachment bytes")
	if code != 200 {
		t.Fatalf("attach: %d %s", code, raw)
	}
	before := z.must("GET", "/api/item?id="+id, nil)
	zzClock(z, "2026-12-05 10:00")
	z.must("POST", "/api/place", map[string]any{"action": "rename", "where": "work", "name": "office"})
	after := z.must("GET", "/api/item?id="+id, nil)
	t.Logf("before: where=%v created=%v updated=%v body=%q files=%v pinned=%v", before["where"], before["created"], before["updated"], before["body"], len(before["files"].([]any)), before["pinned"])
	t.Logf("after : where=%v created=%v updated=%v body=%q files=%v pinned=%v", after["where"], after["created"], after["updated"], after["body"], len(after["files"].([]any)), after["pinned"])
	if after["body"] != before["body"] || after["pinned"] != before["pinned"] {
		t.Errorf("content changed by rename")
	}
	if after["created"] != before["created"] {
		t.Errorf("rename moved the item's creation date from %v to %v", before["created"], after["created"])
	}
	f := after["files"].([]any)[0].(map[string]any)["id"].(string)
	code, _, raw = z.do("GET", "/api/file?id="+id+"&file="+f, nil)
	if code != 200 || string(raw) != "attachment bytes" {
		t.Errorf("attachment after rename: HTTP %d %q", code, raw)
	}
	tr := z.must("GET", "/api/trash", nil)["items"].([]any)
	if len(tr) != 1 {
		t.Errorf("trash after rename: %v", tr)
	}
	days := z.must("GET", "/api/days?from=2026-03-01&to=2026-03-01", nil)["days"].([]any)
	t.Logf("calendar for 1 Mar (the day it was written): %d day(s) with items", len(days))
}

func zzWS() *keysWorkspace { return &keysWorkspace{Name: "personal"} }

var _ = strings.Contains
var _ = filepath.Join

// `onism rm -y bank` deleted "Bob's annual check": the only item, matched
// as scattered letters (b-a-n-k), was taken as clearly meant.
func TestRegress_RmDeletesALooseMatch(t *testing.T) {
	z := zzNew(t, zzEnv(t), "a", time.Hour)
	z.init()
	id := zzItem(z.must("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "personal", "title": "Bob's annual check", "body": "x"}}))["id"].(string)
	err := z.a.dispatch([]string{"rm", "-y", "bank"})
	if err == nil {
		t.Fatal("rm -y with a loose match went ahead")
	}
	if code, _, _ := z.do("GET", "/api/item?id="+id, nil); code != 200 {
		t.Fatalf("the item is gone (HTTP %d)", code)
	}
	// A real match still works without asking.
	if err := z.a.dispatch([]string{"rm", "-y", "annual check"}); err != nil {
		t.Fatalf("a clear match was refused: %v", err)
	}
	if code, _, _ := z.do("GET", "/api/item?id="+id, nil); code == 200 {
		t.Fatal("the clearly meant item wasn't deleted")
	}
}
