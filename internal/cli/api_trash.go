package cli

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"vault/internal/entry"
	"vault/internal/store"
)

// Trash: deleted items stay restorable for trashDays. A delete is a
// tombstone in the encrypted log, so the last version is still there;
// restoring writes it back on top of the delete. "Empty" marks deletes as
// purged so they leave the trash (the ciphertext stays in the log until the
// workspace is re-keyed or deleted).
const trashDays = 30

type trashItem struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Type    string `json:"type"`
	Where   string `json:"where"`
	Deleted string `json:"deleted"`
}

// trashViews lists deleted, not purged items deleted in the last trashDays,
// newest first.
func (a *App) trashViews() ([]*store.View, error) {
	vs, _, _, err := a.views(false)
	if err != nil {
		return nil, err
	}
	cut := a.now().Add(-store.TrashWindow)
	var out []*store.View
	for _, v := range vs {
		if v.Deleted && !v.Purged && v.Last != nil && v.DeletedAt.After(cut) {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DeletedAt.After(out[j].DeletedAt) })
	return out, nil
}

func (a *App) apiTrash(r *http.Request, path string, post bool) (any, int, error, bool) {
	switch {
	case path == "trash" && !post:
		vs, err := a.trashViews()
		if err != nil {
			return nil, 0, err, true
		}
		out := make([]trashItem, 0, len(vs))
		for _, v := range vs {
			w := v.WS.Name
			if v.Last.Project != "" {
				w += "/" + v.Last.Project
			}
			out = append(out, trashItem{ID: v.ID, Title: v.Last.Title, Type: v.Last.Type, Where: w, Deleted: v.DeletedAt.Format(time.RFC3339)})
		}
		return map[string]any{"items": out, "days": trashDays}, 200, nil, true

	case (path == "trash/restore" || path == "trash/purge") && post:
		var b struct {
			ID  string   `json:"id"`
			IDs []string `json:"ids"` // empty trash: exactly the items the page showed
		}
		if err := decode(r, &b); err != nil {
			return nil, 0, err, true
		}
		vs, err := a.trashViews()
		if err != nil {
			return nil, 0, err, true
		}
		want := map[string]bool{strings.ToLower(strings.TrimSpace(b.ID)): true}
		for _, id := range b.IDs {
			want[strings.ToLower(strings.TrimSpace(id))] = true
		}
		n := 0
		for _, v := range vs {
			if !want[v.ID] {
				continue
			}
			p := &entry.Payload{Op: entry.OpDel, ItemID: v.ID, Prev: v.HeadIDs(), TS: a.now().UnixMilli(), Purge: true}
			if path == "trash/restore" {
				it := *v.Last
				p = &entry.Payload{Op: entry.OpPut, ItemID: v.ID, Item: &it, Prev: v.HeadIDs(), TS: a.now().UnixMilli()}
			}
			if _, err := a.st.Append(*v.WS, p); err != nil {
				return nil, 0, err, true
			}
			n++
		}
		if n == 0 {
			return nil, 0, badReq("not in the trash (it may have been restored or emptied already)"), true
		}
		a.pushInBackground()
		return map[string]any{"changed": n}, 200, nil, true
	}
	return nil, 0, nil, false
}
