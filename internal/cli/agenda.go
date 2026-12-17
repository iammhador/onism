package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"vault/internal/desktop"
	"vault/internal/fsutil"
	"vault/internal/keys"
	"vault/internal/store"
)

// The agenda is a small list of upcoming reminders (title, place, time) from
// the default group, written to a private runtime directory (tmpfs on the
// laptops) whenever the vault is used while unlocked. It lets the bar widget
// and reminder notifications work while the vault is locked, at the cost of
// those titles sitting in memory-backed storage readable by your own user.
// Items in other groups ("high") never go into it.

type agendaItem struct {
	ID      string `json:"id"`
	Type    string `json:"type,omitempty"` // "meeting" or "reminder" (any timed item)
	Title   string `json:"title"`
	Where   string `json:"where"`
	Due     string `json:"due"`
	Overdue bool   `json:"overdue"`
}

type agendaFile struct {
	Generated time.Time    `json:"generated"`
	Items     []agendaItem `json:"items"`
	// Ahead: notices to give some days before a renewal (type "renewal";
	// due is when to give the notice, the title says what is coming).
	Ahead []agendaItem `json:"ahead,omitempty"`
}

func (a *App) runtimeDir() string {
	abs, err := filepath.Abs(a.Home)
	if err != nil {
		abs = a.Home
	}
	h := sha256.Sum256([]byte(abs))
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "vault-"+hex.EncodeToString(h[:6]))
}

func (a *App) agendaPath() string { return filepath.Join(a.runtimeDir(), "agenda.json") }

// writeAgenda stores upcoming reminders from the default group.
func (a *App) writeAgenda(vs []*store.View) {
	def := a.defaultGroup()
	now := a.now()
	var items []agendaItem
	for _, v := range vs {
		if v.Deleted || v.Done || v.WS.Group != def {
			continue
		}
		t, ok := dueTime(v)
		if !ok || t.Before(now.AddDate(0, 0, -7)) || t.After(now.AddDate(0, 0, 30)) || !isPending(v, now) {
			continue
		}
		typ := "reminder"
		if v.Type == "meeting" {
			typ = "meeting"
		}
		items = append(items, agendaItem{ID: v.ID, Type: typ, Title: v.Title, Where: where(v), Due: t.Format(time.RFC3339)})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Due < items[j].Due })
	b, _ := json.Marshal(agendaFile{Generated: now, Items: items, Ahead: aheadItems(vs, def, now)})
	dir := a.runtimeDir()
	if os.MkdirAll(dir, 0o700) == nil {
		_ = os.Chmod(dir, 0o700)
		_ = fsutil.WriteAtomic(a.agendaPath(), b, 0o600)
	}
}

// refreshAgendaQuiet rebuilds the agenda only if the default group is
// unlocked, without extending its timeout (used after background syncs).
func (a *App) refreshAgendaQuiet() {
	def := a.defaultGroup()
	gmk, err := a.cache.Peek(def)
	if err != nil {
		return
	}
	wss, err := keys.LoadWorkspaces(a.Home, def, gmk)
	if err != nil {
		return
	}
	st, err := a.store()
	if err != nil {
		return
	}
	ents, _, err := st.Load(wss)
	if err != nil {
		return
	}
	a.writeAgenda(store.Materialize(ents))
}

func (a *App) readAgenda() agendaFile {
	var f agendaFile
	b, err := os.ReadFile(a.agendaPath())
	if err == nil {
		_ = json.Unmarshal(b, &f)
	}
	now := a.now()
	keep := f.Items[:0]
	for _, it := range f.Items {
		t, err := time.Parse(time.RFC3339, it.Due)
		if err != nil {
			continue
		}
		if it.Type == "meeting" {
			// Meetings are never overdue; once over they drop off.
			if !t.Add(meetingGrace).After(now) {
				continue
			}
		} else {
			it.Overdue = t.Before(now)
		}
		keep = append(keep, it)
	}
	f.Items = keep
	if f.Items == nil {
		f.Items = []agendaItem{}
	}
	return f
}

// cmdAgenda prints the cached agenda. It never unlocks or extends the lock.
func (a *App) cmdAgenda(args []string) error {
	fs, err := parseFlags(args, []string{"json"}, nil, nil)
	if err != nil {
		return err
	}
	f := a.readAgenda()
	if fs.b["json"] {
		gen := ""
		if !f.Generated.IsZero() {
			gen = f.Generated.Format(time.RFC3339)
		}
		ahead := f.Ahead
		if ahead == nil {
			ahead = []agendaItem{}
		}
		return a.writeJSON(map[string]any{"generated": gen, "items": f.Items, "ahead": ahead})
	}
	a.printAgenda(f.Items, time.Time{})
	return nil
}

func (a *App) printAgenda(items []agendaItem, until time.Time) int {
	n := 0
	now := a.now()
	for _, it := range items {
		t, err := time.Parse(time.RFC3339, it.Due)
		if err != nil || (!until.IsZero() && t.After(until)) {
			continue
		}
		when := t.Local().Format("Mon 02 Jan 3:04 PM") + " (" + rel(t, now) + ")"
		if it.Overdue {
			when = a.sty.red(when)
		}
		fmt.Fprintf(a.out, "%s  %s  %s\n", when, it.Title, a.sty.dim(it.Where))
		n++
	}
	return n
}

// cmdToday prints today's and overdue reminders, e.g. from ~/.bashrc.
func (a *App) cmdToday(args []string) error {
	fs, err := parseFlags(args, []string{"quiet-empty"}, nil, nil)
	if err != nil {
		return err
	}
	now := a.now()
	end := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, now.Location())
	f := a.readAgenda()
	var buf []agendaItem
	for _, it := range f.Items {
		if t, err := time.Parse(time.RFC3339, it.Due); err == nil && !t.After(end) {
			buf = append(buf, it)
		}
	}
	if len(buf) == 0 {
		if !fs.b["quiet-empty"] {
			fmt.Fprintln(a.out, a.sty.dim("nothing due today"))
		}
		return nil
	}
	fmt.Fprintln(a.out, a.sty.dim("TODAY · "+now.Format("Mon 02 Jan")))
	a.printAgenda(buf, end)
	return nil
}

// cmdNotify sends desktop/phone notifications for reminders that are due or
// coming up. Run every minute by a timer; it never unlocks anything.
func (a *App) cmdNotify(args []string) error {
	if appMode() {
		return nil // the Android app schedules its own notifications
	}
	statePath := filepath.Join(a.runtimeDir(), "notified.json")
	sent := map[string]int64{}
	if b, err := os.ReadFile(statePath); err == nil {
		_ = json.Unmarshal(b, &sent)
	}
	now := a.now()
	lead := time.Duration(a.Cfg.RemindBefore) * time.Minute
	changed := false
	f := a.readAgenda()
	for _, it := range f.Items {
		t, err := time.Parse(time.RFC3339, it.Due)
		if err != nil {
			continue
		}
		soonKey, dueKey := it.ID+"|"+it.Due+"|soon", it.ID+"|"+it.Due+"|due"
		nowWord, kind := "Due now", "In "
		if it.Type == "meeting" {
			nowWord, kind = "Meeting now", "Meeting in "
		}
		switch {
		case !now.Before(t) && now.Sub(t) < 6*time.Hour && sent[dueKey] == 0:
			notify(nowWord+" · "+t.Local().Format("3:04 PM"), it.Title+"  ·  "+it.Where, true)
			sent[dueKey], sent[soonKey], changed = now.Unix(), now.Unix(), true
		case lead > 0 && now.Before(t) && t.Sub(now) <= lead && sent[soonKey] == 0:
			notify(kind+rel(t, now)[3:]+" · "+t.Local().Format("3:04 PM"), it.Title+"  ·  "+it.Where, false)
			sent[soonKey], changed = now.Unix(), true
		}
	}
	// Renewals: one notice some days before (the day itself is a reminder).
	for _, it := range f.Ahead {
		t, err := time.Parse(time.RFC3339, it.Due)
		key := it.ID + "|" + it.Due + "|ahead"
		if err != nil || now.Before(t) || now.Sub(t) > 24*time.Hour || sent[key] != 0 {
			continue
		}
		notify("Coming up", it.Title+"  ·  "+it.Where, false)
		sent[key], changed = now.Unix(), true
	}
	if changed {
		for k, ts := range sent {
			if now.Unix()-ts > 30*24*3600 {
				delete(sent, k)
			}
		}
		b, _ := json.Marshal(sent)
		_ = os.MkdirAll(a.runtimeDir(), 0o700)
		_ = fsutil.WriteAtomic(statePath, b, 0o600)
	}
	return nil
}

// notify shows a notification: termux-notification on the phone (with
// Nothing red LED), Omarchy's notifier or notify-send on computers.
func notify(title, body string, urgent bool) {
	if os.Getenv("WAYLAND_DISPLAY") == "" {
		if p, err := exec.LookPath("termux-notification"); err == nil {
			args := []string{"--title", title, "--content", body, "--group", "vault",
				"--led-color", "d71921", "--priority", "high"}
			if urgent {
				args = append(args, "--vibrate", "200,120,200")
			}
			_ = exec.Command(p, args...).Run()
			return
		}
	}
	for _, p := range []string{"omarchy-notification-send", "/usr/share/omarchy/bin/omarchy-notification-send"} {
		if path, err := exec.LookPath(p); err == nil {
			u := "normal"
			if urgent {
				u = "critical"
			}
			_ = exec.Command(path, "--app-name", "ONISM", "-g", "\U000f009c", "-u", u, title, body).Run()
			return
		}
	}
	if p, err := exec.LookPath("notify-send"); err == nil {
		args := []string{"-a", "ONISM", title, body}
		if urgent {
			args = append([]string{"-u", "critical"}, args...)
		}
		_ = exec.Command(p, args...).Run()
		return
	}
	noNotify.Do(func() {
		fmt.Fprintln(os.Stderr, "onism: can't show notifications: "+desktop.Missing("notify-send"))
	})
}

var noNotify sync.Once
