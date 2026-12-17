package cli

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vault/internal/keys"
	"vault/internal/remote"
	"vault/internal/store"
)

// r2Mistakes answers like R2 does for the usual mistakes, chosen by the
// access key; anything else goes to the in-memory bucket.
func r2Mistakes(t *testing.T) (*httptest.Server, *remote.FakeS3) {
	t.Helper()
	fake := remote.NewFakeS3()
	deny := func(w http.ResponseWriter, status int, code, msg string) {
		w.WriteHeader(status)
		fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>%s</Code><Message>%s</Message></Error>`, code, msg)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		has := func(k string) bool { return strings.Contains(r.Header.Get("Authorization"), "Credential="+k+"/") }
		switch {
		case has("unknown"):
			deny(w, 401, "Unauthorized", "Unauthorized")
		case has("tokenvalue"):
			deny(w, 400, "InvalidArgument", "Credential access key has length 40, should be 32")
		case has("badsecret"):
			deny(w, 403, "SignatureDoesNotMatch", "The request signature we calculated does not match")
		case has("otherbucket"):
			deny(w, 403, "AccessDenied", "Access Denied")
		case has("readonly") && r.Method != http.MethodGet:
			deny(w, 403, "AccessDenied", "Access Denied")
		case has("oldclock"):
			w.Header().Set("Date", time.Now().Add(-3*time.Hour).UTC().Format(http.TimeFormat))
			deny(w, 403, "AccessDenied", "Access Denied")
		case strings.HasPrefix(r.URL.Path, "/nobucket"):
			deny(w, 404, "NoSuchBucket", "The specified bucket does not exist.")
		default:
			fake.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, fake
}

func r2Body(url, bucket, key string) map[string]any {
	return map[string]any{"account": url, "bucket": bucket, "access_key": key, "secret_key": "s"}
}

func TestSetupTestExplainsMistakes(t *testing.T) {
	srv, fake := r2Mistakes(t)
	z := zzNew(t, zzEnv(t), "a", time.Hour) // before the vault exists, as when joining
	for _, c := range []struct{ bucket, key, want string }{
		{"my-bucket", "unknown", "doesn't accept this Access Key ID"},
		{"my-bucket", "tokenvalue", "should be 32 letters and numbers"},
		{"my-bucket", "badsecret", "Secret Access Key doesn't belong"},
		{"my-bucket", "otherbucket", "isn't allowed to use this bucket"},
		{"my-bucket", "readonly", "can only read the bucket"},
		{"my-bucket", "oldclock", "clock is wrong"},
		{"nobucket", "good", `no bucket named "nobucket"`},
		{"", "good", "all four are needed"},
	} {
		code, m, _ := z.do("POST", "/api/setup/test", r2Body(srv.URL, c.bucket, c.key))
		if msg, _ := m["error"].(string); code != 400 || !strings.Contains(msg, c.want) {
			t.Errorf("%s/%s: HTTP %d %q, want %q", c.bucket, c.key, code, msg, c.want)
		}
	}
	m := z.must("POST", "/api/setup/test", r2Body(srv.URL+"/my-bucket", srv.URL+"/my-bucket", "good"))
	if m["ok"] != true || m["vault"] != false {
		t.Errorf("a right bucket: %v", m)
	}
	if len(fake.Objects) != 0 || fake.Puts != 0 {
		t.Errorf("the test left something in the bucket: %v", fake.Objects)
	}
	if z.a.remoteConfigured() || z.a.initialized() {
		t.Error("the test saved something here")
	}
}

// A second vault, started fresh instead of joined, must not take over the
// bucket of the first one.
func TestRemoteRefusesAnotherVaultsBucket(t *testing.T) {
	srv, fake := r2Mistakes(t)
	base := zzEnv(t)
	first := zzNew(t, base, "a", time.Hour)
	first.init()
	if m := first.must("POST", "/api/remote", r2Body(srv.URL, "my-bucket", "good")); m["error"] != "" {
		t.Fatal(m["error"])
	}
	key := "my-bucket/v1/keys/daily/group.json"
	before := string(fake.Objects[key])
	if before == "" {
		t.Fatal("the first device's key file isn't in the bucket")
	}
	// The same details again on the first device are fine.
	if m := first.must("POST", "/api/setup/test", r2Body(srv.URL, "my-bucket", "good")); m["vault"] != true {
		t.Errorf("own bucket: %v", m)
	}
	first.must("POST", "/api/remote", r2Body(srv.URL, "my-bucket", "good"))

	second := zzNew(t, base, "b", time.Hour)
	second.init()
	for _, p := range []string{"/api/setup/test", "/api/remote"} {
		code, m, _ := second.do("POST", p, r2Body(srv.URL, "my-bucket", "good"))
		if msg, _ := m["error"].(string); code != 400 || !strings.Contains(msg, "another ONISM vault") {
			t.Errorf("%s: HTTP %d %q", p, code, msg)
		}
	}
	if second.a.remoteConfigured() || string(fake.Objects[key]) != before {
		t.Fatal("the second vault touched the first one's bucket")
	}
	// Joining is the way in.
	third := zzNew(t, base, "c", time.Hour)
	b := r2Body(srv.URL, "my-bucket", "good")
	b["passphrase"] = zzPass
	if code, m, _ := third.do("POST", "/api/setup/join", b); code != 200 {
		t.Fatalf("join: HTTP %d %v", code, m)
	}
}

func TestSetupWords(t *testing.T) {
	z := zzNew(t, zzEnv(t), "a", time.Hour)
	p, _ := z.must("POST", "/api/setup/words", map[string]any{})["passphrase"].(string)
	if len(strings.Fields(p)) != 6 || len(p) < 12 {
		t.Fatalf("suggested %q", p)
	}
	z.must("POST", "/api/setup/init", map[string]any{"passphrase": p})
	z.must("POST", "/api/lock", map[string]any{})
	z.must("POST", "/api/unlock", map[string]any{"passphrase": p})
}

// Help, hints and the web app must make sense away from Omarchy.
func TestUsageStartsWithTheApp(t *testing.T) {
	z := zzNew(t, zzEnv(t), "a", time.Hour)
	var b strings.Builder
	z.a.out = &b
	if err := z.a.dispatch(nil); err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(b.String(), "\nCapture")
	if !strings.Contains(head, "onism serve --open") || strings.Contains(head, "SUPER") {
		t.Errorf("help starts with:\n%s", head)
	}
}

// A join that failed leaves nothing behind that makes the next try say
// "this device already has a vault", in the terminal too.
func TestJoinAgainAfterWrongPassphrase(t *testing.T) {
	srv, _ := r2Mistakes(t)
	base := zzEnv(t)
	first := zzNew(t, base, "a", time.Hour)
	first.init()
	first.must("POST", "/api/remote", r2Body(srv.URL, "my-bucket", "good"))

	second := zzNew(t, base, "b", time.Hour)
	st, err := store.Init(second.home)
	if err != nil {
		t.Fatal(err)
	}
	second.a.st = st
	creds := remote.Creds{Endpoint: srv.URL, Bucket: "my-bucket", AccessKey: "good", SecretKey: "s"}
	if _, err := second.a.joinWith(creds, []byte("not the right passphrase")); !errors.Is(err, keys.ErrWrongPassphrase) {
		t.Fatal(err)
	}
	if len(keys.Groups(second.home)) != 0 {
		t.Fatal("key files of the failed join are still here")
	}
	if _, err := second.a.joinWith(creds, []byte(zzPass)); err != nil {
		t.Fatal(err)
	}
}
