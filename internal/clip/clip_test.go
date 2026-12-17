package clip

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakes makes a PATH that holds only stand-ins for the given programs, so
// a test never reaches the real clipboard. The clipboard is the file it
// returns; every call is noted in calls.
func fakes(t *testing.T, display map[string]string, progs ...string) (board, calls string) {
	t.Helper()
	dir := t.TempDir()
	board, calls = filepath.Join(dir, "board"), filepath.Join(dir, "calls")
	script := map[string]string{
		"wl-copy":              `case "$*" in *--clear*) : > "$B";; *) cat > "$B";; esac`,
		"wl-paste":             `cat "$B"`,
		"xclip":                `case "$*" in *-out*) cat "$B";; *) cat > "$B";; esac`,
		"xsel":                 `case "$*" in *--output*) cat "$B";; *--clear*) : > "$B";; *) cat > "$B";; esac`,
		"termux-clipboard-set": `cat > "$B"`,
		"termux-clipboard-get": `cat "$B"`,
		"systemctl":            `exit 1`,
		"pacman":               `exit 1`,
	}
	for _, p := range append(progs, "cat") {
		body, ok := script[p]
		if p == "cat" {
			if err := os.Symlink("/bin/cat", filepath.Join(dir, "cat")); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if !ok {
			t.Fatalf("no stand-in for %s", p)
		}
		src := "#!/bin/sh\nB='" + board + "'\necho \"" + p + " $*\" >> '" + calls + "'\n" + body + "\n"
		if err := os.WriteFile(filepath.Join(dir, p), []byte(src), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("WAYLAND_DISPLAY", display["WAYLAND_DISPLAY"])
	t.Setenv("DISPLAY", display["DISPLAY"])
	return board, calls
}

func read(p string) string { b, _ := os.ReadFile(p); return string(b) }

var (
	onWayland = map[string]string{"WAYLAND_DISPLAY": "wayland-9", "DISPLAY": ":9"}
	onX11     = map[string]string{"DISPLAY": ":9"}
)

func TestCopyAndClear(t *testing.T) {
	for _, c := range []struct {
		name    string
		display map[string]string
		progs   []string
		used    string
	}{
		{"wayland", onWayland, []string{"wl-copy", "wl-paste", "xclip"}, "wl-copy --sensitive"},
		{"x11 xclip", onX11, []string{"xclip", "xsel", "wl-copy"}, "xclip -selection clipboard -in"},
		{"x11 xsel", onX11, []string{"xsel"}, "xsel --clipboard --input"},
		{"wayland without wl-clipboard", onWayland, []string{"xclip"}, "xclip -selection clipboard -in"},
		{"termux", nil, []string{"termux-clipboard-set", "termux-clipboard-get", "systemctl"}, "termux-clipboard-set "},
	} {
		t.Run(c.name, func(t *testing.T) {
			board, calls := fakes(t, c.display, c.progs...)
			if err := Copy("s3cret\n", true, 0, "/bin/false"); err != nil {
				t.Fatal(err)
			}
			if read(board) != "s3cret\n" {
				t.Fatalf("clipboard holds %q", read(board))
			}
			if !strings.HasPrefix(read(calls), c.used+"\n") {
				t.Fatalf("used %q, want %q", read(calls), c.used)
			}
			if strings.Contains(read(calls), "s3cret") {
				t.Fatal("the secret was on a command line")
			}
			// Something copied since then stays.
			if err := RunClearer(0, strings.NewReader(digest("another"))); err != nil || read(board) != "s3cret\n" {
				t.Fatalf("cleared what it shouldn't: %v %q", err, read(board))
			}
			if err := RunClearer(0, strings.NewReader(digest("s3cret\n")+"\n")); err != nil || read(board) != "" {
				t.Fatalf("not cleared: %v %q", err, read(board))
			}
		})
	}
}

// The clearer Copy starts gets the digest on stdin and the seconds in argv.
func TestCopyStartsClearer(t *testing.T) {
	board, _ := fakes(t, onX11, "xclip")
	self := filepath.Join(filepath.Dir(board), "self")
	out := filepath.Join(filepath.Dir(board), "clearer")
	if err := os.WriteFile(self, []byte("#!/bin/sh\n{ echo \"$*\"; cat; } > '"+out+".tmp'\n/bin/mv '"+out+".tmp' '"+out+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Copy("s3cret", true, 20*time.Second, self); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200 && read(out) == ""; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if want := "_clipclear 20\n" + digest("s3cret") + "\n"; read(out) != want {
		t.Fatalf("clearer got %q, want %q", read(out), want)
	}
}

func TestNoClipboardTool(t *testing.T) {
	for _, c := range []struct {
		display map[string]string
		want    string
	}{
		{onWayland, "sudo pacman -S wl-clipboard"},
		{onX11, "sudo pacman -S xclip"},
		{nil, ErrNoClipboard.Error()},
	} {
		fakes(t, c.display, "systemctl", "pacman")
		if err := Copy("x", false, 0, "/bin/false"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.display, err, c.want)
		}
	}
}
