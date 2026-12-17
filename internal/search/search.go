// Package search ranks items against a query. Secret field values are never
// part of the searchable text.
package search

import (
	"sort"
	"strings"
	"unicode"

	"vault/internal/store"
)

// Score returns 0 when v does not match every term, otherwise a relevance
// score where higher is better.
func Score(query string, v *store.View) int {
	n, _ := score(query, v)
	return n
}

// score also tells whether some word only matched as scattered letters of
// the title ("bank" in "Bob's ANnual checK"): fine to list, never enough to
// act on without asking.
func score(query string, v *store.View) (int, bool) {
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		return 1, false
	}
	title := strings.ToLower(v.Title)
	var meta []string
	meta = append(meta, strings.ToLower(v.Project), strings.ToLower(v.WS.Name), v.Type)
	meta = append(meta, v.Tags...)
	var rest strings.Builder
	rest.WriteString(strings.ToLower(v.Body))
	for _, a := range v.Appends {
		rest.WriteString("\n")
		rest.WriteString(strings.ToLower(a.Text))
	}
	for _, f := range v.Fields {
		rest.WriteString("\n" + strings.ToLower(f.K))
		if !f.Secret {
			rest.WriteString(" " + strings.ToLower(f.V))
		}
	}
	body := rest.String()

	total, weak := 0, false
	for _, t := range terms {
		s := 0
		switch {
		case strings.Contains(title, t):
			s = 100
			if wordStart(title, t) {
				s += 50
			}
		case containsExact(meta, t):
			s = 80
		case containsSub(meta, t):
			s = 50
		case strings.Contains(body, t):
			s = 30
		case subsequence(title, t):
			s = 10
			weak = true
		}
		if s == 0 {
			return 0, false
		}
		total += s
	}
	return total, weak
}

// Hit is a matching view and its score.
type Hit struct {
	V     *store.View
	Score int
	Weak  bool // a word matched only as scattered letters
}

// Hits filters and sorts views by score, most relevant first; ties go to the
// most recently updated.
func Hits(query string, views []*store.View) []Hit {
	var hs []Hit
	for _, v := range views {
		if s, weak := score(query, v); s > 0 {
			hs = append(hs, Hit{v, s, weak})
		}
	}
	sort.SliceStable(hs, func(i, j int) bool {
		if hs[i].Score != hs[j].Score {
			return hs[i].Score > hs[j].Score
		}
		return hs[i].V.Updated.After(hs[j].V.Updated)
	})
	return hs
}

// Rank is Hits without the scores.
func Rank(query string, views []*store.View) []*store.View {
	hs := Hits(query, views)
	out := make([]*store.View, len(hs))
	for i := range hs {
		out[i] = hs[i].V
	}
	return out
}

// ClearWinner is the margin by which the best hit must beat the next one to
// be picked without asking: one more search word matched in the title.
const ClearWinner = 100

// Best returns the single item a query clearly means, or nil. A loose
// match (scattered letters) is never "clearly meant", even alone: the
// commands that use Best delete, change or type a password.
func Best(hs []Hit) *store.View {
	if len(hs) > 0 && hs[0].Weak {
		return nil
	}
	switch {
	case len(hs) == 1:
		return hs[0].V
	case len(hs) > 1 && hs[0].Score >= hs[1].Score+ClearWinner:
		return hs[0].V
	}
	return nil
}

func wordStart(s, t string) bool {
	i := strings.Index(s, t)
	for i >= 0 {
		if i == 0 || !unicode.IsLetter(rune(s[i-1])) && !unicode.IsDigit(rune(s[i-1])) {
			return true
		}
		j := strings.Index(s[i+1:], t)
		if j < 0 {
			return false
		}
		i += 1 + j
	}
	return false
}

func containsExact(ss []string, t string) bool {
	for _, s := range ss {
		if s == t {
			return true
		}
	}
	return false
}

func containsSub(ss []string, t string) bool {
	for _, s := range ss {
		if strings.Contains(s, t) {
			return true
		}
	}
	return false
}

// subsequence reports whether t's letters appear in s in order ("cpnl"
// matches "cpanel").
func subsequence(s, t string) bool {
	if len(t) < 3 {
		return false
	}
	ri := []rune(t)
	i := 0
	for _, r := range s {
		if r == ri[i] {
			i++
			if i == len(ri) {
				return true
			}
		}
	}
	return false
}
