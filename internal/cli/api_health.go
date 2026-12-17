package cli

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"vault/internal/store"
)

// Password health (Settings → Passwords): weak, reused and old passwords in
// logins and servers. Values never leave the server; only item ids and the
// kind of problem do.

type healthIssue struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Type     string   `json:"type"`
	Where    string   `json:"where"`
	Problems []string `json:"problems"`
}

var commonPasswords = map[string]bool{
	"password": true, "password1": true, "123456": true, "12345678": true, "123456789": true, "1234567890": true,
	"qwerty": true, "qwerty123": true, "111111": true, "abc123": true, "iloveyou": true, "admin": true,
	"admin123": true, "welcome": true, "letmein": true, "monkey": true, "dragon": true, "000000": true,
	"passw0rd": true, "p@ssw0rd": true, "root": true, "toor": true, "changeme": true, "secret": true,
}

// weakReason says why a password is weak, or "" if it is fine.
func weakReason(p string) string {
	if commonPasswords[strings.ToLower(p)] {
		return "common"
	}
	n := len([]rune(p))
	classes := 0
	var lo, up, di, ot bool
	for _, r := range p {
		switch {
		case unicode.IsLower(r):
			lo = true
		case unicode.IsUpper(r):
			up = true
		case unicode.IsDigit(r):
			di = true
		default:
			ot = true
		}
	}
	for _, b := range []bool{lo, up, di, ot} {
		if b {
			classes++
		}
	}
	// A long passphrase is fine with one class; short ones need variety.
	switch {
	case n < 8:
		return "short"
	case n < 12 && classes < 3:
		return "simple"
	case n < 16 && classes < 2:
		return "simple"
	}
	return ""
}

func (a *App) passwordHealth(vs []*store.View) map[string]any {
	type sec struct {
		v   *store.View
		val string
	}
	var secs []sec
	checked := 0
	for _, v := range active(vs) {
		if v.Type != "login" && v.Type != "server" {
			continue
		}
		checked++
		for _, f := range v.Fields {
			if f.Secret && f.V != "" && (f.K == "pass" || f.K == "password") {
				secs = append(secs, sec{v, f.V})
				break
			}
		}
	}
	byHash := map[[32]byte][]string{}
	for _, s := range secs {
		h := sha256.Sum256([]byte(s.val))
		byHash[h] = append(byHash[h], s.v.ID)
	}
	issues := map[string]*healthIssue{}
	add := func(v *store.View, p string) {
		is := issues[v.ID]
		if is == nil {
			is = &healthIssue{ID: v.ID, Title: v.Title, Type: v.Type, Where: where(v)}
			issues[v.ID] = is
		}
		is.Problems = append(is.Problems, p)
	}
	counts := map[string]int{"weak": 0, "reused": 0, "old": 0}
	old := a.now().AddDate(-1, 0, 0)
	for _, s := range secs {
		if r := weakReason(s.val); r != "" {
			add(s.v, map[string]string{"common": "Weak: a very common password", "short": "Weak: under 8 characters", "simple": "Weak: short and simple"}[r])
			counts["weak"]++
		}
		h := sha256.Sum256([]byte(s.val))
		if n := len(byHash[h]); n > 1 {
			add(s.v, fmt.Sprintf("Reused in %d places", n))
			counts["reused"]++
		}
		if s.v.Updated.Before(old) {
			months := int(a.now().Sub(s.v.Updated).Hours() / 24 / 30)
			add(s.v, fmt.Sprintf("Not changed for %d months", months))
			counts["old"]++
		}
	}
	out := make([]*healthIssue, 0, len(issues))
	for _, is := range issues {
		out = append(out, is)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].Problems) != len(out[j].Problems) {
			return len(out[i].Problems) > len(out[j].Problems)
		}
		return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title)
	})
	return map[string]any{"checked": checked, "with_password": len(secs), "issues": out, "counts": counts, "at": a.now().Format(time.RFC3339)}
}
