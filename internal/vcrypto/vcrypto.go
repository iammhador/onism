// Package vcrypto wraps the only primitives vault uses: Argon2id for turning a
// passphrase into a key, and XChaCha20-Poly1305 for everything that is
// encrypted. Nothing here is invented; it is a thin layer over x/crypto.
package vcrypto

import (
	"crypto/rand"
	"errors"
	"fmt"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

const (
	KeySize   = chacha20poly1305.KeySize    // 32
	NonceSize = chacha20poly1305.NonceSizeX // 24
	SaltSize  = 16
)

// ErrDecrypt is returned for any authentication failure. It never says why:
// wrong key, tampered bytes and mismatched associated data all look the same.
var ErrDecrypt = errors.New("decryption failed")

// KDFParams are stored next to the salt so they can be raised later without
// breaking existing vaults.
type KDFParams struct {
	Alg     string `json:"alg"`
	Time    uint32 `json:"t"`
	MemKiB  uint32 `json:"m"`
	Threads uint8  `json:"p"`
	Salt    []byte `json:"salt"`
}

// DefaultKDF: 128 MiB, 3 passes, 1 lane. Chosen so the phone can unlock too.
// Tests lower it through this variable.
var DefaultKDF = KDFParams{Alg: "argon2id", Time: 3, MemKiB: 128 * 1024, Threads: 1}

// NewKDFParams returns DefaultKDF with a fresh random salt.
func NewKDFParams() KDFParams {
	p := DefaultKDF
	p.Salt = Random(SaltSize)
	return p
}

// DeriveKey runs Argon2id. It refuses parameters weaker than a floor so a
// tampered key file cannot silently downgrade the KDF.
func DeriveKey(passphrase []byte, p KDFParams) ([]byte, error) {
	if p.Alg != "argon2id" {
		return nil, fmt.Errorf("unsupported kdf %q", p.Alg)
	}
	if len(p.Salt) < SaltSize || p.Time < 1 || p.Threads < 1 {
		return nil, errors.New("invalid kdf parameters")
	}
	if p.MemKiB < MinMemKiB {
		return nil, fmt.Errorf("kdf memory %d KiB below floor %d KiB", p.MemKiB, MinMemKiB)
	}
	// And a ceiling: a forged key file must not use up the computer's memory.
	if p.MemKiB > 1<<20 || p.Time > 32 || p.Threads > 16 {
		return nil, errors.New("invalid kdf parameters: too large")
	}
	return argon2.IDKey(passphrase, p.Salt, p.Time, p.MemKiB, p.Threads, KeySize), nil
}

// MinMemKiB is the lowest Argon2 memory accepted when reading a key file.
// Tests lower it together with DefaultKDF.
var MinMemKiB uint32 = 64 * 1024

// Seal encrypts plaintext under key with a fresh random 24-byte nonce.
func Seal(key, plaintext, ad []byte) (nonce, ciphertext []byte, err error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, nil, err
	}
	nonce = Random(NonceSize)
	return nonce, aead.Seal(nil, nonce, plaintext, ad), nil
}

// SealNonce encrypts with a caller-supplied nonce. Callers must pass a fresh
// value from Random(NonceSize); it exists so the nonce can sit inside
// authenticated header bytes.
func SealNonce(key, nonce, plaintext, ad []byte) ([]byte, error) {
	if len(nonce) != NonceSize {
		return nil, errors.New("bad nonce size")
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	return aead.Seal(nil, nonce, plaintext, ad), nil
}

// Open decrypts and authenticates. Any failure is ErrDecrypt.
func Open(key, nonce, ciphertext, ad []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, ErrDecrypt
	}
	if len(nonce) != NonceSize {
		return nil, ErrDecrypt
	}
	pt, err := aead.Open(nil, nonce, ciphertext, ad)
	if err != nil {
		return nil, ErrDecrypt
	}
	return pt, nil
}

// Random returns n bytes from the OS CSPRNG and panics if it is unavailable:
// continuing without randomness would be worse than crashing.
func Random(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("vault: system randomness unavailable: " + err.Error())
	}
	return b
}

// Wipe zeroes a buffer. Go may have copied it elsewhere, so this is hygiene,
// not a guarantee.
func Wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
