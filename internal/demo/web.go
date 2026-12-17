package demo

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"vault/internal/remote"
)

// internet answers the few web requests that ONISM makes: its bucket, the
// watched websites, a domain's end date and the check for leaked passwords.
// No request leaves the page.
type internet struct {
	w      *World
	bucket http.Handler
}

func (w *World) Internet() http.RoundTripper { return &internet{w, remote.NewFakeS3()} }

func (n *internet) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer r.Body.Close()
	}
	host := strings.ToLower(r.URL.Hostname())
	text := func(code int, s string) (*http.Response, error) {
		return &http.Response{StatusCode: code, Status: http.StatusText(code), Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
			Header: http.Header{}, Body: io.NopCloser(strings.NewReader(s)), Request: r}, nil
	}
	in := func(days int) time.Time { return time.Now().Add(time.Duration(days) * day) }
	switch {
	case strings.HasSuffix(host, ".r2.cloudflarestorage.com"):
		rec := httptest.NewRecorder()
		c := r.Clone(r.Context())
		if c.Body == nil {
			c.Body = http.NoBody
		}
		n.bucket.ServeHTTP(rec, c)
		res := rec.Result()
		res.Request = r
		return res, nil
	case host == "rdap.org":
		for _, s := range n.w.Sites {
			if strings.HasSuffix(s.URL, "/"+strings.TrimPrefix(r.URL.Path, "/domain/")) {
				return text(200, fmt.Sprintf(`{"events":[{"eventAction":"expiration","eventDate":"%s"}]}`, in(s.Domain).UTC().Format(time.RFC3339)))
			}
		}
		return text(404, "")
	case host == "api.pwnedpasswords.com":
		return text(200, "")
	}
	for _, s := range n.w.Sites {
		if strings.TrimPrefix(s.URL, "https://") == host {
			time.Sleep(time.Duration(wave(60, 40, 3)) * time.Millisecond)
			res, _ := text(200, "<h1>"+s.Title+"</h1>")
			res.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{NotAfter: in(s.Cert)}}}
			return res, nil
		}
	}
	return nil, errors.New("the demo doesn't connect to the internet")
}
