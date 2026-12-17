package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVersionLess(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"2.3.3", "2.4.0", true}, {"2.4.0", "2.3.3", false}, {"2.4.0", "2.4.0", false}, {"2.10.0", "2.9.9", false},
		{"ONISM 2.3.3", "ONISM 2.3.4", true}, {"dev", "2.4.0", false}, {"2.4", "2.4.1", true}} {
		if got := versionLess(c.a, c.b); got != c.want {
			t.Errorf("versionLess(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

// checkUpdate against a real git repo and a local "origin": behind, a
// dirty tree, local commits; it never changes the source folder.
func TestCheckUpdate(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	d := t.TempDir()
	run := func(dir string, args ...string) {
		c := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t", "-c", "init.defaultBranch=main"}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	origin, src, other := filepath.Join(d, "origin.git"), filepath.Join(d, "src"), filepath.Join(d, "other")
	run(d, "init", "-q", "--bare", origin)
	run(d, "clone", "-q", origin, src)
	_ = os.WriteFile(filepath.Join(src, "VERSION"), []byte("2.4.0\n"), 0o644)
	run(src, "add", "VERSION")
	run(src, "commit", "-qm", "v")
	run(src, "push", "-q", "origin", "HEAD")
	run(d, "clone", "-q", origin, other)
	_ = os.WriteFile(filepath.Join(other, "VERSION"), []byte("2.4.1\n"), 0o644)
	run(other, "commit", "-qam", "v2")
	run(other, "push", "-q", "origin", "HEAD")

	a := &App{Home: t.TempDir(), now: time.Now}
	oldSrc, oldVer := SrcDir, Version
	defer func() { SrcDir, Version = oldSrc, oldVer }()
	SrcDir, Version = src, "2.4.0"

	u := a.checkUpdate(context.Background())
	if u.Err != "" || u.Behind != 1 || u.Latest != "2.4.1" || u.Dirty || u.Ahead != 0 || !u.Available() {
		t.Fatalf("behind: %+v", u)
	}
	if b, _ := os.ReadFile(filepath.Join(src, "VERSION")); strings.TrimSpace(string(b)) != "2.4.0" {
		t.Fatal("the check changed the source folder")
	}
	if a.loadUpdate().Latest != "2.4.1" {
		t.Fatal("not saved")
	}
	_ = os.WriteFile(filepath.Join(src, "VERSION"), []byte("2.4.0-mine\n"), 0o644)
	if u := a.checkUpdate(context.Background()); !u.Dirty || u.Available() {
		t.Fatalf("dirty: %+v", u)
	}
	run(src, "commit", "-qam", "mine")
	if u := a.checkUpdate(context.Background()); u.Ahead != 1 || u.Available() {
		t.Fatalf("ahead: %+v", u)
	}
	SrcDir, Version = "", "dev"
	if u := a.checkUpdate(context.Background()); u.Err == "" {
		t.Fatal("a copy without a version or a source folder accepted")
	}
}
