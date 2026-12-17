// Package sshtest is an in-process SSH server for tests: password and key
// logins, a pty "shell" that echoes, exec through a handler, direct-tcpip
// (port forwards) and an sftp subsystem rooted in a directory.
package sshtest

import (
	"bytes"
	"crypto/ed25519"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// Server is a running test server.
type Server struct {
	Addr     string
	Host     string
	Port     int
	HostKey  ssh.PublicKey
	User     string
	Password string
	// AuthorizedKey, if set, may log in as User.
	AuthorizedKey ssh.PublicKey
	// Exec answers exec requests: output, exit code. stdin is what the client sent.
	Exec func(cmd string, stdin []byte) (string, int)
	// SFTPRoot serves the sftp subsystem from this directory ("" = off).
	SFTPRoot string
	// DropKeepalives stops answering keepalive@openssh.com.
	DropKeepalives atomic.Bool
	// HoldLogin: say this before the login and then never answer it, as
	// Tailscale SSH does while it waits for its browser check.
	HoldLogin string
	// HoldChannels leaves every new channel unanswered: a link that went
	// quiet after the login.
	HoldChannels atomic.Bool

	mu      sync.Mutex
	Resizes []string // "COLSxROWS" seen
	Envs    []string
	PtyTerm string
	ln      net.Listener
	conns   []net.Conn
	Logins  atomic.Int32
	Tries   atomic.Int32 // connections that began to log in, failed ones too
}

// New starts a server on 127.0.0.1 and stops it when the test ends.
func New(t testing.TB) *Server {
	_, priv, _ := ed25519.GenerateKey(nil)
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{ln: ln, HostKey: signer.PublicKey(), User: "me", Password: "secret", Addr: ln.Addr().String()}
	s.Host, _, _ = net.SplitHostPort(s.Addr)
	s.Port = ln.Addr().(*net.TCPAddr).Port
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(m ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if m.User() == s.User && string(p) == s.Password && s.Password != "" {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		},
		PublicKeyCallback: func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if m.User() == s.User && s.AuthorizedKey != nil && bytes.Equal(k.Marshal(), s.AuthorizedKey.Marshal()) {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		},
	}
	cfg.BannerCallback = func(ssh.ConnMetadata) string { return s.HoldLogin }
	cfg.NoClientAuth = true
	cfg.NoClientAuthCallback = func(ssh.ConnMetadata) (*ssh.Permissions, error) {
		if s.HoldLogin != "" {
			select {} // held until the client gives up
		}
		return nil, fmt.Errorf("denied")
	}
	cfg.AddHostKey(signer)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.conns = append(s.conns, c)
			s.mu.Unlock()
			go s.serve(c, cfg)
		}
	}()
	t.Cleanup(s.Close)
	return s
}

// Close stops the server and drops every connection.
func (s *Server) Close() {
	s.ln.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.conns {
		c.Close()
	}
}

// Kick drops every open connection (a network change).
func (s *Server) Kick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.conns {
		c.Close()
	}
	s.conns = nil
}

func (s *Server) serve(c net.Conn, cfg *ssh.ServerConfig) {
	s.Tries.Add(1)
	sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		c.Close()
		return
	}
	s.Logins.Add(1)
	go func() {
		for r := range reqs {
			if r.Type == "keepalive@openssh.com" && s.DropKeepalives.Load() {
				continue // never answer
			}
			if r.WantReply {
				_ = r.Reply(r.Type == "keepalive@openssh.com", nil)
			}
		}
	}()
	for nc := range chans {
		if s.HoldChannels.Load() {
			continue
		}
		switch nc.ChannelType() {
		case "session":
			ch, rq, err := nc.Accept()
			if err != nil {
				continue
			}
			go s.session(ch, rq)
		case "direct-tcpip":
			var p struct {
				Host  string
				Port  uint32
				OHost string
				OPort uint32
			}
			if ssh.Unmarshal(nc.ExtraData(), &p) != nil {
				_ = nc.Reject(ssh.ConnectionFailed, "bad")
				continue
			}
			up, err := net.Dial("tcp", net.JoinHostPort(p.Host, fmt.Sprint(p.Port)))
			if err != nil {
				_ = nc.Reject(ssh.ConnectionFailed, err.Error())
				continue
			}
			ch, rq, err := nc.Accept()
			if err != nil {
				up.Close()
				continue
			}
			go ssh.DiscardRequests(rq)
			go func() { _, _ = io.Copy(ch, up); ch.Close() }()
			go func() { _, _ = io.Copy(up, ch); up.Close() }()
		default:
			_ = nc.Reject(ssh.UnknownChannelType, "no")
		}
	}
	_ = sc.Close()
}

func (s *Server) session(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	for r := range reqs {
		switch r.Type {
		case "pty-req":
			var p struct {
				Term  string
				Cols  uint32
				Rows  uint32
				W, H  uint32
				Modes string
			}
			_ = ssh.Unmarshal(r.Payload, &p)
			s.mu.Lock()
			s.PtyTerm = p.Term
			s.Resizes = append(s.Resizes, fmt.Sprintf("%dx%d", p.Cols, p.Rows))
			s.mu.Unlock()
			_ = r.Reply(true, nil)
		case "window-change":
			var p struct{ Cols, Rows, W, H uint32 }
			_ = ssh.Unmarshal(r.Payload, &p)
			s.mu.Lock()
			s.Resizes = append(s.Resizes, fmt.Sprintf("%dx%d", p.Cols, p.Rows))
			s.mu.Unlock()
		case "env":
			var p struct{ K, V string }
			_ = ssh.Unmarshal(r.Payload, &p)
			s.mu.Lock()
			s.Envs = append(s.Envs, p.K+"="+p.V)
			s.mu.Unlock()
			_ = r.Reply(true, nil)
		case "shell":
			_ = r.Reply(true, nil)
			go s.after(reqs)
			s.echo(ch)
			return
		case "exec":
			var p struct{ Cmd string }
			_ = ssh.Unmarshal(r.Payload, &p)
			_ = r.Reply(true, nil)
			go s.after(reqs)
			if s.Exec == nil {
				exit(ch, 127)
				return
			}
			if strings.HasPrefix(p.Cmd, "ECHO-SHELL") { // a "remote command" that behaves like a shell
				s.echo(ch)
				return
			}
			in, _ := io.ReadAll(io.LimitReader(stdinOf(ch, p.Cmd), 1<<20))
			out, code := s.Exec(p.Cmd, in)
			_, _ = io.WriteString(ch, out)
			exit(ch, code)
			return
		case "subsystem":
			var p struct{ Name string }
			_ = ssh.Unmarshal(r.Payload, &p)
			if p.Name != "sftp" || s.SFTPRoot == "" {
				_ = r.Reply(false, nil)
				continue
			}
			_ = r.Reply(true, nil)
			go discard(reqs)
			srv, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(s.SFTPRoot))
			if err == nil {
				_ = srv.Serve()
			}
			return
		default:
			if r.WantReply {
				_ = r.Reply(false, nil)
			}
		}
	}
}

// stdinOf: commands that read stdin get it all; others get nothing (so a
// client that never closes stdin doesn't hang the test).
func stdinOf(ch ssh.Channel, cmd string) io.Reader {
	if strings.Contains(cmd, "cat") || strings.Contains(cmd, "STDIN") {
		return ch
	}
	return strings.NewReader("")
}

// echo: a tiny "shell" that echoes input; "exit\r" ends it.
func (s *Server) echo(ch ssh.Channel) {
	_, _ = io.WriteString(ch, "$ ")
	var line []byte
	buf := make([]byte, 1024)
	for {
		n, err := ch.Read(buf)
		if err != nil {
			return
		}
		for _, b := range buf[:n] {
			if b == '\r' || b == '\n' {
				l := string(line)
				line = line[:0]
				_, _ = io.WriteString(ch, "\r\nyou said: "+l+"\r\n$ ")
				if l == "exit" {
					exit(ch, 0)
					return
				}
				continue
			}
			line = append(line, b)
			_, _ = ch.Write([]byte{b})
		}
	}
}

func exit(ch ssh.Channel, code int) {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, uint32(code))
	_, _ = ch.SendRequest("exit-status", false, b)
	ch.Close()
}

// after records window changes once the shell or command runs.
func (s *Server) after(reqs <-chan *ssh.Request) {
	for r := range reqs {
		if r.Type == "window-change" {
			var p struct{ Cols, Rows, W, H uint32 }
			_ = ssh.Unmarshal(r.Payload, &p)
			s.mu.Lock()
			s.Resizes = append(s.Resizes, fmt.Sprintf("%dx%d", p.Cols, p.Rows))
			s.mu.Unlock()
		}
		if r.WantReply {
			_ = r.Reply(false, nil)
		}
	}
}

// Seen returns the window sizes seen so far.
func (s *Server) Seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.Resizes...)
}

func discard(reqs <-chan *ssh.Request) {
	for r := range reqs {
		if r.WantReply {
			_ = r.Reply(false, nil)
		}
	}
}
