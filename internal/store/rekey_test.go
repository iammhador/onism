package store

import (
	"os"
	"path/filepath"
	"testing"

	"vault/internal/entry"
	"vault/internal/keys"
)

// syncLogs copies every log file from one home to another, like a sync.
func syncLogs(t *testing.T, from, to *Store) {
	t.Helper()
	root := filepath.Join(from.Home, "log")
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(from.Home, p)
		dst := filepath.Join(to.Home, rel)
		if _, err := os.Stat(dst); err == nil {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func viewsOf(t *testing.T, s *Store, w keys.Workspace) map[string]*View {
	t.Helper()
	es, st, err := s.Load([]keys.Workspace{w})
	if err != nil || len(st.Bad) > 0 {
		t.Fatalf("load: %v %+v", err, st)
	}
	out := map[string]*View{}
	for _, v := range Materialize(es) {
		out[v.ID] = v
	}
	return out
}

func TestRekeyTwoDevices(t *testing.T) {
	a, _ := Init(t.TempDir())
	b, _ := Init(t.TempDir())
	old, neu := ws(), ws()
	put := func(s *Store, id, title string, ts int64, prev ...string) string {
		pos, err := s.Append(old, &entry.Payload{Op: entry.OpPut, ItemID: id, TS: ts, Prev: prev, Item: &entry.Item{Type: "login", Title: title}})
		if err != nil {
			t.Fatal(err)
		}
		return pos.ID()
	}
	app := func(s *Store, id, text string, ts int64) {
		if _, err := s.Append(old, &entry.Payload{Op: entry.OpAppend, ItemID: id, TS: ts, Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	h1 := put(a, "item1", "cpanel pass v1", 1)
	h2 := put(a, "item2", "gone", 2)
	if _, err := a.Append(old, &entry.Payload{Op: entry.OpDel, ItemID: "item2", TS: 3, Prev: []string{h2}}); err != nil {
		t.Fatal(err)
	}
	put(a, "item3", "notes", 4)
	app(a, "item3", "line from a", 5)
	syncLogs(t, a, b)

	// b edits and appends before it sees the rekey.
	put(b, "item1", "cpanel pass v2", 10, h1)
	app(b, "item3", "line from b", 11)

	r, items, err := a.Rekey(old, neu)
	if err != nil || items != 2 {
		t.Fatalf("rekey: %d %v", items, err)
	}
	got := viewsOf(t, a, neu)
	if len(got) != 2 || got["item1"].Title != "cpanel pass v1" || len(got["item3"].Appends) != 1 || got["item2"] != nil {
		t.Fatalf("snapshot: %+v", got)
	}
	// The snapshot keeps no history.
	es, _, _ := a.Load([]keys.Workspace{neu})
	if len(es) != 3 {
		t.Fatalf("snapshot entries: %d", len(es))
	}

	// a has nothing late of its own.
	if n, err := a.MoveLate(keys.RetiredWorkspace{Old: old, R: r}, neu); err != nil || n != 0 {
		t.Fatalf("a move: %d %v", n, err)
	}

	// b receives the snapshot and moves its own two late entries.
	syncLogs(t, a, b)
	n, err := b.MoveLate(keys.RetiredWorkspace{Old: old, R: r}, neu)
	if err != nil || n != 2 {
		t.Fatalf("b move: %d %v", n, err)
	}
	got = viewsOf(t, b, neu)
	if v := got["item1"]; v.Title != "cpanel pass v2" || v.Conflict {
		t.Fatalf("item1 after move: %+v", v)
	}
	if v := got["item3"]; len(v.Appends) != 2 {
		t.Fatalf("item3 appends: %+v", v.Appends)
	}
	// a sees b's moved edit as a clean successor of the snapshot.
	syncLogs(t, b, a)
	got = viewsOf(t, a, neu)
	if got["item1"].Title != "cpanel pass v2" || got["item1"].Conflict {
		t.Fatalf("a after b's move: %+v", got["item1"])
	}
}
