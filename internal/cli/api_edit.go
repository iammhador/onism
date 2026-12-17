package cli

import (
	"regexp"
	"sort"
	"strings"
	"time"

	"vault/internal/capture"
	"vault/internal/entry"
	"vault/internal/store"
)

// editReq is POST /api/edit. Every field is optional; only those present
// change. Secret values are never sent back by the server, so the page can
// only replace one, never read it here.
type editReq struct {
	ID string `json:"id"`
	// Updated is the item's "updated" time the page loaded. When set and
	// the item changed since (another device, the CLI, a log line), the
	// edit is refused with 409 instead of silently overwriting it.
	Updated *time.Time `json:"updated"`
	// Version is the item's "version" the page loaded (see View.Version):
	// the exact check; Updated stays for pages from older builds.
	Version  *string   `json:"version"`
	Title    *string   `json:"title"`
	Body     *string   `json:"body"` // the full text as shown, appended lines included
	When     *string   `json:"when"` // "" clears; "2026-11-27T10:00" or words ("fri 15:00")
	Tags     *[]string `json:"tags"`
	Done     *bool     `json:"done"`
	Pinned   *bool     `json:"pinned"`
	Archived *bool     `json:"archived"`
	// Fields replaces the item's non-secret fields, in order. Secret fields
	// are kept as they are.
	Fields *[]struct {
		K string `json:"k"`
		V string `json:"v"`
	} `json:"fields"`
	// Secret sets one secret field to V, or to a new random password.
	Secret *struct {
		K        string `json:"k"`
		V        string `json:"v"`
		Generate bool   `json:"generate"`
	} `json:"secret"`
}

var (
	fieldKeyRe  = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
	localTimeRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(:\d{2})?$`)
)

func badReq(msg string) error { return &apiErr{400, "bad_request", msg, nil} }

// parseWhenText reads a date-time from a datetime-local value or from words
// the capture line understands.
func parseWhenText(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	// A full date-time with its zone (a page in another time zone than this
	// computer sends this): the moment itself, nothing to guess.
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.In(time.Local), nil
	}
	if localTimeRe.MatchString(s) {
		layout := "2006-01-02T15:04"
		if len(s) > 16 {
			layout = "2006-01-02T15:04:05"
		}
		return time.ParseInLocation(layout, s, time.Local)
	}
	toks, err := capture.Split(s)
	if err != nil || len(toks) == 0 || len(toks) > 2 {
		return time.Time{}, badReq("can't read the time " + `"` + s + `"`)
	}
	next := ""
	if len(toks) == 2 {
		next = toks[1]
	}
	t, used, err := capture.ParseWhen(strings.TrimPrefix(toks[0], "!"), next, now)
	if err != nil || (len(toks) == 2 && !used) {
		return time.Time{}, badReq("can't read the time " + `"` + s + `"`)
	}
	return t, nil
}

// applyEdit builds the new version of v. It returns the append entries the
// new body absorbs, and a generated password (to copy) if one was made.
func (a *App) applyEdit(v *store.View, b *editReq) (entry.Item, []string, string, error) {
	it := v.Item
	// Copy slices so the view is not modified.
	it.Fields = append([]entry.Field(nil), v.Fields...)
	it.Tags = append([]string(nil), v.Tags...)
	var absorb []string
	generated := ""
	if b.Title != nil {
		t := strings.Join(strings.Fields(*b.Title), " ") // no newlines: titles become menu rows
		if t == "" {
			return it, nil, "", badReq("a title is needed")
		}
		it.Title = t
	}
	if b.Body != nil {
		it.Body = strings.TrimRight(*b.Body, " \n") + "\n"
		if strings.TrimSpace(it.Body) == "" {
			it.Body = ""
		}
		absorb = v.AppendIDs() // the text shown included the appended lines
	}
	if b.When != nil {
		if strings.TrimSpace(*b.When) == "" {
			it.Due = ""
		} else {
			t, err := parseWhenText(*b.When, a.now())
			if err != nil {
				return it, nil, "", err
			}
			it.Due = t.Format(time.RFC3339)
			if t.After(a.now()) {
				it.Done = false
			}
		}
	}
	if b.Tags != nil {
		var tags []string
		for _, t := range cleanTags(*b.Tags) {
			if len(t) <= 40 {
				tags = append(tags, t)
			}
		}
		it.Tags = tags
	}
	if b.Done != nil {
		it.Done = *b.Done
	}
	if b.Pinned != nil {
		it.Pinned = *b.Pinned
	}
	if b.Archived != nil {
		it.Archived = *b.Archived
		if it.Archived {
			it.Pinned = false
		}
	}
	if b.Fields != nil {
		var out []entry.Field
		for _, f := range it.Fields {
			if f.Secret {
				out = append(out, f)
			}
		}
		seen := map[string]bool{}
		for _, f := range *b.Fields {
			k := strings.ToLower(strings.TrimSpace(f.K))
			val := strings.TrimSpace(f.V)
			if k == "" && val == "" {
				continue
			}
			if !fieldKeyRe.MatchString(k) {
				return it, nil, "", badReq("field names use a-z, 0-9, - and _ (got " + `"` + f.K + `")`)
			}
			if capture.IsSecretKey(k) {
				return it, nil, "", badReq(`"` + k + `" is a secret field: change it with the secret control`)
			}
			if seen[k] || val == "" {
				continue
			}
			seen[k] = true
			for _, s := range out {
				if s.K == k {
					return it, nil, "", badReq(`"` + k + `" is already a secret field`)
				}
			}
			out = append(out, entry.Field{K: k, V: normalizeURLField(it.Type, k, val)})
		}
		it.Fields = out
	}
	if b.Secret != nil {
		k := strings.ToLower(strings.TrimSpace(b.Secret.K))
		if !fieldKeyRe.MatchString(k) {
			return it, nil, "", badReq("bad secret field name")
		}
		val := b.Secret.V
		if b.Secret.Generate && checkSecretValue(k, "") != nil {
			return it, nil, "", badReq("a 2FA key comes from the site; it can't be generated")
		}
		if !b.Secret.Generate {
			if err := checkSecretValue(k, val); err != nil {
				return it, nil, "", err
			}
		}
		if b.Secret.Generate {
			val = generatePassword(24)
			generated = val
		}
		if val == "" {
			return it, nil, "", badReq("the new value is empty")
		}
		for _, f := range it.Fields {
			if f.K == k && !f.Secret {
				return it, nil, "", badReq(`"` + k + `" is not a secret field`)
			}
		}
		it.SetField(entry.Field{K: k, V: val, Secret: true})
	}
	return it, absorb, generated, nil
}

// facets summarises the vault for the library's filters.
func (a *App) facets(vs []*store.View) map[string]any {
	type count struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	places, tags, types := map[string]int{}, map[string]int{}, map[string]int{}
	for _, v := range vs {
		places[where(v)]++
		types[v.Type]++
		for _, t := range v.Tags {
			tags[t]++
		}
	}
	list := func(m map[string]int) []count {
		out := make([]count, 0, len(m))
		for k, n := range m {
			out = append(out, count{k, n})
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Count != out[j].Count {
				return out[i].Count > out[j].Count
			}
			return out[i].Name < out[j].Name
		})
		return out
	}
	return map[string]any{"total": len(vs), "places": list(places), "tags": list(tags), "types": types}
}
