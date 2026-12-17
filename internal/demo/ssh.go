package demo

import (
	"context"
	"crypto/ed25519"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// Dial connects to a made-up server by its name. Nothing else exists: any
// other address can't be found.
func (w *World) Dial(ctx context.Context, _, addr string) (net.Conn, error) {
	name, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	h := w.Hosts[strings.ToLower(name)]
	if h == nil {
		return nil, errors.New("the demo has only its own made-up servers: " + name + " isn't one of them")
	}
	if port != "22" {
		return nil, errors.New("connection refused")
	}
	a, b := pipe()
	go h.serve(b)
	return a, nil
}

func (h *Host) config() *ssh.ServerConfig {
	h.once.Do(func() {
		_, priv, _ := ed25519.GenerateKey(nil)
		signer, _ := ssh.NewSignerFromKey(priv)
		// Everybody may log in: there is nothing behind it.
		h.cfg = &ssh.ServerConfig{
			PasswordCallback:  func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { return nil, nil },
			PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) { return nil, nil },
		}
		h.cfg.AddHostKey(signer)
	})
	return h.cfg
}

func (h *Host) serve(c net.Conn) {
	sc, chans, reqs, err := ssh.NewServerConn(c, h.config())
	if err != nil {
		c.Close()
		return
	}
	defer sc.Close()
	go func() {
		for r := range reqs {
			if r.WantReply {
				_ = r.Reply(r.Type == "keepalive@openssh.com", nil)
			}
		}
	}()
	for nc := range chans {
		switch nc.ChannelType() {
		case "session":
			if ch, rq, err := nc.Accept(); err == nil {
				go h.session(ch, rq)
			}
		case "direct-tcpip":
			var p struct {
				Host  string
				Port  uint32
				From  string
				FPort uint32
			}
			if ssh.Unmarshal(nc.ExtraData(), &p) != nil || p.Port != 5900 || !h.Desktop {
				_ = nc.Reject(ssh.ConnectionFailed, "connection refused")
				continue
			}
			if ch, rq, err := nc.Accept(); err == nil {
				go ssh.DiscardRequests(rq)
				go func() { _ = serveScreen(ch); ch.Close() }()
			}
		default:
			_ = nc.Reject(ssh.UnknownChannelType, "not in the demo")
		}
	}
}

func (h *Host) session(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	tty := &term{w: ch}
	pty := false
	for r := range reqs {
		switch r.Type {
		case "pty-req":
			pty = true
			_ = r.Reply(true, nil)
		case "env":
			_ = r.Reply(true, nil)
		case "subsystem":
			var p struct{ Name string }
			_ = ssh.Unmarshal(r.Payload, &p)
			if p.Name != "sftp" {
				_ = r.Reply(false, nil)
				continue
			}
			_ = r.Reply(true, nil)
			go ssh.DiscardRequests(reqs)
			srv := sftp.NewRequestServer(ch, sftpDisk{h.disk}.handlers(), sftp.WithStartDirectory(h.Home))
			_ = srv.Serve()
			return
		case "shell", "exec":
			var p struct{ Cmd string }
			if r.Type == "exec" {
				_ = ssh.Unmarshal(r.Payload, &p)
			}
			_ = r.Reply(true, nil)
			go func() {
				for r := range reqs {
					if r.Type == "window-change" && tmux(p.Cmd) {
						tty.resized()
					}
					if r.WantReply {
						_ = r.Reply(false, nil)
					}
				}
			}()
			code := 0
			if pty {
				code = h.terminal(ch, tty, p.Cmd)
			} else {
				var out string
				out, code = h.exec(p.Cmd, func() []byte {
					b, _ := io.ReadAll(io.LimitReader(ch, 1<<20))
					return b
				})
				_, _ = io.WriteString(ch, out)
			}
			b := make([]byte, 4)
			binary.BigEndian.PutUint32(b, uint32(code))
			_, _ = ch.SendRequest("exit-status", false, b)
			return
		default:
			if r.WantReply {
				_ = r.Reply(false, nil)
			}
		}
	}
}

// ---------- a connection inside the program ----------

// pipe is like net.Pipe, but a write doesn't wait for the other end to read:
// both ends of an SSH connection begin by writing.
func pipe() (net.Conn, net.Conn) {
	x, y := newHalf(), newHalf()
	return &pipeConn{Conn: deadNet, r: x, w: y}, &pipeConn{Conn: deadNet, r: y, w: x}
}

type half struct {
	mu     sync.Mutex
	more   *sync.Cond
	buf    []byte
	closed bool
}

func newHalf() *half { h := &half{}; h.more = sync.NewCond(&h.mu); return h }

type pipeConn struct {
	net.Conn // deadlines and addresses
	r, w     *half
}

func (c *pipeConn) Read(p []byte) (int, error) {
	c.r.mu.Lock()
	defer c.r.mu.Unlock()
	for len(c.r.buf) == 0 {
		if c.r.closed {
			return 0, io.EOF
		}
		c.r.more.Wait()
	}
	n := copy(p, c.r.buf)
	c.r.buf = c.r.buf[n:]
	return n, nil
}

func (c *pipeConn) Write(p []byte) (int, error) {
	c.w.mu.Lock()
	defer c.w.mu.Unlock()
	if c.w.closed {
		return 0, io.ErrClosedPipe
	}
	c.w.buf = append(c.w.buf, p...)
	c.w.more.Broadcast()
	return len(p), nil
}

func (c *pipeConn) Close() error {
	for _, h := range []*half{c.r, c.w} {
		h.mu.Lock()
		h.closed = true
		h.more.Broadcast()
		h.mu.Unlock()
	}
	return nil
}

type noNet struct{ net.Conn }

var deadNet net.Conn = noNet{}

func (noNet) LocalAddr() net.Addr              { return &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 40000} }
func (noNet) RemoteAddr() net.Addr             { return &net.TCPAddr{IP: net.IPv4(192, 0, 2, 2), Port: 22} }
func (noNet) SetDeadline(time.Time) error      { return nil }
func (noNet) SetReadDeadline(time.Time) error  { return nil }
func (noNet) SetWriteDeadline(time.Time) error { return nil }
