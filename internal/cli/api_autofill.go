package cli

import (
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"vault/internal/entry"
	"vault/internal/search"
	"vault/internal/sites"
	"vault/internal/store"
)

// Phone autofill (Android's autofill service in the app, android/src/…/
// FillService.java). The service asks which logins fit the site or app in
// front of the person, shows them (title and user only), and fetches the
// values only after one is tapped.
//
// Matching is strict on purpose: a login for acme.example is offered on
// acme.example and its subdomains, never on acme.example.evil.com or evilacme.example,
// and apps match only by a package name the person confirmed.

var pkgRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$`)

// browsers are never matched or remembered as an "app": a login saved for
// Chrome would be offered on every website. In a browser the page's domain
// decides.
var browsers = map[string]bool{
	"com.android.chrome": true, "com.chrome.beta": true, "com.chrome.dev": true, "com.chrome.canary": true,
	"org.mozilla.firefox": true, "org.mozilla.firefox_beta": true, "org.mozilla.fenix": true, "org.mozilla.focus": true,
	"com.brave.browser": true, "com.microsoft.emmx": true, "com.opera.browser": true, "com.opera.mini.native": true,
	"com.sec.android.app.sbrowser": true, "com.duckduckgo.mobile.android": true, "com.kiwibrowser.browser": true,
	"com.vivaldi.browser": true, "app.vanadium.browser": true, "org.bromite.bromite": true, "com.nothing.browser": true,
	"com.android.browser": true, "com.google.android.webview": true,
}

// normHost lowercases a host, drops a port, a trailing dot and "www.".
func normHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if hh, _, err := net.SplitHostPort(h); err == nil {
		h = hh
	}
	h = strings.TrimSuffix(strings.Trim(h, "[]"), ".")
	return strings.TrimPrefix(h, "www.")
}

// fieldHost reads the host from a saved url value ("https://cp.acme.example:2083/x",
// "acme.example"). Empty when it isn't a web address.
func fieldHost(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.HasPrefix(strings.ToLower(v), "androidapp://") {
		return ""
	}
	if !strings.Contains(v, "://") {
		v = "https://" + v
	}
	u, err := url.Parse(v)
	if err != nil || u.Host == "" {
		return ""
	}
	return normHost(u.Host)
}

// hostMatches: page is the saved host or one of its subdomains. An IP
// address only matches itself.
func hostMatches(page, saved string) bool {
	if page == "" || saved == "" {
		return false
	}
	if page == saved {
		return true
	}
	if net.ParseIP(saved) != nil || !strings.Contains(saved, ".") {
		return false
	}
	// someone-else.wordpress.com is not wordpress.com, nor my-blog.wordpress.com.
	if sites.UnderShared(page) {
		return false
	}
	return strings.HasSuffix(page, "."+saved)
}

// isURLField: url, url2, uri… (the first URL and ones added by "remember").
func isURLField(k string) bool {
	k = strings.ToLower(k)
	return strings.HasPrefix(k, "url") || strings.HasPrefix(k, "uri") || k == "site" || k == "website"
}

// loginApps lists the Android packages a login is saved for: the "app"
// field (space separated) and Bitwarden's androidapp:// URIs.
func loginApps(v *store.View) []string {
	var out []string
	for _, f := range v.Fields {
		switch {
		case strings.EqualFold(f.K, "app"):
			out = append(out, strings.Fields(f.V)...)
		case isURLField(f.K) && strings.HasPrefix(strings.ToLower(f.V), "androidapp://"):
			out = append(out, strings.TrimSpace(f.V[len("androidapp://"):]))
		}
	}
	return out
}

// isFillable: something with a password to fill.
func isFillable(v *store.View) bool {
	if v.Deleted || v.Type == "server" || v.Type == "env" {
		return false
	}
	_, ok := v.Field("pass")
	return ok || v.Type == "login"
}

// matchLogin reports whether v is saved for the web domain (in a browser)
// or, with no domain, for the app package.
func matchLogin(v *store.View, domain, app string) bool { return matchScore(v, domain, app) > 0 }

// Match strength, best first.
const (
	matchNone  = 0
	matchTitle = 1 // the title names a well-known site ("Gmail") that the page or app belongs to
	matchSite  = 2 // the saved address belongs to the same well-known site (accounts.google.com ↔ gmail.com)
	matchExact = 3 // the saved address or app is this page or app
)

// loginSite is the well-known site (package sites) a login is for: from its
// saved addresses (a URL or a bare name like "gmail"), else from its title.
// A login whose address is some other site is not one, whatever its title.
func loginSite(v *store.View) (s *sites.Site, fromTitle bool) {
	hasURL := false
	for _, f := range v.Fields {
		if !isURLField(f.K) || strings.HasPrefix(strings.ToLower(f.V), "androidapp://") || strings.TrimSpace(f.V) == "" {
			continue
		}
		hasURL = true
		if s := sites.Resolve(f.V); s != nil {
			return s, false
		}
	}
	if hasURL {
		return nil, false
	}
	return sites.ByName(v.Title), true
}

// matchScore: how well v fits the page (domain) or the app. Saved addresses
// match strictly (the host or a subdomain of it); well-known sites also
// match across their own domains and apps (sites.Site), never beyond them.
func matchScore(v *store.View, domain, app string) int {
	if !isFillable(v) {
		return matchNone
	}
	if domain = normHost(domain); domain != "" {
		for _, f := range v.Fields {
			if isURLField(f.K) && hostMatches(domain, fieldHost(f.V)) {
				return matchExact
			}
		}
		if page := sites.ForDomain(domain); page != nil {
			if s, byTitle := loginSite(v); s == page {
				if byTitle {
					return matchTitle
				}
				return matchSite
			}
		}
		return matchNone
	}
	if app = strings.TrimSpace(app); app == "" || browsers[app] {
		return matchNone
	}
	for _, p := range loginApps(v) {
		if p == app {
			return matchExact
		}
	}
	if site := sites.ForApp(app); site != nil {
		if s, byTitle := loginSite(v); s == site {
			if byTitle {
				return matchTitle
			}
			return matchSite
		}
	}
	return matchNone
}

// freeURLKey is the first unused of url, url2 … url9 ("" when all are used).
func freeURLKey(it *entry.Item) string {
	for i := 1; i <= 9; i++ {
		k := "url"
		if i > 1 {
			k += strconv.Itoa(i)
		}
		if _, taken := it.Field(k); !taken {
			return k
		}
	}
	return ""
}

// loginUser is the username a login fills: user, username, login or email.
func loginUser(v *store.View) string {
	for _, k := range []string{"user", "username", "login", "email"} {
		if f, ok := v.Field(k); ok && !f.Secret {
			return f.V
		}
	}
	return ""
}

type fillItem struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	User    string `json:"user"`
	Where   string `json:"where"`
	HasTOTP bool   `json:"has_totp"`
	Matched bool   `json:"matched"`
}

func toFillItem(v *store.View, matched bool) fillItem {
	_, hasKey, _ := totpKey(v)
	return fillItem{ID: v.ID, Title: v.Title, User: loginUser(v), Where: where(v), HasTOTP: hasKey, Matched: matched}
}

func (a *App) apiAutofill(r *http.Request, path string, post bool) (any, int, error, bool) {
	switch {
	case path == "autofill" && !post:
		q := r.URL.Query()
		domain, app, words := q.Get("domain"), q.Get("app"), strings.TrimSpace(q.Get("q"))
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		items := []fillItem{}
		if words != "" {
			// "Search ONISM…": every login, best match first.
			var all []*store.View
			for _, v := range vs {
				if isFillable(v) {
					all = append(all, v)
				}
			}
			for i, v := range search.Rank(words, all) {
				if i == 30 {
					break
				}
				items = append(items, toFillItem(v, matchLogin(v, domain, app)))
			}
		} else {
			var hits []*store.View
			score := map[string]int{}
			for _, v := range vs {
				if n := matchScore(v, domain, app); n > 0 {
					hits = append(hits, v)
					score[v.ID] = n
				}
			}
			sort.SliceStable(hits, func(i, j int) bool {
				if score[hits[i].ID] != score[hits[j].ID] {
					return score[hits[i].ID] > score[hits[j].ID]
				}
				if hits[i].Pinned != hits[j].Pinned {
					return hits[i].Pinned
				}
				return hits[i].Updated.After(hits[j].Updated)
			})
			for _, v := range hits {
				items = append(items, toFillItem(v, true))
			}
		}
		return map[string]any{"items": items, "domain": normHost(domain), "app": app}, 200, nil, true

	case path == "autofill/values" && post:
		var b struct {
			ID string `json:"id"`
		}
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
		pass := ""
		if f, ok := v.Field("pass"); ok {
			pass = f.V
		}
		otp := ""
		if _, ok, _ := totpKey(v); ok {
			if c, _, _, err := a.itemCode(v); err == nil {
				otp = c
			}
		}
		return map[string]any{"title": v.Title, "user": loginUser(v), "pass": pass, "otp": otp}, 200, nil, true

	case path == "autofill/remember" && post:
		var b struct {
			ID     string `json:"id"`
			Domain string `json:"domain"`
			App    string `json:"app"`
		}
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
		if matchLogin(v, b.Domain, b.App) {
			return map[string]any{"item": a.apiItem(v, false)}, 200, nil, true
		}
		it := v.Item
		it.Fields = append([]entry.Field(nil), v.Fields...)
		switch domain := normHost(b.Domain); {
		case domain != "":
			if fieldHost(domain) != domain {
				return nil, 0, badReq("that isn't a web address"), true
			}
			k := freeURLKey(&it)
			if k == "" {
				return nil, 0, badReq("this login already has many addresses; edit it to remove one"), true
			}
			it.SetField(entry.Field{K: k, V: "https://" + domain})
		case browsers[b.App]:
			return nil, 0, badReq("a browser can't be remembered as an app: logins match websites by their address"), true
		case pkgRe.MatchString(b.App):
			apps := append(loginApps(v), b.App)
			it.SetField(entry.Field{K: "app", V: strings.Join(apps, " ")})
		default:
			return nil, 0, badReq("nothing to remember: no site or app"), true
		}
		if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), nil); err != nil {
			return nil, 0, err, true
		}
		a.pushInBackground()
		item, err := a.reload(v.ID)
		if err != nil {
			return nil, 0, err, true
		}
		return map[string]any{"item": item}, 200, nil, true

	case path == "autofill/save" && post:
		return a.apiAutofillSave(r)
	}
	return nil, 0, nil, false
}

// saveTarget is where a login typed on the phone was used.
type saveTarget struct{ domain, app string }

func newSaveTarget(domain, app string) (saveTarget, error) {
	if d := normHost(domain); d != "" {
		if fieldHost(d) != d {
			return saveTarget{}, badReq("that isn't a web address")
		}
		return saveTarget{domain: d}, nil
	}
	if browsers[app] {
		return saveTarget{}, badReq("the browser didn't say which website this is, so ONISM can't tell where the login belongs")
	}
	if !pkgRe.MatchString(app) {
		return saveTarget{}, badReq("nothing to save for: no site or app")
	}
	return saveTarget{app: app}, nil
}

// saveCandidate: the saved login a typed one most likely updates: same site
// or app and the same username; or, when the username wasn't typed or the
// one login there has none, the only login there.
func saveCandidate(vs []*store.View, t saveTarget, user string) *store.View {
	var hits []*store.View
	for _, v := range vs {
		if v.Type == "login" && matchLogin(v, t.domain, t.app) {
			hits = append(hits, v)
		}
	}
	for _, v := range hits {
		if user != "" && strings.EqualFold(loginUser(v), user) {
			return v
		}
	}
	if len(hits) == 1 && (user == "" || loginUser(hits[0]) == "") {
		return hits[0]
	}
	return nil
}

// apiAutofillSave: POST /api/autofill/save {domain|app, user, pass, title,
// id, dry}. With dry, it only says what saving would do: "same" (already
// saved), "update" (a new password for login id) or "new". Without dry it
// updates login id's password, or with no id saves a new login.
func (a *App) apiAutofillSave(r *http.Request) (any, int, error, bool) {
	var b struct {
		Domain string `json:"domain"`
		App    string `json:"app"`
		User   string `json:"user"`
		Pass   string `json:"pass"`
		Title  string `json:"title"`
		ID     string `json:"id"`
		Dry    bool   `json:"dry"`
	}
	if err := decode(r, &b); err != nil {
		return nil, 0, err, true
	}
	b.User = strings.TrimSpace(b.User)
	if b.Pass == "" {
		return nil, 0, badReq("no password to save"), true
	}
	t, err := newSaveTarget(b.Domain, b.App)
	if err != nil {
		return nil, 0, err, true
	}
	vs, err := a.liveViews()
	if err != nil {
		return nil, 0, err, true
	}
	if b.Dry {
		out := map[string]any{"action": "new", "domain": t.domain, "app": t.app}
		if v := saveCandidate(vs, t, b.User); v != nil {
			out["id"], out["title"], out["user"] = v.ID, v.Title, loginUser(v)
			out["action"] = "update"
			if f, ok := v.Field("pass"); ok && f.V == b.Pass {
				out["action"] = "same"
			}
		}
		return out, 200, nil, true
	}

	var id string
	if b.ID != "" {
		// A new password for a saved login.
		v, err := byID(vs, b.ID)
		if err != nil {
			return nil, 0, err, true
		}
		if v.Type != "login" {
			return nil, 0, badReq(v.Title + " isn't a login"), true
		}
		it := v.Item
		it.Fields = append([]entry.Field(nil), v.Fields...)
		it.SetField(entry.Field{K: "pass", V: b.Pass, Secret: true})
		if b.User != "" && loginUser(v) == "" {
			it.SetField(entry.Field{K: "user", V: b.User})
		}
		if err := a.put(*v.WS, v.ID, it, v.HeadIDs(), nil); err != nil {
			return nil, 0, err, true
		}
		id = v.ID
	} else {
		site := sites.ForDomain(t.domain)
		if t.domain == "" {
			site = sites.ForApp(t.app)
		}
		title := strings.TrimSpace(b.Title)
		if site != nil && (title == "" || title == t.domain || title == t.app || sites.ByName(title) == site) {
			title = site.Name // "Google", not "accounts.google.com"
		}
		if title == "" {
			title = t.domain
		}
		if title == "" {
			title = t.app
		}
		f := addForm{Type: "login", Title: title}
		add := func(k, v string) {
			f.Fields = append(f.Fields, struct {
				K string `json:"k"`
				V string `json:"v"`
			}{k, v})
		}
		add("user", b.User)
		switch {
		case site != nil && site.SignIn != "":
			add("url", site.SignIn) // its proper sign-in page: matches all of the site's domains and apps
			if t.app != "" {
				add("app", t.app)
			}
		case t.domain != "":
			add("url", "https://"+t.domain)
		default:
			add("app", t.app)
		}
		w, it, err := a.prepareForm(f, false)
		if err != nil {
			return nil, 0, err, true
		}
		it.SetField(entry.Field{K: "pass", V: b.Pass, Secret: true})
		id = store.NewItemID()
		if err := a.put(*w, id, it, nil, nil); err != nil {
			return nil, 0, err, true
		}
	}
	a.pushInBackground()
	item, err := a.reload(id)
	if err != nil {
		return nil, 0, err, true
	}
	return map[string]any{"item": item}, 200, nil, true
}
