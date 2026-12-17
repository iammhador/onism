package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vault/internal/keys"
)

// A backup opens on a new device. On a device with another vault it is
// refused, because nothing in it could ever be read there.
func TestRestoreOtherVault(t *testing.T) {
	base := t.TempDir()
	one := zzNew(t, base, "one", time.Hour)
	one.must("POST", "/api/setup/init", map[string]any{"passphrase": zzPass})
	one.must("POST", "/api/add", map[string]any{"line": "@personal note from the old phone"})
	name := one.must("POST", "/api/backups", map[string]any{"action": "now"})["name"].(string)
	data, err := os.ReadFile(filepath.Join(one.a.backupDir(), name))
	if err != nil {
		t.Fatal(err)
	}

	two := zzNew(t, base, "two", time.Hour)
	two.must("POST", "/api/setup/init", map[string]any{"passphrase": "a completely different one"})
	for _, locked := range []bool{false, true} {
		if locked {
			two.must("POST", "/api/lock", map[string]any{})
		}
		if other, err := two.a.otherVault(strings.NewReader(string(data))); err != nil || !other {
			t.Errorf("locked %v: other vault = %v, %v", locked, other, err)
		}
		if other, err := one.a.otherVault(strings.NewReader(string(data))); err != nil || other {
			t.Errorf("its own backup: other vault = %v, %v", other, err)
		}
	}
	two.must("POST", "/api/unlock", map[string]any{"passphrase": "a completely different one"})
	if code, _, raw := two.do("POST", "/api/backups/upload", data); code != 400 || !strings.Contains(string(raw), "another ONISM") {
		t.Errorf("restore into another vault: HTTP %d %s", code, raw)
	}
	if left, _ := filepath.Glob(filepath.Join(two.home, "restore-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}

	// The same vault after a new passphrase and a new workspace key.
	gmk := one.a.peekGMK("daily")
	if err := keys.ChangePassphrase(one.home, "daily", gmk, []byte("a newer passphrase here")); err != nil {
		t.Fatal(err)
	}
	if code, _, raw := one.do("POST", "/api/backups/upload", data); code != 200 {
		t.Errorf("an older backup of the same vault: HTTP %d %s", code, raw)
	}

	three := zzNew(t, base, "three", time.Hour)
	if code, _, raw := three.do("POST", "/api/backups/upload", data); code != 200 {
		t.Fatalf("restore on a new device: HTTP %d %s", code, raw)
	}
	three.must("POST", "/api/unlock", map[string]any{"passphrase": zzPass})
	if n := len(three.must("GET", "/api/items", nil)["items"].([]any)); n != 1 {
		t.Errorf("a new device has %d items after the restore, not 1", n)
	}
}

// A reminder made in a terminal is in the list for notifications at once.
func TestRemindNotifies(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	z := zzNew(t, t.TempDir(), "r", time.Hour)
	z.must("POST", "/api/setup/init", map[string]any{"passphrase": zzPass})
	if err := z.a.dispatch([]string{"remind", "+2h", "water", "the", "plants"}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(z.a.agendaPath()); err != nil || !strings.Contains(string(b), "water the plants") {
		t.Errorf("agenda: %s %v", b, err)
	}
}
