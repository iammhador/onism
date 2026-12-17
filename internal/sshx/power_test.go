package sshx

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParsePowerCheck(t *testing.T) {
	now := time.Now()
	ts := func(d time.Duration) string { return strconv.FormatInt(now.Add(-d).Unix(), 10) }
	out := "@os\nLinux\n@claude\n" +
		`{"event":"working","time":` + ts(time.Minute) + `,"tmux":"claude-shop","pane":"%1","payload":{"session_id":"a1","cwd":"/home/me/shop"}}` + "\n@@@\n" +
		`{"event":"stop","time":` + ts(time.Minute) + `,"payload":{"session_id":"a2","cwd":"/home/me/blog"}}` + "\n@@@\n" +
		`{"event":"working","time":` + ts(9*time.Hour) + `,"payload":{"session_id":"a3","cwd":"/home/me/old"}}` + "\n@@@\n" +
		"@tmux\nclaude-shop\nwork\n@users\nme tty1\nme pts/3\n@repos\n/home/me/shop\tmain\t3\t0\t1700000000\n/home/me/api\tdev\t0\t2\t1700000500\nbad line\n" +
		"@sched\n(st) \"poweroff\" 1796800000000000\n@end\n"
	p := ParsePowerCheck(out)
	if p.OS != "Linux" || len(p.Tmux) != 2 || len(p.Users) != 2 || len(p.Repos) != 2 || p.Scheduled != 1796800000 || p.SchedKind != "poweroff" {
		t.Fatalf("%+v", p)
	}
	if p.Repos[1].Unpushed != 2 || p.Repos[0].Changed != 3 || p.Repos[0].Branch != "main" {
		t.Fatalf("repos %+v", p.Repos)
	}
	busy := p.BusyClaude(now)
	if len(busy) != 1 || busy[0].Cwd != "/home/me/shop" {
		t.Fatalf("busy %+v", busy)
	}
	if q := ParsePowerCheck("@sched\n(st) \"\" 18446744073709551615\n"); q.Scheduled != 0 {
		t.Fatal("no shutdown pending read as one")
	}
}

func TestPowerRuleAndPermission(t *testing.T) {
	r, ok := PowerRule("agency")
	if !ok || !strings.Contains(r, `subject.user == "agency"`) || !strings.Contains(r, "login1.power-off\"") || strings.Contains(r, "reboot") {
		t.Fatal(r)
	}
	for _, bad := range []string{"", "root\" || true", "a b", "Me"} {
		if _, ok := PowerRule(bad); ok {
			t.Fatalf("%q accepted", bad)
		}
	}
	if !PowerNeedsPermission("Failed to set wall message, ignoring: Interactive authentication required.\nCall to ScheduleShutdown failed: Access denied") || PowerNeedsPermission("Shutdown scheduled for Wed") {
		t.Fatal("permission detection")
	}
}
