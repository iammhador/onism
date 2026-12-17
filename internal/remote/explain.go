package remote

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"vault/internal/vcrypto"
)

// What goes wrong when connecting a bucket, in words that say what to do.
// The original error stays reachable with errors.Is and errors.As.

// ErrReadOnly: the token can read the bucket but not change it.
var ErrReadOnly = errors.New("this token can only read the bucket. Create a new token with the permission Object Read & Write, and use its two keys")

type plainErr struct {
	msg string
	err error
}

func (e *plainErr) Error() string { return e.msg }
func (e *plainErr) Unwrap() error { return e.err }

const clockMsg = "this device's clock is wrong, so Cloudflare refuses it. Turn on automatic date and time, then try again"

// plainNetErr explains a request that got no answer.
func plainNetErr(err error, host string) error {
	r2 := strings.HasSuffix(host, ".r2.cloudflarestorage.com")
	say := func(m string) error { return &plainErr{m, err} }
	var (
		dns     *net.DNSError
		alert   tls.AlertError
		cert    x509.CertificateInvalidError
		timeout interface{ Timeout() bool }
	)
	switch {
	case errors.Is(err, context.Canceled):
		return err
	case errors.As(err, &cert) && cert.Reason == x509.Expired:
		return say(clockMsg)
	// Cloudflare answers a name with an unknown account id by breaking off
	// the TLS handshake.
	case r2 && (errors.As(err, &alert) || strings.Contains(err.Error(), "handshake failure")):
		return say("Cloudflare doesn't know this Account ID. Copy it again: it's 32 letters and numbers, shown on the R2 Overview page under Account Details")
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()):
		return say("no answer from " + host + " in time. Check this device's internet connection and try again")
	case errors.As(err, &dns) && r2:
		return say("can't reach Cloudflare. Check this device's internet connection and try again")
	case errors.As(err, &dns):
		return say("can't find " + host + ". Check the address and this device's internet connection")
	}
	return err
}

// deniedErr is a 401 or 403; it is ErrUnauthorized to errors.Is.
type deniedErr struct {
	msg  string
	code string
}

func (e *deniedErr) Error() string        { return e.msg }
func (e *deniedErr) Is(target error) bool { return target == ErrUnauthorized }

// noAccess: the keys are right, but not for this.
func (e *deniedErr) noAccess() bool { return e.code == "AccessDenied" }

func s3Code(body []byte) (code, message string) {
	var x struct {
		Code    string `xml:"Code"`
		Message string `xml:"Message"`
	}
	_ = xml.Unmarshal(body, &x)
	return x.Code, x.Message
}

func newDenied(resp *http.Response, body []byte, now time.Time) error {
	code, _ := s3Code(body)
	e := &deniedErr{code: code}
	skew := time.Duration(0)
	if t, err := http.ParseTime(resp.Header.Get("Date")); err == nil {
		skew = now.Sub(t).Abs()
	}
	switch {
	case code == "RequestTimeTooSkewed" || code == "ExpiredRequest" || skew > 10*time.Minute:
		e.msg = clockMsg
	case code == "SignatureDoesNotMatch":
		e.msg = "the Secret Access Key doesn't belong to this Access Key ID. Copy both again from the same token; if you can't see the secret any more, create a new token"
	case code == "AccessDenied":
		e.msg = "this token isn't allowed to use this bucket. Check the bucket's name, and that the token is for this bucket with the permission Object Read & Write"
	case code == "NotEntitled":
		e.msg = "R2 isn't turned on in this Cloudflare account yet. Open R2 in the Cloudflare dashboard and turn it on"
	case code == "Unauthorized" || code == "InvalidAccessKeyId" || resp.StatusCode == http.StatusUnauthorized:
		e.msg = "Cloudflare doesn't accept this Access Key ID. Copy it again from the token (not the \"Token value\"), or create a new token in the same account as the bucket"
	default:
		e.msg = ErrUnauthorized.Error()
	}
	return e
}

// R2's own words: "Credential access key has length 40, should be 32".
var keyLengthRe = regexp.MustCompile(`access key has length \d+, should be (\d+)`)

// badRequest explains the mistakes R2 answers with 400 ("" for others).
func badRequest(body []byte) string {
	code, msg := s3Code(body)
	if m := keyLengthRe.FindStringSubmatch(msg); m != nil {
		return "that isn't an Access Key ID: it should be " + m[1] + " letters and numbers. Copy the one called Access Key ID (not the \"Token value\")"
	}
	if code == "InvalidBucketName" {
		return "that isn't a bucket name: use the name from your bucket list (small letters, numbers and hyphens)"
	}
	return ""
}

// BucketName cleans up what people paste for the bucket: its S3 API address
// has the name on the end.
func BucketName(s string) string {
	s = strings.Trim(strings.TrimSpace(s), `"'/`)
	if i := strings.LastIndex(s, "/"); i >= 0 && strings.Contains(s[:i], ".") {
		s = s[i+1:]
	}
	return s
}

// CheckWrite finds out whether the token may change the bucket, without
// leaving anything in it: it deletes an object that was never there.
func (c *Client) CheckWrite(ctx context.Context) error {
	err := c.Delete(ctx, "onism-write-test/"+hex.EncodeToString(vcrypto.Random(16)))
	var d *deniedErr
	if errors.As(err, &d) && d.noAccess() {
		return ErrReadOnly
	}
	return err
}

// GroupFile reads a group's key file from the bucket, or ErrNotFound when
// the bucket has no vault with that group.
func (c *Client) GroupFile(ctx context.Context, group string) ([]byte, error) {
	b, _, err := c.Get(ctx, keyFile{group, "group.json"}.remote())
	return b, err
}
