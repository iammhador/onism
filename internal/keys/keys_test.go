package keys

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"vault/internal/testutil"
)

func TestGroupsAndWorkspaces(t *testing.T) {
	testutil.FastKDF()
	home := t.TempDir()
	gmk, err := CreateGroup(home, "daily", []byte("correct horse battery staple"))
	if err != nil {
		t.Fatal(err)
	}
	w, err := CreateWorkspace(home, "daily", gmk, "agency")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UnlockGroup(home, "daily", []byte("wrong")); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	g2, err := UnlockGroup(home, "daily", []byte("correct horse battery staple"))
	if err != nil || !bytes.Equal(g2, gmk) {
		t.Fatal("unlock failed")
	}
	wss, err := LoadWorkspaces(home, "daily", g2)
	if err != nil || len(wss) != 1 || wss[0].Name != "agency" || !bytes.Equal(wss[0].Key, w.Key) {
		t.Fatalf("load: %v %+v", err, wss)
	}
	if err := ChangePassphrase(home, "daily", gmk, []byte("new passphrase here")); err != nil {
		t.Fatal(err)
	}
	if _, err := UnlockGroup(home, "daily", []byte("correct horse battery staple")); err == nil {
		t.Fatal("old passphrase still works")
	}
	g3, err := UnlockGroup(home, "daily", []byte("new passphrase here"))
	if err != nil || !bytes.Equal(g3, gmk) {
		t.Fatal("new passphrase failed")
	}
	// A second group has an independent key.
	hk, _ := CreateGroup(home, "high", []byte("another long passphrase"))
	if _, err := LoadWorkspaces(home, "daily", hk); err == nil {
		t.Fatal("high key opened daily workspaces")
	}
}

// A passphrase change from another device waits as pending and is taken at
// the next unlock with the new passphrase; a forged pending file is not.
func TestPendingPassphrase(t *testing.T) {
	testutil.FastKDF()
	a, b := t.TempDir(), t.TempDir()
	gmk, err := CreateGroup(a, "daily", []byte("old passphrase words"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateWorkspace(a, "daily", gmk, "personal"); err != nil {
		t.Fatal(err)
	}
	copyDir(t, a, b)
	if err := ChangePassphrase(a, "daily", gmk, []byte("new passphrase words")); err != nil {
		t.Fatal(err)
	}
	changed, _ := os.ReadFile(filepath.Join(a, "keys/daily/group.json"))
	if VerifyGroupFile(changed, "daily", gmk) != Valid {
		t.Fatal("own file does not verify")
	}
	if err := SavePending(b, "daily", changed); err != nil {
		t.Fatal(err)
	}
	// The old passphrase still opens b's current file; the pending one is
	// genuine and newer, so it is taken.
	if _, err := UnlockGroup(b, "daily", []byte("old passphrase words")); err != nil {
		t.Fatal(err)
	}
	if HasPending(b, "daily") {
		t.Fatal("pending not settled")
	}
	if g, err := UnlockGroup(b, "daily", []byte("new passphrase words")); err != nil || !bytes.Equal(g, gmk) {
		t.Fatalf("new passphrase: %v", err)
	}

	// A device that still has the old file: unlocking with the new
	// passphrase goes through pending.
	c := t.TempDir()
	copyDir(t, b, c)
	if err := writeGroup(c, "daily", gmk, []byte("old passphrase words"), 1); err != nil {
		t.Fatal(err)
	}
	_ = SavePending(c, "daily", changed)
	if g, err := UnlockGroup(c, "daily", []byte("new passphrase words")); err != nil || !bytes.Equal(g, gmk) {
		t.Fatalf("unlock via pending: %v", err)
	}
	if HasPending(c, "daily") {
		t.Fatal("pending not promoted")
	}

	// Forged: a key file for a different GMK, with a valid tag of its own.
	d := t.TempDir()
	copyDir(t, b, d)
	f := t.TempDir()
	if _, err := CreateGroup(f, "daily", []byte("attacker passphrase")); err != nil {
		t.Fatal(err)
	}
	forged := mustRead(t, filepath.Join(f, "keys/daily/group.json"))
	if VerifyGroupFile(forged, "daily", gmk) != Invalid {
		t.Fatal("forged file verifies")
	}
	_ = SavePending(d, "daily", forged)
	if _, err := UnlockGroup(d, "daily", []byte("attacker passphrase")); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("forged pending accepted: %v", err)
	}
	if !HasPending(d, "daily") {
		t.Fatal("pending vanished")
	}
	// The real passphrase works and drops the forged file.
	if _, err := UnlockGroup(d, "daily", []byte("new passphrase words")); err != nil || HasPending(d, "daily") {
		t.Fatalf("real unlock: %v", err)
	}
}

func TestRetirement(t *testing.T) {
	testutil.FastKDF()
	home := t.TempDir()
	gmk, _ := CreateGroup(home, "daily", []byte("a passphrase here"))
	old, _ := CreateWorkspace(home, "daily", gmk, "acme")
	neu, _ := CreateWorkspace(home, "daily", gmk, "acme")
	r := &Retirement{New: neu.IDHex(), Frontier: map[string]uint64{"aa": 3}, Map: map[string]string{"x": "y"}}
	if err := WriteRetirement(home, "daily", gmk, old.IDHex(), r); err != nil {
		t.Fatal(err)
	}
	wss, _ := LoadWorkspaces(home, "daily", gmk)
	if len(wss) != 1 || wss[0].IDHex() != neu.IDHex() {
		t.Fatalf("retired workspace still listed: %+v", wss)
	}
	pend, _ := PendingRetirements(home, "daily", gmk)
	if len(pend) != 1 || pend[0].Old.IDHex() != old.IDHex() || pend[0].R.Map["x"] != "y" {
		t.Fatalf("pending: %+v", pend)
	}
	// A retirement sealed with another key is ignored.
	other := make([]byte, 32)
	if LoadRetirements(home, "daily", other)[old.IDHex()] != nil {
		t.Fatal("retirement opened with the wrong key")
	}
	if err := DropKey(home, "daily", old.IDHex()); err != nil {
		t.Fatal(err)
	}
	if pend, _ := PendingRetirements(home, "daily", gmk); len(pend) != 0 {
		t.Fatal("still pending after drop")
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func copyDir(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o700)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
}
