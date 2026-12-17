package sshx

import (
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
)

// Port forwards, both ways.
//
// Local (ssh -L 5432:localhost:5432): a port on this device (127.0.0.1
// only, so only this device can use it) that leads to a port the server
// can reach.
//
// Remote (ssh -R 8080:localhost:3000): a port on the server (its 127.0.0.1
// only, so only programs on the server can use it) that leads to a port
// this device can reach.

// Rule is one forward.
//
//	"8080:localhost:80"     local 8080 → the server's localhost:80
//	"R:8080:localhost:3000" the server's 8080 → this device's localhost:3000
type Rule struct {
	Reverse    bool   `json:"reverse,omitempty"`
	Local      int    `json:"local"`                // a port on this device
	LocalHost  string `json:"local_host,omitempty"` // reverse: where this device sends it
	RemoteHost string `json:"remote_host"`
	RemotePort int    `json:"remote_port"`
}

func (r Rule) String() string {
	if r.Reverse {
		return fmt.Sprintf("R:%d:%s:%d", r.RemotePort, r.LocalHost, r.Local)
	}
	return fmt.Sprintf("%d:%s:%d", r.Local, r.RemoteHost, r.RemotePort)
}

// Reserved are local ports ONISM itself uses (serve adds its own port when
// it starts, before any forward exists).
var Reserved = map[int]bool{8787: true, 8797: true}

// ownAddr: is host this device itself, by name or by address? ("localhost",
// 127.x, ::1, 0.0.0.0 and :: all end up on this device.)
func ownAddr(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

// guardDial refuses a connection that would end up on one of ONISM's own
// ports on this device, whatever name or spelling of the address led there
// (it sees the address the name resolved to).
func guardDial(network, address string, _ syscall.RawConn) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if p, _ := strconv.Atoi(port); Reserved[p] && ownAddr(host) {
		return errReserved
	}
	return nil
}

var errReserved = errors.New("that port is ONISM itself: it can't be given to a server")

var fwdHostRe = func(h string) bool {
	if h == "" || len(h) > 253 || strings.HasPrefix(h, "-") {
		return false
	}
	for _, c := range h {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == ':' || c == '_') {
			return false
		}
	}
	return true
}

// parseReverse reads the part after "R:": "SERVERPORT:HOST:PORT" or
// "SERVERPORT:PORT" (host localhost).
func parseReverse(s string) (Rule, error) {
	i := strings.Index(s, ":")
	if i < 0 {
		return Rule{}, errors.New("write a remote forward as R:SERVERPORT:HOST:PORT, e.g. R:8080:localhost:3000")
	}
	sp, rest := s[:i], s[i+1:]
	host, lp := "localhost", rest
	if j := strings.LastIndex(rest, ":"); j >= 0 {
		host, lp = strings.Trim(rest[:j], "[]"), rest[j+1:]
	}
	srv, err1 := strconv.Atoi(sp)
	loc, err2 := strconv.Atoi(lp)
	local := ownAddr(host)
	switch {
	case err1 != nil || err2 != nil:
		return Rule{}, errors.New("ports must be numbers, e.g. R:8080:localhost:3000")
	case srv < 1024 || srv > 65535:
		return Rule{}, errors.New("the server port must be between 1024 and 65535")
	case loc < 1 || loc > 65535:
		return Rule{}, errors.New("the port on this device must be between 1 and 65535")
	case !fwdHostRe(host):
		return Rule{}, errors.New("the forward's host isn't a plain name or address")
	case local && Reserved[loc]:
		return Rule{}, fmt.Errorf("port %d is ONISM itself: it can't be given to a server", loc)
	}
	return Rule{Reverse: true, Local: loc, LocalHost: host, RemoteHost: "127.0.0.1", RemotePort: srv}, nil
}

// ParseRule reads "LOCAL:HOST:REMOTE" or "LOCAL:REMOTE" (host localhost),
// or a remote forward "R:SERVERPORT:HOST:PORT".
func ParseRule(s string) (Rule, error) {
	s = strings.TrimSpace(s)
	if len(s) > 2 && (s[0] == 'R' || s[0] == 'r') && s[1] == ':' {
		return parseReverse(s[2:])
	}
	var lp, host, rp string
	if i := strings.Index(s, ":"); i < 0 {
		return Rule{}, errors.New("write a forward as LOCAL:HOST:PORT, e.g. 5432:localhost:5432")
	} else {
		lp = s[:i]
		rest := s[i+1:]
		if j := strings.LastIndex(rest, ":"); j < 0 {
			host, rp = "localhost", rest
		} else {
			host, rp = strings.Trim(rest[:j], "[]"), rest[j+1:]
		}
	}
	l, err1 := strconv.Atoi(lp)
	r, err2 := strconv.Atoi(rp)
	switch {
	case err1 != nil || err2 != nil:
		return Rule{}, errors.New("ports must be numbers, e.g. 5432:localhost:5432")
	case l < 1024 || l > 65535:
		return Rule{}, errors.New("the local port must be between 1024 and 65535")
	case Reserved[l]:
		return Rule{}, fmt.Errorf("port %d is used by ONISM itself: pick another", l)
	case r < 1 || r > 65535:
		return Rule{}, errors.New("the server port must be between 1 and 65535")
	case !fwdHostRe(host):
		return Rule{}, errors.New("the forward's host isn't a plain name or address")
	}
	return Rule{Local: l, RemoteHost: host, RemotePort: r}, nil
}

// ForwardInfo describes a forward.
type ForwardInfo struct {
	ID      string    `json:"id"`
	ItemID  string    `json:"item"`
	Title   string    `json:"title"`
	Rule    Rule      `json:"rule"`
	Spec    string    `json:"spec"`
	Started time.Time `json:"started"`
	Conns   int       `json:"conns"`
	Error   string    `json:"error,omitempty"`
}

// Forward is one running forward.
type Forward struct {
	ID      string
	ItemID  string
	Title   string
	Rule    Rule
	Spec    string
	Started time.Time
	Conns   int
	Error   string

	ln      net.Listener
	c       *ssh.Client
	release func()
	mu      sync.Mutex
	open    map[net.Conn]bool
	stopped bool
}

// Forwards holds the running forwards.
type Forwards struct {
	mu sync.Mutex
	m  map[string]*Forward
}

func NewForwards() *Forwards { return &Forwards{m: map[string]*Forward{}} }

// Start listens on 127.0.0.1:rule.Local and forwards through c; or, for a
// remote forward, asks the server to listen on its 127.0.0.1:rule.RemotePort.
func (fs *Forwards) Start(c *ssh.Client, release func(), itemID, title string, rule Rule) (*Forward, error) {
	var ln net.Listener
	var err error
	if rule.Reverse {
		ln, err = c.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(rule.RemotePort)))
		if err != nil {
			release()
			return nil, fmt.Errorf("the server didn't open port %d: it is taken there, or the server doesn't allow forwarding (AllowTcpForwarding)", rule.RemotePort)
		}
	} else {
		ln, err = net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(rule.Local)))
		if err != nil {
			release()
			return nil, fmt.Errorf("port %d on this device is taken: pick another local port", rule.Local)
		}
	}
	f := &Forward{ID: newID(), ItemID: itemID, Title: title, Rule: rule, Spec: rule.String(), Started: time.Now(),
		ln: ln, c: c, release: release, open: map[net.Conn]bool{}}
	fs.mu.Lock()
	fs.m[f.ID] = f
	fs.mu.Unlock()
	go f.serve()
	go func() { // the SSH connection dropped: stop
		_ = c.Wait()
		f.stop("the connection to the server dropped")
	}()
	return f, nil
}

func (f *Forward) serve() {
	for {
		lc, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.handle(lc)
	}
}

func (f *Forward) handle(lc net.Conn) {
	var rc net.Conn
	var err error
	if f.Rule.Reverse { // lc came in on the server: on to this device's side
		to := net.JoinHostPort(f.Rule.LocalHost, strconv.Itoa(f.Rule.Local))
		d := net.Dialer{Timeout: 10 * time.Second, Control: guardDial}
		if rc, err = d.Dial("tcp", to); errors.Is(err, errReserved) {
			err = errReserved
		} else if err != nil {
			err = errors.New("this device couldn't reach " + to)
		}
	} else {
		to := net.JoinHostPort(f.Rule.RemoteHost, strconv.Itoa(f.Rule.RemotePort))
		if rc, err = f.c.Dial("tcp", to); err != nil {
			err = errors.New("the server couldn't reach " + to)
		}
	}
	if err != nil {
		f.mu.Lock()
		f.Error = err.Error()
		f.mu.Unlock()
		lc.Close()
		return
	}
	f.mu.Lock()
	if f.stopped {
		f.mu.Unlock()
		lc.Close()
		rc.Close()
		return
	}
	f.Error = ""
	f.open[lc] = true
	f.Conns++
	f.mu.Unlock()
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(rc, lc); done <- struct{}{} }()
	go func() { _, _ = io.Copy(lc, rc); done <- struct{}{} }()
	<-done
	lc.Close()
	rc.Close()
	f.mu.Lock()
	delete(f.open, lc)
	f.mu.Unlock()
}

func (f *Forward) stop(why string) {
	f.mu.Lock()
	if f.stopped {
		f.mu.Unlock()
		return
	}
	f.stopped = true
	f.Error = why
	conns := f.open
	f.open = map[net.Conn]bool{}
	f.mu.Unlock()
	f.ln.Close()
	for c := range conns {
		c.Close()
	}
	f.release()
}

// Snapshot describes the forward now.
func (f *Forward) Snapshot() ForwardInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	return ForwardInfo{ID: f.ID, ItemID: f.ItemID, Title: f.Title, Rule: f.Rule, Spec: f.Spec, Started: f.Started, Conns: f.Conns, Error: f.Error}
}

func (f *Forward) Stopped() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stopped
}

// List: running forwards (stopped ones are dropped).
func (fs *Forwards) List() []ForwardInfo {
	fs.mu.Lock()
	var out []ForwardInfo
	for id, f := range fs.m {
		if f.Stopped() {
			delete(fs.m, id)
			continue
		}
		out = append(out, f.Snapshot())
	}
	fs.mu.Unlock()
	if out == nil {
		out = []ForwardInfo{}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.Before(out[j].Started) })
	return out
}

// Stop ends one forward.
func (fs *Forwards) Stop(id string) bool {
	fs.mu.Lock()
	f := fs.m[id]
	delete(fs.m, id)
	fs.mu.Unlock()
	if f == nil {
		return false
	}
	f.stop("stopped")
	return true
}

// StopAll ends every forward.
func (fs *Forwards) StopAll() {
	fs.mu.Lock()
	m := fs.m
	fs.m = map[string]*Forward{}
	fs.mu.Unlock()
	for _, f := range m {
		f.stop("stopped")
	}
}

// Count: running forwards.
func (fs *Forwards) Count() int { return len(fs.List()) }
