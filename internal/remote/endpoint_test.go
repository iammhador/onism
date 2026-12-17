package remote

import (
	"reflect"
	"testing"
)

func TestEndpointFromAccount(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	const want = "https://" + id + ".r2.cloudflarestorage.com"
	for _, in := range []string{
		id,
		" " + want + " ",
		want + "/",
		want + "/my-bucket",
		"R2_ENDPOINT=" + want,
		"R2_ENDPOINT= " + want,
		"R2_ENDPOINT=\"" + want + "\"",
		id + ".r2.cloudflarestorage.com",
		id + ".r2.cloudflarestorage.com/my-bucket",
		"https://dash.cloudflare.com/" + id + "/r2/overview",
		"https://dash.cloudflare.com/" + id,
		"0123456789ABCDEF0123456789ABCDEF",
	} {
		if got := EndpointFromAccount(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestR2Jurisdictions(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	got := R2Jurisdictions("https://" + id + ".us.r2.cloudflarestorage.com")
	want := []string{"https://" + id + ".r2.cloudflarestorage.com", "https://" + id + ".eu.r2.cloudflarestorage.com"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if R2Jurisdictions("https://s3.example.com") != nil {
		t.Fatal("non-R2 endpoint should have no alternatives")
	}
}
