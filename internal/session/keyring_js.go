package session

import (
	"sync"
	"time"
)

// The browser demo is one process, so its keys stay in its own memory.
const (
	defaultBackend   = "memory"
	keyringSupported = true
)

type memKey struct {
	data []byte
	ttl  time.Duration // 0: no expiry
	end  time.Time
}

type memory struct {
	mu sync.Mutex
	m  map[string]*memKey
}

// One for each vault folder: the demo has two, its own and another device's.
var (
	memMu sync.Mutex
	mem   = map[string]*memory{}
)

func newKeyring(ns string) backend {
	memMu.Lock()
	defer memMu.Unlock()
	if mem[ns] == nil {
		mem[ns] = &memory{m: map[string]*memKey{}}
	}
	return mem[ns]
}

func (b *memory) put(name string, data []byte, ttl time.Duration) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.m[name] = &memKey{append([]byte(nil), data...), ttl, time.Now().Add(ttl)}
	return nil
}

func (b *memory) get(name string, touch time.Duration) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	k := b.m[name]
	if k == nil || k.ttl > 0 && time.Now().After(k.end) {
		delete(b.m, name)
		return nil, ErrLocked
	}
	if touch > 0 && k.ttl > 0 {
		k.end = time.Now().Add(touch)
	}
	return append([]byte(nil), k.data...), nil
}

func (b *memory) has(name string) bool { _, err := b.get(name, 0); return err == nil }

func (b *memory) clear(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.m, name)
}
