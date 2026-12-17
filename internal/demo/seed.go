package demo

import (
	"crypto/ed25519"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"regexp"
	"time"

	"golang.org/x/crypto/ssh"

	"vault/internal/monitor"
)

// Passphrase opens the demo after it was locked. It isn't a secret.
const Passphrase = "demo passphrase"

// Seed fills an empty vault through ONISM's own API, as a person would.
func (w *World) Seed(home string, call func(method, path string, body any) (map[string]any, error)) error {
	var err error
	must := func(path string, body any) map[string]any {
		if err != nil {
			return nil
		}
		var m map[string]any
		if m, err = call("POST", path, body); err != nil {
			err = fmt.Errorf("demo: %s: %w", path, err)
		}
		return m
	}
	type m = map[string]any
	id := func(r m) string { it, _ := r["item"].(m); s, _ := it["id"].(string); return s }
	line := func(s string) string { return id(must("/api/add", m{"line": s, "skip": true})) }
	form := func(typ, title, where, body string, tags []string, secret, totp, when string, kv ...string) string {
		fields := []m{}
		for i := 0; i+1 < len(kv); i += 2 {
			fields = append(fields, m{"k": kv[i], "v": kv[i+1]})
		}
		return id(must("/api/add", m{"form": m{"type": typ, "title": title, "where": where, "body": body, "tags": tags, "fields": fields, "when": when}, "secret": secret, "totp": totp, "skip": true}))
	}
	now := time.Now()
	on := func(days int) string { return now.AddDate(0, 0, days).Format("2006-01-02") }
	soon := func(h time.Duration) string { // later today; past eleven in the evening, tomorrow
		t := now.Add(h).Truncate(30 * time.Minute)
		return t.Format("2006-01-02 15:04")
	}

	must("/api/setup/init", m{"passphrase": Passphrase})

	_, priv, _ := ed25519.GenerateKey(nil)
	block, kerr := ssh.MarshalPrivateKey(priv, "northbeam")
	if kerr != nil {
		return kerr
	}
	key := id(must("/api/sshkey/import", m{"title": "Northbeam key", "key": string(pem.EncodeToMemory(block))}))
	servers := map[string]*Host{}
	for _, h := range w.List {
		more := []string{"host", h.Addr, "port", "22", "user", h.User}
		if h.Claude {
			more = append(more, "claude", "on")
		}
		sid := form("server", h.Title, h.Where, "", nil, "", "", "", more...)
		must("/api/sshkey/use", m{"server": sid, "key": key})
		if err != nil {
			return err
		}
		// The first connection asks if this is the right server. Yes.
		if _, terr := call("POST", "/api/x/ssh/test", m{"id": sid}); terr != nil {
			if f := hostKey.FindStringSubmatch(terr.Error()); f != nil {
				must("/api/x/ssh/trust", m{"id": sid, "key": f[1]})
			}
		}
		must("/api/x/monitor/enable", m{"id": sid})
		servers[sid] = h
	}
	for _, x := range w.Sites {
		form("link", x.Title+" website", x.Where, "", nil, "", "", "", "url", x.URL, "watch", "on")
	}

	line("@personal link Bread recipe url=https://bread.example/sourdough")
	form("note", "Colours and type", "work/oak-bikes", "Forest green, cream, one heavy grotesque.\n\n- Headlines: 48 px\n- Text: 18 px\n- Buttons are green, never red", []string{"design"}, "", "", "")
	form("note", "Class cards on the front page", "work/fern-yoga", "Show the next three classes, with a button to book.\n\n- [x] Draw it\n- [ ] Ask Iris for the photos\n- [ ] Build it", []string{"idea"}, "", "", "")
	form("note", "Packing list", "personal", "- [x] Passport\n- [ ] Charger\n- [ ] Rain jacket", nil, "", "", "")
	for _, x := range []struct {
		days        int
		at, t, w, s string
	}{
		{-9, "10:00", "meeting", "work/oak-bikes", "Oak Bikes: first talk"}, {-7, "09:30", "meeting", "work", "Northbeam weekly plan"},
		{-3, "13:00", "meeting", "work/harbour-cafe", "Harbour Café: photo day"}, {1, "11:00", "meeting", "work/fern-yoga", "Fern Yoga: timetable with=Iris"},
		{4, "09:30", "meeting", "work", "Northbeam weekly plan"}, {6, "15:00", "meeting", "work/oak-bikes", "Oak Bikes: shop design with=Theo"},
		{11, "09:30", "meeting", "work", "Northbeam weekly plan"}, {-1, "18:00", "reminder", "personal", "Pay the electricity bill"},
		{1, "08:30", "reminder", "personal", "Dentist"}, {8, "12:00", "reminder", "personal", "Order the birthday cake"},
		{13, "16:00", "reminder", "work/oak-bikes", "Send the second invoice"},
	} {
		line(fmt.Sprintf("@%s %s !%s %s %s", x.w, x.t, on(x.days), x.at, x.s))
	}
	form("meeting", "Harbour Café: menu review", "work/harbour-cafe", "## Agenda\n- The Greek menu page\n- Photos of the terrace\n\n## Decisions\n", nil, "", "", soon(2*time.Hour), "with", "Rosa", "url", "https://meet.example/harbour")
	form("reminder", "Send the menu page to the owner", "work/harbour-cafe", "", nil, "", "", soon(3*time.Hour))
	form("reminder", "Call Rosa about the photos", "work/harbour-cafe", "", nil, "", "", soon(time.Hour))
	form("reminder", "Fern Yoga domain", "work/fern-yoga", "", []string{"renewal"}, "", "", on(9)+" 09:00", "renew", "year", "amount", "14 EUR", "remind", "14", "domain", "fernyoga.example")
	form("reminder", "Design app", "work", "", []string{"renewal"}, "", "", on(20)+" 09:00", "renew", "month", "amount", "12 EUR", "remind", "3")
	must("/api/log", m{"where": "personal", "text": "Ran 5 km along the river"})

	form("snippet", "Free disk space", "work", "", nil, "", "", "", "command", "df -h")
	form("snippet", "Check every page", "work", "", nil, "", "", "", "command", "cd booking && python3 check.py")
	form("login", "Wi-Fi at the studio", "work", "The small router by the window.", nil, "northbeam-Lantern-58", "", "", "user", "Northbeam")
	form("login", "Oak Bikes shop", "work/oak-bikes", "", []string{"client"}, "vK7-mellow-Quarry-29", "", "", "user", "studio@northbeam.example", "url", "https://shop.oakbikes.example/admin")
	form("login", "Harbour Café website", "work/harbour-cafe", "Rosa can reset the account if it is ever locked.", []string{"client"}, "tangerine-Orbit-41-velvet", "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP", "", "user", "studio@northbeam.example", "url", "https://harbourcafe.example/admin")

	if err != nil {
		return err
	}
	// A bucket of its own, so that "Sync now" works too.
	must("/api/remote", m{"account": "0123456789abcdef0123456789abcdef", "bucket": "onism", "access_key": "demo", "secret_key": "demo"})

	// The last day of measurements.
	st := monitor.LoadState(home)
	for sid, h := range servers {
		var past []monitor.Sample
		for i := 96; i > 0; i-- {
			t := now.Add(-time.Duration(i) * 15 * time.Minute)
			v := func(mid, by float64) float64 { return around(mid, by, float64(t.Unix())/4000) }
			past = append(past, monitor.Sample{T: t.Unix(), Up: true, CPU: v(h.CPU, h.CPU/3), Mem: v(h.Mem, 2), Disk: h.Disk, Load: v(h.CPU, h.CPU/3) / 100 * float64(h.Cores), Ms: 30 + i%9})
		}
		st.History[sid] = append(past, st.History[sid]...)
		if s := st.Servers[sid]; s != nil {
			s.Since = h.boot
		}
	}
	if serr := monitor.SaveState(home, st); serr != nil {
		return serr
	}
	must("/api/x/monitor/run", m{})
	return err
}

var hostKey = regexp.MustCompile(`"key":"([^"]+)"`)

// CallError is a refused API call, with the answer as it came.
type CallError struct {
	Status int
	Body   json.RawMessage
}

func (e *CallError) Error() string { return fmt.Sprintf("HTTP %d %s", e.Status, e.Body) }
