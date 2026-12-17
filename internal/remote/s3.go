// Package remote syncs the onism log with an S3-compatible bucket
// (Cloudflare R2). It implements only what sync needs: PUT (conditional),
// GET, DELETE and ListObjectsV2, signed with AWS Signature V4. It has no
// dependencies beyond the standard library.
package remote

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrPrecondition  = errors.New("precondition failed")
	ErrNoBucket      = errors.New("no such bucket: create it in this Cloudflare account (R2 → Create bucket), or check the name and account ID")
	ErrUnauthorized  = errors.New("access denied: check the access key, secret and that the token can read+write this bucket")
	maxObjectSize    = int64(16 << 20)
	emptyPayloadHash = hex.EncodeToString(sha256Sum(nil))
)

// Creds identify the bucket. Endpoint is the account endpoint, e.g.
// https://<account-id>.r2.cloudflarestorage.com.
type Creds struct {
	Endpoint  string `json:"endpoint"`
	Bucket    string `json:"bucket"`
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key"`
	Region    string `json:"region,omitempty"` // "auto" for R2
}

var (
	accountIDRe = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)
	dashRe      = regexp.MustCompile(`^https?://dash\.cloudflare\.com/([0-9a-fA-F]{32})(?:[/?#]|$)`)
)

// EndpointFromAccount turns what people paste for "Account ID" into the
// endpoint URL: the bare id, the S3 API address (with or without https://
// and the bucket name on its end), a line from an env file, or the address
// of the Cloudflare dashboard, which has the id in it.
func EndpointFromAccount(s string) string {
	s = strings.TrimSpace(s)
	// Pasted from an env file: R2_ENDPOINT=https://…
	if i := strings.Index(s, "="); i >= 0 && !strings.Contains(s[:i], "/") {
		s = strings.TrimSpace(s[i+1:])
	}
	s = strings.Trim(s, `"'`)
	if m := dashRe.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	if i := strings.Index(s, ".r2.cloudflarestorage.com"); i > 0 && !strings.Contains(s, "://") {
		s = "https://" + s
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		// Keep only scheme and host: the bucket page in Cloudflare shows the
		// S3 URL with the bucket name on the end.
		if u, err := url.Parse(s); err == nil && u.Host != "" {
			return u.Scheme + "://" + u.Host
		}
		return strings.TrimRight(s, "/")
	}
	if accountIDRe.MatchString(s) {
		s = strings.ToLower(s)
	}
	return "https://" + s + ".r2.cloudflarestorage.com"
}

var r2HostRe = regexp.MustCompile(`^([0-9a-f]{32})(?:\.(eu|us|fedramp))?\.r2\.cloudflarestorage\.com$`)

// R2Jurisdictions returns the same account's endpoints for the other R2
// jurisdictions, or nil when endpoint isn't an R2 one.
func R2Jurisdictions(endpoint string) []string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil
	}
	m := r2HostRe.FindStringSubmatch(u.Host)
	if m == nil {
		return nil
	}
	var out []string
	for _, j := range []string{"", "eu", "us"} {
		if j == m[2] {
			continue
		}
		h := m[1]
		if j != "" {
			h += "." + j
		}
		out = append(out, "https://"+h+".r2.cloudflarestorage.com")
	}
	return out
}

type Client struct {
	c    Creds
	base *url.URL
	HTTP *http.Client
	now  func() time.Time
}

func NewClient(c Creds) (*Client, error) {
	if c.Region == "" {
		c.Region = "auto"
	}
	u, err := url.Parse(c.Endpoint)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("bad endpoint %q", c.Endpoint)
	}
	if u.Scheme != "https" && !strings.HasPrefix(u.Host, "127.0.0.1") && !strings.HasPrefix(u.Host, "localhost") {
		return nil, errors.New("endpoint must use https")
	}
	if c.Bucket == "" || c.AccessKey == "" || c.SecretKey == "" {
		return nil, errors.New("bucket, access key and secret are required")
	}
	return &Client{c: c, base: u, HTTP: httpClient(), now: time.Now}, nil
}

func sha256Sum(b []byte) []byte { h := sha256.Sum256(b); return h[:] }

func hmacSHA256(key []byte, s string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(s))
	return m.Sum(nil)
}

// uriEncode follows the SigV4 rules: unreserved characters stay, everything
// else is %XX; "/" is kept when encodeSlash is false.
func uriEncode(s string, encodeSlash bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// request builds and signs a path-style request: <endpoint>/<bucket>/<key>.
func (cl *Client) request(ctx context.Context, method, key string, query url.Values, body []byte, extra map[string]string) (*http.Request, error) {
	path := "/" + cl.c.Bucket
	if key != "" {
		path += "/" + key
	}
	canonURI := uriEncode(path, false)

	var qs []string
	for k, vs := range query {
		for _, v := range vs {
			qs = append(qs, uriEncode(k, true)+"="+uriEncode(v, true))
		}
	}
	sort.Strings(qs)
	canonQuery := strings.Join(qs, "&")

	u := *cl.base
	u.Path = path
	u.RawPath = canonURI
	u.RawQuery = canonQuery
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	payloadHash := emptyPayloadHash
	if body != nil {
		payloadHash = hex.EncodeToString(sha256Sum(body))
		req.ContentLength = int64(len(body))
	}
	t := cl.now().UTC()
	amzDate := t.Format("20060102T150405Z")
	day := t.Format("20060102")
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)
	for k, v := range extra {
		req.Header.Set(k, v)
	}

	signed := []string{"host", "x-amz-content-sha256", "x-amz-date"}
	for k := range extra {
		signed = append(signed, strings.ToLower(k))
	}
	sort.Strings(signed)
	var ch strings.Builder
	for _, h := range signed {
		v := req.Header.Get(h)
		if h == "host" {
			v = u.Host
		}
		ch.WriteString(h + ":" + strings.TrimSpace(v) + "\n")
	}
	canonical := strings.Join([]string{method, canonURI, canonQuery, ch.String(), strings.Join(signed, ";"), payloadHash}, "\n")
	scope := day + "/" + cl.c.Region + "/s3/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(sha256Sum([]byte(canonical)))
	k := hmacSHA256([]byte("AWS4"+cl.c.SecretKey), day)
	k = hmacSHA256(k, cl.c.Region)
	k = hmacSHA256(k, "s3")
	k = hmacSHA256(k, "aws4_request")
	sig := hex.EncodeToString(hmacSHA256(k, toSign))
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		cl.c.AccessKey, scope, strings.Join(signed, ";"), sig))
	return req, nil
}

func (cl *Client) do(req *http.Request) (*http.Response, []byte, error) {
	resp, err := cl.HTTP.Do(req)
	if err != nil {
		return nil, nil, plainNetErr(err, cl.base.Hostname())
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxObjectSize+1))
	if err != nil {
		return resp, nil, err
	}
	if int64(len(b)) > maxObjectSize {
		return resp, nil, errors.New("object too large")
	}
	switch resp.StatusCode {
	case 200, 201, 204:
		return resp, b, nil
	case 404:
		if bytes.Contains(b, []byte("<Code>NoSuchBucket</Code>")) {
			return resp, b, ErrNoBucket
		}
		return resp, b, ErrNotFound
	case 412:
		return resp, b, ErrPrecondition
	case 401, 403:
		return resp, b, newDenied(resp, b, cl.now())
	}
	if resp.StatusCode == 400 {
		if why := badRequest(b); why != "" {
			return resp, b, errors.New(why)
		}
	}
	msg := strings.TrimSpace(string(b))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return resp, b, fmt.Errorf("%s %s: HTTP %d %s", req.Method, req.URL.Path, resp.StatusCode, msg)
}

// Put uploads body. ifNoneMatch makes it fail with ErrPrecondition if the key
// exists; ifMatch (an ETag) makes it fail unless the current object matches.
func (cl *Client) Put(ctx context.Context, key string, body []byte, ifNoneMatch bool, ifMatch string) (string, error) {
	extra := map[string]string{"content-type": "application/octet-stream"}
	if ifNoneMatch {
		extra["if-none-match"] = "*"
	}
	if ifMatch != "" {
		extra["if-match"] = ifMatch
	}
	req, err := cl.request(ctx, http.MethodPut, key, nil, body, extra)
	if err != nil {
		return "", err
	}
	resp, b, err := cl.do(req)
	if err != nil {
		// A bucket lock answers before the precondition does: the object is
		// there and can't be replaced, which is all ifNoneMatch asks about.
		if ifNoneMatch && resp != nil && resp.StatusCode == http.StatusConflict && bytes.Contains(b, []byte("ObjectLockedByBucketPolicy")) {
			return "", ErrPrecondition
		}
		return "", err
	}
	return resp.Header.Get("ETag"), nil
}

// Delete removes key. A missing key is not an error.
func (cl *Client) Delete(ctx context.Context, key string) error {
	req, err := cl.request(ctx, http.MethodDelete, key, nil, nil, nil)
	if err != nil {
		return err
	}
	_, _, err = cl.do(req)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// Get downloads key.
func (cl *Client) Get(ctx context.Context, key string) ([]byte, string, error) {
	req, err := cl.request(ctx, http.MethodGet, key, nil, nil, nil)
	if err != nil {
		return nil, "", err
	}
	resp, b, err := cl.do(req)
	if err != nil {
		return nil, "", err
	}
	return b, resp.Header.Get("ETag"), nil
}

// Object is one list entry.
type Object struct {
	Key  string
	ETag string
	Size int64
}

type listResult struct {
	Contents []struct {
		Key  string `xml:"Key"`
		ETag string `xml:"ETag"`
		Size int64  `xml:"Size"`
	} `xml:"Contents"`
	CommonPrefixes []struct {
		Prefix string `xml:"Prefix"`
	} `xml:"CommonPrefixes"`
	IsTruncated           bool   `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
}

// List runs ListObjectsV2 through every page.
func (cl *Client) List(ctx context.Context, prefix, delimiter, startAfter string) ([]Object, []string, error) {
	var objs []Object
	var prefixes []string
	token := ""
	for page := 0; page < 1000; page++ {
		q := url.Values{"list-type": {"2"}, "prefix": {prefix}, "max-keys": {"1000"}}
		if delimiter != "" {
			q.Set("delimiter", delimiter)
		}
		if startAfter != "" && token == "" {
			q.Set("start-after", startAfter)
		}
		if token != "" {
			q.Set("continuation-token", token)
		}
		req, err := cl.request(ctx, http.MethodGet, "", q, nil, nil)
		if err != nil {
			return nil, nil, err
		}
		_, b, err := cl.do(req)
		if err != nil {
			return nil, nil, err
		}
		var r listResult
		if err := xml.Unmarshal(b, &r); err != nil {
			return nil, nil, fmt.Errorf("list: %w", err)
		}
		for _, c := range r.Contents {
			objs = append(objs, Object{Key: c.Key, ETag: strings.Trim(c.ETag, `"`), Size: c.Size})
		}
		for _, p := range r.CommonPrefixes {
			prefixes = append(prefixes, p.Prefix)
		}
		if !r.IsTruncated || r.NextContinuationToken == "" {
			return objs, prefixes, nil
		}
		token = r.NextContinuationToken
	}
	return nil, nil, errors.New("list: too many pages")
}
