package cli

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestCleanTags(t *testing.T) {
	got := cleanTags([]string{"#Sam", "+urgent", "urgent", " ", "#", "client/acme"})
	want := []string{"sam", "urgent", "client-acme"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestAddFormTags(t *testing.T) {
	for _, in := range []string{`{"tags":"a, #b c"}`, `{"tags":["a","#b","c"]}`} {
		var f addForm
		if err := json.Unmarshal([]byte(in), &f); err != nil {
			t.Fatal(err)
		}
		if got := cleanTags(f.Tags); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
			t.Fatalf("%s: got %v", in, got)
		}
	}
	var f addForm
	if err := json.Unmarshal([]byte(`{"type":"login","title":"x","fields":[{"k":"user","v":"me"}]}`), &f); err != nil || f.Type != "login" || len(f.Fields) != 1 {
		t.Fatalf("fields/type lost: %+v %v", f, err)
	}
}
