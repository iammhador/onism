package capture

import (
	"testing"
	"time"
)

// A shell hands over "!tomorrow 10:00" as one word when it is in quotes.
func TestQuotedWhen(t *testing.T) {
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.Local)
	want := time.Date(2026, 12, 18, 10, 0, 0, 0, time.Local)
	for _, tokens := range [][]string{
		{"@work", "reminder", "!tomorrow 10:00", "Pay", "rent"},
		{"@work", "reminder", "!tomorrow", "10:00", "Pay", "rent"},
	} {
		p, err := Parse(tokens, now)
		if err != nil || p.Due == nil || !p.Due.Equal(want) || p.Title != "Pay rent" {
			t.Errorf("%q: %+v %v", tokens, p, err)
		}
	}
	if _, err := Parse([]string{"reminder", "!tomorrow nonsense", "x"}, now); err == nil {
		t.Error("a quoted time with other words in it was taken")
	}
}
