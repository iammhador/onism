package breach

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestCounts(t *testing.T) {
	// SHA-1("password") = 5BAA61E4C9B93F3F0682250B6CF8331B7EE68FD8
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		if r.Header.Get("Add-Padding") != "true" {
			t.Error("no padding header")
		}
		if strings.HasSuffix(r.URL.Path, "/5BAA6") {
			w.Write([]byte("003D68EB55068C33ACE09247EE4C639306B:3\r\n1E4C9B93F3F0682250B6CF8331B7EE68FD8:9659365\r\nFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF:0\r\n"))
			return
		}
		w.Write([]byte("0000000000000000000000000000000000A:0\r\n"))
	}))
	defer srv.Close()
	old := Endpoint
	Endpoint = srv.URL + "/range/"
	defer func() { Endpoint = old }()

	got, err := Counts(context.Background(), srv.Client(), []string{"password", "x7#Kq!9vLm2$Rt8&wZ", "password"})
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != 9659365 || got[1] != 0 || got[2] != 9659365 {
		t.Fatalf("got %v", got)
	}
	// Only 5-character prefixes are sent, one request per distinct prefix.
	if len(asked) != 2 {
		t.Fatalf("asked %v", asked)
	}
	for _, p := range asked {
		if len(p) != len("/range/")+5 {
			t.Fatalf("sent more than a 5-character prefix: %s", p)
		}
	}
}

func TestCountsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "slow down", 429) }))
	defer srv.Close()
	old := Endpoint
	Endpoint = srv.URL + "/range/"
	defer func() { Endpoint = old }()
	if _, err := Counts(context.Background(), srv.Client(), []string{"a"}); err == nil {
		t.Fatal("no error on 429")
	}
}
