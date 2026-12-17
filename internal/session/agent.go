package session

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"vault/internal/desktop"
)

// SocketPath is where the agent for namespace ns listens: in
// $XDG_RUNTIME_DIR, else $TMPDIR (Termux: app-private), else /tmp, inside a
// 0700 directory.
func SocketPath(ns string) string {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" {
		base = os.TempDir()
	}
	p := filepath.Join(base, "vault-"+ns, "agent.sock")
	if len(p) > 100 { // sun_path is ~108 bytes
		p = filepath.Join(os.TempDir(), fmt.Sprintf("vault-%d-%s", os.Getuid(), ns), "agent.sock")
	}
	return p
}

type agentClient struct {
	ns   string
	path string
}

func newAgent(ns string) backend { return &agentClient{ns: ns, path: SocketPath(ns)} }

type agentReq struct {
	Op    string `json:"op"` // put get has clear
	Name  string `json:"name"`
	Data  []byte `json:"data,omitempty"`
	TTL   int64  `json:"ttl,omitempty"`   // seconds; 0 = no expiry
	Touch int64  `json:"touch,omitempty"` // seconds to extend on get
}

type agentResp struct {
	OK   bool   `json:"ok"`
	Data []byte `json:"data,omitempty"`
	Err  string `json:"err,omitempty"`
}

func (a *agentClient) call(req agentReq) (*agentResp, error) {
	conn, err := net.DialTimeout("unix", a.path, time.Second)
	if err != nil {
		return nil, ErrLocked
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return nil, err
	}
	var resp agentResp
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// start launches "vault _agent <socket>" detached and waits for the socket.
func (a *agentClient) start() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(a.path), 0o700); err != nil {
		return err
	}
	cmd := exec.Command(self, "_agent", a.path)
	cmd.SysProcAttr = desktop.OwnSession()
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	for i := 0; i < 40; i++ {
		if c, err := net.Dial("unix", a.path); err == nil {
			c.Close()
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return ErrUnavailable
}

func (a *agentClient) put(name string, data []byte, ttl time.Duration) error {
	req := agentReq{Op: "put", Name: name, Data: data, TTL: int64(ttl / time.Second)}
	resp, err := a.call(req)
	if err != nil {
		if err := a.start(); err != nil {
			return ErrUnavailable
		}
		if resp, err = a.call(req); err != nil {
			return ErrUnavailable
		}
	}
	if !resp.OK {
		return errors.New(resp.Err)
	}
	return nil
}

func (a *agentClient) get(name string, touch time.Duration) ([]byte, error) {
	resp, err := a.call(agentReq{Op: "get", Name: name, Touch: int64(touch / time.Second)})
	if err != nil || !resp.OK {
		return nil, ErrLocked
	}
	return resp.Data, nil
}

func (a *agentClient) has(name string) bool {
	resp, err := a.call(agentReq{Op: "has", Name: name})
	return err == nil && resp.OK
}

func (a *agentClient) clear(name string) { _, _ = a.call(agentReq{Op: "clear", Name: name}) }

// ---- server ---------------------------------------------------------------

type agentEntry struct {
	data    []byte
	expires time.Time // zero = never
}

// RunAgent is the body of "vault _agent <socket>". It exits after 30 minutes
// with nothing stored.
func RunAgent(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = os.Chmod(dir, 0o700)
	if c, err := net.Dial("unix", path); err == nil { // already running
		c.Close()
		return nil
	}
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer os.Remove(path)
	_ = os.Chmod(path, 0o600)

	var mu sync.Mutex
	store := map[string]*agentEntry{}
	lastNonEmpty := time.Now()
	wipe := func(e *agentEntry) {
		for i := range e.data {
			e.data[i] = 0
		}
	}
	go func() {
		for range time.Tick(time.Second) {
			mu.Lock()
			now := time.Now()
			for k, e := range store {
				if !e.expires.IsZero() && now.After(e.expires) {
					wipe(e)
					delete(store, k)
				}
			}
			if len(store) > 0 {
				lastNonEmpty = now
			} else if now.Sub(lastNonEmpty) > 30*time.Minute {
				mu.Unlock()
				ln.Close()
				return
			}
			mu.Unlock()
		}
	}()

	uid := os.Getuid()
	for {
		conn, err := ln.Accept()
		if err != nil {
			return nil
		}
		go func(conn net.Conn) {
			defer conn.Close()
			if !samePeer(conn, uid) {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
			var req agentReq
			if err := json.NewDecoder(conn).Decode(&req); err != nil {
				return
			}
			resp := agentResp{}
			mu.Lock()
			e := store[req.Name]
			if e != nil && !e.expires.IsZero() && time.Now().After(e.expires) {
				wipe(e)
				delete(store, req.Name)
				e = nil
			}
			switch req.Op {
			case "put":
				if e != nil {
					wipe(e)
				}
				ne := &agentEntry{data: req.Data}
				if req.TTL > 0 {
					ne.expires = time.Now().Add(time.Duration(req.TTL) * time.Second)
				}
				store[req.Name] = ne
				resp.OK = true
			case "get":
				if e != nil {
					// A copy: the expiry timer may wipe e.data while the
					// answer is still being written, after mu is released.
					resp.OK, resp.Data = true, append([]byte(nil), e.data...)
					if req.Touch > 0 && !e.expires.IsZero() {
						e.expires = time.Now().Add(time.Duration(req.Touch) * time.Second)
					}
				}
			case "has":
				resp.OK = e != nil
			case "clear":
				if e != nil {
					wipe(e)
					delete(store, req.Name)
				}
				resp.OK = true
			}
			mu.Unlock()
			_ = json.NewEncoder(conn).Encode(resp)
			for i := range resp.Data { // the copy doesn't outlive the answer
				resp.Data[i] = 0
			}
		}(conn)
	}
}
