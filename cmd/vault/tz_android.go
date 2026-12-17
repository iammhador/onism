//go:build android

package main

import (
	"os"
	"os/exec"
	"strings"
	"time"

	_ "time/tzdata" // Android's zoneinfo isn't where Go looks; embed it
)

// Go on Android uses UTC unless TZ is set, which would shift every reminder.
// Ask Android for the phone's time zone instead.
func init() {
	name := os.Getenv("TZ")
	if name == "" {
		if out, err := exec.Command("getprop", "persist.sys.timezone").Output(); err == nil {
			name = strings.TrimSpace(string(out))
		}
	}
	if name == "" {
		return
	}
	if loc, err := time.LoadLocation(name); err == nil {
		time.Local = loc
	}
}
