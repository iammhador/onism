package cli

import (
	"testing"

	"vault/internal/entry"
	"vault/internal/store"
)

func TestSnippetKeepsPlainSymbols(t *testing.T) {
	for in, want := range map[string]string{
		"cost > 500 and a < b":     "cost > 500 and a < b",
		"<b>bold?</b>":             "<b>bold?</b>",
		"**bold** and _it_ `code`": "bold and it code",
		"> quoted line":            "quoted line",
		"snake_case_name stays":    "snake_case_name stays",
	} {
		v := &store.View{Item: entry.Item{Type: "note"}}
		if got := snippet(v, in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}
