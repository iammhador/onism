package sshx

import (
	"context"
	"strings"
	"testing"
	"time"

	"vault/internal/sshx/sshtest"
)

func readUntil(t *testing.T, ch <-chan []byte, want string) string {
	t.Helper()
	var got strings.Builder
	deadline := time.After(3 * time.Second)
	for !strings.Contains(got.String(), want) {
		select {
		case b, ok := <-ch:
			if !ok {
				t.Fatalf("closed before %q; got %q", want, got.String())
			}
			got.Write(b)
		case <-deadline:
			t.Fatalf("timeout waiting for %q; got %q", want, got.String())
		}
	}
	return got.String()
}

func TestTerminalSessionLifecycle(t *testing.T) {
	s := sshtest.New(t)
	c, err := Dial(context.Background(), target(s), Auth{Password: "secret"}, Options{HostKeys: trusted(t, s)})
	if err != nil {
		t.Fatal(err)
	}
	released := make(chan struct{})
	reg := NewRegistry()
	sess, err := reg.Start(c, func() { close(released) }, StartOpts{ItemID: "srv1", Title: "web", Kind: "shell", Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	_, ch, detach := sess.Attach()
	readUntil(t, ch, "$ ")
	_ = sess.Write([]byte("hello\r"))
	readUntil(t, ch, "you said: hello")
	_ = sess.Resize(120, 40)
	_ = sess.Resize(0, 9999) // clamped to 80x24
	detach()

	// Reattach: the scrollback has everything so far.
	snap, ch2, detach2 := sess.Attach()
	if !strings.Contains(string(snap), "you said: hello") {
		t.Fatalf("scrollback: %q", snap)
	}
	if l := reg.List(); len(l) != 1 || l[0].Attached != 1 || l[0].Title != "web" {
		t.Fatalf("list: %+v", l)
	}
	_ = sess.Write([]byte("exit\r"))
	for range ch2 { // drains until the session ends
	}
	detach2()
	<-sess.Done()
	if sess.Exit() != "session ended" {
		t.Fatalf("exit: %q", sess.Exit())
	}
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("connection not released")
	}
	if err := sess.Write([]byte("x")); err == nil {
		t.Fatal("write after end should fail")
	}
	time.Sleep(50 * time.Millisecond)
	seen := strings.Join(s.Seen(), ",")
	if !strings.HasPrefix(seen, "100x30,120x40,80x24") {
		t.Fatalf("sizes: %s", seen)
	}
	if s.PtyTerm != "xterm-256color" {
		t.Fatalf("TERM %q", s.PtyTerm)
	}
}

func TestRegistryLimitAndReap(t *testing.T) {
	s := sshtest.New(t)
	c, err := Dial(context.Background(), target(s), Auth{Password: "secret"}, Options{HostKeys: trusted(t, s)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	reg := &Registry{Max: 2, IdleDetached: time.Minute, Scrollback: 1024, m: map[string]*Session{}}
	a, _ := reg.Start(c, func() {}, StartOpts{})
	_, _ = reg.Start(c, func() {}, StartOpts{})
	if _, err := reg.Start(c, func() {}, StartOpts{}); err != ErrTooMany {
		t.Fatalf("want too many, got %v", err)
	}
	_, _, detach := a.Attach()
	reg.reapOnce(time.Now().Add(2 * time.Minute))
	if reg.Get(a.ID) == nil {
		t.Fatal("watched session reaped")
	}
	if reg.Count() != 1 {
		t.Fatalf("unwatched session should be reaped, count %d", reg.Count())
	}
	detach()
	reg.reapOnce(time.Now().Add(2 * time.Minute))
	if reg.Get(a.ID) != nil {
		t.Fatal("idle session kept")
	}
}

func TestScrollbackRingKeepsTail(t *testing.T) {
	r := newRing(10)
	r.Write([]byte("0123456789abc"))
	r.Write([]byte("de"))
	if string(r.Bytes()) != "56789abcde" {
		t.Fatalf("%q", r.Bytes())
	}
}

func TestRemoteCommandsQuote(t *testing.T) {
	if n := TmuxName("claude", "My App!/x"); n != "claude-my-app-x" {
		t.Fatal(n)
	}
	if n := TmuxName("onism", ""); n != "onism-main" {
		t.Fatal(n)
	}
	cmd := ClaudeCommand("claude-x", "/home/me/it's here")
	if !strings.Contains(cmd, `'/home/me/it'\''s here'`) || !strings.Contains(cmd, "send-keys -t ='claude-x': claude Enter") {
		t.Fatal(cmd)
	}
	if !strings.Contains(TmuxCommand("onism-a", ""), "exec tmux -u attach-session -t ='onism-a'") || !strings.Contains(TmuxCommand("onism-a", ""), "C.UTF-8") {
		t.Fatal("tmux attach")
	}
}

// The page works out the same default name (servers.js tmuxName) to find a
// server's open tab: keep the two in step.
func TestTmuxNameForThePage(t *testing.T) {
	for in, want := range map[string]string{"BIG DESKTOP": "onism-big-desktop", "prod-web": "onism-prod-web", "": "onism-main", "Ünïcode box!": "onism-n-code-box"} {
		if got := TmuxName("onism", in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
