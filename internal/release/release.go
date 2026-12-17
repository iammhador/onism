// Package release signs and checks ONISM's downloads. A release carries
// SHA256SUMS (which version, and the checksum of every file) and
// SHA256SUMS.sig, an ed25519 signature over that file.
package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// >>> THE RELEASE KEY <<<
// PublicKey checks every downloaded update: the line `onism-release keygen`
// prints. Empty means no key yet, and then downloaded updates are refused.
const PublicKey = "DgF5aCTAcwFiF3ylD1AKcIVE1p4NR9iZSd3Ih44BIZA="

// TagRe is what a release tag looks like: v3.0.0.
var TagRe = regexp.MustCompile(`^v\d{1,6}\.\d{1,6}\.\d{1,6}$`)

// DefaultKeyPath is where the private key lives, outside every repo.
func DefaultKeyPath() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".local", "share", "onism-release", "key")
}

// NewKey writes a new private key to path (0600, never over an existing
// file) and returns its public key.
func NewKey(path string) (string, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	_, err = fmt.Fprintln(f, base64.StdEncoding.EncodeToString(priv.Seed()))
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return base64.StdEncoding.EncodeToString(pub), err
}

// ReadKey reads a private key, and refuses one other users can read.
func ReadKey(path string) (ed25519.PrivateKey, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s can be read by other users: chmod 600 it", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("%s isn't a release key", path)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// PublicOf is the public key that belongs to a private one.
func PublicOf(k ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey))
}

// Sign returns what goes into the .sig file.
func Sign(k ed25519.PrivateKey, data []byte) []byte {
	return []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(k, data)) + "\n")
}

// Verify checks a .sig file against the data and the public key.
func Verify(pub string, data, sig []byte) error {
	if pub == "" {
		return errors.New("this copy has no release key, so it can't check a download")
	}
	k, err := base64.StdEncoding.DecodeString(pub)
	if err != nil || len(k) != ed25519.PublicKeySize {
		return errors.New("the release key in this copy isn't a key")
	}
	s, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || len(s) != ed25519.SignatureSize || !ed25519.Verify(k, data, s) {
		return errors.New("the signature is wrong: this download wasn't made by ONISM's author")
	}
	return nil
}

// SumsHeader is the first line of SHA256SUMS. It is signed with the rest,
// so an old release can't be handed out again under a newer tag.
// (sha256sum -c skips lines that start with #.)
func SumsHeader(tag string) string { return "# onism " + tag }

// Sum finds a file's checksum in a SHA256SUMS that must be for tag.
func Sum(sums []byte, tag, name string) (string, error) {
	lines := strings.Split(string(sums), "\n")
	if lines[0] != SumsHeader(tag) {
		return "", fmt.Errorf("the checksums aren't for %s", tag)
	}
	for _, l := range lines[1:] {
		f := strings.Fields(l)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name && len(f[0]) == 64 {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("no checksum for %s", name)
}

// CheckSum: does data have this checksum?
func CheckSum(data []byte, want string) error {
	h := sha256.Sum256(data)
	if hex.EncodeToString(h[:]) != want {
		return errors.New("the checksum is wrong: the download is damaged or was changed")
	}
	return nil
}

// maxUnpacked is far above what a release holds (about 15 MB).
var maxUnpacked int64 = 200 << 20

// Names that can't leave the onism/ folder: no "..", no leading dot or slash.
var tarNameRe = regexp.MustCompile(`^onism(/[A-Za-z0-9_-][A-Za-z0-9._-]*)*/?$`)

// Unpack reads the files of a release archive into memory; nothing is
// written. It refuses links, devices and paths outside onism/. The caller
// takes the files it knows by name.
func Unpack(tgz []byte) (map[string][]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(tgz))
	if err != nil {
		return nil, fmt.Errorf("the archive can't be read: %w", err)
	}
	lim := &io.LimitedReader{R: gz, N: maxUnpacked + 1}
	tr := tar.NewReader(lim)
	files := map[string][]byte{}
	for n := 0; ; n++ {
		h, err := tr.Next()
		if lim.N <= 0 || n > 1000 {
			return nil, errors.New("the archive is too big")
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("the archive can't be read: %w", err)
		}
		if !tarNameRe.MatchString(h.Name) {
			return nil, fmt.Errorf("the archive has a file where none belongs: %q", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
		default:
			return nil, fmt.Errorf("the archive has a link or device in it: %q", h.Name)
		}
		if _, twice := files[h.Name]; twice {
			return nil, fmt.Errorf("the archive has %q twice", h.Name)
		}
		b, err := io.ReadAll(tr)
		if lim.N <= 0 {
			return nil, errors.New("the archive is too big")
		}
		if err != nil {
			return nil, fmt.Errorf("the archive can't be read: %w", err)
		}
		files[h.Name] = b
	}
	if len(files["onism/onism"]) == 0 {
		return nil, errors.New("the archive has no onism program in it")
	}
	return files, nil
}
