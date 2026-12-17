package remote

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Expected signatures were produced by botocore's S3SigV4Auth for the same
// inputs (the reference implementation), so this pins our SigV4 to AWS's.
func TestSigV4MatchesBotocore(t *testing.T) {
	cl, err := NewClient(Creds{Endpoint: "https://acct123.r2.cloudflarestorage.com", Bucket: "vault-bkt",
		AccessKey: "AKIDEXAMPLE", SecretKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY", Region: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	cl.now = func() time.Time { return time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC) }
	put, _ := cl.request(context.Background(), "PUT", "v1/log/abcd/0000000001.ve", nil, []byte("hello"),
		map[string]string{"if-none-match": "*", "content-type": "application/octet-stream"})
	list, _ := cl.request(context.Background(), "GET", "", url.Values{"list-type": {"2"}, "prefix": {"v1/log/"},
		"delimiter": {"/"}, "start-after": {"v1/log/ab/0000000003.ve"}}, nil, nil)
	for _, c := range []struct {
		got, want string
	}{
		{put.Header.Get("Authorization"), "Signature=cc46b08c786057d914bd5a5f61ac2dcde8b1267566f2932e99b38ca77bf93a33"},
		{list.Header.Get("Authorization"), "Signature=47cd46c94a90acc53e4d88e4964ccd08daefb63ccd88c89294e68243269b86db"},
	} {
		if !strings.HasSuffix(c.got, c.want) {
			t.Errorf("signature mismatch:\n got %s\nwant …%s", c.got, c.want)
		}
	}
}
