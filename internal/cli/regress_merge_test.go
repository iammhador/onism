package cli

import (
	"strings"
	"testing"
	"time"

	"vault/internal/store"
)

var storeInit = store.Init

func zzClock(z *zzApp, s string) {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
	if err != nil {
		panic(err)
	}
	z.a.now = func() time.Time { return t }
}

// A line appended on the phone at 10:01 reaches the laptop (sync) while the
// laptop has the note open in the editor. The laptop edited the note at 10:03,
// so "updated" stays 10:03 and the stale check passes: the save absorbs the
// phone's line without containing it.
func TestRegress_StaleCheckMissesOlderEntries_AppendLost(t *testing.T) {
	base := zzEnv(t)
	lap := zzNew(t, base, "lap", time.Hour)
	lap.init()
	zzClock(lap, "2026-12-01 10:00")
	it := zzItem(lap.must("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "personal", "title": "Trip plan", "body": "book flights"}}))
	id := it["id"].(string)

	phone := zzJoin(t, base, lap, "phone")
	zzClock(phone, "2026-12-01 10:01")
	phone.must("POST", "/api/append", map[string]any{"id": id, "text": "PHONE: passport expires in March"})

	zzClock(lap, "2026-12-01 10:03")
	lap.must("POST", "/api/edit", map[string]any{"id": id, "tags": []string{"travel"}})

	// 10:05 the laptop opens the note in the editor.
	zzClock(lap, "2026-12-01 10:05")
	open := lap.must("GET", "/api/item?id="+id, nil)
	if strings.Contains(open["body"].(string), "PHONE") {
		t.Fatal("setup: phone line should not be here yet")
	}

	// 10:06 sync brings the phone's line.
	zzSync(t, lap, phone)

	// 10:07 the laptop saves what it had on screen.
	zzClock(lap, "2026-12-01 10:07")
	code, res, raw := lap.do("POST", "/api/edit", map[string]any{"id": id, "updated": open["updated"], "version": open["version"], "body": open["body"].(string) + "hotel: booked\n"})
	t.Logf("save: HTTP %d %s", code, raw)
	if code == 409 {
		return // correct: refused as stale
	}
	after := zzItem(res)
	body, _ := after["body"].(string)
	t.Logf("body after save: %q conflict=%v", body, after["conflict"])
	if !strings.Contains(body, "PHONE") {
		t.Errorf("DATA LOSS: the phone's appended line is gone and no conflict/409 was raised")
	}
	// And the phone after sync:
	zzSync(t, lap, phone)
	p := phone.must("GET", "/api/item?id="+id, nil)
	t.Logf("phone sees: %q conflict=%v", p["body"], p["conflict"])
}

// Same hole with a whole edit: the phone rewrote the body at 10:01.
func TestRegress_StaleCheckMissesOlderEntries_EditLost(t *testing.T) {
	base := zzEnv(t)
	lap := zzNew(t, base, "lap", time.Hour)
	lap.init()
	zzClock(lap, "2026-12-01 10:00")
	id := zzItem(lap.must("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "personal", "title": "Trip plan", "body": "book flights"}}))["id"].(string)
	phone := zzJoin(t, base, lap, "phone")

	zzClock(phone, "2026-12-01 10:01")
	phone.must("POST", "/api/edit", map[string]any{"id": id, "body": "book flights\nPHONE: visa appointment 12 Dec 09:00\n"})

	zzClock(lap, "2026-12-01 10:03")
	lap.must("POST", "/api/edit", map[string]any{"id": id, "tags": []string{"travel"}})
	zzClock(lap, "2026-12-01 10:05")
	open := lap.must("GET", "/api/item?id="+id, nil)
	zzSync(t, lap, phone)
	mid := lap.must("GET", "/api/item?id="+id, nil)
	t.Logf("after sync, before save: updated=%v (page has %v) conflict=%v body=%q", mid["updated"], open["updated"], mid["conflict"], mid["body"])

	zzClock(lap, "2026-12-01 10:07")
	code, res, _ := lap.do("POST", "/api/edit", map[string]any{"id": id, "updated": open["updated"], "version": open["version"], "title": "Trip plan (Dhaka)"})
	if code == 409 {
		return
	}
	after := zzItem(res)
	t.Logf("after save: HTTP %d body=%q conflict=%v", code, after["body"], after["conflict"])
	if !strings.Contains(after["body"].(string), "PHONE") && after["conflict"] != true {
		t.Errorf("DATA LOSS: the phone's edit was superseded silently (no 409, no conflict flag)")
	}
}

// A conflicted item ("both versions were kept; resolve it from the CLI"):
// tapping Done / Pin in the app writes the winner over every head.
func TestRegress_ConflictSilentlyResolvedByAnyWrite(t *testing.T) {
	base := zzEnv(t)
	lap := zzNew(t, base, "lap", time.Hour)
	lap.init()
	zzClock(lap, "2026-12-01 10:00")
	id := zzItem(lap.must("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "personal", "title": "Server notes", "body": "base"}}))["id"].(string)
	phone := zzJoin(t, base, lap, "phone")

	zzClock(phone, "2026-12-01 10:01")
	phone.must("POST", "/api/edit", map[string]any{"id": id, "body": "base\nPHONE VERSION: new root password is in the safe\n"})
	zzClock(lap, "2026-12-01 10:02")
	lap.must("POST", "/api/edit", map[string]any{"id": id, "body": "base\nLAPTOP VERSION\n"})
	zzSync(t, lap, phone)

	got := lap.must("GET", "/api/item?id="+id, nil)
	if got["conflict"] != true {
		t.Fatalf("setup: expected a conflict, got %v", got)
	}
	t.Logf("conflict shown, winner body=%q", got["body"])

	// The user taps "Pin" on the phone (no CLI there).
	zzClock(phone, "2026-12-01 10:10")
	res := zzItem(phone.must("POST", "/api/edit", map[string]any{"id": id, "pinned": true}))
	t.Logf("after pin: conflict=%v body=%q", res["conflict"], res["body"])
	vs, _ := phone.a.liveViews()
	for _, v := range vs {
		if v.ID == id {
			t.Logf("heads now: %d", len(v.Heads))
			if len(v.Heads) == 1 && !strings.Contains(v.Body, "PHONE VERSION") {
				t.Errorf("DATA LOSS: pinning a conflicted item discarded the other version (heads=1, conflict cleared)")
			}
		}
	}
}

// The phone can choose a version (there is no CLI there): /api/versions
// lists them without secret values, /api/resolve keeps the chosen one.
func TestRegress_ResolveFromTheApp(t *testing.T) {
	base := zzEnv(t)
	lap := zzNew(t, base, "lap", time.Hour)
	lap.init()
	zzClock(lap, "2026-12-01 10:00")
	id := zzItem(lap.must("POST", "/api/add", map[string]any{"form": map[string]any{"type": "note", "where": "personal", "title": "Server notes", "body": "base"}}))["id"].(string)
	phone := zzJoin(t, base, lap, "phone")
	zzClock(phone, "2026-12-01 10:01")
	phone.must("POST", "/api/edit", map[string]any{"id": id, "body": "base\nPHONE VERSION\n"})
	zzClock(lap, "2026-12-01 10:02")
	lap.must("POST", "/api/edit", map[string]any{"id": id, "body": "base\nLAPTOP VERSION\n"})
	zzSync(t, lap, phone)

	vr := phone.must("GET", "/api/versions?id="+id, nil)
	if vr["conflict"] != true {
		t.Fatalf("want a conflict: %v", vr)
	}
	var keep string
	for _, x := range vr["versions"].([]any) {
		m := x.(map[string]any)
		if strings.Contains(m["body"].(string), "PHONE VERSION") {
			keep = m["entry"].(string)
		}
	}
	if keep == "" {
		t.Fatal("the phone's version isn't listed")
	}
	// A stale page is refused.
	if code, _, _ := phone.do("POST", "/api/resolve", map[string]any{"id": id, "keep": keep, "version": "stale"}); code != 409 {
		t.Fatalf("stale resolve: HTTP %d, want 409", code)
	}
	phone.must("POST", "/api/resolve", map[string]any{"id": id, "keep": keep, "version": vr["version"]})
	got := phone.must("GET", "/api/item?id="+id, nil)
	if got["conflict"] == true || !strings.Contains(got["body"].(string), "PHONE VERSION") {
		t.Fatalf("after resolve: conflict=%v body=%q", got["conflict"], got["body"])
	}
}
