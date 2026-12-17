package words

import (
	"strings"
	"testing"
)

func TestPassphrase(t *testing.T) {
	all := strings.Fields(list)
	if len(all) != 2048 {
		t.Fatalf("%d words, want 2048", len(all))
	}
	known := map[string]bool{}
	for _, w := range all {
		known[w] = true
	}
	if len(known) != 2048 {
		t.Fatal("the list repeats a word")
	}
	a, b := Passphrase(6), Passphrase(6)
	if a == b {
		t.Fatal("twice the same passphrase")
	}
	f := strings.Split(a, " ")
	if len(f) != 6 {
		t.Fatalf("%q isn't six words", a)
	}
	for _, w := range f {
		if !known[w] {
			t.Fatalf("%q isn't in the list", w)
		}
	}
}
