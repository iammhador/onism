//go:build linux && !android

package session

import (
	"runtime"
	"time"

	"golang.org/x/sys/unix"
)

const (
	defaultBackend   = "keyring"
	keyringSupported = true
	// possessor and user: view/read/write/search/link/setattr; group/other: none.
	keyPerm = 0x3f3f0000
)

type keyring struct{ ns string }

func newKeyring(ns string) backend { return &keyring{ns: "vault:" + ns} }

func (k *keyring) desc(name string) string { return k.ns + ":" + name }

// hold makes this thread a possessor of the user keyring, until done is
// called. A desktop login links that keyring into each session; a service, a
// cron job or a container often has a session without it. There a key could
// be added, but not read, and not given an end time.
func hold() (done func()) {
	runtime.LockOSThread() // the kernel keeps this per thread
	_, _ = unix.KeyctlInt(unix.KEYCTL_LINK, unix.KEY_SPEC_USER_KEYRING, unix.KEY_SPEC_THREAD_KEYRING, 0, 0)
	return runtime.UnlockOSThread
}

func (k *keyring) put(name string, data []byte, ttl time.Duration) error {
	defer hold()()
	id, err := unix.AddKey("user", k.desc(name), data, unix.KEY_SPEC_USER_KEYRING)
	if err != nil {
		return ErrUnavailable
	}
	// A key that can't be read again, or would never end, is no use.
	err = unix.KeyctlSetperm(id, keyPerm)
	if err == nil {
		_, err = unix.KeyctlInt(unix.KEYCTL_SET_TIMEOUT, id, int(ttl/time.Second), 0, 0) // 0 = never expires
	}
	if err == nil {
		_, err = unix.KeyctlBuffer(unix.KEYCTL_READ, id, make([]byte, 8192), 0)
	}
	if err != nil {
		_, _ = unix.KeyctlInt(unix.KEYCTL_INVALIDATE, id, 0, 0, 0)
		_, _ = unix.KeyctlInt(unix.KEYCTL_UNLINK, id, unix.KEY_SPEC_USER_KEYRING, 0, 0)
		return ErrUnavailable
	}
	return nil
}

func (k *keyring) find(name string) (int, error) {
	id, err := unix.KeyctlSearch(unix.KEY_SPEC_USER_KEYRING, "user", k.desc(name), 0)
	if err != nil {
		return 0, ErrLocked
	}
	return id, nil
}

func (k *keyring) get(name string, touch time.Duration) ([]byte, error) {
	defer hold()()
	id, err := k.find(name)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, 8192)
	n, err := unix.KeyctlBuffer(unix.KEYCTL_READ, id, buf, 0)
	if err != nil || n > len(buf) {
		return nil, ErrLocked
	}
	if touch > 0 {
		_, _ = unix.KeyctlInt(unix.KEYCTL_SET_TIMEOUT, id, int(touch/time.Second), 0, 0)
	}
	return buf[:n], nil
}

func (k *keyring) has(name string) bool {
	defer hold()()
	_, err := k.find(name)
	return err == nil
}

func (k *keyring) clear(name string) {
	defer hold()()
	if id, err := k.find(name); err == nil {
		_, _ = unix.KeyctlInt(unix.KEYCTL_INVALIDATE, id, 0, 0, 0)
	}
}
