package cli

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"vault/internal/remote"
)

// Somebody with the bucket's token puts rubbish where a device writes next,
// and over what it wrote. Nothing is lost, and sync goes on.
func TestForgedEntriesInTheBucket(t *testing.T) {
	base := zzEnv(t)
	one := zzNew(t, base, "one", time.Hour)
	one.init()
	one.must("POST", "/api/add", map[string]any{"line": "note first", "skip": true})
	two := zzJoin(t, base, one, "two")

	fake := remote.NewFakeS3()
	srv := httptest.NewServer(fake)
	defer srv.Close()
	cl, err := remote.NewClient(remote.Creds{Endpoint: srv.URL, Bucket: "b", AccessKey: "k", SecretKey: "s"})
	if err != nil {
		t.Fatal(err)
	}
	dev := one.a.st.DeviceHex()
	sync := func(z *zzApp) remote.Result {
		t.Helper()
		res, err := z.a.newSyncer(z.a.st.DeviceHex(), cl).Run(context.Background(), remote.Both)
		if err != nil {
			t.Fatalf("sync: %v", err)
		}
		return res
	}
	sync(one)
	sync(two)
	real, err := os.ReadFile(filepath.Join(one.home, "log", dev, "0000000001.ve"))
	if err != nil {
		t.Fatal(err)
	}
	forgedKnown := append([]byte{}, real...) // the id of a real workspace, for the wrong place
	forgedOther := append([]byte{}, real...)
	copy(forgedOther[5:21], bytes.Repeat([]byte{7}, 16)) // an id nobody has

	for _, c := range []struct {
		name, next string
		forged     []byte
	}{
		{"known workspace", "0000000002.ve", forgedKnown},
		{"unknown workspace", "0000000003.ve", forgedOther},
	} {
		t.Run(c.name, func(t *testing.T) {
			name, next, forged := c.name, c.next, c.forged
			key := "b/v1/log/" + dev + "/" + next
			fake.Objects[key] = forged
			sync(two) // takes it over, or leaves it out
			title := "written after " + name
			one.must("POST", "/api/add", map[string]any{"line": "note " + title, "skip": true})
			res := sync(one)
			if len(res.Warnings) == 0 {
				t.Error("no warning about the token")
			}
			mine, _ := os.ReadFile(filepath.Join(one.home, "log", dev, next))
			if !bytes.Equal(fake.Objects[key], mine) {
				t.Fatal("the bucket still has the forged file")
			}
			sync(two)
			if _, _, raw := two.do("GET", "/api/items", nil); !strings.Contains(string(raw), title) {
				t.Fatalf("the other device never got it: %s", raw)
			}

			// Over a file that is there already.
			fake.Objects[key] = forged
			sync(two)
			if !bytes.Equal(fake.Objects[key], mine) {
				t.Fatal("an overwritten file wasn't put back")
			}
		})
	}

	// Locked, a device can't tell, so it must not replace anything.
	key := "b/v1/log/" + dev + "/0000000001.ve"
	fake.Objects[key] = forgedOther
	two.must("POST", "/api/lock", map[string]any{})
	two.a.gmks = map[string][]byte{}
	sync(two)
	if !bytes.Equal(fake.Objects[key], forgedOther) {
		t.Fatal("a locked device replaced a file")
	}
}

func TestSignInCode(t *testing.T) {
	base := zzEnv(t)
	z := zzNew(t, base, "v", time.Hour)
	if c, _, _ := z.do("POST", "/signin", map[string]string{"code": ""}); c != 401 {
		t.Fatalf("empty code: %d", c)
	}
	code, _ := z.must("POST", "/signin/new", nil)["code"].(string)
	if len(code) != 32 {
		t.Fatalf("code %q", code)
	}
	if c, _, _ := z.do("POST", "/signin", map[string]string{"code": strings.Repeat("0", 32)}); c != 401 {
		t.Fatal("a wrong code was taken")
	}
	if got := z.must("POST", "/signin", map[string]string{"code": code})["token"]; got != z.tok {
		t.Fatal("no token for a good code")
	}
	if c, _, _ := z.do("POST", "/signin", map[string]string{"code": code}); c != 401 {
		t.Fatal("a code worked twice")
	}
	old := z.a.signIn.make()
	z.a.signIn.until = time.Now().Add(-time.Second)
	if z.a.signIn.take(old) {
		t.Fatal("an old code was taken")
	}
	tok := z.tok
	z.tok = "wrong"
	if c, _, _ := z.do("POST", "/signin/new", nil); c != 401 {
		t.Fatal("a code without the token")
	}
	z.tok = tok
}

// Another program on the port says it is fine, but can't prove it.
func TestHealthyNeedsProof(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer fake.Close()
	if healthy(portOf(t, fake.URL), "tok") {
		t.Fatal("took a stranger for ONISM")
	}
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(healthProof("tok", r.URL.Query().Get("c"))))
	}))
	defer good.Close()
	if !healthy(portOf(t, good.URL), "tok") {
		t.Fatal("didn't know its own server")
	}
}

func portOf(t *testing.T, url string) int {
	t.Helper()
	n, err := strconv.Atoi(url[strings.LastIndex(url, ":")+1:])
	if err != nil {
		t.Fatal(err)
	}
	return n
}
