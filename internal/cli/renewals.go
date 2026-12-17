package cli

import (
	"context"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"vault/internal/monitor"
	"vault/internal/remote"
	"vault/internal/store"
)

// Renewals: a reminder with a "renew" field is something that comes back: a
// subscription, a bill, a domain, a server. Marking it done moves it to its
// next date instead of closing it, and it gives a notice some days before
// (the "remind" field, 3 by default) as well as on the day.
//
// Fields: renew (week, month, quarter, year, once), amount ("9.99 USD"),
// remind (days before), renew_day (the day of the month it falls on, so the
// 31st stays the 31st after February) and domain (for a domain name).

var renewPeriods = map[string]bool{"week": true, "month": true, "quarter": true, "year": true, "once": true}

func renewOf(v *store.View) string {
	f, ok := v.Field("renew")
	if !ok {
		return ""
	}
	p := strings.ToLower(strings.TrimSpace(f.V))
	if !renewPeriods[p] {
		return ""
	}
	return p
}

func fieldText(v *store.View, k string) string {
	f, ok := v.Field(k)
	if !ok || f.Secret {
		return ""
	}
	return strings.TrimSpace(f.V)
}

// remindDays: how many days before the date to give notice (0: only on the day).
func remindDays(v *store.View) int {
	s := fieldText(v, "remind")
	if s == "" {
		return 3
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 3
	}
	if n > 60 {
		n = 60
	}
	return n
}

// addMonths moves t by n months and keeps it on day (0: t's own day), or on
// the month's last day when the month is shorter.
func addMonths(t time.Time, n, day int) time.Time {
	if day < 1 || day > 31 {
		day = t.Day()
	}
	first := time.Date(t.Year(), t.Month(), 1, t.Hour(), t.Minute(), t.Second(), 0, t.Location()).AddDate(0, n, 0)
	last := first.AddDate(0, 1, -1).Day()
	if day > last {
		day = last
	}
	return time.Date(first.Year(), first.Month(), day, t.Hour(), t.Minute(), t.Second(), 0, t.Location())
}

// nextRenewal: the first date after now, at least one period after t.
func nextRenewal(t time.Time, period string, day int, now time.Time) time.Time {
	step := func(t time.Time) time.Time {
		switch period {
		case "week":
			return t.AddDate(0, 0, 7)
		case "quarter":
			return addMonths(t, 3, day)
		case "year":
			return addMonths(t, 12, day)
		}
		return addMonths(t, 1, day)
	}
	for i := 0; i < 2000; i++ {
		t = step(t)
		if t.After(now) {
			break
		}
	}
	return t
}

var amountRe = regexp.MustCompile(`^\s*([^\d\s.,+-]{0,4})\s*(\d[\d,]*(?:\.\d+)?)\s*([^\d\s.,]{0,5})\s*$`)

// parseAmount reads "9.99 USD", "$9.99", "৳1,200" or "1200".
func parseAmount(s string) (float64, string, bool) {
	m := amountRe.FindStringSubmatch(s)
	if m == nil {
		return 0, "", false
	}
	num := m[2]
	// "9,99": one comma with one or two digits after it is a decimal comma;
	// "1,200" and "1,200.50" have a thousands comma.
	if i := strings.LastIndex(num, ","); i >= 0 && strings.Count(num, ",") == 1 && !strings.Contains(num, ".") && len(num)-i-1 <= 2 {
		num = num[:i] + "." + num[i+1:]
	}
	n, err := strconv.ParseFloat(strings.ReplaceAll(num, ",", ""), 64)
	if err != nil {
		return 0, "", false
	}
	cur := m[1]
	if cur == "" {
		cur = m[3]
	}
	return n, strings.ToUpper(cur), true
}

type renewalJSON struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Where   string    `json:"where"`
	Due     string    `json:"due"`
	Renew   string    `json:"renew"`
	Amount  string    `json:"amount,omitempty"`
	Remind  int       `json:"remind"`
	Domain  string    `json:"domain,omitempty"`
	Days    int       `json:"days"` // whole days until the date; negative: late
	Overdue bool      `json:"overdue,omitempty"`
	Updated time.Time `json:"updated"`
}

// daysUntil counts calendar days from now's date to t's date.
func daysUntil(t, now time.Time) int {
	a := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	t = t.In(now.Location())
	b := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return int(b.Sub(a).Hours() / 24)
}

// renewals lists what is coming back, soonest first.
func renewals(vs []*store.View, now time.Time) []renewalJSON {
	out := []renewalJSON{}
	for _, v := range vs {
		p := renewOf(v)
		t, ok := dueTime(v)
		if p == "" || !ok || v.Deleted || v.Done || v.Archived {
			continue
		}
		out = append(out, renewalJSON{ID: v.ID, Title: v.Title, Where: where(v), Due: v.Due, Renew: p, Amount: fieldText(v, "amount"),
			Remind: remindDays(v), Domain: fieldText(v, "domain"), Days: daysUntil(t, now), Overdue: t.Before(now), Updated: v.Updated})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Due < out[j].Due })
	return out
}

// renewalTotals: what the repeating ones cost a month and a year, per currency.
func renewalTotals(items []renewalJSON) []map[string]any {
	per := map[string]float64{"week": 52.0 / 12, "month": 1, "quarter": 1.0 / 3, "year": 1.0 / 12}
	sum := map[string]float64{}
	var order []string
	for _, it := range items {
		n, cur, ok := parseAmount(it.Amount)
		if !ok || per[it.Renew] == 0 {
			continue
		}
		if _, seen := sum[cur]; !seen {
			order = append(order, cur)
		}
		sum[cur] += n * per[it.Renew]
	}
	out := []map[string]any{}
	for _, cur := range order {
		out = append(out, map[string]any{"currency": cur, "month": round2(sum[cur]), "year": round2(sum[cur] * 12)})
	}
	return out
}

func round2(f float64) float64 { return float64(int64(f*100+0.5)) / 100 }

// aheadTitle: the words of the notice given some days before.
func aheadTitle(v *store.View, period string, n int) string {
	when := "in " + strconv.Itoa(n) + " days"
	if n == 1 {
		when = "tomorrow"
	}
	verb := " renews "
	if period == "once" {
		verb = " is due "
	}
	s := v.Title + verb + when
	if a := fieldText(v, "amount"); a != "" {
		s += " · " + a
	}
	return s
}

// aheadItems: the notices to give before each renewal's date (the agenda
// keeps them apart from the reminders, so counts and lists don't change).
func aheadItems(vs []*store.View, def string, now time.Time) []agendaItem {
	var out []agendaItem
	for _, v := range vs {
		p := renewOf(v)
		t, ok := dueTime(v)
		if p == "" || !ok || v.Deleted || v.Done || v.Archived || v.WS.Group != def || !t.After(now) {
			continue
		}
		n := remindDays(v)
		if n == 0 {
			continue
		}
		at := t.AddDate(0, 0, -n)
		if at.After(now.AddDate(0, 0, 30)) {
			continue
		}
		out = append(out, agendaItem{ID: v.ID, Type: "renewal", Title: aheadTitle(v, p, n), Where: where(v), Due: at.Format(time.RFC3339)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Due < out[j].Due })
	return out
}

// renewForward moves a renewal to its next date (the caller saves it). ok is
// false for anything that isn't a repeating renewal.
func renewForward(v *store.View, now time.Time) (next string, ok bool) {
	p := renewOf(v)
	t, has := dueTime(v)
	if p == "" || p == "once" || !has {
		return "", false
	}
	day, _ := strconv.Atoi(fieldText(v, "renew_day"))
	orig, err := time.Parse(time.RFC3339, v.Due)
	if err != nil {
		return "", false
	}
	n := nextRenewal(t.In(orig.Location()), p, day, now)
	return n.Format(time.RFC3339), true
}

func (a *App) apiRenewals(r *http.Request, path string, post bool) (any, int, error, bool) {
	switch {
	case path == "renewals" && !post:
		vs, err := a.liveViews()
		if err != nil {
			return nil, 0, err, true
		}
		items := renewals(vs, a.now())
		return map[string]any{"items": items, "totals": renewalTotals(items)}, 200, nil, true
	}
	return nil, 0, nil, false
}

var domainNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

// xDomainExpiry asks the public registry data (RDAP) when a domain ends.
func (a *App) xDomainExpiry(r *http.Request) (any, error) {
	var b struct {
		Domain string `json:"domain"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	d := strings.ToLower(strings.TrimSpace(b.Domain))
	d = strings.TrimPrefix(strings.TrimPrefix(d, "https://"), "http://")
	if i := strings.IndexAny(d, "/:?#"); i >= 0 {
		d = d[:i]
	}
	d = strings.TrimSuffix(d, ".")
	if !domainNameRe.MatchString(d) {
		return nil, badReq("that isn't a domain name (for example: example.com)")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	reg := monitor.RegistrableDomain(d)
	exp, err := monitor.DomainExpiry(ctx, remote.HTTPClient(), "https://rdap.org/domain/", d)
	if err != nil {
		return map[string]any{"ok": false, "domain": reg, "message": "The registry gives no end date for " + reg + ". Type the date yourself."}, nil
	}
	return map[string]any{"ok": true, "domain": reg, "expires": exp.Format(time.RFC3339)}, nil
}
