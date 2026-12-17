package cli

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"vault/internal/capture"
	"vault/internal/entry"
)

// The editor form: "key: value" header lines, a line with only "---", then
// the markdown body. Secret values show as a placeholder and are kept unless
// replaced. Lines starting with "# " in the header are comments.
//
//	title: cPanel
//	type: login
//	project: acme
//	tags: hosting, cpanel
//	due: 2026-11-26 10:00
//	user: acmeadmin
//	pass: <unchanged>
//	---
//	Notes in markdown…

const unchanged = "<unchanged>"

var reservedKeys = map[string]bool{"title": true, "type": true, "project": true, "tags": true, "due": true, "done": true}

func formFor(it entry.Item, body string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "title: %s\n", it.Title)
	fmt.Fprintf(&b, "type: %s\n", it.Type)
	fmt.Fprintf(&b, "project: %s\n", it.Project)
	fmt.Fprintf(&b, "tags: %s\n", strings.Join(it.Tags, ", "))
	due := ""
	if it.Due != "" {
		if t, err := time.Parse(time.RFC3339, it.Due); err == nil {
			due = t.Local().Format("2006-01-02 15:04")
		}
	}
	if it.Type == "reminder" || due != "" {
		fmt.Fprintf(&b, "due: %s\n", due)
	}
	for _, f := range it.Fields {
		v := f.V
		if f.Secret {
			v = unchanged
		}
		fmt.Fprintf(&b, "%s: %s\n", f.K, v)
	}
	b.WriteString("---\n")
	b.WriteString(body)
	if body != "" && !strings.HasSuffix(body, "\n") {
		b.WriteString("\n")
	}
	return b.String()
}

// parseForm reads the editor form back into an item. old supplies secret
// values that were left as the placeholder.
func parseForm(text string, old entry.Item, now time.Time) (entry.Item, error) {
	// The form doesn't show flags or attachments: keep them as they were.
	it := entry.Item{Done: old.Done, Pinned: old.Pinned, Archived: old.Archived, Files: old.Files, Extra: old.Extra}
	head, body, found := strings.Cut(text, "\n---\n")
	if !found {
		if strings.HasPrefix(text, "---\n") {
			head, body = "", strings.TrimPrefix(text, "---\n")
		} else if h, ok := strings.CutSuffix(text, "\n---"); ok {
			head, body = h, ""
		} else {
			return it, errors.New("missing the '---' line between the header and the body")
		}
	}
	it.Body = strings.TrimRight(body, "\n")
	for _, line := range strings.Split(head, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "# ") {
			continue
		}
		k, v, ok := strings.Cut(trim, ":")
		if !ok {
			return it, fmt.Errorf("header line without 'key: value': %q", trim)
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		forceSecret := strings.HasPrefix(k, "!")
		k = strings.TrimPrefix(k, "!")
		switch k {
		case "title":
			it.Title = v
		case "type":
			if v == "" {
				v = old.Type
			}
			if !entry.IsType(v) {
				return it, fmt.Errorf("unknown type %q (use %s)", v, strings.Join(entry.Types, ", "))
			}
			it.Type = v
		case "project":
			it.Project = v
		case "tags":
			for _, t := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
				it.Tags = append(it.Tags, strings.ToLower(strings.TrimPrefix(t, "#")))
			}
		case "due":
			if v == "" {
				continue
			}
			t, err := time.ParseInLocation("2006-01-02 15:04", v, now.Location())
			if err != nil {
				words := strings.Fields(v)
				next := ""
				if len(words) > 1 {
					next = words[1]
				}
				t, _, err = capture.ParseWhen(words[0], next, now)
				if err != nil {
					return it, fmt.Errorf("due: %w", err)
				}
			}
			it.Due = t.Format(time.RFC3339)
		default:
			if reservedKeys[k] {
				continue
			}
			if v == "" {
				continue // empty value removes the field
			}
			prev, had := old.Field(k)
			secret := forceSecret || capture.IsSecretKey(k) || (had && prev.Secret)
			if v == unchanged {
				if !had {
					continue
				}
				v = prev.V
			}
			it.SetField(entry.Field{K: k, V: v, Secret: secret})
		}
	}
	if it.Type == "" {
		it.Type = old.Type
	}
	if it.Title == "" {
		first, _, _ := strings.Cut(strings.TrimSpace(it.Body), "\n")
		it.Title = strings.TrimSpace(strings.TrimLeft(first, "# "))
	}
	return it, nil
}
