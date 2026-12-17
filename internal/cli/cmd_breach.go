package cli

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"vault/internal/breach"
	"vault/internal/remote"
	"vault/internal/store"
)

// Leak check (Settings → Password health → Check for leaks, `onism breach`):
// are any saved passwords in a known data breach? Only on request, and only
// 5 characters of each password's SHA-1 hash leave the device (see package
// breach). Results go to the person, never into the vault or the bucket.

type leakedItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Type  string `json:"type"`
	Where string `json:"where"`
	Count int    `json:"count"`
}

// savedPasswords: the password of each active login and server.
func savedPasswords(vs []*store.View) ([]*store.View, []string) {
	var items []*store.View
	var pass []string
	for _, v := range active(vs) {
		if v.Type != "login" && v.Type != "server" {
			continue
		}
		for _, f := range v.Fields {
			if f.Secret && f.V != "" && (f.K == "pass" || f.K == "password") {
				items = append(items, v)
				pass = append(pass, f.V)
				break
			}
		}
	}
	return items, pass
}

func (a *App) leakCheck(vs []*store.View) (map[string]any, error) {
	items, pass := savedPasswords(vs)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	counts, err := breach.Counts(ctx, remote.HTTPClient(), pass)
	for i := range pass {
		pass[i] = ""
	}
	if err != nil {
		return nil, err
	}
	leaked := []leakedItem{}
	for i, n := range counts {
		if n > 0 {
			v := items[i]
			leaked = append(leaked, leakedItem{ID: v.ID, Title: v.Title, Type: v.Type, Where: where(v), Count: n})
		}
	}
	sort.Slice(leaked, func(i, j int) bool { return leaked[i].Count > leaked[j].Count })
	return map[string]any{"checked": len(items), "leaked": leaked, "at": a.now().Format(time.RFC3339)}, nil
}

// cmdBreach: `onism breach` lists saved passwords found in data breaches.
func (a *App) cmdBreach(args []string) error {
	fs, err := parseFlags(args, []string{"json"}, nil, nil)
	if err != nil {
		return err
	}
	vs, _, _, err := a.views(true)
	if err != nil {
		return err
	}
	res, err := a.leakCheck(live(vs))
	if err != nil {
		return fail(exitErr, "leak check failed: %v", err)
	}
	if fs.b["json"] {
		return a.writeJSON(res)
	}
	leaked := res["leaked"].([]leakedItem)
	if len(leaked) == 0 {
		fmt.Fprintf(a.out, "no leaks · checked %d passwords against known data breaches\n", res["checked"])
		return nil
	}
	fmt.Fprintln(a.out, a.sty.red(fmt.Sprintf("%d of %d passwords are in known data breaches: change them", len(leaked), res["checked"])))
	for _, l := range leaked {
		fmt.Fprintf(a.out, "  %s  %s  %s\n", l.Title, a.sty.dim(l.Type+" · "+l.Where), a.sty.dim("seen "+humanCount(l.Count)+" times"))
	}
	return nil
}

func humanCount(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return strings.TrimSpace(fmt.Sprint(n))
}
