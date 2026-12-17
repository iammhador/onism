package totp

import (
	"encoding/base32"
	"testing"
	"time"
)

// RFC 6238 appendix B: 8 digits, 30 s, one seed per algorithm.
func TestRFC6238(t *testing.T) {
	seeds := map[string]string{
		"SHA1":   "12345678901234567890",
		"SHA256": "12345678901234567890123456789012",
		"SHA512": "1234567890123456789012345678901234567890123456789012345678901234",
	}
	cases := []struct {
		unix int64
		algo string
		want string
	}{
		{59, "SHA1", "94287082"}, {59, "SHA256", "46119246"}, {59, "SHA512", "90693936"},
		{1111111109, "SHA1", "07081804"}, {1111111109, "SHA256", "68084774"}, {1111111109, "SHA512", "25091201"},
		{1234567890, "SHA1", "89005924"}, {1234567890, "SHA256", "91819424"}, {1234567890, "SHA512", "93441116"},
		{20000000000, "SHA1", "65353130"}, {20000000000, "SHA256", "77737706"}, {20000000000, "SHA512", "47863826"},
	}
	for _, c := range cases {
		k := &Key{Secret: []byte(seeds[c.algo]), Digits: 8, Period: 30, Algo: c.algo}
		if got, _ := k.CodeAt(time.Unix(c.unix, 0)); got != c.want {
			t.Errorf("%s @%d: got %s want %s", c.algo, c.unix, got, c.want)
		}
	}
}

func TestParse(t *testing.T) {
	b32 := base32.StdEncoding.EncodeToString([]byte("12345678901234567890")) // GEZDGNBV…
	spaced := "gezd gnbv gy3t qojq gezd gnbv gy3t qojq"
	for _, in := range []string{b32, spaced, "  " + b32 + "  ", "otpauth://totp/ACME:me@x.com?secret=" + b32 + "&issuer=ACME"} {
		k, err := Parse(in)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if string(k.Secret) != "12345678901234567890" || k.Digits != 6 || k.Period != 30 {
			t.Fatalf("%q: %+v", in, k)
		}
		if got, rem := k.CodeAt(time.Unix(59, 0)); got != "287082" || rem != 1 {
			t.Fatalf("%q: code %s rem %d", in, got, rem)
		}
	}
	k, err := Parse("otpauth://totp/x?secret=" + b32 + "&digits=8&period=60&algorithm=sha256")
	if err != nil || k.Digits != 8 || k.Period != 60 || k.Algo != "SHA256" {
		t.Fatalf("params: %+v %v", k, err)
	}
	for _, bad := range []string{"", "hello world!", "otpauth://hotp/x?secret=" + b32, "otpauth://totp/x?secret=" + b32 + "&digits=3", "AAAA"} {
		if _, err := Parse(bad); err == nil {
			t.Fatalf("%q: accepted", bad)
		}
	}
}
