// Package keys manages the key hierarchy:
//
//	passphrase --Argon2id--> KEK --wraps--> group master key (GMK)
//	GMK --wraps--> one random key per workspace (WK)
//
// A group ("daily", "high") has one passphrase. Each workspace belongs to one
// group and has its own key, so unlocking "daily" never exposes "high".
// Every file here is safe to sync: it holds only ciphertext, a salt and KDF
// parameters. Workspace files are written once and never change, so two
// devices adding workspaces at the same time cannot conflict.
package keys

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"vault/internal/fsutil"
	"vault/internal/vcrypto"
)

var (
	ErrWrongPassphrase = errors.New("wrong passphrase")
	ErrNoGroup         = errors.New("group does not exist")
	nameRe             = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
)

// ValidName reports whether s is usable as a group or workspace name.
func ValidName(s string) bool { return nameRe.MatchString(s) }

type groupFile struct {
	V     int               `json:"v"`
	Group string            `json:"group"`
	KDF   vcrypto.KDFParams `json:"kdf"`
	Nonce []byte            `json:"nonce"`
	GMK   []byte            `json:"gmk"`
	Rev   int               `json:"rev"`
	// Auth is HMAC-SHA256(GMK, the file without auth). It proves the file was
	// written by someone who holds the group key, so a device that is
	// unlocked can tell a real passphrase change from a forged key file
	// uploaded with a leaked bucket token.
	Auth []byte `json:"auth,omitempty"`
}

func (g *groupFile) mac(gmk []byte) []byte {
	c := *g
	c.Auth = nil
	b, _ := json.Marshal(c)
	m := hmac.New(sha256.New, gmk)
	m.Write([]byte("vault/group-auth/v1|"))
	m.Write(b)
	return m.Sum(nil)
}

type wsFile struct {
	V     int    `json:"v"`
	ID    string `json:"id"`
	Group string `json:"group"`
	Nonce []byte `json:"nonce"`
	CT    []byte `json:"ct"`
}

type wsPlain struct {
	Name    string `json:"name"`
	Key     []byte `json:"key"`
	Created int64  `json:"created"`
}

// Workspace is an unwrapped workspace key. Key must not be persisted.
type Workspace struct {
	ID    [16]byte
	Name  string
	Group string
	Key   []byte
}

func (w Workspace) IDHex() string { return hex.EncodeToString(w.ID[:]) }

func groupDir(home, group string) string { return filepath.Join(home, "keys", group) }

func gmkAD(group string) []byte { return []byte("vault/gmk/v1|" + group) }

func wsAD(group, idHex string) []byte { return []byte("vault/ws/v1|" + group + "|" + idHex) }

// Groups lists groups that exist in this vault.
func Groups(home string) []string {
	ents, _ := os.ReadDir(filepath.Join(home, "keys"))
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(home, "keys", e.Name(), "group.json")); err == nil {
				out = append(out, e.Name())
			}
		}
	}
	sort.Strings(out)
	return out
}

// GroupExists reports whether the group has a key file.
func GroupExists(home, group string) bool {
	_, err := os.Stat(filepath.Join(groupDir(home, group), "group.json"))
	return err == nil
}

// CreateGroup creates a new group protected by passphrase and returns its GMK.
func CreateGroup(home, group string, passphrase []byte) ([]byte, error) {
	if !ValidName(group) {
		return nil, fmt.Errorf("invalid group name %q", group)
	}
	if GroupExists(home, group) {
		return nil, fmt.Errorf("group %q already exists", group)
	}
	gmk := vcrypto.Random(vcrypto.KeySize)
	if err := writeGroup(home, group, gmk, passphrase, 1); err != nil {
		return nil, err
	}
	return gmk, nil
}

func writeGroup(home, group string, gmk, passphrase []byte, rev int) error {
	kdf := vcrypto.NewKDFParams()
	kek, err := vcrypto.DeriveKey(passphrase, kdf)
	if err != nil {
		return err
	}
	defer vcrypto.Wipe(kek)
	nonce, ct, err := vcrypto.Seal(kek, gmk, gmkAD(group))
	if err != nil {
		return err
	}
	g := groupFile{V: 1, Group: group, KDF: kdf, Nonce: nonce, GMK: ct, Rev: rev}
	g.Auth = g.mac(gmk)
	b, _ := json.MarshalIndent(g, "", "  ")
	return fsutil.WriteAtomic(filepath.Join(groupDir(home, group), "group.json"), b, 0o600)
}

func parseGroup(b []byte, group string) (*groupFile, error) {
	var g groupFile
	if err := json.Unmarshal(b, &g); err != nil {
		return nil, fmt.Errorf("group %s: corrupt key file: %w", group, err)
	}
	if g.V != 1 || g.Group != group {
		return nil, fmt.Errorf("group %s: unexpected key file", group)
	}
	return &g, nil
}

func readGroupFile(path, group string) (*groupFile, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoGroup
	}
	if err != nil {
		return nil, err
	}
	return parseGroup(b, group)
}

func readGroup(home, group string) (*groupFile, error) {
	return readGroupFile(filepath.Join(groupDir(home, group), "group.json"), group)
}

func (g *groupFile) unwrap(group string, passphrase []byte) ([]byte, error) {
	kek, err := vcrypto.DeriveKey(passphrase, g.KDF)
	if err != nil {
		return nil, err
	}
	defer vcrypto.Wipe(kek)
	gmk, err := vcrypto.Open(kek, g.Nonce, g.GMK, gmkAD(group))
	if err != nil {
		return nil, ErrWrongPassphrase
	}
	return gmk, nil
}

// UnlockGroup derives the KEK from passphrase and unwraps the GMK.
//
// If the passphrase was changed on another device, sync leaves the new key
// file aside as group.pending.json (a device that is locked cannot tell a
// real change from a forged file). When the current file rejects the
// passphrase, the pending one is tried, and it replaces the current file only
// if it yields this group's real key: the key must open an existing
// workspace key file and match the file's auth tag.
func UnlockGroup(home, group string, passphrase []byte) ([]byte, error) {
	g, err := readGroup(home, group)
	if err != nil {
		return nil, err
	}
	gmk, err := g.unwrap(group, passphrase)
	if err == nil {
		ReconcilePending(home, group, gmk)
		return gmk, nil
	}
	if !errors.Is(err, ErrWrongPassphrase) {
		return nil, err
	}
	pb, perr := os.ReadFile(pendingPath(home, group))
	if perr != nil {
		return nil, ErrWrongPassphrase
	}
	pg, perr := parseGroup(pb, group)
	if perr != nil {
		return nil, ErrWrongPassphrase
	}
	pk, perr := pg.unwrap(group, passphrase)
	if perr != nil {
		return nil, ErrWrongPassphrase
	}
	if !hmac.Equal(pg.Auth, pg.mac(pk)) || !opensWorkspaces(home, group, pk) {
		vcrypto.Wipe(pk)
		return nil, ErrWrongPassphrase
	}
	if err := promotePending(home, group, pb); err != nil {
		return nil, err
	}
	return pk, nil
}

func pendingPath(home, group string) string {
	return filepath.Join(groupDir(home, group), "group.pending.json")
}

// HasPending reports whether a passphrase change from another device is
// waiting to be confirmed on this one.
func HasPending(home, group string) bool {
	_, err := os.Stat(pendingPath(home, group))
	return err == nil
}

// SavePending keeps a group key file from the bucket aside until it is
// verified. It is never synced.
func SavePending(home, group string, data []byte) error {
	return fsutil.WriteAtomic(pendingPath(home, group), data, 0o600)
}

func promotePending(home, group string, data []byte) error {
	if err := fsutil.WriteAtomic(filepath.Join(groupDir(home, group), "group.json"), data, 0o600); err != nil {
		return err
	}
	return os.Remove(pendingPath(home, group))
}

// Verdict is what a device holding the group key concludes about a key file.
type Verdict int

const (
	Unknown Verdict = iota // the group is locked here
	Valid                  // written by a holder of this group's key
	Invalid                // not: forged or corrupt
)

// VerifyGroupFile checks a group.json against the unlocked group key.
func VerifyGroupFile(data []byte, group string, gmk []byte) Verdict {
	g, err := parseGroup(data, group)
	if err != nil || len(g.Auth) == 0 || !hmac.Equal(g.Auth, g.mac(gmk)) {
		return Invalid
	}
	return Valid
}

// GroupSigned reports whether a group key file says who wrote it (the first
// ones didn't).
func GroupSigned(data []byte) bool {
	var g groupFile
	return json.Unmarshal(data, &g) == nil && len(g.Auth) > 0
}

// GroupRev returns the rev of a group key file, or 0.
func GroupRev(data []byte) int {
	var g struct {
		Rev int `json:"rev"`
	}
	_ = json.Unmarshal(data, &g)
	return g.Rev
}

// ReconcilePending settles a waiting passphrase change once the group key is
// known: a genuine newer file replaces the current one, anything else is
// dropped.
func ReconcilePending(home, group string, gmk []byte) {
	pb, err := os.ReadFile(pendingPath(home, group))
	if err != nil {
		return
	}
	cur, err := readGroup(home, group)
	if err == nil && VerifyGroupFile(pb, group, gmk) == Valid && GroupRev(pb) > cur.Rev {
		_ = promotePending(home, group, pb)
		return
	}
	_ = os.Remove(pendingPath(home, group))
}

// opensWorkspaces is true when gmk unwraps a workspace key of group, or the
// group has none yet.
func opensWorkspaces(home, group string, gmk []byte) bool {
	files, _ := filepath.Glob(filepath.Join(groupDir(home, group), "ws-*.json"))
	if len(files) == 0 {
		return true
	}
	for _, f := range files {
		if _, err := readWorkspaceFile(f, group, gmk); err == nil {
			return true
		}
	}
	return false
}

// ChangePassphrase rewraps the GMK under a new passphrase. Workspace keys and
// entries are untouched.
func ChangePassphrase(home, group string, gmk, newPassphrase []byte) error {
	g, err := readGroup(home, group)
	if err != nil {
		return err
	}
	return writeGroup(home, group, gmk, newPassphrase, g.Rev+1)
}

// CreateWorkspace makes a new workspace key in group, wrapped by gmk.
func CreateWorkspace(home, group string, gmk []byte, name string) (*Workspace, error) {
	if !ValidName(name) {
		return nil, fmt.Errorf("invalid workspace name %q (use a-z, 0-9, -)", name)
	}
	var w Workspace
	copy(w.ID[:], vcrypto.Random(16))
	w.Name, w.Group, w.Key = name, group, vcrypto.Random(vcrypto.KeySize)
	pt, _ := json.Marshal(wsPlain{Name: name, Key: w.Key, Created: time.Now().Unix()})
	defer vcrypto.Wipe(pt)
	nonce, ct, err := vcrypto.Seal(gmk, pt, wsAD(group, w.IDHex()))
	if err != nil {
		return nil, err
	}
	b, _ := json.MarshalIndent(wsFile{V: 1, ID: w.IDHex(), Group: group, Nonce: nonce, CT: ct}, "", "  ")
	if err := fsutil.WriteNew(filepath.Join(groupDir(home, group), "ws-"+w.IDHex()+".json"), b, 0o600); err != nil {
		return nil, err
	}
	return &w, nil
}

func readWorkspaceFile(path, group string, gmk []byte) (*Workspace, error) {
	n := filepath.Base(path)
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f wsFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", n, err)
	}
	// The file name, the id inside and the AD must all agree.
	if f.V != 1 || f.Group != group || "ws-"+f.ID+".json" != n {
		return nil, fmt.Errorf("%s: unexpected workspace key file", n)
	}
	pt, err := vcrypto.Open(gmk, f.Nonce, f.CT, wsAD(group, f.ID))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", n, err)
	}
	var p wsPlain
	err = json.Unmarshal(pt, &p)
	vcrypto.Wipe(pt)
	if err != nil {
		return nil, err
	}
	idb, err := hex.DecodeString(f.ID)
	if err != nil || len(idb) != 16 {
		return nil, fmt.Errorf("%s: bad id", n)
	}
	var w Workspace
	copy(w.ID[:], idb)
	w.Name, w.Group, w.Key = p.Name, group, p.Key
	return &w, nil
}

func loadAll(home, group string, gmk []byte) ([]Workspace, error) {
	dir := groupDir(home, group)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []Workspace
	var first error
	for _, e := range ents {
		n := e.Name()
		if !strings.HasPrefix(n, "ws-") || !strings.HasSuffix(n, ".json") {
			continue
		}
		w, err := readWorkspaceFile(filepath.Join(dir, n), group, gmk)
		if err != nil {
			// One bad file (pulled from a bucket another vault also uses,
			// or put there by someone with the bucket's token) must not
			// stop every read and write: it is left out, with a warning.
			// If none can be read, the key itself is wrong: that is an error.
			if first == nil {
				first = err
			}
			fmt.Fprintf(os.Stderr, "warning: workspace key file %s can't be read with this vault's key (%v); leaving it out\n", n, err)
			continue
		}
		out = append(out, *w)
	}
	if len(out) == 0 && first != nil {
		return nil, first
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// LoadWorkspaces unwraps every workspace key in group, leaving out retired
// workspaces (see Retire).
func LoadWorkspaces(home, group string, gmk []byte) ([]Workspace, error) {
	all, err := loadAll(home, group, gmk)
	if err != nil {
		return nil, err
	}
	ret := LoadRetirements(home, group, gmk)
	var out []Workspace
	for _, w := range all {
		if _, gone := ret[w.IDHex()]; !gone {
			out = append(out, w)
		}
	}
	return out, nil
}

// ---- rekey -------------------------------------------------------------------

// Retirement records that a workspace was re-keyed: its live items were
// copied into a new workspace (same name, new key) and its key is to be
// destroyed everywhere, so old versions of secrets in the log become
// unreadable even to someone who later learns the passphrase.
//
// It is stored as keys/<group>/retired-<old id>.json, sealed with the GMK,
// written once and synced like workspace key files.
type Retirement struct {
	Old string `json:"-"`
	New string `json:"new"` // id hex of the replacement workspace
	// Frontier is, per device, the highest sequence number up to which the
	// re-keying device had every entry. Extra lists entry ids it also had
	// beyond that. An entry outside both was written after the rekey (or
	// had not synced yet) and is moved over by the device that wrote it.
	Frontier map[string]uint64 `json:"frontier"`
	Extra    []string          `json:"extra,omitempty"`
	// Map takes old entry ids (item heads and appends) to the entry ids of
	// their copies in the new workspace, so later edits keep their history.
	Map map[string]string `json:"map"`
	TS  int64             `json:"ts"`
}

// Covered reports whether the re-keying device had the entry at dev/seq.
func (r *Retirement) Covered(dev string, seq uint64, id string) bool {
	if seq <= r.Frontier[dev] {
		return true
	}
	for _, e := range r.Extra {
		if e == id {
			return true
		}
	}
	return false
}

type retiredFile struct {
	V     int    `json:"v"`
	Old   string `json:"old"`
	Group string `json:"group"`
	Nonce []byte `json:"nonce"`
	CT    []byte `json:"ct"`
}

func retireAD(group, old string) []byte { return []byte("vault/retire/v1|" + group + "|" + old) }

// WriteRetirement stores r for the workspace old in group.
func WriteRetirement(home, group string, gmk []byte, old string, r *Retirement) error {
	pt, _ := json.Marshal(r)
	nonce, ct, err := vcrypto.Seal(gmk, pt, retireAD(group, old))
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(retiredFile{V: 1, Old: old, Group: group, Nonce: nonce, CT: ct}, "", "  ")
	return fsutil.WriteNew(filepath.Join(groupDir(home, group), "retired-"+old+".json"), b, 0o600)
}

// LoadRetirements returns the authentic retirements of group, by old id.
// Files that fail to authenticate (forged in the bucket) are ignored.
func LoadRetirements(home, group string, gmk []byte) map[string]*Retirement {
	out := map[string]*Retirement{}
	files, _ := filepath.Glob(filepath.Join(groupDir(home, group), "retired-*.json"))
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var f retiredFile
		if json.Unmarshal(b, &f) != nil || f.V != 1 || f.Group != group || "retired-"+f.Old+".json" != filepath.Base(path) {
			continue
		}
		pt, err := vcrypto.Open(gmk, f.Nonce, f.CT, retireAD(group, f.Old))
		if err != nil {
			continue
		}
		var r Retirement
		if json.Unmarshal(pt, &r) == nil {
			r.Old = f.Old
			out[f.Old] = &r
		}
	}
	return out
}

// RetiredWorkspace is a retired workspace whose key is still on this device.
type RetiredWorkspace struct {
	Old Workspace
	R   *Retirement
}

// PendingRetirements lists retired workspaces whose key file is still here,
// so the caller can move this device's late entries and then DropKey.
func PendingRetirements(home, group string, gmk []byte) ([]RetiredWorkspace, error) {
	ret := LoadRetirements(home, group, gmk)
	if len(ret) == 0 {
		return nil, nil
	}
	all, err := loadAll(home, group, gmk)
	if err != nil {
		return nil, err
	}
	var out []RetiredWorkspace
	for _, w := range all {
		if r, ok := ret[w.IDHex()]; ok {
			out = append(out, RetiredWorkspace{Old: w, R: r})
		}
	}
	return out, nil
}

// IsRetired reports whether id has an authentic retirement in group.
func IsRetired(home, group string, gmk []byte, id string) bool {
	_, ok := LoadRetirements(home, group, gmk)[id]
	return ok
}

// DropKey deletes a workspace key file from this device.
func DropKey(home, group, id string) error {
	err := os.Remove(filepath.Join(groupDir(home, group), "ws-"+id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
