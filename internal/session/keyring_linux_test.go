//go:build linux && !android

package session

import (
	"fmt"
	"runtime"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// A service often runs in a session without a link to the user's keyring.
// Keys must work there too.
func TestKeyringInBareSession(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread() // never unlocked: the thread ends with its session
		if _, err := unix.KeyctlInt(unix.KEYCTL_JOIN_SESSION_KEYRING, 0, 0, 0, 0); err != nil {
			t.Log("no new session here:", err)
			return
		}
		c := &Cache{b: newKeyring(fmt.Sprint("bare-test-", time.Now().UnixNano())), TTL: 2 * time.Second}
		if err := c.Put("g", []byte("k")); err != nil {
			t.Log("no keyring here:", err)
			return
		}
		if b, err := c.Get("g"); err != nil || string(b) != "k" {
			t.Errorf("get: %q %v", b, err)
		}
		time.Sleep(3 * time.Second)
		if c.Unlocked("g") {
			t.Error("the key is still there after its time")
		}
	}()
	<-done
}

// deaf is a keyring that takes nothing, as in a container that blocks it.
type deaf struct{}

func (deaf) put(string, []byte, time.Duration) error   { return ErrUnavailable }
func (deaf) get(string, time.Duration) ([]byte, error) { return nil, ErrLocked }
func (deaf) has(string) bool                           { return false }
func (deaf) clear(string)                              {}

func TestAgentWhenNoKeyring(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	a := newAgent("deaf-test").(*agentClient)
	go RunAgent(a.path)
	time.Sleep(100 * time.Millisecond)
	testCache(t, &Cache{b: &either{first: deaf{}, second: a}, TTL: 5 * time.Second})
}
