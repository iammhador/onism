package store

import (
	"testing"

	"vault/internal/entry"
	"vault/internal/keys"
	"vault/internal/vcrypto"
)

func ws() keys.Workspace {
	var w keys.Workspace
	copy(w.ID[:], vcrypto.Random(16))
	w.Name, w.Key = "agency", vcrypto.Random(32)
	return w
}

func TestAppendLoadSequence(t *testing.T) {
	s, err := Init(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := ws()
	for i := 0; i < 3; i++ {
		pos, err := s.Append(w, &entry.Payload{Op: entry.OpPut, ItemID: "x", TS: int64(i + 1), Item: &entry.Item{Type: "note", Title: "t"}})
		if err != nil || pos.Seq != uint64(i+1) {
			t.Fatalf("seq %d: %v", pos.Seq, err)
		}
	}
	es, st, err := s.Load([]keys.Workspace{w})
	if err != nil || len(es) != 3 || st.Total != 3 {
		t.Fatalf("load %d %+v %v", len(es), st, err)
	}
	// Locked workspace: entries are skipped, not failed.
	_, st, _ = s.Load(nil)
	if st.Locked != 3 {
		t.Fatalf("locked count %d", st.Locked)
	}
}

func e(dev byte, seq uint64, ts int64, p entry.Payload, w *keys.Workspace) Entry {
	var d [8]byte
	d[0] = dev
	p.TS = ts
	return Entry{Pos: entry.Position{Device: d, Seq: seq}, WS: w, P: &p}
}

func id(dev byte, seq uint64) string {
	var d [8]byte
	d[0] = dev
	return entry.Position{Device: d, Seq: seq}.ID()
}

func TestMaterialize(t *testing.T) {
	w := ws()
	it := func(title string) *entry.Item { return &entry.Item{Type: "note", Title: title} }
	es := []Entry{
		e(1, 1, 100, entry.Payload{Op: entry.OpPut, ItemID: "a", Item: it("v1")}, &w),
		// Linear edit.
		e(1, 2, 200, entry.Payload{Op: entry.OpPut, ItemID: "a", Item: it("v2"), Prev: []string{id(1, 1)}}, &w),
		// Appends from two devices, out of order.
		e(2, 1, 260, entry.Payload{Op: entry.OpAppend, ItemID: "a", Text: "second"}, &w),
		e(1, 3, 250, entry.Payload{Op: entry.OpAppend, ItemID: "a", Text: "first"}, &w),
		// Concurrent edits of b.
		e(1, 4, 100, entry.Payload{Op: entry.OpPut, ItemID: "b", Item: it("b0")}, &w),
		e(1, 5, 300, entry.Payload{Op: entry.OpPut, ItemID: "b", Item: it("laptop"), Prev: []string{id(1, 4)}}, &w),
		e(2, 2, 310, entry.Payload{Op: entry.OpPut, ItemID: "b", Item: it("phone"), Prev: []string{id(1, 4)}}, &w),
		// c deleted.
		e(1, 6, 100, entry.Payload{Op: entry.OpPut, ItemID: "c", Item: it("gone")}, &w),
		e(1, 7, 150, entry.Payload{Op: entry.OpDel, ItemID: "c", Prev: []string{id(1, 6)}}, &w),
		// d: same derived item created identically on two devices: no conflict.
		e(1, 8, 50, entry.Payload{Op: entry.OpPut, ItemID: "d", Item: it("log")}, &w),
		e(2, 3, 50, entry.Payload{Op: entry.OpPut, ItemID: "d", Item: it("log")}, &w),
	}
	got := map[string]*View{}
	for _, v := range Materialize(es) {
		got[v.ID] = v
	}
	a := got["a"]
	if a.Title != "v2" || a.Conflict || len(a.Appends) != 2 || a.Appends[0].Text != "first" {
		t.Fatalf("a: %+v", a)
	}
	b := got["b"]
	if b.Title != "phone" || !b.Conflict || len(b.Heads) != 2 {
		t.Fatalf("b: title=%s conflict=%v heads=%d", b.Title, b.Conflict, len(b.Heads))
	}
	if !got["c"].Deleted {
		t.Fatal("c not deleted")
	}
	if got["d"].Conflict {
		t.Fatal("identical derived heads flagged as conflict")
	}
	// An edit that absorbs the appends hides them.
	es = append(es, e(1, 9, 400, entry.Payload{Op: entry.OpPut, ItemID: "a", Item: it("v3"),
		Prev: []string{id(1, 2)}, Absorb: []string{id(1, 3), id(2, 1)}}, &w))
	for _, v := range Materialize(es) {
		if v.ID == "a" && (v.Title != "v3" || len(v.Appends) != 0) {
			t.Fatalf("absorb: %+v", v)
		}
	}
}
