// Package editor opens decrypted text in the user's editor without leaving
// plaintext behind: the file lives on tmpfs (/dev/shm) with mode 0600,
// vim/nvim run with swap, undo, backup and shada/viminfo off, and the file is
// overwritten with zeros and removed afterwards.
package editor

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Command picks the editor: configured, $VISUAL, $EDITOR, nvim, vi.
func Command(configured string) []string {
	for _, c := range []string{configured, os.Getenv("VISUAL"), os.Getenv("EDITOR")} {
		if f := strings.Fields(c); len(f) > 0 {
			return f
		}
	}
	for _, c := range []string{"nvim", "vim", "vi", "nano"} {
		if _, err := exec.LookPath(c); err == nil {
			return []string{c}
		}
	}
	return []string{"vi"}
}

func hardened(cmd []string) []string {
	switch filepath.Base(cmd[0]) {
	case "nvim":
		return append(cmd, "-n", "-i", "NONE", "--cmd", "set noswapfile noundofile nobackup nowritebackup shada=")
	case "vim", "vi":
		return append(cmd, "-n", "-i", "NONE", "--cmd", "set noswapfile noundofile nobackup nowritebackup viminfo=")
	}
	return cmd
}

func tmpDir() (string, bool) {
	if st, err := os.Stat("/dev/shm"); err == nil && st.IsDir() {
		d := filepath.Join("/dev/shm", fmt.Sprintf("vault-%d", os.Getuid()))
		if err := os.MkdirAll(d, 0o700); err == nil {
			_ = os.Chmod(d, 0o700)
			return d, true
		}
	}
	return os.TempDir(), false
}

// Warning is set when no tmpfs was available, so the caller can tell the user.
var Warning string

// Edit writes initial to a private temp file, runs the editor on it and
// returns the edited text.
func Edit(configured, initial string) (string, error) {
	dir, onTmpfs := tmpDir()
	if !onTmpfs {
		Warning = "no /dev/shm here; the temporary file was on disk (wiped afterwards)"
	}
	f, err := os.CreateTemp(dir, "edit-*.md")
	if err != nil {
		return "", err
	}
	path := f.Name()
	defer func() {
		if st, err := os.Stat(path); err == nil {
			if w, err := os.OpenFile(path, os.O_WRONLY, 0); err == nil {
				_, _ = w.Write(make([]byte, st.Size()))
				_ = w.Sync()
				w.Close()
			}
		}
		os.Remove(path)
	}()
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return "", err
	}
	if _, err := f.WriteString(initial); err != nil {
		f.Close()
		return "", err
	}
	f.Close()

	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return "", errors.New("editing needs a terminal")
	}
	defer tty.Close()
	argv := append(hardened(Command(configured)), path)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("editor: %w", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
