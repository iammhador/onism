package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A big text file imported as a note (Settings → Import → text) makes an entry
// over 16 MiB: restore skips it without a word.
func TestRegress_BigImportedNoteIsNotRestored(t *testing.T) {
	base := zzEnv(t)
	z := zzNew(t, base, "v", time.Hour)
	z.init()
	z.must("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "personal", "title": "small note"}})
	line := []byte("line of an exported chat <b>with</b> markup & \"quotes\"\n")
	big := bytes.Repeat(line, (17<<20)/len(line)+1) // 17 MB of text
	code, res, raw := z.do("POST", "/api/import?kind=text&where=personal&name=export.txt", big)
	t.Logf("import %d MB: HTTP %d %s", len(big)>>20, code, raw)
	if code != 200 || res["added"].(float64) != 1 {
		t.Skip("import refused it")
	}
	var biggest int64
	_ = filepath.WalkDir(filepath.Join(z.home, "log"), func(p string, d os.DirEntry, err error) error {
		if fi, e := os.Stat(p); e == nil && !fi.IsDir() && fi.Size() > biggest {
			biggest = fi.Size()
		}
		return nil
	})
	t.Logf("largest entry file: %d MB (sync pull and restore both skip anything over 16 MB)", biggest>>20)
	bk := z.must("POST", "/api/backups", map[string]any{"action": "now"})
	t.Logf("backup: %v", bk["name"])
	path := filepath.Join(z.a.backupDir(), bk["name"].(string))

	fresh := zzNew(t, base, "fresh", time.Hour)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	code, r2, raw := fresh.do("POST", "/api/backups/upload", data)
	t.Logf("restore on a new device: HTTP %d %s", code, raw)
	fresh.must("POST", "/api/unlock", map[string]any{"passphrase": zzPass})
	items := fresh.must("GET", "/api/items", nil)["items"].([]any)
	t.Logf("items after restore: %d (the vault had 2); skipped reported: %v", len(items), r2["skipped"])
	if len(items) != 2 {
		t.Errorf("the imported note is missing after restore and nothing said so")
	}
}
