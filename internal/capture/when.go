package capture

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	relRe   = regexp.MustCompile(`^\+(\d+)(m|min|h|d|w)$`)
	timeRe  = regexp.MustCompile(`^(\d{1,2})(?::(\d{2}))?\s*(am|pm)?$`)
	isoRe   = regexp.MustCompile(`^(\d{4})-(\d{1,2})-(\d{1,2})$`)
	dmyRe   = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})(?:/(\d{2,4}))?$`)
	weekday = map[string]time.Weekday{
		"sun": time.Sunday, "sunday": time.Sunday,
		"mon": time.Monday, "monday": time.Monday,
		"tue": time.Tuesday, "tues": time.Tuesday, "tuesday": time.Tuesday,
		"wed": time.Wednesday, "wednesday": time.Wednesday,
		"thu": time.Thursday, "thur": time.Thursday, "thurs": time.Thursday, "thursday": time.Thursday,
		"fri": time.Friday, "friday": time.Friday,
		"sat": time.Saturday, "saturday": time.Saturday,
	}
)

// DefaultHour is the time used when only a day is given.
const DefaultHour = 9

// parseClock parses "10:00", "9am", "10:30pm", "22". A bare number without
// ":" or am/pm is accepted only when strict is false.
func parseClock(s string, strict bool) (h, m int, ok bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	mm := timeRe.FindStringSubmatch(s)
	if mm == nil {
		return 0, 0, false
	}
	if strict && mm[2] == "" && mm[3] == "" {
		return 0, 0, false
	}
	h, _ = strconv.Atoi(mm[1])
	if mm[2] != "" {
		m, _ = strconv.Atoi(mm[2])
	}
	if mm[3] != "" && (h < 1 || h > 12) {
		return 0, 0, false
	}
	switch mm[3] {
	case "am":
		if h == 12 {
			h = 0
		}
	case "pm":
		if h < 12 {
			h += 12
		}
	}
	if h > 23 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}

// IsClock reports whether s looks like a time of day ("10:00", "9pm").
func IsClock(s string) bool {
	_, _, ok := parseClock(strings.TrimPrefix(s, "!"), true)
	return ok
}

// ParseWhen parses a date/time expression (without the leading "!") relative
// to now. next is the following token; if it is a time of day it is consumed
// and usedNext is true.
//
//	+30m +2h +3d +1w        relative
//	10:00 9am 10:30pm        today, or tomorrow if already past
//	today tonight tomorrow tmr mon..sun   day at 09:00 (tonight 20:00)
//	2026-12-01  25/12  25/12/2026         date (day-first)
//	tomorrow@10:00 or "tomorrow 10:00"   day with time
func ParseWhen(expr, next string, now time.Time) (t time.Time, usedNext bool, err error) {
	expr = strings.ToLower(strings.TrimSpace(expr))
	if expr == "" {
		return t, false, fmt.Errorf("empty date")
	}
	if m := relRe.FindStringSubmatch(expr); m != nil {
		n, _ := strconv.Atoi(m[1])
		switch m[2] {
		case "m", "min":
			return now.Add(time.Duration(n) * time.Minute).Truncate(time.Minute), false, nil
		case "h":
			return now.Add(time.Duration(n) * time.Hour).Truncate(time.Minute), false, nil
		case "d":
			return now.AddDate(0, 0, n).Truncate(time.Minute), false, nil
		case "w":
			return now.AddDate(0, 0, 7*n).Truncate(time.Minute), false, nil
		}
	}

	dayPart, clockPart, hasAt := strings.Cut(expr, "@")
	if !hasAt {
		dayPart = expr
		clockPart = ""
	}

	// Time only.
	if !hasAt {
		if h, m, ok := parseClock(dayPart, true); ok {
			t := at(now, h, m)
			if !t.After(now) {
				t = t.AddDate(0, 0, 1)
			}
			return t, false, nil
		}
	}

	day, defHour, err := parseDay(dayPart, now)
	if err != nil {
		return t, false, err
	}
	h, m := defHour, 0
	timeGiven := false
	if clockPart != "" {
		var ok bool
		if h, m, ok = parseClock(clockPart, false); !ok {
			return t, false, fmt.Errorf("can't read time %q", clockPart)
		}
		timeGiven = true
	} else if next != "" && IsClock(next) {
		h, m, _ = parseClock(strings.TrimPrefix(next, "!"), true)
		usedNext, timeGiven = true, true
	}
	t = at(day, h, m)
	// "mon" said on a Monday means next Monday, unless a later time today
	// was given.
	if wd, ok := weekday[dayPart]; ok && wd == now.Weekday() && (!timeGiven || !t.After(now)) {
		t = t.AddDate(0, 0, 7)
	}
	return t, usedNext, nil
}

func at(d time.Time, h, m int) time.Time {
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, d.Location())
}

func parseDay(s string, now time.Time) (time.Time, int, error) {
	switch s {
	case "today", "tod":
		return now, DefaultHour, nil
	case "tonight":
		return now, 20, nil
	case "tomorrow", "tmr", "tom", "tmrw":
		return now.AddDate(0, 0, 1), DefaultHour, nil
	}
	if wd, ok := weekday[s]; ok {
		d := (int(wd) - int(now.Weekday()) + 7) % 7
		return now.AddDate(0, 0, d), DefaultHour, nil
	}
	if m := isoRe.FindStringSubmatch(s); m != nil {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		d, _ := strconv.Atoi(m[3])
		return validDate(y, mo, d, now)
	}
	if m := dmyRe.FindStringSubmatch(s); m != nil {
		d, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		y := now.Year()
		explicitYear := m[3] != ""
		if explicitYear {
			y, _ = strconv.Atoi(m[3])
			if y < 100 {
				y += 2000
			}
		}
		t, h, err := validDate(y, mo, d, now)
		// "25/1" in December means next January.
		if err == nil && !explicitYear && at(t, 23, 59).Before(now) {
			t = t.AddDate(1, 0, 0)
		}
		return t, h, err
	}
	return time.Time{}, 0, fmt.Errorf("can't read date %q (try today, tomorrow, mon, 25/12, 2026-12-25, +2h, 10:00)", s)
}

func validDate(y, mo, d int, now time.Time) (time.Time, int, error) {
	t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, now.Location())
	if t.Day() != d || int(t.Month()) != mo {
		return t, 0, fmt.Errorf("no such date %d-%02d-%02d", y, mo, d)
	}
	return t, DefaultHour, nil
}
