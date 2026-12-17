package store

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"vault/internal/entry"
	"vault/internal/keys"
)

// frontier returns, per device, the highest seq up to which this device has
// every entry, plus the ids of entries it has beyond a gap.
func (s *Store) frontier() (map[string]uint64, []string, error) {
	front := map[string]uint64{}
	var extra []string
	root := filepath.Join(s.Home, "log")
	devs, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return front, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	for _, d := range devs {
		raw, err := hex.DecodeString(d.Name())
		if !d.IsDir() || err != nil || len(raw) != 8 {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, d.Name()))
		if err != nil {
			return nil, nil, err
		}
		var seqs []uint64
		for _, f := range files {
			if n, ok := parseSeq(f.Name()); ok {
				seqs = append(seqs, n)
			}
		}
		sort.Slice(seqs, func(i, j int) bool { return seqs[i] < seqs[j] })
		var c uint64
		for _, n := range seqs {
			if n == c+1 {
				c = n
			} else if n > c {
				extra = append(extra, fmt.Sprintf("%s-%d", d.Name(), n))
			}
		}
		front[d.Name()] = c
	}
	return front, extra, nil
}

// TrashWindow is how long deleted items stay restorable (Settings → Trash).
const TrashWindow = 30 * 24 * time.Hour

// Rekey copies the current state of workspace old into neu: one put per
// current version of each live item (conflicts stay conflicts) and one
// append per line not yet folded into a body. Deleted items and superseded
// versions are left behind, which is the point. Timestamps are kept.
//
// The caller then writes the returned retirement and drops old's key.
func (s *Store) Rekey(old, neu keys.Workspace) (*keys.Retirement, int, error) {
	front, extra, err := s.frontier()
	if err != nil {
		return nil, 0, err
	}
	ents, _, err := s.Load([]keys.Workspace{old})
	if err != nil {
		return nil, 0, err
	}
	r := &keys.Retirement{New: neu.IDHex(), Frontier: front, Extra: extra, Map: map[string]string{}, TS: time.Now().UnixMilli()}
	items := 0
	trashFrom := time.Now().Add(-TrashWindow)
	for _, v := range Materialize(ents) {
		if v.Deleted {
			// Keep the trash: an item deleted in the last TrashWindow (and
			// not emptied) is copied as its last version plus the delete,
			// so it can still be restored after a rename.
			if v.Purged || v.Last == nil || v.DeletedAt.Before(trashFrom) {
				continue
			}
			ts := v.DeletedAt.UnixMilli()
			put, err := s.Append(neu, &entry.Payload{Op: entry.OpPut, ItemID: v.ID, TS: ts - 1, Item: v.Last})
			if err != nil {
				return nil, items, err
			}
			del, err := s.Append(neu, &entry.Payload{Op: entry.OpDel, ItemID: v.ID, TS: ts, Prev: []string{put.ID()}})
			if err != nil {
				return nil, items, err
			}
			for _, h := range v.Heads {
				r.Map[h.EntryID] = del.ID()
			}
			continue
		}
		items++
		written := map[string]string{} // head content -> new entry id
		for _, h := range v.Heads {
			k := headKey(h)
			if id, ok := written[k]; ok {
				r.Map[h.EntryID] = id
				continue
			}
			p := &entry.Payload{Op: h.Op, ItemID: v.ID, TS: h.TS, Item: h.Item}
			if h.Op == entry.OpPut && !v.Created.IsZero() {
				p.Created = v.Created.UnixMilli()
			}
			pos, err := s.Append(neu, p)
			if err != nil {
				return nil, items, err
			}
			written[k] = pos.ID()
			r.Map[h.EntryID] = pos.ID()
		}
		for _, a := range v.Appends {
			pos, err := s.Append(neu, &entry.Payload{Op: entry.OpAppend, ItemID: v.ID, TS: a.TS, Text: a.Text})
			if err != nil {
				return nil, items, err
			}
			r.Map[a.EntryID] = pos.ID()
		}
	}
	return r, items, nil
}

// MoveLate copies this device's own entries in a retired workspace that the
// re-keying device did not have into the new workspace, rewriting their
// links to the copies. Every device moves only what it wrote itself, so
// nothing is copied twice. It returns how many entries moved.
func (s *Store) MoveLate(rw keys.RetiredWorkspace, neu keys.Workspace) (int, error) {
	ents, _, err := s.Load([]keys.Workspace{rw.Old})
	if err != nil {
		return 0, err
	}
	var late []Entry
	me := s.DeviceHex()
	for _, e := range ents {
		if e.Pos.Device == s.Device && !rw.R.Covered(me, e.Pos.Seq, e.Pos.ID()) {
			late = append(late, e)
		}
	}
	sort.Slice(late, func(i, j int) bool { return late[i].Pos.Seq < late[j].Pos.Seq })
	idmap := map[string]string{}
	for k, v := range rw.R.Map {
		idmap[k] = v
	}
	remap := func(ids []string) []string {
		var out []string
		for _, id := range ids {
			if n, ok := idmap[id]; ok {
				out = append(out, n)
			}
		}
		return out
	}
	for _, e := range late {
		p := *e.P
		p.Prev = remap(p.Prev)
		p.Absorb = remap(p.Absorb)
		pos, err := s.Append(neu, &p)
		if err != nil {
			return 0, err
		}
		idmap[e.Pos.ID()] = pos.ID()
	}
	return len(late), nil
}
