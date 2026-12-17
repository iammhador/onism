// Package session caches unlocked keys between commands, with an expiry so
// the vault locks itself after a period of no use.
//
// Two backends:
//   - keyring (Linux desktops): "user" keys in the kernel user keyring (@u),
//     named "vault:<home-hash>:<name>", permissions possessor+user only.
//   - agent (Android/Termux, where keyctl is blocked by seccomp): a small
//     background process ("vault _agent") holding keys in memory behind a
//     0600 unix socket that only accepts connections from the same uid.
//     Linux uses it too where the kernel's keyring can't be used, such as in
//     some containers.
//
// Get extends the expiry (a sliding timeout). Peek and Unlocked never do, so
// status polling (bar widget, timers) cannot keep the vault unlocked forever.
// Persistent entries (sync credentials) have no expiry and live until logout
// or reboot.
package session

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"time"
)

var (
	ErrLocked      = errors.New("locked")
	ErrUnavailable = errors.New("key cache unavailable")
)

type backend interface {
	put(name string, data []byte, ttl time.Duration) error
	get(name string, touch time.Duration) ([]byte, error) // touch 0: don't extend
	has(name string) bool
	clear(name string)
}

// either keeps a key in the first backend that takes it.
type either struct{ first, second backend }

func (e *either) put(name string, data []byte, ttl time.Duration) error {
	if err := e.first.put(name, data, ttl); err != nil {
		return e.second.put(name, data, ttl)
	}
	e.second.clear(name) // no older copy stays there
	return nil
}

func (e *either) get(name string, touch time.Duration) ([]byte, error) {
	if b, err := e.first.get(name, touch); err == nil {
		return b, nil
	}
	return e.second.get(name, touch)
}

func (e *either) has(name string) bool { return e.first.has(name) || e.second.has(name) }

func (e *either) clear(name string) { e.first.clear(name); e.second.clear(name) }

type Cache struct {
	b   backend
	TTL time.Duration
}

// New returns a cache namespaced to one vault home directory. VAULT_CACHE
// ("keyring" or "agent") overrides the platform default.
func New(home string, ttl time.Duration) *Cache {
	abs, err := filepath.Abs(home)
	if err != nil {
		abs = home
	}
	h := sha256.Sum256([]byte(abs))
	ns := hex.EncodeToString(h[:6])
	kind := os.Getenv("VAULT_CACHE")
	if kind == "" {
		kind = defaultBackend
	}
	var b backend
	switch {
	case kind == "agent" || !keyringSupported:
		b = newAgent(ns)
	case os.Getenv("VAULT_CACHE") == "keyring":
		b = newKeyring(ns)
	default:
		b = &either{first: newKeyring(ns), second: newAgent(ns)}
	}
	return &Cache{b: b, TTL: ttl}
}

// Put stores a group key with the cache's timeout.
func (c *Cache) Put(group string, key []byte) error { return c.b.put(group, key, c.TTL) }

// Get returns the key for group and extends its timeout.
func (c *Cache) Get(group string) ([]byte, error) { return c.b.get(group, c.TTL) }

// Peek returns the key for group without extending its timeout.
func (c *Cache) Peek(group string) ([]byte, error) { return c.b.get(group, 0) }

// Unlocked reports whether group has a cached key, without extending it.
func (c *Cache) Unlocked(group string) bool { return c.b.has(group) }

// Clear removes the cached key for group.
func (c *Cache) Clear(group string) { c.b.clear(group) }

// PutPersistent stores data with no expiry. Names start with "@" so they can
// never collide with group names.
func (c *Cache) PutPersistent(name string, data []byte) error { return c.b.put("@"+name, data, 0) }

// GetPersistent reads data stored with PutPersistent.
func (c *Cache) GetPersistent(name string) ([]byte, error) { return c.b.get("@"+name, 0) }

// ClearPersistent removes data stored with PutPersistent.
func (c *Cache) ClearPersistent(name string) { c.b.clear("@" + name) }
