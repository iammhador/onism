package sshx

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// HostKeys is this device's list of trusted server keys (a known_hosts
// file ONISM owns), plus read-only known_hosts files to also trust (the
// laptop's ~/.ssh/known_hosts).
type HostKeys struct {
	path     string
	readOnly []string
	mu       sync.Mutex
}

func NewHostKeys(path string, readOnly ...string) *HostKeys {
	return &HostKeys{path: path, readOnly: readOnly}
}

// UnknownHostError: first connection to this server. Show Fingerprint and
// let the person trust it (Trust with Key).
type UnknownHostError struct {
	Addr, KeyType, Fingerprint, Key string
}

func (e *UnknownHostError) Error() string {
	return fmt.Sprintf("first connection to %s: check the fingerprint %s, then trust it", e.Addr, e.Fingerprint)
}

// ChangedHostError: the server's key is not the trusted one. Could be a
// reinstalled server, or someone in the middle. Never connect.
type ChangedHostError struct {
	Addr, Fingerprint, Want string
}

func (e *ChangedHostError) Error() string {
	return fmt.Sprintf("WARNING: %s's identity changed (now %s, trusted %s). Someone may be intercepting the connection. ONISM won't connect. If you reinstalled the server, forget its old key in Servers → Keys → Known hosts.", e.Addr, e.Fingerprint, e.Want)
}

// KeyLine is "type base64" for a public key (the synced hostkey field).
func KeyLine(k ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
}

func (h *HostKeys) files() []string {
	var fs []string
	for _, p := range append([]string{h.path}, h.readOnly...) {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			fs = append(fs, p)
		}
	}
	return fs
}

// check: nil if trusted, else *UnknownHostError or *ChangedHostError.
func (h *HostKeys) check(t Target, pinned string, key ssh.PublicKey) error {
	addr := t.Addr()
	fp := ssh.FingerprintSHA256(key)
	if pinned = strings.TrimSpace(pinned); pinned != "" {
		pk, _, _, _, err := ssh.ParseAuthorizedKey([]byte(pinned))
		if err == nil {
			if bytes.Equal(pk.Marshal(), key.Marshal()) {
				return nil
			}
			return &ChangedHostError{Addr: addr, Fingerprint: fp, Want: ssh.FingerprintSHA256(pk)}
		}
	}
	h.mu.Lock()
	files := h.files()
	h.mu.Unlock()
	if len(files) > 0 {
		cb, err := knownhosts.New(files...)
		if err == nil {
			err = cb(addr, &net.TCPAddr{}, key)
			var ke *knownhosts.KeyError
			switch {
			case err == nil:
				return nil
			case errors.As(err, &ke) && len(ke.Want) > 0:
				return &ChangedHostError{Addr: addr, Fingerprint: fp, Want: ssh.FingerprintSHA256(ke.Want[0].Key)}
			case errors.As(err, &ke):
			default:
				return err
			}
		}
	}
	return &UnknownHostError{Addr: addr, KeyType: key.Type(), Fingerprint: fp, Key: KeyLine(key)}
}

func (h *HostKeys) callback(t Target, pinned string) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error { return h.check(t, pinned, key) }
}

var probeKey = func() ssh.PublicKey {
	pk, _, _ := ed25519.GenerateKey(nil)
	k, _ := ssh.NewPublicKey(pk)
	return k
}()

// algorithms: the trusted key types for t, so the server shows the key we
// know (not a different type that would look like a change). nil = any.
func (h *HostKeys) algorithms(t Target, pinned string) []string {
	var types []string
	if pk, _, _, _, err := ssh.ParseAuthorizedKey([]byte(strings.TrimSpace(pinned))); err == nil {
		types = append(types, pk.Type())
	} else if files := h.files(); len(files) > 0 {
		if cb, err := knownhosts.New(files...); err == nil {
			var ke *knownhosts.KeyError
			if errors.As(cb(t.Addr(), &net.TCPAddr{}, probeKey), &ke) {
				for _, w := range ke.Want {
					types = append(types, w.Key.Type())
				}
			}
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, ty := range types {
		algs := []string{ty}
		if ty == ssh.KeyAlgoRSA {
			algs = []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
		}
		for _, a := range algs {
			if !seen[a] {
				seen[a] = true
				out = append(out, a)
			}
		}
	}
	return out
}

// Trust records key (a KeyLine) as t's key on this device.
func (h *HostKeys) Trust(t Target, key string) error {
	pk, _, _, _, err := ssh.ParseAuthorizedKey([]byte(strings.TrimSpace(key)))
	if err != nil {
		return errors.New("not a public key")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.forgetLocked(t); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(h.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintln(f, knownhosts.Line([]string{knownhosts.Normalize(t.Addr())}, pk))
	return err
}

// Forget removes t from this device's list (not from read-only files).
func (h *HostKeys) Forget(t Target) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.forgetLocked(t)
}

func (h *HostKeys) forgetLocked(t Target) error {
	b, err := os.ReadFile(h.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	want := knownhosts.Normalize(t.Addr())
	var out bytes.Buffer
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := sc.Text()
		if f := strings.Fields(line); len(f) >= 3 && hostsField(f[0], want) {
			continue
		}
		out.WriteString(line + "\n")
	}
	return os.WriteFile(h.path, out.Bytes(), 0o600)
}

// ForgetHost removes entries listed under host (as List shows it).
func (h *HostKeys) ForgetHost(host string) error {
	if strings.TrimSpace(host) == "" {
		return errors.New("no host")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := os.ReadFile(h.path)
	if err != nil {
		return nil
	}
	var out bytes.Buffer
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) >= 3 && f[0] == host {
			continue
		}
		out.WriteString(sc.Text() + "\n")
	}
	return os.WriteFile(h.path, out.Bytes(), 0o600)
}

func hostsField(field, want string) bool {
	for _, h := range strings.Split(field, ",") {
		if h == want {
			return true
		}
	}
	return false
}

// Known is one trusted server on this device.
type Known struct {
	Host        string `json:"host"`
	KeyType     string `json:"type"`
	Fingerprint string `json:"fingerprint"`
}

// List: the servers trusted in this device's own file.
func (h *HostKeys) List() []Known {
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := os.ReadFile(h.path)
	if err != nil {
		return []Known{}
	}
	out := []Known{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 3 || strings.HasPrefix(f[0], "#") {
			continue
		}
		pk, _, _, _, err := ssh.ParseAuthorizedKey([]byte(f[1] + " " + f[2]))
		if err != nil {
			continue
		}
		out = append(out, Known{Host: f[0], KeyType: pk.Type(), Fingerprint: ssh.FingerprintSHA256(pk)})
	}
	return out
}
