package remote

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"vault/internal/blob"
	"vault/internal/entry"
	"vault/internal/fsutil"
	"vault/internal/keys"
)

// Remote layout (docs/SPEC.md §6):
//
//	v1/keys/<group>/group.json
//	v1/keys/<group>/ws-<id>.json
//	v1/log/<device-hex>/<seq>.ve
//	v1/files/<workspace-hex>/<blob-hex>.vf   attachments (package blob)
const prefix = "v1/"

var (
	devRe     = regexp.MustCompile(`^[0-9a-f]{16}$`)
	seqRe     = regexp.MustCompile(`^([0-9]{10})\.ve$`)
	etagRe    = regexp.MustCompile(`^[0-9a-f]{32}$`) // the MD5 of a plain upload
	groupRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	wsRe      = regexp.MustCompile(`^ws-([0-9a-f]{32})\.json$`)
	retiredRe = regexp.MustCompile(`^retired-[0-9a-f]{32}\.json$`)
)

// State is the per-device sync bookkeeping in $VAULT_HOME/sync.json.
type State struct {
	Pushed   uint64            `json:"pushed"`
	Seen     map[string]uint64 `json:"seen"`
	LastSync time.Time         `json:"last_sync,omitempty"`
	LastPull time.Time         `json:"last_pull,omitempty"`
	LastErr  string            `json:"last_error,omitempty"`
}

func statePath(home string) string { return filepath.Join(home, "sync.json") }

func LoadState(home string) *State {
	s := &State{Seen: map[string]uint64{}}
	if b, err := os.ReadFile(statePath(home)); err == nil {
		_ = json.Unmarshal(b, s)
	}
	if s.Seen == nil {
		s.Seen = map[string]uint64{}
	}
	return s
}

func (s *State) Save(home string) error {
	b, _ := json.MarshalIndent(s, "", "  ")
	return fsutil.WriteAtomic(statePath(home), b, 0o600)
}

// Result summarises one sync.
type Result struct {
	Pushed int `json:"pushed"`
	Pulled int `json:"pulled"`
	Keys   int `json:"keys"`
	// Restored counts entries put back in the bucket because they were
	// missing there (deleted, or a fresh bucket after a restore).
	Restored int `json:"restored,omitempty"`
	// Warnings are non-fatal problems (e.g. a passphrase changed on two
	// devices at once).
	Warnings []string `json:"warnings,omitempty"`
}

// Mode selects what a sync does.
type Mode int

const (
	Push Mode = 1 << iota
	Pull
	Both = Push | Pull
)

// Syncer copies files between $VAULT_HOME and the bucket.
type Syncer struct {
	Home   string
	Device string // own device hex
	C      *Client
	// Check judges a group key file with the group key, or returns
	// keys.Unknown when that group is locked here. Nil means always Unknown.
	Check func(group string, data []byte) keys.Verdict
	// Retired reports an authentic retirement of workspace id (onism rekey).
	// Nil means none are known.
	Retired func(group, id string) bool
	// Judge checks an entry at a device's position with the workspace keys.
	// Nil means it can't be told.
	Judge func(data []byte, pos entry.Position) Verdict
}

// Verdict says whether an entry was written by this vault.
type Verdict int

const (
	CantTell  Verdict = iota // locked here
	Genuine                  // opens with its workspace's key
	Forged                   // has the id of a workspace here, but doesn't open with its key
	NoSuchKey                // no workspace here has this id, and nothing is locked
)

func (s *Syncer) judge(data []byte, dev string, seq uint64) Verdict {
	raw, err := hex.DecodeString(dev)
	if s.Judge == nil || err != nil || len(raw) != 8 {
		return CantTell
	}
	pos := entry.Position{Seq: seq}
	copy(pos.Device[:], raw)
	return s.Judge(data, pos)
}

// replaces: of two different entries at one position, is a the real one?
// Somebody with the bucket's token can put rubbish where a device will
// write next, or over what it wrote; without this, that device could never
// upload again.
func (s *Syncer) replaces(a, b []byte, dev string, seq uint64) bool {
	if s.judge(a, dev, seq) != Genuine {
		return false
	}
	v := s.judge(b, dev, seq)
	return v == Forged || v == NoSuchKey
}

const forgedWarning = "replaced a forged file in the bucket: somebody has its token. Delete that token at Cloudflare and make a new one"

func (r *Result) warn(w string) {
	for _, x := range r.Warnings {
		if x == w {
			return
		}
	}
	r.Warnings = append(r.Warnings, w)
}

// Run performs one sync under an exclusive, non-blocking lock. If another
// sync is running it returns ErrBusy.
func (s *Syncer) Run(ctx context.Context, mode Mode) (Result, error) {
	var res Result
	unlock, err := fsutil.TryLock(filepath.Join(s.Home, ".sync.lock"))
	if err != nil {
		return res, err
	}
	defer unlock()
	st := LoadState(s.Home)
	err = s.run(ctx, mode, st, &res)
	now := time.Now()
	if err == nil {
		st.LastSync = now
		if mode&Pull != 0 {
			st.LastPull = now
		}
		st.LastErr = ""
	} else {
		st.LastErr = err.Error()
	}
	if serr := st.Save(s.Home); serr != nil && err == nil {
		err = serr
	}
	return res, err
}

func (s *Syncer) run(ctx context.Context, mode Mode, st *State, res *Result) error {
	if err := s.syncKeys(ctx, mode&Push != 0, res); err != nil {
		return fmt.Errorf("keys: %w", err)
	}
	if mode&Push != 0 {
		if err := s.pushLog(ctx, st, res); err != nil {
			return fmt.Errorf("push: %w", err)
		}
	}
	// A full sync also checks that every entry this device has is in the
	// bucket, and puts back any that are missing.
	if mode == Both {
		if err := s.heal(ctx, res); err != nil {
			return fmt.Errorf("heal: %w", err)
		}
	}
	if mode&Pull != 0 {
		if err := s.pullLog(ctx, st, res); err != nil {
			return fmt.Errorf("pull: %w", err)
		}
	}
	if err := s.syncFiles(ctx, mode); err != nil {
		return fmt.Errorf("files: %w", err)
	}
	return nil
}

// syncFiles copies attachments both ways: each is written once, so a file
// is only ever uploaded where the bucket lacks it (If-None-Match) and
// downloaded where this device lacks it.
func (s *Syncer) syncFiles(ctx context.Context, mode Mode) error {
	objs, _, err := s.C.List(ctx, prefix+"files/", "", "")
	if err != nil {
		return err
	}
	remote := map[string]Object{}
	for _, o := range objs {
		rel := strings.TrimPrefix(o.Key, prefix+"files/")
		if blob.NameRe.MatchString(rel) && o.Size <= maxObjectSize {
			remote[rel] = o
		}
	}
	local := map[string]string{}
	root := filepath.Join(s.Home, "files")
	wss, _ := os.ReadDir(root)
	for _, w := range wss {
		files, _ := os.ReadDir(filepath.Join(root, w.Name()))
		for _, f := range files {
			rel := w.Name() + "/" + f.Name()
			if blob.NameRe.MatchString(rel) {
				local[rel] = filepath.Join(root, w.Name(), f.Name())
			}
		}
	}
	if mode&Push != 0 {
		for rel, p := range local {
			if _, ok := remote[rel]; ok {
				continue
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if _, err := s.C.Put(ctx, prefix+"files/"+rel, data, true, ""); err != nil && !errors.Is(err, ErrPrecondition) {
				return err
			}
		}
	}
	if mode&Pull != 0 {
		for rel, o := range remote {
			if _, ok := local[rel]; ok {
				continue
			}
			m := blob.NameRe.FindStringSubmatch(rel)
			data, _, err := s.C.Get(ctx, o.Key)
			if err != nil {
				return err
			}
			if !blob.Valid(data, m[1], m[2]) {
				continue
			}
			if err := fsutil.WriteNew(blob.Path(s.Home, m[1], m[2]), data, 0o600); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
		}
	}
	return nil
}

func seqName(n uint64) string { return fmt.Sprintf("%010d.ve", n) }

// ---- log ---------------------------------------------------------------------

func (s *Syncer) ownSeqs() ([]uint64, error) {
	ents, err := os.ReadDir(filepath.Join(s.Home, "log", s.Device))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []uint64
	for _, e := range ents {
		if m := seqRe.FindStringSubmatch(e.Name()); m != nil {
			n, _ := strconv.ParseUint(m[1], 10, 64)
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}

func (s *Syncer) pushLog(ctx context.Context, st *State, res *Result) error {
	seqs, err := s.ownSeqs()
	if err != nil {
		return err
	}
	for _, n := range seqs {
		if n <= st.Pushed {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.Home, "log", s.Device, seqName(n)))
		if err != nil {
			return err
		}
		key := prefix + "log/" + s.Device + "/" + seqName(n)
		_, err = s.C.Put(ctx, key, data, true, "")
		if errors.Is(err, ErrPrecondition) {
			// 412: something is there already. Normally this device's own
			// upload from a sync that was cut short; but if the bytes
			// differ, another machine writes under this device's id (a
			// copied data folder) and both would lose entries silently.
			there, tag, gerr := s.C.Get(ctx, key)
			if gerr != nil {
				return gerr
			}
			if !bytes.Equal(there, data) {
				if !s.replaces(data, there, s.Device, n) {
					hint := ""
					if s.judge(data, s.Device, n) == CantTell || s.judge(there, s.Device, n) == CantTell {
						hint = ". If that can't be, unlock ONISM and sync again"
					}
					return fmt.Errorf("another computer syncs with this device's id (%s): its data folder was probably copied from this one. Nothing more is uploaded from here until one of them gets a new id (a fresh setup with \"join\")%s", s.Device, hint)
				}
				if _, err := s.C.Put(ctx, key, data, false, tag); err != nil {
					return fmt.Errorf("a forged file is in the way in the bucket and can't be replaced: %w", err)
				}
				res.warn(forgedWarning)
				res.Pushed++
			}
		} else if err != nil {
			return err
		} else {
			res.Pushed++
		}
		st.Pushed = n
	}
	return nil
}

// heal uploads every local entry (any device's) that the bucket lacks.
// Uploads use If-None-Match, so nothing in the bucket is replaced, except a
// file that is certainly forged (see replaces). A forged copy that this
// device took over while it was locked is replaced by the real one.
func (s *Syncer) heal(ctx context.Context, res *Result) error {
	devs, err := os.ReadDir(filepath.Join(s.Home, "log"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, d := range devs {
		if !d.IsDir() || !devRe.MatchString(d.Name()) {
			continue
		}
		dp := prefix + "log/" + d.Name() + "/"
		objs, _, err := s.C.List(ctx, dp, "", "")
		if err != nil {
			return err
		}
		there := map[string]Object{}
		for _, o := range objs {
			there[strings.TrimPrefix(o.Key, dp)] = o
		}
		files, err := os.ReadDir(filepath.Join(s.Home, "log", d.Name()))
		if err != nil {
			return err
		}
		for _, f := range files {
			m := seqRe.FindStringSubmatch(f.Name())
			o, exists := there[f.Name()]
			if m == nil || (exists && s.Judge == nil) {
				continue
			}
			local := filepath.Join(s.Home, "log", d.Name(), f.Name())
			data, err := os.ReadFile(local)
			if err != nil {
				return err
			}
			if exists {
				n, _ := strconv.ParseUint(m[1], 10, 64)
				if err := s.settle(ctx, o, local, data, d.Name(), n, res); err != nil {
					return err
				}
				continue
			}
			if _, err := entry.PeekWorkspace(data); err != nil {
				continue
			}
			if _, err := s.C.Put(ctx, dp+f.Name(), data, true, ""); err != nil && !errors.Is(err, ErrPrecondition) {
				return err
			}
			res.Restored++
		}
	}
	return nil
}

// settle compares an entry that is both here and in the bucket, and where
// only one of the two is genuine, puts it in the place of the other.
func (s *Syncer) settle(ctx context.Context, o Object, local string, data []byte, dev string, seq uint64, res *Result) error {
	if !etagRe.MatchString(o.ETag) || md5hex(data) == o.ETag || o.Size > maxObjectSize {
		return nil
	}
	if s.judge(data, dev, seq) == CantTell {
		return nil // locked: the next sync after an unlock looks again
	}
	theirs, tag, err := s.C.Get(ctx, o.Key)
	if err != nil {
		return err
	}
	switch {
	case s.replaces(data, theirs, dev, seq):
		if _, err := s.C.Put(ctx, o.Key, data, false, tag); err != nil {
			res.warn("a forged file in the bucket can't be replaced (" + err.Error() + "). This device keeps the real one")
			return nil
		}
		res.Restored++
		res.warn(forgedWarning)
	case s.replaces(theirs, data, dev, seq):
		if err := fsutil.WriteAtomic(local, theirs, 0o600); err != nil {
			return err
		}
		res.Pulled++
	}
	return nil
}

func (s *Syncer) pullLog(ctx context.Context, st *State, res *Result) error {
	_, devPrefixes, err := s.C.List(ctx, prefix+"log/", "/", "")
	if err != nil {
		return err
	}
	for _, dp := range devPrefixes {
		dev := strings.TrimSuffix(strings.TrimPrefix(dp, prefix+"log/"), "/")
		if !devRe.MatchString(dev) || dev == s.Device {
			continue
		}
		seen := st.Seen[dev]
		after := ""
		if seen > 0 {
			after = dp + seqName(seen)
		}
		objs, _, err := s.C.List(ctx, dp, "", after)
		if err != nil {
			return err
		}
		next := seen + 1
		for _, o := range objs {
			m := seqRe.FindStringSubmatch(strings.TrimPrefix(o.Key, dp))
			if m == nil || o.Size > maxObjectSize {
				continue
			}
			n, _ := strconv.ParseUint(m[1], 10, 64)
			local := filepath.Join(s.Home, "log", dev, seqName(n))
			if _, err := os.Stat(local); err != nil {
				data, _, err := s.C.Get(ctx, o.Key)
				if err != nil {
					return err
				}
				// Only well-formed entries are stored; authenticity is checked
				// on every read with the workspace key.
				if _, err := entry.PeekWorkspace(data); err != nil {
					continue
				}
				if s.judge(data, dev, n) == Forged {
					res.warn("left out a forged file in the bucket: somebody has its token. Delete that token at Cloudflare and make a new one")
					continue
				}
				if err := fsutil.WriteNew(local, data, 0o600); err != nil && !errors.Is(err, os.ErrExist) {
					return err
				}
				res.Pulled++
			}
			// Advance only across contiguous sequence numbers so a gap is
			// listed again next time.
			if n == next {
				st.Seen[dev] = n
				next++
			}
		}
	}
	return nil
}

// ---- keys ----------------------------------------------------------------------

func md5hex(b []byte) string { h := md5.Sum(b); return hex.EncodeToString(h[:]) }

// keyFile is a synced file under keys/: group.json, ws-<id>.json or
// retired-<id>.json.
type keyFile struct {
	group, name string
}

func (k keyFile) remote() string { return prefix + "keys/" + k.group + "/" + k.name }

func (k keyFile) wsID() string {
	if m := wsRe.FindStringSubmatch(k.name); m != nil {
		return m[1]
	}
	return ""
}

func validKeyName(n string) bool {
	return n == "group.json" || wsRe.MatchString(n) || retiredRe.MatchString(n)
}

func (s *Syncer) localKeyFiles() (map[keyFile]string, error) {
	out := map[keyFile]string{}
	root := filepath.Join(s.Home, "keys")
	groups, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, g := range groups {
		if !g.IsDir() || !groupRe.MatchString(g.Name()) {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, g.Name()))
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if validKeyName(f.Name()) {
				out[keyFile{g.Name(), f.Name()}] = filepath.Join(root, g.Name(), f.Name())
			}
		}
	}
	return out, nil
}

func (s *Syncer) remoteKeyFiles(ctx context.Context) (map[keyFile]Object, error) {
	objs, _, err := s.C.List(ctx, prefix+"keys/", "", "")
	if err != nil {
		return nil, err
	}
	out := map[keyFile]Object{}
	for _, o := range objs {
		parts := strings.Split(strings.TrimPrefix(o.Key, prefix+"keys/"), "/")
		if len(parts) == 2 && groupRe.MatchString(parts[0]) && validKeyName(parts[1]) && o.Size <= maxObjectSize {
			out[keyFile{parts[0], parts[1]}] = o
		}
	}
	return out, nil
}

func (s *Syncer) retired(k keyFile) bool {
	id := k.wsID()
	return id != "" && s.Retired != nil && s.Retired(k.group, id)
}

func (s *Syncer) verdict(group string, data []byte) keys.Verdict {
	if s.Check == nil {
		return keys.Unknown
	}
	return s.Check(group, data)
}

// syncKeys reconciles key files. Workspace and retirement files are written
// once, so they are only ever copied where missing. A retired workspace's key
// is deleted from the bucket by any device that can verify the retirement.
//
// group.json changes when a passphrase changes, so the bucket's copy is
// judged before it is used: a device holding the group key checks its auth
// tag; a locked device only parks a newer copy as group.pending.json, which
// is checked at the next unlock. A forged copy (leaked token) therefore
// never replaces a working key file, and an unlocked device puts the real
// one back.
func (s *Syncer) syncKeys(ctx context.Context, push bool, res *Result) error {
	local, err := s.localKeyFiles()
	if err != nil {
		return err
	}
	remote, err := s.remoteKeyFiles(ctx)
	if err != nil {
		return err
	}
	for k, o := range remote {
		if k.name == "group.json" {
			continue
		}
		if s.retired(k) {
			if push {
				if err := s.C.Delete(ctx, k.remote()); err != nil {
					return err
				}
				res.Keys++
			}
			continue
		}
		if _, have := local[k]; have {
			continue
		}
		data, _, err := s.C.Get(ctx, o.Key)
		if err != nil {
			return err
		}
		if !json.Valid(data) {
			continue
		}
		path := filepath.Join(s.Home, "keys", k.group, k.name)
		if err := fsutil.WriteNew(path, data, 0o600); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		res.Keys++
	}
	if push {
		for k, path := range local {
			if _, there := remote[k]; there || k.name == "group.json" || s.retired(k) {
				continue
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if _, err := s.C.Put(ctx, k.remote(), data, true, ""); err != nil && !errors.Is(err, ErrPrecondition) {
				return err
			}
			res.Keys++
		}
	}
	groups := map[string]bool{}
	for k := range local {
		if k.name == "group.json" {
			groups[k.group] = true
		}
	}
	for k := range remote {
		if k.name == "group.json" {
			groups[k.group] = true
		}
	}
	for g := range groups {
		if err := s.syncGroup(ctx, g, local, remote, push, res); err != nil {
			return err
		}
	}
	return nil
}

func (s *Syncer) syncGroup(ctx context.Context, g string, local map[keyFile]string, remote map[keyFile]Object, push bool, res *Result) error {
	k := keyFile{g, "group.json"}
	lpath, haveL := local[k]
	ro, haveR := remote[k]
	switch {
	case !haveL && haveR: // joining: take the bucket's
		data, _, err := s.C.Get(ctx, ro.Key)
		if err != nil {
			return err
		}
		if !json.Valid(data) {
			return nil
		}
		path := filepath.Join(s.Home, "keys", g, "group.json")
		if err := fsutil.WriteNew(path, data, 0o600); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		res.Keys++
		return nil
	case haveL && !haveR:
		if !push {
			return nil
		}
		data, err := os.ReadFile(lpath)
		if err != nil {
			return err
		}
		if _, err := s.C.Put(ctx, k.remote(), data, true, ""); err != nil && !errors.Is(err, ErrPrecondition) {
			return err
		}
		res.Keys++
		return nil
	}
	ldata, err := os.ReadFile(lpath)
	if err != nil {
		return err
	}
	if md5hex(ldata) == ro.ETag {
		return nil
	}
	rdata, etag, err := s.C.Get(ctx, ro.Key)
	if err != nil {
		return err
	}
	if md5hex(ldata) == md5hex(rdata) {
		return nil
	}
	lr, rr := keys.GroupRev(ldata), keys.GroupRev(rdata)
	pushOurs := func() error {
		if !push {
			return nil
		}
		if _, err := s.C.Put(ctx, k.remote(), ldata, false, etag); err != nil && !errors.Is(err, ErrPrecondition) {
			return err
		}
		res.Keys++
		return nil
	}
	switch s.verdict(g, rdata) {
	case keys.Invalid:
		res.Warnings = append(res.Warnings, fmt.Sprintf("the bucket's key file for %q was not written by you (forged or corrupt); keeping yours", g))
		return pushOurs()
	case keys.Valid:
		if rr < lr {
			return pushOurs()
		}
		if rr == lr {
			res.Warnings = append(res.Warnings, "passphrase was changed on two devices at once; keeping the bucket's version")
		}
		if err := fsutil.WriteAtomic(lpath, rdata, 0o600); err != nil {
			return err
		}
		_ = os.Remove(filepath.Join(s.Home, "keys", g, "group.pending.json"))
		res.Keys++
		return nil
	}
	// Locked here: cannot judge the bucket's copy.
	if rr < lr {
		return pushOurs()
	}
	if rr == lr {
		res.Warnings = append(res.Warnings, "passphrase was changed on two devices at once; unlock to settle it")
	}
	if err := keys.SavePending(s.Home, g, rdata); err != nil {
		return err
	}
	res.Keys++
	return nil
}

// Check verifies credentials by listing the bucket.
func (c *Client) Check(ctx context.Context) error {
	_, _, err := c.List(ctx, prefix+"keys/", "", "")
	return err
}
