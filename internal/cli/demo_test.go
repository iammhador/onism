package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"vault/internal/demo"
	"vault/internal/remote"
)

// The online demo's made-up studio must look real to ONISM: every check and
// tool gets an answer that it can read.
func TestDemoWorld(t *testing.T) {
	base := zzEnv(t)
	w := demo.NewWorld()
	dial, web := remote.Dial, remote.Web
	remote.Dial, remote.Web = w.Dial, w.Internet()
	t.Cleanup(func() { remote.Dial, remote.Web = dial, web })
	z := zzNew(t, base, "demo", time.Hour)
	call := func(method, path string, body any) (map[string]any, error) {
		code, m, raw := z.do(method, path, body)
		if code/100 != 2 {
			return nil, &demo.CallError{Status: code, Body: json.RawMessage(raw)}
		}
		return m, nil
	}
	if err := w.Seed(z.home, call); err != nil {
		t.Fatal(err)
	}
	has := func(what string, m map[string]any, words ...string) {
		t.Helper()
		b, _ := json.Marshal(m)
		for _, x := range words {
			if !strings.Contains(string(b), x) {
				t.Errorf("%s: no %q in %.900s", what, x, b)
			}
		}
	}
	st := z.must("GET", "/api/monitor/status", nil)
	ids := map[string]string{}
	for _, x := range st["servers"].([]any) {
		s := x.(map[string]any)
		ids[s["title"].(string)] = s["id"].(string)
		has("status", s, `"up":true`, `"mem_pct":`, `"net_rx":`, `"disk_pct":`)
		if n := len(s["history"].([]any)); n < 90 {
			t.Errorf("%v: %d points of history", s["title"], n)
		}
	}
	if len(ids) != len(w.List) {
		t.Fatalf("servers: %v", ids)
	}
	has("websites", st, "harbourcafe.example", "cert_expires", "domain_expires")
	has("claude", st, "claude-booking", `"waiting"`)
	web1, shop, studio := ids["Client websites"], ids["Oak Bikes shop server"], ids["Studio computer"]
	id := func(s string) map[string]any { return map[string]any{"id": s} }
	has("live", z.must("POST", "/api/x/monitor/live", map[string]any{}), `"cpu":`)
	has("processes", z.must("POST", "/api/x/server/processes", id(web1)), "nginx", `"cpu":`)
	has("docker", z.must("POST", "/api/x/server/docker", id(web1)), "umami", "running")
	has("docker stop", z.must("POST", "/api/x/server/docker-action", map[string]any{"id": web1, "name": "umami", "action": "stop"}), "Exited")
	has("services", z.must("POST", "/api/x/server/services", id(shop)), "mariadb.service", "failed")
	has("security", z.must("POST", "/api/x/server/security", id(shop)), "findings", "388")
	has("usage", z.must("POST", "/api/x/claude/usage", id(studio)), "booking")
	has("diff", z.must("POST", "/api/x/claude/diff", map[string]any{"id": studio, "dir": "/home/deploy/booking"}), "index.html", "Sunday, 10 to 16")
	has("snippet", z.must("POST", "/api/x/snippet/run", map[string]any{"servers": []string{web1}, "command": "cd booking && python3 check.py"}), "all good")
	has("screen", z.must("POST", "/api/x/vnc/open", id(studio)), `"ticket"`)
	has("sync", z.must("POST", "/api/sync", map[string]any{}))
	has("renewals", z.must("GET", "/api/renewals", nil), "Fern Yoga domain", "Design app")

	files := func(op string, b map[string]any) map[string]any {
		b["id"] = web1
		return z.must("POST", "/api/x/files/"+op, b)
	}
	files("write", map[string]any{"path": "~/booking/new.txt", "text": "hello"})
	has("read", z.must("GET", "/api/x/files/read?id="+web1+"&path=~/booking/new.txt", nil), `"hello"`)
	files("mkdir", map[string]any{"path": "~/booking/a"})
	files("rename", map[string]any{"path": "~/booking/new.txt", "to": "~/booking/a/b.txt"})
	files("rm", map[string]any{"path": "~/booking/a", "recursive": true})
	has("list", z.must("GET", "/api/x/files/ls?id="+web1+"&path=~/booking", nil), "server.js")

	z.must("POST", "/api/lock", map[string]any{})
	z.must("POST", "/api/unlock", map[string]any{"passphrase": demo.Passphrase})
}
