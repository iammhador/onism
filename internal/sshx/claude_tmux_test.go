package sshx

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMergeAndRemoveBashrc(t *testing.T) {
	orig := "# my rc\nexport A=1\n"
	out, changed := MergeBashrc([]byte(orig))
	if !changed || !strings.HasPrefix(string(out), orig+"\n"+bashrcBegin) || strings.Count(string(out), "claude()") != 1 {
		t.Fatalf("merge:\n%s", out)
	}
	again, changed := MergeBashrc(out)
	if changed || string(again) != string(out) {
		t.Fatalf("second merge changed it:\n%s", again)
	}
	back, changed := RemoveBashrc(out)
	if !changed || string(back) != orig {
		t.Fatalf("remove gave %q", back)
	}
	if _, changed := RemoveBashrc([]byte(orig)); changed {
		t.Fatal("removing from a file without the block changed it")
	}
	// The hand-made version from before is replaced, not doubled.
	legacy := orig + "\n" + strings.Join(legacyBashrc, "\n") + "\n"
	out, _ = MergeBashrc([]byte(legacy))
	if strings.Count(string(out), "claude()") != 1 || strings.Contains(string(out), "command -v claude-in-tmux") {
		t.Fatalf("legacy not replaced:\n%s", out)
	}
	if back, _ := RemoveBashrc(out); string(back) != orig {
		t.Fatalf("legacy remove gave %q", back)
	}
	// No ~/.bashrc yet, and one without a final newline.
	if out, _ := MergeBashrc(nil); string(out) != BashrcBlock {
		t.Fatalf("empty: %q", out)
	}
	if out, _ := MergeBashrc([]byte("x=1")); !strings.HasPrefix(string(out), "x=1\n\n"+bashrcBegin) {
		t.Fatalf("no newline: %q", out)
	}
	// A begin marker someone cut the end off: left alone, block still added once.
	broken := orig + bashrcBegin + "\nstuff\n"
	if out, _ := RemoveBashrc([]byte(broken)); string(out) != broken {
		t.Fatal("half a block was removed")
	}
}

func TestRemoveClaudeHooks(t *testing.T) {
	in := `{"model":"opus","hooks":{"Stop":[{"hooks":[{"type":"command","command":"say done"}]}]}}`
	merged, _, _ := MergeClaudeHooks([]byte(in), "/home/me/"+ClaudeHookPath)
	out, changed, err := RemoveClaudeHooks(merged)
	if err != nil || !changed {
		t.Fatal(err, changed)
	}
	var m map[string]any
	_ = json.Unmarshal(out, &m)
	h := m["hooks"].(map[string]any)
	if m["model"] != "opus" || len(h) != 1 || !strings.Contains(string(out), "say done") || strings.Contains(string(out), "claude-hook") {
		t.Fatalf("%s", out)
	}
	if _, changed, _ := RemoveClaudeHooks(out); changed {
		t.Fatal("second remove changed something")
	}
	only, _, _ := MergeClaudeHooks([]byte(`{"model":"x"}`), "/h/"+ClaudeHookPath)
	out, _, _ = RemoveClaudeHooks(only)
	if strings.Contains(string(out), "hooks") {
		t.Fatalf("empty hooks left: %s", out)
	}
	if _, _, err := RemoveClaudeHooks([]byte("{oops")); err == nil {
		t.Fatal("bad JSON accepted")
	}
}

// The wrapper on a terminal: a session named like ONISM's, -2 when taken;
// not on a terminal or already in tmux: plain claude.
func TestClaudeTmuxWrapper(t *testing.T) {
	for _, p := range []string{"bash", "script"} {
		if _, err := exec.LookPath(p); err != nil {
			t.Skip("needs " + p)
		}
	}
	d := t.TempDir()
	bin := filepath.Join(d, "bin")
	proj := filepath.Join(d, "My_Proj")
	_ = os.MkdirAll(bin, 0o755)
	_ = os.MkdirAll(proj, 0o755)
	w := filepath.Join(d, "claude-in-tmux")
	_ = os.WriteFile(w, []byte(ClaudeTmuxScript), 0o755)
	log := filepath.Join(d, "log")
	taken := filepath.Join(d, "taken")
	_ = os.WriteFile(filepath.Join(bin, "tmux"), []byte("#!/bin/sh\necho \"tmux $*\" >> "+log+"\n"+
		"[ \"$1\" = has-session ] && { grep -qx \"${3#=}\" "+taken+"; exit $?; }\nexit 0\n"), 0o755)
	_ = os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\necho \"plain claude $*\" >> "+log+"\n"), 0o755)
	env := []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + d, "XDG_RUNTIME_DIR=" + d}
	run := func(tty bool, extra []string, args string) {
		var c *exec.Cmd
		if tty {
			c = exec.Command("script", "-qec", w+" "+args, "/dev/null")
		} else {
			c = exec.Command(w, strings.Fields(args)...)
		}
		c.Dir, c.Env = proj, append(env, extra...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	read := func() string { b, _ := os.ReadFile(log); _ = os.Remove(log); return string(b) }

	names := map[string]bool{}
	for _, at := range []time.Time{time.Now(), time.Now().Add(time.Minute)} {
		names[TmuxName("claude", "My_Proj-"+at.Format("0102-1504"))] = true
	}
	var base string
	for n := range names {
		base += n + "\n"
	}
	_ = os.WriteFile(taken, []byte(base), 0o644)
	run(true, nil, "--continue")
	got := read()
	ok := false
	for n := range names {
		if strings.Contains(got, "tmux new-session -s "+n+"-2 -c "+proj) {
			ok = true
		}
	}
	if !ok || strings.Contains(got, "plain claude") {
		t.Fatalf("want a new session %v-2 in %s:\n%s", names, proj, got)
	}
	run(false, nil, "--continue")
	if got := read(); !strings.Contains(got, "plain claude --continue") || strings.Contains(got, "new-session") {
		t.Fatalf("not on a terminal: %s", got)
	}
	run(true, []string{"TMUX=/x,1,0"}, "")
	if got := read(); !strings.Contains(got, "plain claude") || strings.Contains(got, "new-session") {
		t.Fatalf("inside tmux: %s", got)
	}
	run(true, nil, "mcp list")
	if got := read(); !strings.Contains(got, "plain claude mcp list") {
		t.Fatalf("subcommand: %s", got)
	}
}
