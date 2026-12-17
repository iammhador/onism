package store

import (
	"testing"

	"vault/internal/entry"
	"vault/internal/keys"
)

func TestFlagOnlyChangesMerge(t *testing.T) {
	ws := &keys.Workspace{Name: "agency"}
	devA, devB := [8]byte{1}, [8]byte{2}
	put := func(dev [8]byte, seq uint64, ts int64, it entry.Item, prev ...string) Entry {
		return Entry{Pos: entry.Position{Device: dev, Seq: seq}, WS: ws, P: &entry.Payload{Op: entry.OpPut, ItemID: "item1", TS: ts, Item: &it, Prev: prev}}
	}
	base := entry.Item{Type: "note", Title: "Brief"}
	b := put(devA, 1, 100, base)
	pinned := base
	pinned.Pinned = true
	archived := base
	archived.Archived = true

	// A pins, B archives the same version at the same time.
	vs := Materialize([]Entry{b, put(devA, 2, 200, pinned, b.Pos.ID()), put(devB, 1, 300, archived, b.Pos.ID())})
	v := vs[0]
	if v.Conflict || !v.Archived || v.Pinned {
		t.Fatalf("pin + archive: conflict=%v archived=%v pinned=%v", v.Conflict, v.Archived, v.Pinned)
	}

	// A unarchives (newer), B pins its stale archived copy: unarchived and pinned.
	arch := put(devA, 3, 100, archived)
	un := base
	vs = Materialize([]Entry{arch, put(devA, 4, 400, un, arch.Pos.ID()), put(devB, 2, 300, func() entry.Item { x := archived; x.Pinned = true; return x }(), arch.Pos.ID())})
	v = vs[0]
	if v.Conflict || v.Archived || !v.Pinned {
		t.Fatalf("unarchive + pin: conflict=%v archived=%v pinned=%v", v.Conflict, v.Archived, v.Pinned)
	}

	// Different titles stay a conflict.
	retitled := base
	retitled.Title = "Brief v2"
	vs = Materialize([]Entry{b, put(devA, 2, 200, retitled, b.Pos.ID()), put(devB, 1, 300, archived, b.Pos.ID())})
	if !vs[0].Conflict {
		t.Fatal("a title change and an archive should still be a conflict")
	}
}
