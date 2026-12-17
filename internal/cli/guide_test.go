package cli

import (
	"os"
	"testing"
)

// The app's Help page and `onism guide` embed a copy of docs/GUIDE.md.
func TestGuideCopyIsCurrent(t *testing.T) {
	src, err := os.ReadFile("../../docs/GUIDE.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(src) != guideText() {
		t.Fatal("internal/serve/web/guide.md is out of date: cp docs/GUIDE.md internal/serve/web/guide.md (make build does it)")
	}
}
