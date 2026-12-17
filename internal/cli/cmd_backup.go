package cli

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"vault/internal/blob"
	"vault/internal/config"
	"vault/internal/entry"
	"vault/internal/fsutil"
	"vault/internal/keys"
	"vault/internal/remote"
	"vault/internal/store"
)

// ---- rekey -------------------------------------------------------------------

func (a *App) cmdRekey(args []string) error {
	fs, err := parseFlags(args, []string{"yes"}, nil, map[string]string{"-y": "yes"})
	if err != nil {
		return err
	}
	if len(fs.rest) != 1 {
		return fail(exitUsage, "usage: onism rekey <workspace>   (e.g. onism rekey @acme)")
	}
	if _, err := a.store(); err != nil {
		return err
	}
	// Start from everything the other devices have pushed, so as little as
	// possible has to be moved over later.
	if a.remoteConfigured() {
		if _, err := a.doSync(remote.Both, true, 2*time.Minute); err != nil {
			a.warn("sync before rekey failed (%v); entries not yet synced will be moved over by the devices that wrote them", err)
		}
	}
	wsName, _ := a.Cfg.Resolve(strings.TrimPrefix(fs.rest[0], "@"))
	wss, locked, err := a.workspaces(true)
	if err != nil {
		return err
	}
	w := findWS(wss, wsName)
	if w == nil {
		msg := fmt.Sprintf("no workspace %q", wsName)
		if len(locked) > 0 {
			msg += fmt.Sprintf(" (locked groups: %s; onism unlock %s)", strings.Join(locked, ", "), locked[0])
		}
		return fail(exitUsage, "%s", msg)
	}
	gmk, err := a.gmk(w.Group, true)
	if err != nil {
		return err
	}
	if !fs.b["yes"] {
		fmt.Fprintf(a.out, `Re-key %s:
  · its current items are copied under a new key
  · the old key is destroyed here, in the bucket, and on each other device
    at its next unlock, so old versions of passwords can't be read any more
  · backups made before now still hold the old key: replace them afterwards
`, w.Name)
		if !a.interactive() {
			return fail(exitNeedsTerminal, "confirm in a terminal, or pass --yes")
		}
		if !a.confirm("Continue?") {
			return fail(exitErr, "cancelled")
		}
	}
	neu, err := keys.CreateWorkspace(a.Home, w.Group, gmk, w.Name)
	if err != nil {
		return err
	}
	r, items, err := a.st.Rekey(*w, *neu)
	if err != nil {
		// Don't leave two workspaces with one name behind.
		_ = keys.DropKey(a.Home, w.Group, neu.IDHex())
		return fmt.Errorf("rekey: %w", err)
	}
	if _, err := blob.Rekey(a.Home, *w, *neu); err != nil {
		_ = keys.DropKey(a.Home, w.Group, neu.IDHex())
		return fmt.Errorf("rekey attachments: %w", err)
	}
	if err := keys.WriteRetirement(a.Home, w.Group, gmk, w.IDHex(), r); err != nil {
		return err
	}
	if err := keys.DropKey(a.Home, w.Group, w.IDHex()); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "re-keyed %s · %d items copied · old key destroyed on this device\n", w.Name, items)
	if a.remoteConfigured() {
		if _, err := a.doSync(remote.Both, true, 2*time.Minute); err != nil {
			a.warn("sync failed (%v); run `onism sync` to remove the old key from the bucket", err)
		} else {
			fmt.Fprintln(a.out, "bucket updated · old key deleted there")
		}
	}
	fmt.Fprintln(a.out, "Other devices finish at their next unlock. Make a fresh backup: onism export")
	return nil
}

// ---- export / import -----------------------------------------------------------

const backupManifest = "vault/vault-backup.json"

var (
	backupKeyRe  = regexp.MustCompile(`^vault/keys/([a-z0-9][a-z0-9-]{0,31})/(group\.json|ws-[0-9a-f]{32}\.json|retired-[0-9a-f]{32}\.json)$`)
	backupLogRe  = regexp.MustCompile(`^vault/log/([0-9a-f]{16})/([0-9]{10}\.ve)$`)
	backupFileRe = regexp.MustCompile(`^vault/files/([0-9a-f]{32})/([0-9a-f]{32})\.vf$`)
)

type manifest struct {
	V       int       `json:"v"`
	Created time.Time `json:"created"`
	Device  string    `json:"device"`
	Entries int       `json:"entries"`
	Keys    int       `json:"keys"`
}

// backupFiles lists what a backup holds: the synced key files and every log
// entry. Device-local files (sync credentials, the web app token, device id)
// are left out. Everything listed is ciphertext.
func (a *App) backupFiles() (map[string]string, int, int, error) {
	files := map[string]string{} // archive name -> local path
	nk, ne := 0, 0
	err := filepath.WalkDir(a.Home, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(a.Home, p)
		name := "vault/" + filepath.ToSlash(rel)
		switch {
		case backupKeyRe.MatchString(name):
			nk++
		case backupLogRe.MatchString(name):
			ne++
		case backupFileRe.MatchString(name):
		default:
			return nil
		}
		files[name] = p
		return nil
	})
	return files, nk, ne, err
}

func (a *App) cmdExport(args []string) error {
	fs, err := parseFlags(args, []string{"auto", "quiet"}, []string{"keep"}, map[string]string{"-q": "quiet"})
	if err != nil {
		return err
	}
	if fs.b["auto"] {
		keep := keepBackups()
		if k, err := strconv.Atoi(fs.v["keep"]); err == nil && k > 0 {
			keep = k
		}
		made, path, err := a.autoBackup(keep)
		if err != nil {
			return err
		}
		if !fs.b["quiet"] {
			if made {
				fmt.Fprintf(a.out, "backup %s\n", path)
			} else {
				fmt.Fprintln(a.out, "today's backup is already there")
			}
		}
		return nil
	}
	name := "vault-backup-" + a.now().Format("2006-01-02-1504") + ".tar.gz"
	out := name
	if len(fs.rest) > 0 {
		out = fs.rest[0]
		if fi, err := os.Stat(out); err == nil && fi.IsDir() {
			out = filepath.Join(out, name)
		}
	}
	ne, nk, err := a.writeBackup(out)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "backup %s · %d entries · %d key files\n", out, ne, nk)
	fmt.Fprintln(a.out, a.sty.dim("Everything in it is encrypted and still needs your passphrase(s). Keep it off the bucket, e.g. on a USB stick."))
	return nil
}

// writeBackup writes a backup archive to out (which must not exist).
func (a *App) writeBackup(out string) (entries, keyFiles int, err error) {
	st, err := a.store()
	if err != nil {
		return 0, 0, err
	}
	files, nk, ne, err := a.backupFiles()
	if err != nil {
		return 0, 0, err
	}
	if nk == 0 {
		return 0, 0, store.ErrNotInitialized
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		return 0, 0, err
	}
	tmp := out + ".part"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 0, 0, err
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(tmp)
		}
	}()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	add := func(name string, data []byte) error {
		hdr := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), ModTime: a.now(), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err := tw.Write(data)
		return err
	}
	m, _ := json.MarshalIndent(manifest{V: 1, Created: a.now(), Device: st.DeviceHex(), Entries: ne, Keys: nk}, "", "  ")
	if err := add(backupManifest, m); err != nil {
		return 0, 0, err
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		data, err := os.ReadFile(files[name])
		if err != nil {
			return 0, 0, err
		}
		if err := add(name, data); err != nil {
			return 0, 0, err
		}
	}
	if err := tw.Close(); err != nil {
		return 0, 0, err
	}
	if err := gz.Close(); err != nil {
		return 0, 0, err
	}
	if err := f.Sync(); err != nil {
		return 0, 0, err
	}
	if err := f.Close(); err != nil {
		return 0, 0, err
	}
	if _, err := os.Stat(out); err == nil {
		return 0, 0, fmt.Errorf("%s already exists", out)
	}
	if err := os.Rename(tmp, out); err != nil {
		return 0, 0, err
	}
	ok = true
	return ne, nk, nil
}

// backupDir holds the automatic backups: next to the data folder, so
// deleting one doesn't delete the other.
func (a *App) backupDir() string {
	return filepath.Join(filepath.Dir(filepath.Clean(a.Home)), filepath.Base(filepath.Clean(a.Home))+"-backups")
}

var autoBackupRe = regexp.MustCompile(`^onism-(\d{4}-\d{2}-\d{2})-(\d{4})\.tar\.gz$`)

type backupInfo struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Created string `json:"created"`
}

// listBackups lists the backups in backupDir, newest first.
func (a *App) listBackups() []backupInfo {
	ents, _ := os.ReadDir(a.backupDir())
	var out []backupInfo
	for _, e := range ents {
		if e.IsDir() || !autoBackupRe.MatchString(e.Name()) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, backupInfo{Name: e.Name(), Size: fi.Size(), Created: fi.ModTime().Format(time.RFC3339)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out
}

// newBackup writes a backup into backupDir now and keeps the newest keep.
func (a *App) newBackup(keep int) (string, error) {
	name := "onism-" + a.now().Format("2006-01-02-1504") + ".tar.gz"
	path := filepath.Join(a.backupDir(), name)
	if _, err := os.Stat(path); err == nil {
		return path, nil // one this minute already
	}
	if _, _, err := a.writeBackup(path); err != nil {
		return "", err
	}
	a.pruneBackups(keep)
	return path, nil
}

// autoBackup makes today's backup if there isn't one yet.
func (a *App) autoBackup(keep int) (bool, string, error) {
	today := a.now().Format("2006-01-02")
	for _, b := range a.listBackups() {
		if m := autoBackupRe.FindStringSubmatch(b.Name); m != nil && m[1] == today {
			return false, filepath.Join(a.backupDir(), b.Name), nil
		}
	}
	p, err := a.newBackup(keep)
	return err == nil, p, err
}

func (a *App) pruneBackups(keep int) {
	for i, b := range a.listBackups() {
		if i >= keep {
			_ = os.Remove(filepath.Join(a.backupDir(), b.Name))
		}
	}
}

func (a *App) cmdImport(args []string) error {
	if len(args) != 1 {
		return fail(exitUsage, "usage: onism import <backup.tar.gz>")
	}
	fresh := len(keys.Groups(a.Home)) == 0
	f, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer f.Close()
	ne, nk, skipped, err := a.importBackup(f)
	if err != nil {
		if errors.Is(err, errNotBackup) {
			return fail(exitErr, "%s is not an ONISM backup", args[0])
		}
		return err
	}
	fmt.Fprintf(a.out, "imported %d entries · %d key files", ne, nk)
	if skipped > 0 {
		fmt.Fprintf(a.out, " · skipped %d unexpected files", skipped)
	}
	fmt.Fprintln(a.out)
	if fresh {
		if _, _, err := config.WriteDefault(); err != nil {
			a.warn("could not write the config: %v", err)
		}
		fmt.Fprintf(a.out, "Restored as a new device (%s). Next: onism unlock, then onism remote set to connect the bucket (missing entries are uploaded on the first full sync).\n", a.st.DeviceHex())
	}
	return nil
}

var (
	errNotBackup   = errors.New("not an ONISM backup")
	errOtherBackup = errors.New("this backup is from another ONISM, with its own passphrase, so nothing in it could be read here. Restore it on a device where ONISM isn't set up yet")
)

// otherVault reports whether a backup belongs to another vault than the one
// here: its key files would be left out and its entries stay unreadable.
func (a *App) otherVault(r io.Reader) (bool, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return false, errNotBackup
	}
	groups, ids := map[string][]byte{}, map[string]map[string]bool{}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return false, fmt.Errorf("reading backup: %w", err)
		}
		m := backupKeyRe.FindStringSubmatch(hdr.Name)
		if m == nil || hdr.Typeflag != tar.TypeReg || hdr.Size > 16<<20 {
			continue
		}
		if m[2] == "group.json" {
			if groups[m[1]], err = io.ReadAll(io.LimitReader(tr, hdr.Size)); err != nil {
				return false, fmt.Errorf("reading backup: %w", err)
			}
			continue
		}
		if ids[m[1]] == nil {
			ids[m[1]] = map[string]bool{}
		}
		ids[m[1]][wsFileID(m[2])] = true
	}
	for group, data := range groups {
		if !keys.GroupExists(a.Home, group) {
			continue
		}
		if gmk := a.peekGMK(group); gmk != nil && keys.GroupSigned(data) {
			if keys.VerifyGroupFile(data, group, gmk) == keys.Invalid {
				return true, nil
			}
			continue
		}
		// Locked: two copies of one vault have a workspace in common, at
		// least a retired one.
		ents, err := os.ReadDir(filepath.Join(a.Home, "keys", group))
		if err != nil {
			return false, err
		}
		same := len(ids[group]) == 0
		for _, e := range ents {
			same = same || ids[group][wsFileID(e.Name())]
		}
		if !same {
			return true, nil
		}
	}
	return false, nil
}

// wsFileID is the workspace id in the name of a key file (ws-ID.json or
// retired-ID.json).
func wsFileID(name string) string {
	_, id, _ := strings.Cut(strings.TrimSuffix(name, ".json"), "-")
	return id
}

// seekable gives r itself if it can be read twice, else a copy of it on disk.
func (a *App) seekable(r io.Reader) (io.ReadSeeker, func(), error) {
	if s, ok := r.(io.ReadSeeker); ok {
		return s, func() {}, nil
	}
	f, err := os.CreateTemp(a.Home, "restore-*.part")
	if err != nil {
		return nil, nil, err
	}
	done := func() { f.Close(); os.Remove(f.Name()) }
	if _, err = io.Copy(f, r); err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		done()
		return nil, nil, err
	}
	return f, done, nil
}

// importBackup merges a backup archive into this device: key files and
// entries that are missing here are added; nothing here is replaced, so a
// restore can never undo later changes.
func (a *App) importBackup(r io.Reader) (ne, nk, skipped int, err error) {
	if len(keys.Groups(a.Home)) > 0 {
		s, done, err := a.seekable(r)
		if err != nil {
			return 0, 0, 0, err
		}
		defer done()
		other, err := a.otherVault(s)
		if err == nil && other {
			err = errOtherBackup
		}
		if err == nil {
			_, err = s.Seek(0, io.SeekStart)
		}
		if err != nil {
			return 0, 0, 0, err
		}
		r = s
	}
	gz, err := gzip.NewReader(r)
	if err != nil {
		return 0, 0, 0, errNotBackup
	}
	st, err := store.Init(a.Home)
	if err != nil {
		return 0, 0, 0, err
	}
	a.st = st
	tr := tar.NewReader(gz)
	var gotManifest bool
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return ne, nk, skipped, fmt.Errorf("reading backup: %w", err)
		}
		if m := backupFileRe.FindStringSubmatch(hdr.Name); m != nil && hdr.Typeflag == tar.TypeReg && hdr.Size <= 16<<20 {
			data, err := io.ReadAll(io.LimitReader(tr, hdr.Size))
			if err != nil {
				return ne, nk, skipped, err
			}
			if !blob.Valid(data, m[1], m[2]) {
				skipped++
				continue
			}
			if err := fsutil.WriteNew(blob.Path(a.Home, m[1], m[2]), data, 0o600); err != nil && !errors.Is(err, os.ErrExist) {
				return ne, nk, skipped, err
			}
			continue
		}
		if hdr.Typeflag != tar.TypeReg || hdr.Size > 16<<20 {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, hdr.Size))
		if err != nil {
			return ne, nk, skipped, err
		}
		if hdr.Name == backupManifest {
			var m manifest
			gotManifest = json.Unmarshal(data, &m) == nil && m.V == 1
			continue
		}
		if m := backupKeyRe.FindStringSubmatch(hdr.Name); m != nil {
			if !json.Valid(data) {
				skipped++
				continue
			}
			path := filepath.Join(a.Home, "keys", m[1], m[2])
			if m[2] == "group.json" {
				if cur, err := os.ReadFile(path); err == nil {
					// Never replace a working key file; a newer one waits
					// to be confirmed by the passphrase, as after sync.
					if keys.GroupRev(data) > keys.GroupRev(cur) {
						if err := keys.SavePending(a.Home, m[1], data); err != nil {
							return ne, nk, skipped, err
						}
						nk++
					}
					continue
				}
			}
			if err := fsutil.WriteNew(path, data, 0o600); err == nil {
				nk++
			} else if !errors.Is(err, os.ErrExist) {
				return ne, nk, skipped, err
			}
			continue
		}
		if m := backupLogRe.FindStringSubmatch(hdr.Name); m != nil {
			if _, err := entry.PeekWorkspace(data); err != nil {
				skipped++
				continue
			}
			path := filepath.Join(a.Home, "log", m[1], m[2])
			if err := fsutil.WriteNew(path, data, 0o600); err == nil {
				ne++
			} else if !errors.Is(err, os.ErrExist) {
				return ne, nk, skipped, err
			}
			continue
		}
		skipped++
	}
	if !gotManifest {
		return ne, nk, skipped, errNotBackup
	}
	return ne, nk, skipped, nil
}
