package sshx

import (
	"context"
	"crypto/ed25519"
	"encoding/pem"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"vault/internal/sshx/sshtest"
)

func target(s *sshtest.Server) Target { return Target{Host: s.Host, Port: s.Port, User: s.User} }

func newKey(t *testing.T) ([]byte, ssh.PublicKey) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	blk, err := ssh.MarshalPrivateKey(priv, "test")
	if err != nil {
		t.Fatal(err)
	}
	pk, _ := ssh.NewPublicKey(pub)
	return pem.EncodeToMemory(blk), pk
}

func TestUnknownThenTrustThenConnect(t *testing.T) {
	s := sshtest.New(t)
	hk := NewHostKeys(filepath.Join(t.TempDir(), "known_hosts"))
	ctx := context.Background()
	_, err := Dial(ctx, target(s), Auth{Password: "secret"}, Options{HostKeys: hk})
	var uh *UnknownHostError
	if !errors.As(err, &uh) {
		t.Fatalf("want unknown host, got %v", err)
	}
	if uh.Fingerprint != ssh.FingerprintSHA256(s.HostKey) || !strings.HasPrefix(uh.Key, "ssh-ed25519 ") {
		t.Fatalf("bad unknown-host info: %+v", uh)
	}
	if err := hk.Trust(target(s), uh.Key); err != nil {
		t.Fatal(err)
	}
	c, err := Dial(ctx, target(s), Auth{Password: "secret"}, Options{HostKeys: hk})
	if err != nil {
		t.Fatal(err)
	}
	out, code, err := Exec(ctx, c, "hello", nil, 0, 5*time.Second)
	c.Close()
	if err != nil || code != 127 || len(out) != 0 { // no Exec handler: 127
		t.Fatalf("exec: %q %d %v", out, code, err)
	}
	if l := hk.List(); len(l) != 1 || l[0].Fingerprint != uh.Fingerprint {
		t.Fatalf("list: %+v", l)
	}
	// Trusting again doesn't duplicate; forgetting makes it unknown again.
	_ = hk.Trust(target(s), uh.Key)
	if l := hk.List(); len(l) != 1 {
		t.Fatalf("duplicate: %+v", l)
	}
	_ = hk.Forget(target(s))
	if _, err := Dial(ctx, target(s), Auth{Password: "secret"}, Options{HostKeys: hk}); !errors.As(err, &uh) {
		t.Fatalf("after forget want unknown, got %v", err)
	}
}

func TestChangedHostKeyIsHardStop(t *testing.T) {
	s := sshtest.New(t)
	other := sshtest.New(t) // a different server key
	hk := NewHostKeys(filepath.Join(t.TempDir(), "known_hosts"))
	if err := hk.Trust(target(s), KeyLine(other.HostKey)); err != nil {
		t.Fatal(err)
	}
	_, err := Dial(context.Background(), target(s), Auth{Password: "secret"}, Options{HostKeys: hk})
	var ch *ChangedHostError
	if !errors.As(err, &ch) || !strings.Contains(err.Error(), "WARNING") {
		t.Fatalf("want changed host, got %v", err)
	}
	// A wrong pinned (synced) key is a hard stop too, even with nothing on this device.
	hk2 := NewHostKeys(filepath.Join(t.TempDir(), "known_hosts"))
	_, err = Dial(context.Background(), target(s), Auth{Password: "secret"}, Options{HostKeys: hk2, Pinned: KeyLine(other.HostKey)})
	if !errors.As(err, &ch) {
		t.Fatalf("pinned mismatch: want changed host, got %v", err)
	}
	// The right pinned key connects without a local entry.
	c, err := Dial(context.Background(), target(s), Auth{Password: "secret"}, Options{HostKeys: hk2, Pinned: KeyLine(s.HostKey)})
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

func TestReadOnlyKnownHostsTrusted(t *testing.T) {
	s := sshtest.New(t)
	dir := t.TempDir()
	ro := NewHostKeys(filepath.Join(dir, "laptop_known_hosts"))
	_ = ro.Trust(target(s), KeyLine(s.HostKey))
	hk := NewHostKeys(filepath.Join(dir, "known_hosts"), filepath.Join(dir, "laptop_known_hosts"))
	c, err := Dial(context.Background(), target(s), Auth{Password: "secret"}, Options{HostKeys: hk})
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if algs := hk.algorithms(target(s), ""); len(algs) != 1 || algs[0] != ssh.KeyAlgoED25519 {
		t.Fatalf("algorithms pinned to known type: %v", algs)
	}
	if hk.algorithms(Target{Host: "elsewhere", Port: 22}, "") != nil {
		t.Fatal("unknown host should allow any algorithm")
	}
}

func trusted(t *testing.T, s *sshtest.Server) *HostKeys {
	hk := NewHostKeys(filepath.Join(t.TempDir(), "known_hosts"))
	if err := hk.Trust(target(s), KeyLine(s.HostKey)); err != nil {
		t.Fatal(err)
	}
	return hk
}

func TestAuth(t *testing.T) {
	s := sshtest.New(t)
	hk := trusted(t, s)
	ctx := context.Background()
	if _, err := Dial(ctx, target(s), Auth{Password: "nope"}, Options{HostKeys: hk}); !errors.As(err, new(*AuthError)) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := Dial(ctx, target(s), Auth{}, Options{HostKeys: hk}); err == nil || !strings.Contains(err.Error(), "no password or SSH key") {
		t.Fatalf("no auth: %v", err)
	}
	if _, err := Dial(ctx, target(s), Auth{Keys: [][]byte{[]byte("junk")}}, Options{HostKeys: hk}); err == nil || !strings.Contains(err.Error(), "can't be read") {
		t.Fatalf("bad key: %v", err)
	}
	key, pub := newKey(t)
	s.AuthorizedKey = pub
	s.Password = ""
	c, err := Dial(ctx, target(s), Auth{Keys: [][]byte{key}, Password: "x"}, Options{HostKeys: hk})
	if err != nil {
		t.Fatalf("key login: %v", err)
	}
	c.Close()
}

func TestExecOutputCapAndTimeout(t *testing.T) {
	s := sshtest.New(t)
	s.Exec = func(cmd string, in []byte) (string, int) {
		switch cmd {
		case "big":
			return strings.Repeat("x", 5000), 0
		case "cat":
			return "got:" + string(in), 3
		case "slow":
			time.Sleep(2 * time.Second)
		}
		return "", 0
	}
	c, err := Dial(context.Background(), target(s), Auth{Password: "secret"}, Options{HostKeys: trusted(t, s)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	out, _, _ := Exec(context.Background(), c, "big", nil, 1000, 5*time.Second)
	if len(out) != 1000 {
		t.Fatalf("cap: %d", len(out))
	}
	out, code, err := Exec(context.Background(), c, "cat", []byte("hi"), 0, 5*time.Second)
	if string(out) != "got:hi" || code != 3 || err != nil {
		t.Fatalf("stdin/exit: %q %d %v", out, code, err)
	}
	if _, _, err := Exec(context.Background(), c, "slow", nil, 0, 200*time.Millisecond); !errors.Is(err, ErrTimeout) {
		t.Fatalf("timeout: %v", err)
	}
}

func TestKeepaliveClosesDeadLink(t *testing.T) {
	s := sshtest.New(t)
	c, err := Dial(context.Background(), target(s), Auth{Password: "secret"}, Options{HostKeys: trusted(t, s), Keepalive: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	s.DropKeepalives.Store(true)
	done := make(chan struct{})
	go func() { _ = c.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("dead link not noticed")
	}
}

func TestPoolShares(t *testing.T) {
	s := sshtest.New(t)
	hk := trusted(t, s)
	p := NewPool()
	p.Idle = 50 * time.Millisecond
	dial := func(ctx context.Context) (*ssh.Client, error) {
		return Dial(ctx, target(s), Auth{Password: "secret"}, Options{HostKeys: hk})
	}
	c1, r1, err := p.Get(context.Background(), "a", dial)
	if err != nil {
		t.Fatal(err)
	}
	c2, r2, _ := p.Get(context.Background(), "a", dial)
	if c1 != c2 || s.Logins.Load() != 1 {
		t.Fatalf("not shared: logins %d", s.Logins.Load())
	}
	r1()
	r1() // twice is harmless
	r2()
	time.Sleep(200 * time.Millisecond)
	c3, r3, _ := p.Get(context.Background(), "a", dial)
	defer r3()
	if c3 == c1 || s.Logins.Load() != 2 {
		t.Fatalf("idle connection should have closed; logins %d", s.Logins.Load())
	}
	// A dropped connection is replaced.
	s.Kick()
	time.Sleep(100 * time.Millisecond)
	c4, r4, err := p.Get(context.Background(), "a", dial)
	if err != nil {
		t.Fatal(err)
	}
	defer r4()
	if c4 == c3 {
		t.Fatal("dead connection reused")
	}
}

func TestFriendlyErrors(t *testing.T) {
	hk := NewHostKeys(filepath.Join(t.TempDir(), "kh"))
	_, err := Dial(context.Background(), Target{Host: "127.0.0.1", Port: 1, User: "x"}, Auth{Password: "p"}, Options{HostKeys: hk, Timeout: 2 * time.Second})
	if err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("refused: %v", err)
	}
}
