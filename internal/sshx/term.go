package sshx

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// A terminal session keeps running in this process when its tab closes, so
// reopening shows it again (with the last output). With tmux on the server
// it also survives this process, the phone sleeping or a network change:
// the next connection attaches to the same tmux session.

// Session is one open terminal.
type Session struct {
	ID      string    `json:"id"`
	ItemID  string    `json:"item"`
	Title   string    `json:"title"`
	Kind    string    `json:"kind"` // shell, tmux, claude, cmd
	Tmux    string    `json:"tmux,omitempty"`
	Created time.Time `json:"created"`

	sess    *ssh.Session
	stdin   io.WriteCloser
	release func()
	out     *ring

	mu         sync.Mutex
	subs       map[int]chan []byte
	nextSub    int
	lastActive time.Time
	detachedAt time.Time
	done       chan struct{}
	exitMsg    string
	closeOnce  sync.Once
}

// Info is a session as listed.
type Info struct {
	ID       string    `json:"id"`
	ItemID   string    `json:"item"`
	Title    string    `json:"title"`
	Kind     string    `json:"kind"`
	Tmux     string    `json:"tmux,omitempty"`
	Created  time.Time `json:"created"`
	Active   time.Time `json:"active"`
	Attached int       `json:"attached"`
	Ended    bool      `json:"ended"`
	Exit     string    `json:"exit,omitempty"`
}

// StartOpts describe a new session.
type StartOpts struct {
	ItemID, Title, Kind string
	Command             string // remote command; "" = login shell
	Tmux                string // tmux session name, if Command uses one
	Cols, Rows          int
}

// Registry holds the open sessions of this process.
type Registry struct {
	Max          int           // most sessions at once (default 12)
	IdleDetached time.Duration // a session nobody watches is closed after this (default 30 min)
	Scrollback   int           // bytes kept for reattaching (default 256 KB)

	mu sync.Mutex
	m  map[string]*Session
}

func NewRegistry() *Registry {
	r := &Registry{Max: 12, IdleDetached: 30 * time.Minute, Scrollback: 256 << 10, m: map[string]*Session{}}
	go r.reap()
	return r
}

var ErrTooMany = errors.New("too many open terminals: close one first")

func clampSize(cols, rows int) (int, int) {
	if cols < 1 || cols > 500 {
		cols = 80
	}
	if rows < 1 || rows > 500 {
		rows = 24
	}
	return cols, rows
}

// Start opens a terminal on c. release is called when the session ends.
func (r *Registry) Start(c *ssh.Client, release func(), o StartOpts) (*Session, error) {
	r.mu.Lock()
	n := 0
	for _, s := range r.m {
		if !s.ended() {
			n++
		}
	}
	r.mu.Unlock()
	if n >= r.Max {
		release()
		return nil, ErrTooMany
	}
	ss, err := c.NewSession()
	if err != nil {
		release()
		return nil, err
	}
	cols, rows := clampSize(o.Cols, o.Rows)
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 38400, ssh.TTY_OP_OSPEED: 38400}
	if err := ss.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		ss.Close()
		release()
		return nil, err
	}
	_ = ss.Setenv("COLORTERM", "truecolor") // most servers refuse; the command exports it too
	stdin, err := ss.StdinPipe()
	if err != nil {
		ss.Close()
		release()
		return nil, err
	}
	stdout, err := ss.StdoutPipe()
	if err != nil {
		ss.Close()
		release()
		return nil, err
	}
	ss.Stderr = nil // a pty merges stderr into stdout
	if o.Command == "" {
		err = ss.Shell()
	} else {
		err = ss.Start(o.Command)
	}
	if err != nil {
		ss.Close()
		release()
		return nil, err
	}
	now := time.Now()
	s := &Session{
		ID: newID(), ItemID: o.ItemID, Title: o.Title, Kind: o.Kind, Tmux: o.Tmux, Created: now,
		sess: ss, stdin: stdin, release: release, out: newRing(r.Scrollback),
		subs: map[int]chan []byte{}, lastActive: now, detachedAt: now, done: make(chan struct{}),
	}
	go s.pump(stdout)
	r.mu.Lock()
	r.m[s.ID] = s
	r.mu.Unlock()
	return s, nil
}

func newID() string {
	b := make([]byte, 9)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// pump copies output to the scrollback and every attached viewer.
func (s *Session) pump(out io.Reader) {
	buf := make([]byte, 32<<10)
	for {
		n, err := out.Read(buf)
		if n > 0 {
			p := append([]byte(nil), buf[:n]...)
			s.mu.Lock()
			s.out.Write(p)
			s.lastActive = time.Now()
			for id, ch := range s.subs {
				select {
				case ch <- p:
				default: // a viewer that can't keep up is dropped; it reattaches with the scrollback
					close(ch)
					delete(s.subs, id)
				}
			}
			s.mu.Unlock()
		}
		if err != nil {
			break
		}
	}
	werr := s.sess.Wait()
	msg := "session ended"
	var ee *ssh.ExitError
	switch {
	case werr == nil:
	case errors.As(werr, &ee):
		msg = "session ended (exit " + itoa(ee.ExitStatus()) + ")"
	default:
		msg = "connection lost"
	}
	s.finish(msg)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func (s *Session) finish(msg string) {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.exitMsg = msg
		for id, ch := range s.subs {
			close(ch)
			delete(s.subs, id)
		}
		s.mu.Unlock()
		close(s.done)
		s.sess.Close()
		s.release()
	})
}

func (s *Session) ended() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

// Done is closed when the session ends; Exit says why.
func (s *Session) Done() <-chan struct{} { return s.done }

func (s *Session) Exit() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exitMsg
}

// Attach returns the scrollback so far and a channel of new output (closed
// when the session ends or this viewer falls behind). Call detach when done.
func (s *Session) Attach() ([]byte, <-chan []byte, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan []byte, 512)
	id := s.nextSub
	s.nextSub++
	snap := s.out.Bytes()
	if s.ended() {
		close(ch)
		return snap, ch, func() {}
	}
	s.subs[id] = ch
	var once sync.Once
	return snap, ch, func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if c, ok := s.subs[id]; ok {
				close(c)
				delete(s.subs, id)
			}
			if len(s.subs) == 0 {
				s.detachedAt = time.Now()
			}
		})
	}
}

// Write sends keystrokes.
func (s *Session) Write(p []byte) error {
	if s.ended() {
		return errors.New("session ended")
	}
	s.mu.Lock()
	s.lastActive = time.Now()
	s.mu.Unlock()
	_, err := s.stdin.Write(p)
	return err
}

// Resize changes the terminal size.
func (s *Session) Resize(cols, rows int) error {
	if s.ended() {
		return nil
	}
	cols, rows = clampSize(cols, rows)
	return s.sess.WindowChange(rows, cols)
}

// Close ends the session (the tmux session on the server keeps running).
func (s *Session) Close() { s.finish("closed") }

func (s *Session) info() Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Info{ID: s.ID, ItemID: s.ItemID, Title: s.Title, Kind: s.Kind, Tmux: s.Tmux, Created: s.Created,
		Active: s.lastActive, Attached: len(s.subs), Ended: s.ended(), Exit: s.exitMsg}
}

// Get returns a session by id.
func (r *Registry) Get(id string) *Session {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.m[id]
}

// List: open sessions, newest first.
func (r *Registry) List() []Info {
	r.mu.Lock()
	ss := make([]*Session, 0, len(r.m))
	for _, s := range r.m {
		ss = append(ss, s)
	}
	r.mu.Unlock()
	out := make([]Info, 0, len(ss))
	for _, s := range ss {
		out = append(out, s.info())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out
}

// Remove closes and forgets a session.
func (r *Registry) Remove(id string) {
	r.mu.Lock()
	s := r.m[id]
	delete(r.m, id)
	r.mu.Unlock()
	if s != nil {
		s.Close()
	}
}

// CloseAll closes every session (Lock).
func (r *Registry) CloseAll() {
	r.mu.Lock()
	ss := r.m
	r.m = map[string]*Session{}
	r.mu.Unlock()
	for _, s := range ss {
		s.Close()
	}
}

// Count: sessions still running.
func (r *Registry) Count() int {
	n := 0
	for _, i := range r.List() {
		if !i.Ended {
			n++
		}
	}
	return n
}

// reap closes sessions nobody has watched for IdleDetached, and forgets
// ended ones after a few minutes.
func (r *Registry) reap() {
	for {
		time.Sleep(20 * time.Second)
		r.reapOnce(time.Now())
	}
}

func (r *Registry) reapOnce(now time.Time) {
	r.mu.Lock()
	var drop []*Session
	for id, s := range r.m {
		s.mu.Lock()
		idle := len(s.subs) == 0 && now.Sub(s.detachedAt) > r.IdleDetached
		gone := s.ended() && len(s.subs) == 0 && now.Sub(s.detachedAt) > 5*time.Minute
		s.mu.Unlock()
		if idle || gone {
			delete(r.m, id)
			drop = append(drop, s)
		}
	}
	r.mu.Unlock()
	for _, s := range drop {
		s.finish("closed after being idle")
	}
}

// ---------- remote commands ----------

var tmuxBad = regexp.MustCompile(`[^a-z0-9-]+`)

// TmuxName makes a safe tmux session name: "onism-web-server".
func TmuxName(prefix, name string) string {
	n := strings.Trim(tmuxBad.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(n) > 32 {
		n = strings.Trim(n[:32], "-")
	}
	if n == "" {
		n = "main"
	}
	return prefix + "-" + n
}

// colorEnv: true colour, and a UTF-8 locale. A command run straight from
// SSH doesn't get the login profile's LANG, and tmux started without a
// UTF-8 locale draws every non-ASCII character as "_" (Bangla text, emoji,
// Claude Code's symbols and boxes). When none is set, the system's own
// (/etc/locale.conf, /etc/default/locale) is used, else C.UTF-8.
const colorEnv = "COLORTERM=truecolor; export COLORTERM; " + utf8Env

// UTF8Env is exported for the other commands that start tmux sessions.
const UTF8Env = utf8Env

const utf8Env = `case "${LC_ALL:-${LC_CTYPE:-$LANG}}" in *[Uu][Tt][Ff]-8*|*[Uu][Tt][Ff]8*) ;; *) ` +
	`for f in /etc/locale.conf /etc/default/locale; do [ -r "$f" ] && . "$f" 2>/dev/null; done; ` +
	`case "${LC_ALL:-${LC_CTYPE:-$LANG}}" in *[Uu][Tt][Ff]-8*|*[Uu][Tt][Ff]8*) ;; *) LANG=C.UTF-8 ;; esac; export LANG ;; esac; `

// TmuxCommand attaches to tmux session name, creating it if needed (with
// mouse scrolling on and tmux's own status line off: the tab shows the name). Without tmux on the server it opens a login shell.
func TmuxCommand(name, dir string) string {
	q := ShellQuote(name)
	cd := ""
	if dir != "" {
		cd = " -c " + ShellQuote(dir)
	}
	return colorEnv + "if command -v tmux >/dev/null 2>&1; then " +
		"tmux has-session -t =" + q + " 2>/dev/null || tmux new-session -d -s " + q + cd + "; " +
		// Every time, so sessions made by an older build get them too. The
		// target needs the trailing colon: tmux 3.x rejects a bare "=name" here.
		"tmux set-option -q -t =" + q + ": mouse on; tmux set-option -q -t =" + q + ": status off; " +
		"exec tmux -u attach-session -t =" + q + "; " + // -u: UTF-8 even in a session started without it
		"else " + cdShell(dir) + "fi"
}

// ClaudeCommand opens (or reattaches to) a tmux session in dir running
// Claude Code. The session's shell is a login shell, so `claude` is on PATH.
func ClaudeCommand(name, dir string) string {
	q := ShellQuote(name)
	cd := ""
	if dir != "" {
		cd = " -c " + ShellQuote(dir)
	}
	return colorEnv + "if command -v tmux >/dev/null 2>&1; then " +
		"tmux has-session -t =" + q + " 2>/dev/null || { tmux new-session -d -s " + q + cd + " && tmux set-option -q -t =" + q + ": mouse on && tmux set-option -q -t =" + q + ": status off && tmux send-keys -t =" + q + ": claude Enter; }; " +
		"exec tmux -u attach-session -t =" + q + "; " + // -u: UTF-8 even in a session started without it
		"else echo 'tmux is not installed on this computer: Claude runs without it (it stops if the connection drops).'; " + cdShell(dir) + "fi"
}

func cdShell(dir string) string {
	cd := ""
	if dir != "" {
		cd = "cd " + ShellQuote(dir) + " 2>/dev/null; "
	}
	return cd + "exec \"${SHELL:-/bin/sh}\" -l; "
}
