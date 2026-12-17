package sshx

import (
	"bytes"
	"errors"
	"io"
	"sort"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// ErrTimeout: a command ran longer than allowed and was stopped.
var ErrTimeout = errors.New("took too long and was stopped")

func asExit(err error, ee **ssh.ExitError) bool { return errors.As(err, ee) }

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }

// capped keeps the first max bytes written and drops the rest.
type capped struct {
	mu        sync.Mutex
	b         bytes.Buffer
	max       int
	Truncated bool
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.max > 0 && c.b.Len()+len(p) > c.max {
		c.Truncated = true
		if room := c.max - c.b.Len(); room > 0 {
			c.b.Write(p[:room])
		}
		return len(p), nil
	}
	c.b.Write(p)
	return len(p), nil
}

func (c *capped) Bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.b.Bytes()...)
}

// ring keeps the last size bytes written.
type ring struct {
	mu   sync.Mutex
	buf  []byte
	size int
}

func newRing(size int) *ring { return &ring{size: size} }

func (r *ring) Write(p []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf = append(r.buf, p...)
	if over := len(r.buf) - r.size; over > 0 {
		r.buf = append([]byte(nil), r.buf[over:]...)
	}
}

func (r *ring) Bytes() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]byte(nil), r.buf...)
}

func sortProjects(p []UsageProject) {
	sort.Slice(p, func(i, j int) bool { return p[i].Output > p[j].Output })
}

func sortTimesAsc(t []time.Time) {
	sort.Slice(t, func(i, j int) bool { return t[i].Before(t[j]) })
}
