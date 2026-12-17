package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKeyAndSignature(t *testing.T) {
	p := filepath.Join(t.TempDir(), "k", "key")
	pub, err := NewKey(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewKey(p); !os.IsExist(err) {
		t.Fatalf("overwrote a key: %v", err)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
	k, err := ReadKey(p)
	if err != nil || PublicOf(k) != pub {
		t.Fatalf("read back: %v", err)
	}
	data := []byte("# onism v2.8.0\n")
	sig := Sign(k, data)
	if err := Verify(pub, data, sig); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"no key":        Verify("", data, sig),
		"not a key":     Verify("abc", data, sig),
		"other data":    Verify(pub, []byte("x"), sig),
		"no signature":  Verify(pub, data, nil),
		"bad signature": Verify(pub, data, []byte("AAAA")),
	} {
		if err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	_ = os.Chmod(p, 0o644)
	if _, err := ReadKey(p); err == nil {
		t.Fatal("a key everyone can read was used")
	}
}

func TestSum(t *testing.T) {
	h := strings.Repeat("ab", 32)
	sums := []byte("# onism v2.8.0\n" + h + "  onism.apk\n")
	if got, err := Sum(sums, "v2.8.0", "onism.apk"); err != nil || got != h {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := Sum(sums, "v2.9.0", "onism.apk"); err == nil {
		t.Fatal("an old release under a new tag was accepted")
	}
	if _, err := Sum(sums, "v2.8.0", "apk"); err == nil {
		t.Fatal("half a name matched")
	}
}

type file struct {
	tar.Header
	body string
}

func pack(t *testing.T, fs ...file) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for _, f := range fs {
		h := f.Header
		h.Mode, h.Size = 0o755, int64(len(f.body))
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(f.body))
	}
	tw.Close()
	gz.Close()
	return b.Bytes()
}

func reg(name, body string) file { return file{tar.Header{Name: name, Typeflag: tar.TypeReg}, body} }

func TestUnpack(t *testing.T) {
	prog := reg("onism/onism", "program")
	files, err := Unpack(pack(t, file{Header: tar.Header{Name: "onism/", Typeflag: tar.TypeDir}}, prog, reg("onism/systemd/vault-serve.service", "unit")))
	if err != nil || string(files["onism/onism"]) != "program" || len(files) != 2 {
		t.Fatalf("%v %v", files, err)
	}
	for name, b := range map[string][]byte{
		"dot dot":       pack(t, prog, reg("onism/../../evil", "x")),
		"absolute":      pack(t, prog, reg("/etc/evil", "x")),
		"other folder":  pack(t, prog, reg("evil/onism", "x")),
		"hidden file":   pack(t, prog, reg("onism/.profile", "x")),
		"new line":      pack(t, prog, reg("onism/a\nb", "x")),
		"symlink":       pack(t, prog, file{Header: tar.Header{Name: "onism/omarchy", Typeflag: tar.TypeSymlink, Linkname: "/etc"}}),
		"hard link":     pack(t, file{Header: tar.Header{Name: "onism/onism", Typeflag: tar.TypeLink, Linkname: "/bin/sh"}}),
		"device":        pack(t, prog, file{Header: tar.Header{Name: "onism/tty", Typeflag: tar.TypeChar}}),
		"twice":         pack(t, prog, prog),
		"no program":    pack(t, reg("onism/LICENSE", "x")),
		"not a gzip":    []byte("hello"),
		"cut off":       pack(t, prog)[:40],
		"nothing in it": nil,
	} {
		if _, err := Unpack(b); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	old := maxUnpacked
	defer func() { maxUnpacked = old }()
	maxUnpacked = 64 << 10
	if _, err := Unpack(pack(t, reg("onism/onism", strings.Repeat("0", 1<<20)))); err == nil || !strings.Contains(err.Error(), "too big") {
		t.Errorf("a small archive that unpacks to a lot: %v", err)
	}
}
