package cli

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"vault/internal/store"
)

// Calendar feed: meetings and reminders as iCalendar (RFC 5545), for
// calendar apps on this computer (subscribe to the local URL) or to import
// as a file. Only titles, times, places and meeting links are included;
// never notes, fields or secrets.

// calendarToken is a read-only token for the feed URL, derived from the
// app token so it changes with it but can't be used for anything else.
func calendarToken(appToken string) string {
	m := hmac.New(sha256.New, []byte(appToken))
	m.Write([]byte("vault-calendar-feed"))
	return hex.EncodeToString(m.Sum(nil))[:32]
}

func icsEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`)
	return r.Replace(s)
}

// icsFold folds a content line at 75 octets without splitting a UTF-8 rune.
func icsFold(line string) string {
	var b strings.Builder
	n := 0
	for _, r := range line {
		l := len(string(r))
		if n+l > 75 {
			b.WriteString("\r\n ")
			n = 1
		}
		b.WriteRune(r)
		n += l
	}
	b.WriteString("\r\n")
	return b.String()
}

// buildICS returns the calendar for items with a time: from 60 days ago on,
// not archived, finished items left out.
func (a *App) buildICS(vs []*store.View) []byte {
	var b strings.Builder
	w := func(s string) { b.WriteString(icsFold(s)) }
	w("BEGIN:VCALENDAR")
	w("VERSION:2.0")
	w("PRODID:-//ONISM//ONISM 1.0//EN")
	w("CALSCALE:GREGORIAN")
	w("METHOD:PUBLISH")
	w("X-WR-CALNAME:ONISM")
	w("REFRESH-INTERVAL;VALUE=DURATION:PT15M")
	w("X-PUBLISHED-TTL:PT15M")
	stamp := a.now().UTC().Format("20060102T150405Z")
	from := a.now().AddDate(0, 0, -60)
	for _, v := range active(vs) {
		t, ok := dueTime(v)
		if !ok || v.Done || t.Before(from) {
			continue
		}
		dur := 15 * time.Minute
		if v.Type == "meeting" {
			dur = time.Hour
		}
		w("BEGIN:VEVENT")
		w("UID:" + v.ID + "@onism")
		w("DTSTAMP:" + stamp)
		w("DTSTART:" + t.UTC().Format("20060102T150405Z"))
		w("DTEND:" + t.Add(dur).UTC().Format("20060102T150405Z"))
		w("SUMMARY:" + icsEscape(v.Title))
		desc := "@" + where(v)
		if f, ok := v.Field("with"); ok && f.V != "" && !f.Secret {
			desc += "\nWith: " + f.V
		}
		if f, ok := v.Field("url"); ok && f.V != "" && !f.Secret {
			w("URL:" + icsEscape(f.V))
			if v.Type == "meeting" {
				w("LOCATION:" + icsEscape(f.V))
			}
		}
		w("DESCRIPTION:" + icsEscape(desc))
		w("CATEGORIES:" + icsEscape(strings.ToUpper(v.Type)))
		if v.Type == "reminder" || v.Type == "meeting" {
			w("BEGIN:VALARM")
			w("ACTION:DISPLAY")
			w("DESCRIPTION:" + icsEscape(v.Title))
			w("TRIGGER:-PT10M")
			w("END:VALARM")
		}
		w("END:VEVENT")
	}
	w("END:VCALENDAR")
	return []byte(b.String())
}
