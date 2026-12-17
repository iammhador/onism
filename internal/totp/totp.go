// Package totp makes time-based one-time codes (RFC 6238), the 6-digit
// "2FA codes" of authenticator apps. A key is either the bare base32 secret a
// site shows under its QR code, or the otpauth:// link inside that QR code.
package totp

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Key is a parsed TOTP secret with its settings.
type Key struct {
	Secret []byte
	Digits int    // 6 or 8 (default 6)
	Period int    // seconds (default 30)
	Algo   string // SHA1 (default), SHA256, SHA512
	Issuer string
	Label  string
}

var ErrBadKey = errors.New("not a 2FA key: use the base32 key the site shows, or an otpauth:// link")

// IsField reports whether a field name holds a TOTP key. Both names are
// secret fields (see capture.IsSecretKey); Bitwarden imports use "totp".
func IsField(k string) bool {
	switch strings.ToLower(k) {
	case "totp", "otp":
		return true
	}
	return false
}

// Parse reads a bare base32 secret or an otpauth://totp/… link.
func Parse(s string) (*Key, error) {
	s = strings.TrimSpace(s)
	k := &Key{Digits: 6, Period: 30, Algo: "SHA1"}
	if strings.HasPrefix(strings.ToLower(s), "otpauth://") {
		u, err := url.Parse(s)
		if err != nil {
			return nil, ErrBadKey
		}
		if !strings.EqualFold(u.Host, "totp") {
			return nil, fmt.Errorf("only time-based (totp) codes are supported, not %q", u.Host)
		}
		q := u.Query()
		s = q.Get("secret")
		k.Issuer = q.Get("issuer")
		k.Label = strings.TrimPrefix(u.Path, "/")
		if v := q.Get("digits"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 6 || n > 8 {
				return nil, fmt.Errorf("unsupported digits %q", v)
			}
			k.Digits = n
		}
		if v := q.Get("period"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 3600 {
				return nil, fmt.Errorf("unsupported period %q", v)
			}
			k.Period = n
		}
		if v := q.Get("algorithm"); v != "" {
			k.Algo = strings.ToUpper(v)
			if k.Algo != "SHA1" && k.Algo != "SHA256" && k.Algo != "SHA512" {
				return nil, fmt.Errorf("unsupported algorithm %q", v)
			}
		}
	}
	sec, err := decodeBase32(s)
	if err != nil || len(sec) < 10 {
		return nil, ErrBadKey
	}
	k.Secret = sec
	return k, nil
}

// decodeBase32 accepts the forms sites print: lower case, spaces or dashes
// between groups, with or without padding.
func decodeBase32(s string) ([]byte, error) {
	s = strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "\t", "").Replace(s))
	s = strings.TrimRight(s, "=")
	if s == "" {
		return nil, ErrBadKey
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(s)
}

func (k *Key) hash() func() hash.Hash {
	switch k.Algo {
	case "SHA256":
		return sha256.New
	case "SHA512":
		return sha512.New
	}
	return sha1.New
}

// CodeAt returns the code for time t and the seconds it stays valid.
func (k *Key) CodeAt(t time.Time) (code string, remaining int) {
	period := int64(k.Period)
	unix := t.Unix()
	counter := uint64(unix / period)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	m := hmac.New(k.hash(), k.Secret)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	bin := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	mod := uint32(1)
	for i := 0; i < k.Digits; i++ {
		mod *= 10
	}
	code = fmt.Sprintf("%0*d", k.Digits, bin%mod)
	return code, int(period - unix%period)
}
