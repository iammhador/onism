package remote

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"vault/internal/keys"
)

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// entryBytes is a syntactically valid entry header (contents don't matter
// to sync; decryption is checked on read).
func entryBytes(tag string) string {
	return "VLT1\x01" + string(make([]byte, 16)) + string(make([]byte, 24)) + tag
}

func TestTwoDeviceSync(t *testing.T) {
	fake := NewFakeS3()
	srv := httptest.NewServer(fake)
	defer srv.Close()
	creds := Creds{Endpoint: srv.URL, Bucket: "b", AccessKey: "k", SecretKey: "s"}
	cl, err := NewClient(creds)
	if err != nil {
		t.Fatal(err)
	}
	a := &Syncer{Home: t.TempDir(), Device: "aaaaaaaaaaaaaaaa", C: cl}
	b := &Syncer{Home: t.TempDir(), Device: "bbbbbbbbbbbbbbbb", C: cl}
	ctx := context.Background()

	write(t, filepath.Join(a.Home, "keys/daily/group.json"), `{"v":1,"rev":1}`)
	write(t, filepath.Join(a.Home, "keys/daily/ws-0123456789abcdef0123456789abcdef.json"), `{"v":1}`)
	for i, s := range []string{"0000000001.ve", "0000000002.ve"} {
		write(t, filepath.Join(a.Home, "log", a.Device, s), entryBytes(string(rune('x'+i))))
	}
	res, err := a.Run(ctx, Both)
	if err != nil || res.Pushed != 2 || res.Keys != 2 {
		t.Fatalf("a push: %+v %v", res, err)
	}
	// Second run pushes nothing new.
	if res, _ := a.Run(ctx, Both); res.Pushed != 0 {
		t.Fatalf("re-push: %+v", res)
	}

	res, err = b.Run(ctx, Both)
	if err != nil || res.Pulled != 2 || res.Keys != 2 {
		t.Fatalf("b pull: %+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(b.Home, "log", a.Device, "0000000002.ve")); err != nil {
		t.Fatal("entry not pulled")
	}
	if _, err := os.Stat(filepath.Join(b.Home, "keys/daily/group.json")); err != nil {
		t.Fatal("keys not pulled")
	}

	// b writes; a pulls only the new one.
	write(t, filepath.Join(b.Home, "log", b.Device, "0000000001.ve"), entryBytes("b1"))
	if res, err := b.Run(ctx, Both); err != nil || res.Pushed != 1 {
		t.Fatalf("b push: %+v %v", res, err)
	}
	if res, err := a.Run(ctx, Pull); err != nil || res.Pulled != 1 {
		t.Fatalf("a pull: %+v %v", res, err)
	}

	// Passphrase change on b (rev 2) reaches a. a is locked, so it can't
	// judge the file: it parks it as pending and keeps its working copy.
	write(t, filepath.Join(b.Home, "keys/daily/group.json"), `{"v":1,"rev":2}`)
	if _, err := b.Run(ctx, Both); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(ctx, Both); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(a.Home, "keys/daily/group.json"))
	pend, _ := os.ReadFile(filepath.Join(a.Home, "keys/daily/group.pending.json"))
	if string(got) != `{"v":1,"rev":1}` || string(pend) != `{"v":1,"rev":2}` {
		t.Fatalf("group.json %s, pending %s", got, pend)
	}
	// a's older copy never overwrites the bucket's newer one.
	if string(fake.Objects["b/v1/keys/daily/group.json"]) != `{"v":1,"rev":2}` {
		t.Fatal("bucket group.json rolled back")
	}

	// Garbage objects in the bucket are ignored.
	fake.Objects["b/v1/log/cccccccccccccccc/0000000001.ve"] = []byte("not an entry")
	fake.Objects["b/v1/log/../../etc/passwd"] = []byte("x")
	if _, err := a.Run(ctx, Pull); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(a.Home, "log", "cccccccccccccccc", "0000000001.ve")); err == nil {
		t.Fatal("malformed entry stored")
	}
	// Local files are never overwritten by the bucket.
	fake.Objects["b/v1/log/bbbbbbbbbbbbbbbb/0000000001.ve"] = []byte(entryBytes("evil"))
	st := LoadState(a.Home)
	st.Seen = map[string]uint64{}
	_ = st.Save(a.Home)
	if _, err := a.Run(ctx, Pull); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(a.Home, "log", b.Device, "0000000001.ve")); string(got) != entryBytes("b1") {
		t.Fatal("existing entry overwritten")
	}
}

func newPair(t *testing.T) (*FakeS3, *Syncer, *Syncer) {
	t.Helper()
	fake := NewFakeS3()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := NewClient(Creds{Endpoint: srv.URL, Bucket: "b", AccessKey: "k", SecretKey: "s"})
	if err != nil {
		t.Fatal(err)
	}
	return fake, &Syncer{Home: t.TempDir(), Device: "aaaaaaaaaaaaaaaa", C: cl}, &Syncer{Home: t.TempDir(), Device: "bbbbbbbbbbbbbbbb", C: cl}
}

// An unlocked device judges the bucket's group.json: a genuine newer one is
// taken, a forged one is replaced by the device's own.
func TestGroupFileJudged(t *testing.T) {
	fake, a, _ := newPair(t)
	ctx := context.Background()
	gpath := filepath.Join(a.Home, "keys/daily/group.json")
	write(t, gpath, `{"v":1,"rev":1}`)
	if _, err := a.Run(ctx, Both); err != nil {
		t.Fatal(err)
	}
	verdict := keys.Invalid
	a.Check = func(string, []byte) keys.Verdict { return verdict }

	fake.Objects["b/v1/keys/daily/group.json"] = []byte(`{"v":1,"rev":9,"forged":true}`)
	res, err := a.Run(ctx, Both)
	if err != nil || len(res.Warnings) == 0 {
		t.Fatalf("forged: %+v %v", res, err)
	}
	if got, _ := os.ReadFile(gpath); string(got) != `{"v":1,"rev":1}` {
		t.Fatalf("forged file applied: %s", got)
	}
	if string(fake.Objects["b/v1/keys/daily/group.json"]) != `{"v":1,"rev":1}` {
		t.Fatal("bucket not restored")
	}

	verdict = keys.Valid
	fake.Objects["b/v1/keys/daily/group.json"] = []byte(`{"v":1,"rev":2}`)
	write(t, filepath.Join(a.Home, "keys/daily/group.pending.json"), `{"v":1,"rev":2}`)
	if _, err := a.Run(ctx, Both); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(gpath); string(got) != `{"v":1,"rev":2}` {
		t.Fatalf("genuine change not applied: %s", got)
	}
	if _, err := os.Stat(filepath.Join(a.Home, "keys/daily/group.pending.json")); err == nil {
		t.Fatal("pending left behind")
	}
}

// A full sync puts back entries and key files missing from the bucket, from
// every device, without replacing anything that is there.
func TestHealRestoresBucket(t *testing.T) {
	fake, a, b := newPair(t)
	ctx := context.Background()
	write(t, filepath.Join(a.Home, "keys/daily/group.json"), `{"v":1,"rev":1}`)
	write(t, filepath.Join(a.Home, "log", a.Device, "0000000001.ve"), entryBytes("a1"))
	write(t, filepath.Join(b.Home, "log", b.Device, "0000000001.ve"), entryBytes("b1"))
	for _, s := range []*Syncer{a, b, a} {
		if _, err := s.Run(ctx, Both); err != nil {
			t.Fatal(err)
		}
	}
	for k := range fake.Objects { // the bucket is wiped
		delete(fake.Objects, k)
	}
	res, err := a.Run(ctx, Both)
	if err != nil {
		t.Fatal(err)
	}
	// a's own entry was already marked pushed, so heal puts it back, and
	// b's entry (which a has a copy of) too.
	if res.Restored != 2 || res.Keys != 1 {
		t.Fatalf("restore: %+v", res)
	}
	for _, k := range []string{"b/v1/log/" + a.Device + "/0000000001.ve", "b/v1/log/" + b.Device + "/0000000001.ve", "b/v1/keys/daily/group.json"} {
		if _, ok := fake.Objects[k]; !ok {
			t.Fatalf("%s not restored", k)
		}
	}
	if res, _ := a.Run(ctx, Both); res.Restored != 0 {
		t.Fatalf("second heal: %+v", res)
	}
}

// A verified retirement deletes the old workspace key from the bucket and
// stops it coming back.
func TestRetiredKeyDeleted(t *testing.T) {
	fake, a, _ := newPair(t)
	ctx := context.Background()
	old := "0123456789abcdef0123456789abcdef"
	write(t, filepath.Join(a.Home, "keys/daily/ws-"+old+".json"), `{"v":1}`)
	if _, err := a.Run(ctx, Both); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(a.Home, "keys/daily/ws-"+old+".json"))
	a.Retired = func(g, id string) bool { return g == "daily" && id == old }
	if _, err := a.Run(ctx, Both); err != nil {
		t.Fatal(err)
	}
	if _, ok := fake.Objects["b/v1/keys/daily/ws-"+old+".json"]; ok {
		t.Fatal("retired key still in the bucket")
	}
	if _, err := os.Stat(filepath.Join(a.Home, "keys/daily/ws-"+old+".json")); err == nil {
		t.Fatal("retired key pulled back")
	}
}

// With a bucket lock on the log, an upload the device doesn't remember is
// "already there", not an error that stops every later sync.
func TestLockedLogAfterCutShortSync(t *testing.T) {
	fake, a, _ := newPair(t)
	fake.Locked = "v1/log/"
	ctx := context.Background()
	write(t, filepath.Join(a.Home, "log", a.Device, "0000000001.ve"), entryBytes("one"))
	if _, err := a.Run(ctx, Both); err != nil {
		t.Fatal(err)
	}
	st := LoadState(a.Home)
	st.Pushed = 0 // cut short before it was written down
	_ = st.Save(a.Home)
	write(t, filepath.Join(a.Home, "log", a.Device, "0000000002.ve"), entryBytes("two"))
	if res, err := a.Run(ctx, Both); err != nil || res.Pushed != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if LoadState(a.Home).Pushed != 2 {
		t.Fatal("not caught up")
	}
}
