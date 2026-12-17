package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"vault/internal/entry"
	"vault/internal/keys"
)

// Append is a chunk of text added to an item that no put has folded in yet.
type Append struct {
	EntryID string
	TS      int64
	Text    string
}

// Head is one current version of an item.
type Head struct {
	EntryID string
	TS      int64
	Op      string
	Item    *entry.Item
	Purge   bool // a del that also empties it from the trash
}

// View is an item as it currently stands after replaying the log.
type View struct {
	ID string
	WS *keys.Workspace
	entry.Item
	Created  time.Time
	Updated  time.Time
	Heads    []Head // more than one means devices edited concurrently
	Conflict bool
	// Win is the put head that is shown (empty for a deleted item).
	Win     string
	Appends []Append
	Deleted bool
	// For a deleted item: its last version (to bring it back from the
	// trash), when it was deleted, and whether it was emptied from the trash.
	Last      *entry.Item
	DeletedAt time.Time
	Purged    bool
}

// ShortID is the id prefix shown to people.
func (v *View) ShortID() string { return v.ID[:6] }

// HeadIDs lists the entry ids a new put must supersede. While two devices'
// versions are in conflict, that is only the shown one: an ordinary write
// (an edit, a pin, marking it done) builds on what the user sees and must
// not quietly drop the other version. Choosing between them is Resolve's
// job, with AllHeadIDs.
func (v *View) HeadIDs() []string {
	if v.Conflict && v.Win != "" {
		return []string{v.Win}
	}
	return v.AllHeadIDs()
}

// AllHeadIDs lists every head: for resolving a conflict, or deleting.
func (v *View) AllHeadIDs() []string {
	out := make([]string, len(v.Heads))
	for i, h := range v.Heads {
		out[i] = h.EntryID
	}
	return out
}

// Version names the exact state of an item: which heads and which appended
// lines it is made of. A save that started from another state is refused,
// however old the entries that changed it are (a timestamp can't tell:
// a device that was offline syncs in entries older than the last edit).
func (v *View) Version() string {
	ids := append(v.AllHeadIDs(), v.AppendIDs()...)
	sort.Strings(ids)
	h := sha256.Sum256([]byte(strings.Join(ids, ",")))
	return hex.EncodeToString(h[:8])
}

// AppendIDs lists the append entry ids a new put folds into its body.
func (v *View) AppendIDs() []string {
	out := make([]string, len(v.Appends))
	for i, a := range v.Appends {
		out[i] = a.EntryID
	}
	return out
}

// Materialize replays entries into current items.
//
// Rules (see docs/SPEC.md):
//   - put/del entries form a graph through prev. Heads are entries no other
//     entry lists in prev.
//   - If any head is a put, the item is alive; the put head with the greatest
//     (ts, entry id) is shown. More than one distinct head is a conflict.
//   - If every head is a del, the item is deleted.
//   - Appends are ordered by (ts, entry id) and shown after the body unless a
//     put lists them in absorb. Appends commute, so they never conflict.
func Materialize(entries []Entry) []*View {
	type key struct {
		ws [16]byte
		id string
	}
	groups := map[key][]Entry{}
	for _, e := range entries {
		k := key{e.WS.ID, e.P.ItemID}
		groups[k] = append(groups[k], e)
	}
	var out []*View
	for k, es := range groups {
		SortEntries(es)
		superseded := map[string]bool{}
		absorbed := map[string]bool{}
		for _, e := range es {
			for _, p := range e.P.Prev {
				superseded[p] = true
			}
			for _, a := range e.P.Absorb {
				absorbed[a] = true
			}
		}
		v := &View{ID: k.id, WS: es[0].WS}
		putItem := map[string]*entry.Item{} // entry id → the item that put wrote
		putPrev := map[string][]string{}
		for _, e := range es {
			if e.P.Op == entry.OpPut && e.P.Item != nil {
				putItem[e.Pos.ID()] = e.P.Item
				putPrev[e.Pos.ID()] = e.P.Prev
			}
		}
		var created, updated int64
		for _, e := range es {
			if updated < e.P.TS {
				updated = e.P.TS
			}
			switch e.P.Op {
			case entry.OpPut:
				if created == 0 || e.P.TS < created {
					created = e.P.TS
				}
				if c := e.P.Created; c > 0 && c < created {
					created = c
				}
				fallthrough
			case entry.OpDel:
				if !superseded[e.Pos.ID()] {
					v.Heads = append(v.Heads, Head{EntryID: e.Pos.ID(), TS: e.P.TS, Op: e.P.Op, Item: e.P.Item, Purge: e.P.Purge})
				}
			case entry.OpAppend:
				if !absorbed[e.Pos.ID()] {
					v.Appends = append(v.Appends, Append{EntryID: e.Pos.ID(), TS: e.P.TS, Text: e.P.Text})
				}
			}
		}
		var win *Head
		for i := range v.Heads {
			h := &v.Heads[i]
			if h.Op != entry.OpPut {
				continue
			}
			if win == nil || h.TS > win.TS || (h.TS == win.TS && h.EntryID > win.EntryID) {
				win = h
			}
		}
		if win == nil {
			// Only deletions, or appends whose put has not arrived yet.
			if len(v.Heads) == 0 {
				continue
			}
			v.Deleted = true
			for _, e := range es { // entries are in (ts, id) order: the last put wins
				if e.P.Op == entry.OpPut && e.P.Item != nil {
					v.Last = e.P.Item
				}
			}
			for _, h := range v.Heads {
				if t := time.UnixMilli(h.TS); t.After(v.DeletedAt) {
					v.DeletedAt = t
				}
				if h.Purge {
					v.Purged = true
				}
			}
		} else {
			v.Item = *win.Item
			v.Win = win.EntryID
		}
		v.Conflict = distinctHeads(v.Heads)
		if v.Conflict && win != nil {
			// A head that only repeats what another head was built on (two
			// devices made today's log note with the same first put, then
			// one of them edited it) changed nothing: no conflict.
			if keep := changedHeads(v.Heads, putItem, putPrev); len(keep) == 1 && keep[0].Op == entry.OpPut {
				v.Item, v.Win, v.Conflict = *keep[0].Item, keep[0].EntryID, false
			}
		}
		if v.Conflict && win != nil {
			if it, ok := mergeFlags(v.Heads, win, putItem, putPrev); ok {
				v.Item, v.Conflict = it, false
			}
		}
		v.Created = time.UnixMilli(created)
		v.Updated = time.UnixMilli(updated)
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Updated.Equal(out[j].Updated) {
			return out[i].Updated.After(out[j].Updated)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// distinctHeads is true when heads disagree. Two devices that independently
// create the same derived item (a daily log) with identical content do not
// count as a conflict.
func distinctHeads(hs []Head) bool {
	if len(hs) < 2 {
		return false
	}
	first := headKey(hs[0])
	for _, h := range hs[1:] {
		if headKey(h) != first {
			return true
		}
	}
	return false
}

// changedHeads leaves out the put heads whose content equals a version
// some other head was written over: they add nothing to that head.
func changedHeads(hs []Head, putItem map[string]*entry.Item, putPrev map[string][]string) []Head {
	ancestors := func(id string) map[string]bool { // content keys of id's ancestors
		seen, keys := map[string]bool{}, map[string]bool{}
		todo := append([]string(nil), putPrev[id]...)
		for len(todo) > 0 && len(seen) < 10000 {
			x := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			if seen[x] {
				continue
			}
			seen[x] = true
			if it := putItem[x]; it != nil {
				keys[headKey(Head{Op: entry.OpPut, Item: it})] = true
			}
			todo = append(todo, putPrev[x]...)
		}
		return keys
	}
	var out []Head
	for i, h := range hs {
		stale := false
		if h.Op == entry.OpPut {
			k := headKey(h)
			for j, g := range hs {
				if j != i && g.Op == entry.OpPut && headKey(g) != k && ancestors(g.EntryID)[k] {
					stale = true
					break
				}
			}
		}
		if !stale {
			out = append(out, h)
		}
	}
	return out
}

func headKey(h Head) string {
	if h.Op == entry.OpDel {
		return "del"
	}
	b, _ := json.Marshal(h.Item)
	return string(b)
}

// mergeFlags settles concurrent puts that differ only in the pin, archive or
// done flags (one device pinned, another archived): each head's change is
// read against the version it was written over, and every change is kept.
// It returns ok=false when the heads differ in anything else, or include a
// deletion: that stays a conflict for the person to resolve.
func mergeFlags(hs []Head, win *Head, itemOf map[string]*entry.Item, prevOf map[string][]string) (entry.Item, bool) {
	plain := func(it entry.Item) string {
		it.Pinned, it.Archived, it.Done = false, false, false
		b, _ := json.Marshal(it)
		return string(b)
	}
	want := plain(*win.Item)
	for _, h := range hs {
		if h.Op != entry.OpPut || h.Item == nil || plain(*h.Item) != want {
			return entry.Item{}, false
		}
	}
	base := func(h Head) *entry.Item {
		for _, p := range prevOf[h.EntryID] {
			if it := itemOf[p]; it != nil {
				return it
			}
		}
		return nil
	}
	out := *win.Item
	flags := []func(*entry.Item) *bool{
		func(it *entry.Item) *bool { return &it.Pinned },
		func(it *entry.Item) *bool { return &it.Archived },
		func(it *entry.Item) *bool { return &it.Done },
	}
	// Newest first, so the latest change to a flag wins.
	order := append([]Head(nil), hs...)
	sort.Slice(order, func(i, j int) bool {
		if order[i].TS != order[j].TS {
			return order[i].TS > order[j].TS
		}
		return order[i].EntryID > order[j].EntryID
	})
	for _, f := range flags {
		for _, h := range order {
			b := base(h)
			cur := *f(h.Item)
			if b == nil || *f(b) != cur {
				*f(&out) = cur
				break
			}
		}
	}
	if out.Archived {
		out.Pinned = false
	}
	return out, true
}
