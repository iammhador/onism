package sshx

import (
	"context"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Pool shares one connection per server between terminal sessions, the
// file browser, forwards and checks. A connection nobody uses is closed
// after Idle.
type Pool struct {
	Idle time.Duration
	mu   sync.Mutex
	m    map[string]*pooled
}

type pooled struct {
	c     *ssh.Client
	refs  int
	timer *time.Timer
	dead  chan struct{}
}

func NewPool() *Pool { return &Pool{Idle: 60 * time.Second, m: map[string]*pooled{}} }

// Get returns a live connection for key, dialing with dial when there is
// none. Call release when done with it.
func (p *Pool) Get(ctx context.Context, key string, dial func(context.Context) (*ssh.Client, error)) (*ssh.Client, func(), error) {
	p.mu.Lock()
	if e := p.m[key]; e != nil {
		select {
		case <-e.dead:
			delete(p.m, key)
		default:
			e.refs++
			if e.timer != nil {
				e.timer.Stop()
				e.timer = nil
			}
			p.mu.Unlock()
			return e.c, p.releaser(key, e), nil
		}
	}
	p.mu.Unlock()
	c, err := dial(ctx)
	if err != nil {
		return nil, nil, err
	}
	e := &pooled{c: c, refs: 1, dead: make(chan struct{})}
	go func() { _ = c.Wait(); close(e.dead) }()
	p.mu.Lock()
	if old := p.m[key]; old != nil { // raced with another Get: keep ours separate
		p.mu.Unlock()
		return c, func() { c.Close() }, nil
	}
	p.m[key] = e
	p.mu.Unlock()
	return c, p.releaser(key, e), nil
}

// Has: is a connection kept under key right now?
func (p *Pool) Has(key string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.m[key]
	if e == nil {
		return false
	}
	select {
	case <-e.dead:
		return false
	default:
		return true
	}
}

func (p *Pool) releaser(key string, e *pooled) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			e.refs--
			if e.refs > 0 {
				return
			}
			e.timer = time.AfterFunc(p.Idle, func() {
				p.mu.Lock()
				defer p.mu.Unlock()
				if e.refs == 0 && p.m[key] == e {
					delete(p.m, key)
					e.c.Close()
				}
			})
		})
	}
}

// Drop closes key's connection now (its host key was forgotten, or Lock).
func (p *Pool) Drop(key string) {
	p.mu.Lock()
	e := p.m[key]
	delete(p.m, key)
	p.mu.Unlock()
	if e != nil {
		e.c.Close()
	}
}

// CloseAll closes every connection.
func (p *Pool) CloseAll() {
	p.mu.Lock()
	es := p.m
	p.m = map[string]*pooled{}
	p.mu.Unlock()
	for _, e := range es {
		e.c.Close()
	}
}

// Exec runs cmd on c with stdin and returns its output (stdout and stderr
// together), capped at max bytes, within timeout.
func Exec(ctx context.Context, c *ssh.Client, cmd string, stdin []byte, max int, timeout time.Duration) ([]byte, int, error) {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	limit := time.NewTimer(timeout)
	defer limit.Stop()
	buf := &capped{max: max}
	// Opening the session waits for the server too: on a link that died
	// without a word it would wait for as long as TCP does, so it is inside
	// the time limit as well. A session that opens after we gave up is closed.
	type opened struct {
		s   *ssh.Session
		err error
	}
	start := make(chan opened, 1)
	go func() {
		s, err := c.NewSession()
		if err == nil {
			s.Stdout, s.Stderr = buf, buf
			if stdin != nil {
				s.Stdin = bytesReader(stdin)
			}
			if err = s.Start(cmd); err != nil {
				s.Close()
			}
		}
		start <- opened{s, err}
	}()
	giveUp := func() {
		go func() {
			if o := <-start; o.err == nil {
				o.s.Close()
			}
		}()
	}
	var s *ssh.Session
	select {
	case o := <-start:
		if o.err != nil {
			return nil, -1, o.err
		}
		s = o.s
	case <-limit.C:
		giveUp()
		return nil, -1, ErrTimeout
	case <-ctx.Done():
		giveUp()
		return nil, -1, ctx.Err()
	}
	defer s.Close()
	done := make(chan error, 1)
	go func() { done <- s.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-limit.C:
		_ = s.Signal(ssh.SIGKILL)
		s.Close()
		return buf.Bytes(), -1, ErrTimeout
	case <-ctx.Done():
		_ = s.Signal(ssh.SIGKILL)
		s.Close()
		return buf.Bytes(), -1, ctx.Err()
	}
	code := 0
	if err != nil {
		var ee *ssh.ExitError
		if asExit(err, &ee) {
			code = ee.ExitStatus()
			err = nil
		} else {
			code = -1
		}
	}
	return buf.Bytes(), code, err
}
