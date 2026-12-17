package remote

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/xml"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
)

// FakeS3 is an in-memory stand-in for R2 used by tests and cmd/vault-fakes3.
// It implements exactly what Syncer uses: PUT with If-None-Match/If-Match,
// GET, DELETE, and ListObjectsV2 (prefix, delimiter, start-after). It does not check
// signatures, but rejects requests without an Authorization header.
type FakeS3 struct {
	mu      sync.Mutex
	Objects map[string][]byte // "bucket/key"
	Puts    int
	Locked  string // keys under this prefix can't be replaced (a bucket lock)
}

func NewFakeS3() *FakeS3 { return &FakeS3{Objects: map[string][]byte{}} }

func etag(b []byte) string { h := md5.Sum(b); return `"` + hex.EncodeToString(h[:]) + `"` }

func (f *FakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
		http.Error(w, "unsigned", http.StatusForbidden)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/")
	bucket, key, _ := strings.Cut(path, "/")
	full := bucket + "/" + key
	switch {
	case r.Method == http.MethodPut:
		cur, exists := f.Objects[full]
		if exists && f.Locked != "" && strings.HasPrefix(key, f.Locked) {
			http.Error(w, "<Error><Code>ObjectLockedByBucketPolicy</Code></Error>", http.StatusConflict)
			return
		}
		if r.Header.Get("If-None-Match") == "*" && exists {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		if m := r.Header.Get("If-Match"); m != "" && (!exists || etag(cur) != m) {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		b, _ := io.ReadAll(r.Body)
		f.Objects[full] = b
		f.Puts++
		w.Header().Set("ETag", etag(b))
	case r.Method == http.MethodDelete:
		delete(f.Objects, full)
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodGet && key != "":
		b, ok := f.Objects[full]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("ETag", etag(b))
		_, _ = w.Write(b)
	case r.Method == http.MethodGet:
		q := r.URL.Query()
		pfx, delim, after := q.Get("prefix"), q.Get("delimiter"), q.Get("start-after")
		var keys []string
		for k := range f.Objects {
			if strings.HasPrefix(k, bucket+"/") {
				keys = append(keys, strings.TrimPrefix(k, bucket+"/"))
			}
		}
		sort.Strings(keys)
		var res listResult
		seen := map[string]bool{}
		for _, k := range keys {
			if !strings.HasPrefix(k, pfx) || (after != "" && k <= after) {
				continue
			}
			if delim != "" {
				if i := strings.Index(k[len(pfx):], delim); i >= 0 {
					cp := k[:len(pfx)+i+len(delim)]
					if !seen[cp] {
						seen[cp] = true
						res.CommonPrefixes = append(res.CommonPrefixes, struct {
							Prefix string `xml:"Prefix"`
						}{cp})
					}
					continue
				}
			}
			b := f.Objects[bucket+"/"+k]
			res.Contents = append(res.Contents, struct {
				Key  string `xml:"Key"`
				ETag string `xml:"ETag"`
				Size int64  `xml:"Size"`
			}{k, etag(b), int64(len(b))})
		}
		w.Header().Set("Content-Type", "application/xml")
		out, _ := xml.Marshal(struct {
			XMLName xml.Name `xml:"ListBucketResult"`
			listResult
		}{listResult: res})
		_, _ = w.Write(out)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
