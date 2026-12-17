package remote

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"testing"
)

func TestPlainNetErr(t *testing.T) {
	const r2 = "0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com"
	wrap := func(err error) error { return &url.Error{Op: "Get", URL: "https://" + r2, Err: err} }
	for _, c := range []struct {
		err  error
		host string
		want string
	}{
		// What Cloudflare does with an unknown account id.
		{wrap(&net.OpError{Op: "remote error", Err: tls.AlertError(40)}), r2, "doesn't know this Account ID"},
		{wrap(errors.New("remote error: tls: handshake failure")), r2, "doesn't know this Account ID"},
		{wrap(&net.DNSError{Err: "no such host", Name: r2}), r2, "internet connection"},
		{wrap(&net.DNSError{Err: "no such host", Name: "s3.example.com"}), "s3.example.com", "can't find s3.example.com"},
		{wrap(&net.DNSError{Err: "i/o timeout", IsTimeout: true}), r2, "in time"},
		{wrap(x509.CertificateInvalidError{Reason: x509.Expired}), r2, "clock is wrong"},
	} {
		got := plainNetErr(c.err, c.host)
		if !strings.Contains(got.Error(), c.want) || strings.Contains(got.Error(), "tls") {
			t.Errorf("%v: %q, want %q", c.err, got, c.want)
		}
		if !errors.Is(got, c.err) {
			t.Errorf("%v: the original error is lost", c.err)
		}
	}
	other := fmt.Errorf("something else")
	if plainNetErr(other, r2) != other {
		t.Error("an unknown error should stay as it is")
	}
}

func TestBucketName(t *testing.T) {
	for in, want := range map[string]string{
		" my-bucket ": "my-bucket",
		"my-bucket/":  "my-bucket",
		"https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/my-bucket": "my-bucket",
		"a/b": "a/b",
	} {
		if got := BucketName(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}
