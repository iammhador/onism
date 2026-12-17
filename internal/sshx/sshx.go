// Package sshx is ONISM's SSH client: connecting with a saved password or
// key, checking the server's host key (trust on first use, then a hard stop
// if it ever changes), a pool so a terminal, the file browser, forwards and
// stats share one connection per server, terminal sessions that outlive a
// closed tab, SFTP, port forwards and read-only stats.
//
// Nothing here reads the vault: the caller passes a Target and an Auth.
package sshx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Target is where to connect. Host is a name or an IP (IPv6 without brackets).
type Target struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	User string `json:"user"`
}

func (t Target) Addr() string {
	return net.JoinHostPort(strings.Trim(t.Host, "[]"), strconv.Itoa(t.Port))
}

func (t Target) String() string { return t.User + "@" + t.Addr() }

// Auth is how to log in: keys first (each a PEM/OpenSSH private key), then
// the password (also answers keyboard-interactive password prompts).
type Auth struct {
	Keys     [][]byte
	Password string
}

// Methods turns Auth into ssh auth methods. A key that can't be parsed is an
// error, so a broken saved key is reported instead of silently skipped.
func (a Auth) Methods() ([]ssh.AuthMethod, error) {
	var signers []ssh.Signer
	for _, k := range a.Keys {
		s, err := ssh.ParsePrivateKey(k)
		if err != nil {
			var pe *ssh.PassphraseMissingError
			if errors.As(err, &pe) {
				return nil, errors.New("the saved SSH key has a passphrase: import it again in Servers → Keys")
			}
			return nil, fmt.Errorf("the saved SSH key can't be read: %v", err)
		}
		signers = append(signers, s)
	}
	var m []ssh.AuthMethod
	if len(signers) > 0 {
		m = append(m, ssh.PublicKeys(signers...))
	}
	if a.Password != "" {
		pw := a.Password
		m = append(m, ssh.Password(pw), ssh.KeyboardInteractive(func(_, _ string, qs []string, echo []bool) ([]string, error) {
			ans := make([]string, len(qs))
			for i := range qs {
				if !echo[i] {
					ans[i] = pw
				}
			}
			return ans, nil
		}))
	}
	if len(m) == 0 {
		return nil, errors.New("no password or SSH key is saved for this server")
	}
	return m, nil
}

// DialFunc opens the TCP connection (tests and Android pass their own).
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// Options for Dial.
type Options struct {
	Dial      DialFunc
	HostKeys  *HostKeys
	Pinned    string        // the item's synced hostkey field ("ssh-ed25519 AAAA…"), may be ""
	Timeout   time.Duration // connect + handshake; default 15s
	Keepalive time.Duration // default 15s; < 0 turns keepalives off
}

// Dial connects and logs in. An unknown server gives *UnknownHostError (show
// the fingerprint, ask to trust); a changed key gives *ChangedHostError.
func Dial(ctx context.Context, t Target, a Auth, o Options) (*ssh.Client, error) {
	if o.HostKeys == nil {
		return nil, errors.New("sshx: no host key store")
	}
	methods, err := a.Methods()
	if err != nil {
		return nil, err
	}
	if o.Timeout == 0 {
		o.Timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	dial := o.Dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	conn, err := dialHost(ctx, dial, t)
	if err != nil {
		return nil, friendlyNetErr(t, err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	cfg := &ssh.ClientConfig{
		User:              t.User,
		Auth:              methods,
		HostKeyCallback:   o.HostKeys.callback(t, o.Pinned),
		HostKeyAlgorithms: o.HostKeys.algorithms(t, o.Pinned),
		Timeout:           o.Timeout,
		ClientVersion:     "SSH-2.0-ONISM",
	}
	// What the server says before it lets anyone in: Tailscale SSH puts the
	// link for its browser check there, and then waits.
	var said strings.Builder
	cfg.BannerCallback = func(msg string) error {
		if said.Len() < 4096 {
			said.WriteString(msg)
		}
		if tailscaleCheckURL(said.String()) != "" {
			return errHeld // no use waiting: it holds until approved
		}
		return nil
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, t.Addr(), cfg)
	if err != nil {
		conn.Close()
		if u := tailscaleCheckURL(said.String()); u != "" {
			return nil, &CheckError{Addr: t.Addr(), URL: u}
		}
		var uh *UnknownHostError
		var ch *ChangedHostError
		if errors.As(err, &uh) || errors.As(err, &ch) {
			return nil, errors.Unwrap(err)
		}
		if strings.Contains(err.Error(), "unable to authenticate") {
			return nil, &AuthError{err}
		}
		return nil, fmt.Errorf("%s: %v", t.Addr(), err)
	}
	_ = conn.SetDeadline(time.Time{})
	client := ssh.NewClient(c, chans, reqs)
	if o.Keepalive >= 0 {
		every := o.Keepalive
		if every == 0 {
			every = 15 * time.Second
		}
		go keepalive(client, every)
	}
	return client, nil
}

var errHeld = errors.New("held for a Tailscale check")

// CheckError: the computer runs Tailscale SSH (not its own SSH server) and
// holds the login until it is approved in a browser.
type CheckError struct{ Addr, URL string }

func (e *CheckError) Error() string {
	return e.Addr + " uses Tailscale SSH, which wants this login approved in a browser first"
}

var tailscaleURL = regexp.MustCompile(`https://login\.tailscale\.com/[A-Za-z0-9/_\-]+`)

// tailscaleCheckURL finds Tailscale's approval link in a server's banner.
// Only Tailscale's own address counts: the text comes from the server, and
// a link from it is offered to the user to open.
func tailscaleCheckURL(banner string) string {
	if !strings.Contains(banner, "Tailscale") {
		return ""
	}
	return tailscaleURL.FindString(banner)
}

// AuthError: the server refused the password/key.
type AuthError struct{ err error }

func (e *AuthError) Error() string {
	return "the server refused the saved password or key"
}

// keepalive pings; three missed answers in a row close the connection, so
// a dead link (phone changed network) is noticed in under a minute.
func keepalive(c *ssh.Client, every time.Duration) {
	misses := 0
	t := time.NewTicker(every)
	defer t.Stop()
	done := make(chan struct{})
	go func() { _ = c.Wait(); close(done) }()
	for {
		select {
		case <-done:
			return
		case <-t.C:
		}
		res := make(chan error, 1)
		go func() { _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); res <- err }()
		select {
		case err := <-res:
			if err != nil {
				c.Close()
				return
			}
			misses = 0
		case <-time.After(every):
			misses++
			if misses >= 3 {
				c.Close()
				return
			}
		case <-done:
			return
		}
	}
}

// tailscaleDNS answers MagicDNS names (desktop, desktop.tail1234.ts.net).
var tailscaleDNS = "100.100.100.100:53"

// dialHost dials t; a name the normal resolver can't find is tried again
// through Tailscale's resolver when it looks like a tailnet name.
func dialHost(ctx context.Context, dial DialFunc, t Target) (net.Conn, error) {
	conn, err := dial(ctx, "tcp", t.Addr())
	if err == nil {
		return conn, nil
	}
	var dnsErr *net.DNSError
	h := strings.Trim(t.Host, "[]")
	if errors.As(err, &dnsErr) && (!strings.Contains(h, ".") || strings.HasSuffix(strings.TrimSuffix(h, "."), ".ts.net")) {
		r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, tailscaleDNS)
		}}
		if ips, rerr := r.LookupHost(ctx, h); rerr == nil && len(ips) > 0 {
			if c2, err2 := dial(ctx, "tcp", net.JoinHostPort(ips[0], strconv.Itoa(t.Port))); err2 == nil {
				return c2, nil
			}
		}
	}
	return nil, err
}

func friendlyNetErr(t Target, err error) error {
	var dnsErr *net.DNSError
	switch {
	case errors.As(err, &dnsErr):
		return fmt.Errorf("can't find %s: check the host name (on Tailscale use the full name, like desktop.tailXXXX.ts.net, or its 100.x address)", t.Host)
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "i/o timeout"):
		return fmt.Errorf("%s didn't answer (offline, or a firewall?)", t.Addr())
	case strings.Contains(err.Error(), "connection refused"):
		return fmt.Errorf("%s refused the connection: is SSH running on port %d?", t.Host, t.Port)
	}
	return fmt.Errorf("%s: %v", t.Addr(), err)
}

// ShellQuote quotes s for a POSIX shell.
func ShellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
