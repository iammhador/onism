package session

import (
	"bytes"
	"testing"
	"time"
)

func testCache(t *testing.T, c *Cache) {
	if c.Unlocked("g") {
		t.Fatal("unexpectedly unlocked")
	}
	key := bytes.Repeat([]byte{7}, 32)
	if err := c.Put("g", key); err != nil {
		t.Skip("backend unavailable:", err)
	}
	got, err := c.Get("g")
	if err != nil || !bytes.Equal(got, key) {
		t.Fatalf("get: %v %x", err, got)
	}
	if p, err := c.Peek("g"); err != nil || !bytes.Equal(p, key) {
		t.Fatal("peek failed")
	}
	if err := c.PutPersistent("remote", []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if b, err := c.GetPersistent("remote"); err != nil || string(b) != `{"a":1}` {
		t.Fatal("persistent get failed")
	}
	c.Clear("g")
	if _, err := c.Get("g"); err == nil {
		t.Fatal("still unlocked after Clear")
	}
	c.ClearPersistent("remote")
}

func TestKeyring(t *testing.T) {
	if !keyringSupported {
		t.Skip()
	}
	t.Setenv("VAULT_CACHE", "keyring")
	testCache(t, New(t.TempDir(), 5*time.Second))
}

func TestAgent(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("VAULT_CACHE", "agent")
	c := New(t.TempDir(), 5*time.Second)
	go RunAgent(c.b.(*agentClient).path) // in-process server for the test
	time.Sleep(100 * time.Millisecond)
	testCache(t, c)
}

func TestExpiryAndPeekDoesNotExtend(t *testing.T) {
	for _, kind := range []string{"keyring", "agent"} {
		t.Run(kind, func(t *testing.T) {
			if kind == "keyring" && !keyringSupported {
				t.Skip()
			}
			t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
			t.Setenv("VAULT_CACHE", kind)
			c := New(t.TempDir(), 2*time.Second)
			if kind == "agent" {
				go RunAgent(c.b.(*agentClient).path)
				time.Sleep(100 * time.Millisecond)
			}
			if err := c.Put("g", []byte("k")); err != nil {
				t.Skip("unavailable")
			}
			time.Sleep(1200 * time.Millisecond)
			_, _ = c.Peek("g") // must not extend
			_ = c.Unlocked("g")
			time.Sleep(1800 * time.Millisecond)
			if c.Unlocked("g") {
				t.Fatal("peek extended the timeout")
			}
		})
	}
}
