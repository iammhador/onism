// Package capture parses one-line input such as
//
//	@mobileapp client wants dark mode #ui     (or +ui in a shell)
//	@personal !tomorrow 10:00 dentist
//	@acme login cPanel user=acmeadmin url=https://cp.example.com
//	@acme server VPS host=1.2.3.4 user=root
//	@acme env DB_URL
//	https://figma.com/file/abc #design
//
// Secrets are never taken from the line: shell history, /proc/<pid>/cmdline
// and launcher input boxes would all see them. The CLI prompts for them.
package capture

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"vault/internal/entry"
)

// Parsed is the result of reading a capture line.
type Parsed struct {
	Target   string // after "@", "" if none
	Type     string // explicit or inferred
	TypeSet  bool   // type was given explicitly
	Due      *time.Time
	Tags     []string
	Title    string
	Fields   []entry.Field
	Body     string
	HasInput bool // anything besides target/type was given
}

var (
	ErrInlineSecret = errors.New("secrets are never taken on the command line; leave the value out and ONISM asks for it")
	fieldRe         = regexp.MustCompile(`^([a-z][a-z0-9_-]{0,31})=(.+)$`)
	secretKeys      = map[string]bool{
		"pass": true, "password": true, "passwd": true, "pw": true, "secret": true,
		"token": true, "key": true, "apikey": true, "api_key": true, "api-key": true,
		"pin": true, "otp": true, "totp": true, "value": true, "private_key": true,
	}
)

// IsSecretKey reports whether a field name is always treated as secret.
func IsSecretKey(k string) bool { return secretKeys[strings.ToLower(k)] }

// Parse reads tokens (already split like shell words).
func Parse(tokens []string, now time.Time) (*Parsed, error) {
	p := &Parsed{}
	type word struct {
		text  string
		field *entry.Field
	}
	var words []word
	var urls []string
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch {
		case tok == "--":
			p.Body = strings.TrimSpace(strings.Join(tokens[i+1:], " "))
			i = len(tokens)
		case strings.HasPrefix(tok, "@") && len(tok) > 1 && p.Target == "" && len(words) == 0:
			p.Target = tok[1:]
		case (strings.HasPrefix(tok, "#") || strings.HasPrefix(tok, "+")) && len(tok) > 1 && unicode.IsLetter([]rune(tok[1:])[0]):
			// "+tag" is the shell-safe spelling: bash treats " #tag" as a comment.
			p.Tags = append(p.Tags, strings.ToLower(tok[1:]))
		case strings.HasPrefix(tok, "!") && len(tok) > 1:
			next := ""
			if i+1 < len(tokens) {
				next = tokens[i+1]
			}
			when, rest, quoted := strings.Cut(tok[1:], " ") // "!tomorrow 10:00" in quotes is one word
			if quoted {
				next = strings.TrimSpace(rest)
			}
			t, used, err := ParseWhen(when, next, now)
			if err == nil && quoted && !used && next != "" {
				_, _, err = ParseWhen(tok[1:], "", now) // what is left isn't a time: say so
			}
			if err != nil {
				return nil, err
			}
			p.Due = &t
			if used && !quoted {
				i++
			}
		case !p.TypeSet && len(words) == 0 && entry.IsType(strings.ToLower(tok)):
			p.Type, p.TypeSet = strings.ToLower(tok), true
		case isURL(tok):
			urls = append(urls, tok)
			words = append(words, word{text: tok})
		default:
			if m := fieldRe.FindStringSubmatch(tok); m != nil {
				f := entry.Field{K: m[1], V: m[2], Secret: IsSecretKey(m[1])}
				words = append(words, word{text: tok, field: &f})
			} else {
				words = append(words, word{text: tok})
			}
		}
	}

	if !p.TypeSet {
		switch {
		case p.Due != nil:
			p.Type = "reminder"
		case len(urls) > 0 && len(words) <= 3:
			p.Type = "link"
		default:
			p.Type = "note"
		}
	}

	// Notes and reminders keep k=v text as written; other types turn it into
	// fields. Links keep the URL as a field.
	takeFields := p.Type != "note" && p.Type != "reminder"
	var title []string
	for _, w := range words {
		switch {
		case w.field != nil && takeFields:
			if w.field.Secret {
				return nil, fmt.Errorf("%s=…: %w", w.field.K, ErrInlineSecret)
			}
			p.Fields = append(p.Fields, *w.field)
		case p.Type == "link" && isURL(w.text) && !hasField(p.Fields, "url"):
			p.Fields = append(p.Fields, entry.Field{K: "url", V: w.text})
		default:
			title = append(title, w.text)
		}
	}
	p.Title = strings.TrimSpace(strings.Join(title, " "))
	if p.Title == "" && p.Type == "link" {
		if f, ok := fieldValue(p.Fields, "url"); ok {
			if u, err := url.Parse(f); err == nil {
				p.Title = u.Host + strings.TrimSuffix(u.Path, "/")
			}
		}
	}
	if p.Title == "" && p.Body != "" {
		first, _, _ := strings.Cut(p.Body, "\n")
		p.Title = first
	}
	p.HasInput = p.Title != "" || p.Body != "" || len(p.Fields) > 0
	return p, nil
}

func isURL(s string) bool {
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

func hasField(fs []entry.Field, k string) bool { _, ok := fieldValue(fs, k); return ok }

func fieldValue(fs []entry.Field, k string) (string, bool) {
	for _, f := range fs {
		if f.K == k {
			return f.V, true
		}
	}
	return "", false
}

// Split breaks a line into words like a shell would for quotes: "a b" and
// 'a b' are one word, backslash escapes the next character.
func Split(line string) ([]string, error) {
	var out []string
	var cur strings.Builder
	inWord := false
	var quote rune
	esc := false
	for _, r := range line {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\' && quote != '\'':
			esc, inWord = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, inWord = r, true
		case unicode.IsSpace(r):
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unclosed quote")
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out, nil
}
