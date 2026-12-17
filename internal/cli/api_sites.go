package cli

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"vault/internal/entry"
	"vault/internal/sites"
	"vault/internal/store"
)

// normalizeURLField makes a saved address work: "namecheap.com/myaccount"
// gets https://, and in a login a bare well-known name ("gmail",
// "facebook") becomes that site's sign-in page. Other values stay as typed.
func normalizeURLField(typ, k, v string) string {
	v = strings.TrimSpace(v)
	if !isURLField(k) || v == "" || strings.Contains(v, "://") || strings.ContainsAny(v, " \t") {
		return v
	}
	if strings.Contains(v, ".") {
		return "https://" + v
	}
	if typ == "login" {
		if s := sites.ByName(v); s != nil && s.SignIn != "" {
			return s.SignIn
		}
	}
	return v
}

// ---- the website picker and the website check -------------------------------

// siteRef is one entry of the picker.
type siteRef struct {
	Key    string   `json:"key,omitempty"` // a well-known site (package sites)
	Name   string   `json:"name"`
	URL    string   `json:"url"`              // the address to save
	Domain string   `json:"domain,omitempty"` // shown under the name
	Count  int      `json:"count,omitempty"`  // logins saved for it ("yours")
	Apps   int      `json:"apps,omitempty"`   // Android apps that sign in with it
	Also   []string `json:"also,omitempty"`   // other domains autofill offers it on
}

func refOf(s *sites.Site) siteRef {
	r := siteRef{Key: s.Key, Name: s.Name, URL: s.SignIn, Apps: len(s.Apps)}
	if len(s.Domains) > 0 {
		r.Domain = s.Domains[0]
		r.Also = s.Domains[1:min(len(s.Domains), 5)]
	}
	return r
}

// yourSites: the sites of the person's own logins, most used first.
func yourSites(vs []*store.View) []siteRef {
	byKey := map[string]*siteRef{}
	var order []string
	for _, v := range active(vs) {
		if v.Type != "login" {
			continue
		}
		var r siteRef
		if s, _ := loginSite(v); s != nil {
			r = refOf(s)
		} else {
			for _, f := range v.Fields {
				if h := fieldHost(f.V); isURLField(f.K) && strings.Contains(h, ".") {
					r = siteRef{Name: v.Title, URL: f.V, Domain: h}
					break
				}
			}
		}
		if r.Name == "" {
			continue
		}
		k := r.Key
		if k == "" {
			k = "h:" + r.Domain
		}
		if byKey[k] == nil {
			byKey[k] = &r
			order = append(order, k)
		}
		byKey[k].Count++
	}
	out := make([]siteRef, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out
}

// urlFix is one change to a login's address.
type urlFix struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Where  string `json:"where"`
	Key    string `json:"key"`    // the field: url, url2 …
	Before string `json:"before"` // "" when the field was added
	After  string `json:"after"`
}

// autoURLFixes lists the changes that have exactly one right answer:
// an address without https://, a login's bare well-known name ("gmail"),
// or a login with no address at all whose whole title is a well-known
// site ("Gmail", "Facebook").
func autoURLFixes(v *store.View) []urlFix {
	if v.Type != "login" || v.Deleted || v.Conflict || len(v.Heads) > 1 || autofixOff(&v.Item) {
		return nil
	}
	var out []urlFix
	has := false
	for _, f := range v.Fields {
		if !isURLField(f.K) || f.Secret || strings.HasPrefix(strings.ToLower(f.V), "androidapp://") {
			continue
		}
		has = true
		if n := normalizeURLField("login", f.K, f.V); n != f.V {
			out = append(out, urlFix{ID: v.ID, Title: v.Title, Where: where(v), Key: f.K, Before: f.V, After: n})
		}
	}
	if !has {
		if s := sites.Exact(v.Title); s != nil && s.SignIn != "" {
			out = append(out, urlFix{ID: v.ID, Title: v.Title, Where: where(v), Key: "url", After: s.SignIn})
		}
	}
	return out
}

// autofixOff: the person undid an automatic website fix on this login, so
// it is never fixed automatically again. Kept in the item itself (synced,
// not shown), so every device respects it.
const autofixKey = "autofix"

func autofixOff(it *entry.Item) bool { return string(it.Extra[autofixKey]) == `"off"` }

func setAutofixOff(it *entry.Item) {
	extra := map[string]json.RawMessage{}
	for k, v := range it.Extra {
		extra[k] = v
	}
	extra[autofixKey] = json.RawMessage(`"off"`)
	it.Extra = extra
}

// applyURLFixes writes the fixes of each login as one edit (it syncs and
// keeps the old version, so Undo can put it back). Two devices fixing the
// same login write the same content, which is not a conflict.
func (a *App) applyURLFixes(vs []*store.View, only map[string]bool) ([]urlFix, error) {
	var done []urlFix
	for _, v := range vs {
		if only != nil && !only[v.ID] {
			continue
		}
		fx := autoURLFixes(v)
		if len(fx) == 0 {
			continue
		}
		it := v.Item
		it.Fields = append([]entry.Field(nil), v.Fields...)
		for _, f := range fx {
			it.SetField(entry.Field{K: f.Key, V: f.After})
		}
		if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), nil); err != nil {
			return done, err
		}
		done = append(done, fx...)
	}
	if len(done) > 0 {
		a.pushInBackground()
	}
	return done, nil
}

// fixAfterUnlock runs the automatic website fixes once the vault is open
// and remembers them (in memory only) for the Websites page's Undo.
func (a *App) fixAfterUnlock() int {
	vs, err := a.liveViews()
	if err != nil {
		return 0
	}
	done, _ := a.applyURLFixes(vs, nil)
	if len(done) > 0 {
		a.recentFixes = append(done, a.recentFixes...)
		if len(a.recentFixes) > 100 {
			a.recentFixes = a.recentFixes[:100]
		}
	}
	return len(done)
}

// websiteCheck: logins whose address can't be matched to a page, each with
// a suggestion when there is a likely one.
type websiteIssue struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Where   string   `json:"where"`
	Problem string   `json:"problem"`
	Suggest *siteRef `json:"suggest,omitempty"`
}

func websiteIssues(vs []*store.View) []websiteIssue {
	out := []websiteIssue{}
	for _, v := range active(vs) {
		if v.Type != "login" {
			continue
		}
		hasHost := false
		for _, f := range v.Fields {
			// A real address: has a dot, a scheme (http://nas) or is a plain
			// name that isn't a known site ("router"). A bare "gmail" is not.
			if h := fieldHost(f.V); isURLField(f.K) && h != "" &&
				(strings.Contains(h, ".") || strings.Contains(f.V, "://") || sites.Resolve(f.V) == nil) {
				hasHost = true
			}
		}
		if hasHost || len(loginApps(v)) > 0 || len(autoURLFixes(v)) > 0 { // listed under "can be fixed" instead
			continue
		}
		is := websiteIssue{ID: v.ID, Title: v.Title, Where: where(v), Problem: "No website · tap to add one"}
		// A suggestion only when it is clear: the saved word ("gmail") or the
		// title names a well-known site. No guessing from parts of words.
		var s *sites.Site
		for _, f := range v.Fields {
			if isURLField(f.K) && s == nil {
				s = sites.Resolve(f.V)
			}
		}
		if s == nil {
			s = sites.ByName(v.Title)
		}
		if s != nil && s.SignIn != "" {
			r := refOf(s)
			is.Suggest = &r
		}
		out = append(out, is)
	}
	return out
}

func (a *App) apiSites(r *http.Request, path string, post bool) (any, int, error, bool) {
	switch {
	case path == "sites" && !post:
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		limit := 40
		if r.URL.Query().Get("all") != "" {
			limit = len(sites.All())
		}
		common := []siteRef{}
		found := map[string]bool{}
		for i, s := range sites.Search(q) {
			found[s.Key] = true
			if i < limit {
				common = append(common, refOf(&s))
			}
		}
		yours := []siteRef{}
		if vs, err := a.liveViews(); err == nil {
			for _, y := range yourSites(vs) {
				// "gmail" finds your Google logins, "fb" your Facebook ones.
				if q == "" || found[y.Key] || strings.Contains(strings.ToLower(y.Name+" "+y.Domain), strings.ToLower(q)) {
					yours = append(yours, y)
				}
			}
		}
		return map[string]any{"yours": yours, "common": common}, 200, nil, true

	case path == "sites/check" && !post:
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		pending := []urlFix{}
		for _, v := range active(vs) {
			pending = append(pending, autoURLFixes(v)...)
		}
		return map[string]any{"issues": websiteIssues(vs), "fixable": nonNil(pending), "fixed": nonNil(a.recentFixes)}, 200, nil, true

	case path == "sites/fix" && post:
		var b struct {
			IDs []string `json:"ids"`
		}
		if err := decode(r, &b); err != nil {
			return nil, 0, err, true
		}
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		var only map[string]bool
		if len(b.IDs) > 0 {
			only = map[string]bool{}
			for _, id := range b.IDs {
				only[id] = true
			}
		}
		done, err := a.applyURLFixes(vs, only)
		if err != nil {
			return nil, 0, err, true
		}
		a.recentFixes = append(done, a.recentFixes...)
		return map[string]any{"fixed": nonNil(done)}, 200, nil, true

	case path == "sites/use" && post:
		// Give a login without a website the address picked for it.
		var b struct{ ID, URL string }
		if err := decode(r, &b); err != nil {
			return nil, 0, err, true
		}
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		v, err := byID(vs, b.ID)
		if err != nil {
			return nil, 0, err, true
		}
		u := normalizeURLField(v.Type, "url", b.URL)
		if v.Type != "login" || !strings.Contains(fieldHost(u), ".") {
			return nil, 0, badReq("that isn't a website address"), true
		}
		it := v.Item
		it.Fields = append([]entry.Field(nil), v.Fields...)
		k := "url"
		if f, ok := it.Field("url"); ok && strings.Contains(fieldHost(f.V), ".") {
			if k = freeURLKey(&it); k == "" {
				return nil, 0, badReq("this login already has many addresses; edit it"), true
			}
		}
		it.SetField(entry.Field{K: k, V: u})
		if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), nil); err != nil {
			return nil, 0, err, true
		}
		a.pushInBackground()
		return map[string]any{"ok": true, "url": u}, 200, nil, true

	case path == "sites/undo" && post:
		// Put one fixed address back as it was, if nobody changed it since.
		var b urlFix
		if err := decode(r, &b); err != nil {
			return nil, 0, err, true
		}
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		v, err := byID(vs, b.ID)
		if err != nil {
			return nil, 0, err, true
		}
		cur, ok := v.Field(b.Key)
		if !isURLField(b.Key) || !ok || cur.V != b.After {
			return nil, 0, badReq("this address was changed again since; edit the login instead"), true
		}
		it := v.Item
		setAutofixOff(&it) // undone: never fixed automatically again
		it.Fields = nil
		for _, f := range v.Fields {
			if f.K != b.Key {
				it.Fields = append(it.Fields, f)
			} else if b.Before != "" {
				it.Fields = append(it.Fields, entry.Field{K: f.K, V: b.Before})
			}
		}
		if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), nil); err != nil {
			return nil, 0, err, true
		}
		var keep []urlFix
		for _, f := range a.recentFixes {
			if !(f.ID == b.ID && f.Key == b.Key) {
				keep = append(keep, f)
			}
		}
		a.recentFixes = keep
		a.pushInBackground()
		return map[string]any{"ok": true}, 200, nil, true
	}
	return nil, 0, nil, false
}
