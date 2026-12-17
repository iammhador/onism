// Package clip copies to the clipboard and clears it again later.
//
// On Wayland it uses wl-copy. Secrets are copied with --sensitive, which
// offers the x-kde-passwordManagerHint type; clipboard histories that know
// it (KDE's, Omarchy's) skip anything carrying that hint. On X11 it uses
// xclip or xsel, which have no such hint: a clipboard history running there
// may keep a copied secret. In Termux it uses termux-clipboard-*.
//
// Clearing runs in a detached child ("vault _clipclear N") that receives a
// SHA-256 of the value on stdin, never in argv, and clears only if the
// clipboard still holds that value, so it never wipes something you copied
// afterwards.
package clip

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"vault/internal/desktop"
)

var ErrNoClipboard = errors.New("no clipboard here (no desktop session, and no termux-api); in a terminal, --print shows the value instead")

// inBrowser is how the browser demo copies (clip_js.go).
var inBrowser func(value string, clearAfter time.Duration) error

type backend struct {
	copy  func(value string, sensitive bool) error
	paste func() (string, error)
	clear func() error
}

// tool is a backend made of programs that read the value on stdin and
// print it on stdout. wait is how long reading may take (0: no limit).
func tool(env []string, wait time.Duration, sensitive string, set, get, clear []string) *backend {
	feed := func(v string, argv []string) error {
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Env = env
		cmd.Stdin = strings.NewReader(v)
		return cmd.Run()
	}
	return &backend{
		copy: func(v string, secret bool) error {
			if secret && sensitive != "" {
				return feed(v, append(append([]string{}, set...), sensitive))
			}
			return feed(v, set)
		},
		paste: func() (string, error) {
			ctx := context.Background()
			if wait > 0 {
				c, cancel := context.WithTimeout(ctx, wait)
				defer cancel()
				ctx = c
			}
			cmd := exec.CommandContext(ctx, get[0], get[1:]...)
			cmd.Env = env
			out, err := cmd.Output()
			return string(out), err
		},
		clear: func() error { return feed("", clear) },
	}
}

func detect() (*backend, error) {
	has := func(p string) bool { _, err := exec.LookPath(p); return err == nil }
	env := os.Environ()
	if os.Getenv("WAYLAND_DISPLAY") == "" && os.Getenv("DISPLAY") == "" && !has("termux-clipboard-set") {
		env = desktop.Env()
	}
	wayland, x11 := desktop.Get(env, "WAYLAND_DISPLAY") != "", desktop.Get(env, "DISPLAY") != ""
	switch {
	case wayland && has("wl-copy"):
		return tool(env, 2*time.Second, "--sensitive", []string{"wl-copy"}, []string{"wl-paste", "--no-newline"}, []string{"wl-copy", "--clear"}), nil
	case has("termux-clipboard-set"):
		return tool(env, 0, "", []string{"termux-clipboard-set"}, []string{"termux-clipboard-get"}, []string{"termux-clipboard-set"}), nil
	case x11 && has("xclip"):
		set := []string{"xclip", "-selection", "clipboard", "-in"}
		return tool(env, 2*time.Second, "", set, []string{"xclip", "-selection", "clipboard", "-out"}, set), nil
	case x11 && has("xsel"):
		return tool(env, 2*time.Second, "", []string{"xsel", "--clipboard", "--input"}, []string{"xsel", "--clipboard", "--output"}, []string{"xsel", "--clipboard", "--clear"}), nil
	case wayland:
		return nil, errors.New("can't copy: " + desktop.Missing("wl-copy"))
	case x11:
		return nil, errors.New("can't copy: " + desktop.Missing("xclip"))
	}
	return nil, ErrNoClipboard
}

func digest(v string) string {
	h := sha256.Sum256([]byte(v))
	return hex.EncodeToString(h[:])
}

// Copy puts value on the clipboard. If clearAfter > 0 it starts the detached
// clearer, using self (the vault binary) as the program.
func Copy(value string, sensitive bool, clearAfter time.Duration, self string) error {
	if inBrowser != nil {
		return inBrowser(value, clearAfter)
	}
	b, err := detect()
	if err != nil {
		return err
	}
	if err := b.copy(value, sensitive); err != nil {
		return err
	}
	if clearAfter <= 0 {
		return nil
	}
	// The digest goes through a real pipe filled before the child starts. A
	// strings.Reader would be copied by a goroutine that dies when vault exits,
	// leaving the clearer with nothing to compare against.
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	defer r.Close()
	if _, err := w.WriteString(digest(value) + "\n"); err != nil {
		w.Close()
		return err
	}
	w.Close()
	cmd := exec.Command(self, "_clipclear", strconv.Itoa(int(clearAfter/time.Second)))
	cmd.Stdin = r
	cmd.Stdout, cmd.Stderr = nil, nil
	cmd.SysProcAttr = desktop.OwnSession()
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// RunClearer is the body of "vault _clipclear N": read the digest from stdin,
// wait, then clear the clipboard if it still holds the same value.
func RunClearer(seconds int, stdin io.Reader) error {
	want, err := io.ReadAll(io.LimitReader(stdin, 128))
	if err != nil {
		return err
	}
	want = bytes.TrimSpace(want)
	time.Sleep(time.Duration(seconds) * time.Second)
	b, err := detect()
	if err != nil {
		return err
	}
	cur, err := b.paste()
	if err != nil {
		return nil // clipboard empty or owner gone: nothing to clear
	}
	if subtle.ConstantTimeCompare([]byte(digest(cur)), want) == 1 {
		return b.clear()
	}
	return nil
}
