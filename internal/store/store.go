// Package store is the local append-only log:
//
//	$VAULT_HOME/device.json                 this device's random id
//	$VAULT_HOME/keys/<group>/...            wrapped keys (package keys)
//	$VAULT_HOME/log/<device-hex>/<seq>.ve   entries, seq zero-padded to 10 digits
//
// The log layout is identical to the R2 layout, so sync is a file copy.
package store

import (
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"vault/internal/entry"
	"vault/internal/fsutil"
	"vault/internal/keys"
	"vault/internal/vcrypto"
)

var ErrNotInitialized = errors.New("vault is not initialized here: run `onism init`")

type Store struct {
	Home   string
	Device [8]byte
}

type deviceFile struct {
	V       int    `json:"v"`
	Device  string `json:"device"`
	Created int64  `json:"created"`
}

// Init creates the vault directory and a new random device id if needed.
func Init(home string) (*Store, error) {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	_ = os.Chmod(home, 0o700)
	if s, err := Open(home); err == nil {
		return s, nil
	}
	var dev [8]byte
	copy(dev[:], vcrypto.Random(8))
	b, _ := json.MarshalIndent(deviceFile{V: 1, Device: hex.EncodeToString(dev[:]), Created: time.Now().Unix()}, "", "  ")
	if err := fsutil.WriteAtomic(filepath.Join(home, "device.json"), b, 0o600); err != nil {
		return nil, err
	}
	return &Store{Home: home, Device: dev}, nil
}

// Open opens an existing vault.
func Open(home string) (*Store, error) {
	b, err := os.ReadFile(filepath.Join(home, "device.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotInitialized
	}
	if err != nil {
		return nil, err
	}
	var d deviceFile
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("device.json: %w", err)
	}
	raw, err := hex.DecodeString(d.Device)
	if err != nil || len(raw) != 8 {
		return nil, errors.New("device.json: bad device id")
	}
	s := &Store{Home: home}
	copy(s.Device[:], raw)
	return s, nil
}

func (s *Store) DeviceHex() string { return hex.EncodeToString(s.Device[:]) }

func (s *Store) logDir(dev [8]byte) string {
	return filepath.Join(s.Home, "log", hex.EncodeToString(dev[:]))
}

// EntryPath is where the entry at pos lives.
func (s *Store) EntryPath(pos entry.Position) string {
	return filepath.Join(s.logDir(pos.Device), fmt.Sprintf("%010d.ve", pos.Seq))
}

func parseSeq(name string) (uint64, bool) {
	if len(name) != 13 || !strings.HasSuffix(name, ".ve") {
		return 0, false
	}
	n, err := strconv.ParseUint(name[:10], 10, 64)
	return n, err == nil && n > 0
}

// Append encrypts p into the next sequence number of this device's log.
func (s *Store) Append(ws keys.Workspace, p *entry.Payload) (entry.Position, error) {
	unlock, err := fsutil.Lock(s.Home)
	if err != nil {
		return entry.Position{}, err
	}
	defer unlock()
	if p.TS == 0 {
		p.TS = time.Now().UnixMilli()
	}
	dir := s.logDir(s.Device)
	var max uint64
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if n, ok := parseSeq(e.Name()); ok && n > max {
			max = n
		}
	}
	pos := entry.Position{Device: s.Device, Seq: max + 1}
	data, err := entry.Encode(ws.ID, ws.Key, pos, p)
	if err != nil {
		return pos, err
	}
	return pos, fsutil.WriteNew(s.EntryPath(pos), data, 0o600)
}

// Entry is one decrypted log entry.
type Entry struct {
	Pos entry.Position
	WS  *keys.Workspace
	P   *entry.Payload
}

// LoadStats reports what Load skipped.
type LoadStats struct {
	Total  int
	Locked int      // entries for workspaces that are not unlocked
	Bad    []string // files that failed to authenticate or parse
}

// Load reads and decrypts every entry belonging to one of wss.
func (s *Store) Load(wss []keys.Workspace) ([]Entry, LoadStats, error) {
	var st LoadStats
	byID := map[[16]byte]*keys.Workspace{}
	for i := range wss {
		byID[wss[i].ID] = &wss[i]
	}
	root := filepath.Join(s.Home, "log")
	devs, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, st, nil
	}
	if err != nil {
		return nil, st, err
	}
	var out []Entry
	for _, d := range devs {
		raw, err := hex.DecodeString(d.Name())
		if !d.IsDir() || err != nil || len(raw) != 8 {
			continue
		}
		var dev [8]byte
		copy(dev[:], raw)
		files, err := os.ReadDir(filepath.Join(root, d.Name()))
		if err != nil {
			return nil, st, err
		}
		for _, f := range files {
			seq, ok := parseSeq(f.Name())
			if !ok {
				continue
			}
			st.Total++
			pos := entry.Position{Device: dev, Seq: seq}
			path := s.EntryPath(pos)
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, st, err
			}
			wsid, err := entry.PeekWorkspace(data)
			if err != nil {
				st.Bad = append(st.Bad, path)
				continue
			}
			ws, ok := byID[wsid]
			if !ok {
				st.Locked++
				continue
			}
			p, err := entry.Decode(data, ws.Key, pos)
			if err != nil {
				st.Bad = append(st.Bad, path)
				continue
			}
			out = append(out, Entry{Pos: pos, WS: ws, P: p})
		}
	}
	return out, st, nil
}

var idEnc = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// NewItemID returns a random 16-character item id.
func NewItemID() string { return idEnc.EncodeToString(vcrypto.Random(10)) }

// DerivedItemID returns a stable id for items that several devices may create
// independently, such as one project's daily log note. Every device computes
// the same id, so the notes merge instead of duplicating.
func DerivedItemID(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return idEnc.EncodeToString(h[:10])
}

// SortEntries orders entries by timestamp, then entry id, for stable output.
func SortEntries(es []Entry) {
	sort.Slice(es, func(i, j int) bool {
		if es[i].P.TS != es[j].P.TS {
			return es[i].P.TS < es[j].P.TS
		}
		return es[i].Pos.ID() < es[j].Pos.ID()
	})
}
