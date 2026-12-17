package cli

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"vault/internal/config"
)

// Backups (Settings → Backups). Automatic: one a day (systemd timer on the
// laptops, the sync job on the phone), the newest backupKeep are kept.
const backupKeep = 14

// keepBackups is how many backups this device keeps: fewer on the phone,
// where storage is tighter (every backup holds every attachment).
func keepBackups() int {
	if appMode() {
		return 5
	}
	return backupKeep
}

func (a *App) apiBackups(r *http.Request, path string, post bool) (any, int, error, bool) {
	switch {
	case path == "backups" && !post:
		return map[string]any{"dir": a.backupDir(), "keep": keepBackups(), "backups": nonNil(a.listBackups())}, 200, nil, true

	case path == "backups" && post:
		var b struct {
			Action string `json:"action"` // "now" | "restore"
			Name   string `json:"name"`
		}
		if err := decode(r, &b); err != nil {
			return nil, 0, err, true
		}
		switch b.Action {
		case "now":
			p, err := a.newBackup(keepBackups())
			if err != nil {
				return nil, 0, err, true
			}
			return map[string]any{"name": filepath.Base(p), "backups": nonNil(a.listBackups())}, 200, nil, true
		case "restore":
			if !autoBackupRe.MatchString(b.Name) {
				return nil, 0, badReq("no such backup"), true
			}
			f, err := os.Open(filepath.Join(a.backupDir(), b.Name))
			if err != nil {
				return nil, 0, badReq("no such backup"), true
			}
			defer f.Close()
			return a.restoreResult(a.importBackup(f))
		}
		return nil, 0, badReq("unknown action"), true

	case path == "backups/upload" && post:
		// The body is a backup file chosen on this device.
		body := http.MaxBytesReader(nil, r.Body, 1<<30)
		fresh := !a.initialized()
		ne, nk, skipped, err := a.importBackup(body)
		if err == nil && fresh {
			_, _, _ = config.WriteDefault()
		}
		return a.restoreResult(ne, nk, skipped, err)

	case path == "backups/file" && !post:
		name := r.URL.Query().Get("name")
		if !autoBackupRe.MatchString(name) || strings.ContainsAny(name, `/\`) {
			return nil, 0, badReq("no such backup"), true
		}
		data, err := os.ReadFile(filepath.Join(a.backupDir(), name))
		if err != nil {
			return nil, 0, badReq("no such backup"), true
		}
		return &rawResp{data: data, ctype: "application/gzip", filename: name}, 200, nil, true
	}
	return nil, 0, nil, false
}

func (a *App) restoreResult(ne, nk, skipped int, err error) (any, int, error, bool) {
	if errors.Is(err, errNotBackup) {
		return nil, 0, badReq("that file is not an ONISM backup"), true
	}
	if errors.Is(err, errOtherBackup) {
		return nil, 0, badReq(err.Error()), true
	}
	if err != nil {
		return nil, 0, err, true
	}
	a.pushInBackground()
	return map[string]any{"entries": ne, "keys": nk, "skipped": skipped}, 200, nil, true
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
