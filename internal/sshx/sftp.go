package sshx

import (
	"errors"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// File transfer over SFTP (the file browser).

// FileEntry is one file or folder.
type FileEntry struct {
	Name  string    `json:"name"`
	Size  int64     `json:"size"`
	Mode  string    `json:"mode"`
	Dir   bool      `json:"dir"`
	Link  bool      `json:"link"`
	MTime time.Time `json:"mtime"`
}

// SFTP opens a file session on c.
func SFTP(c *ssh.Client) (*sftp.Client, error) {
	s, err := sftp.NewClient(c)
	if err != nil {
		return nil, errors.New("this server doesn't offer file transfer (SFTP)")
	}
	return s, nil
}

// CleanRemote makes a remote path absolute ("" or "~" = home).
func CleanRemote(fc *sftp.Client, p string) (string, error) {
	p = strings.TrimSpace(p)
	if strings.ContainsRune(p, 0) {
		return "", errors.New("bad path")
	}
	if p == "" || p == "~" || strings.HasPrefix(p, "~/") {
		home, err := fc.Getwd()
		if err != nil {
			return "", err
		}
		if p == "" || p == "~" {
			return home, nil
		}
		p = path.Join(home, p[2:])
	}
	if !strings.HasPrefix(p, "/") {
		home, err := fc.Getwd()
		if err != nil {
			return "", err
		}
		p = path.Join(home, p)
	}
	return path.Clean(p), nil
}

// List returns a folder's contents, folders first.
func List(fc *sftp.Client, dir string) ([]FileEntry, error) {
	infos, err := fc.ReadDir(dir)
	if err != nil {
		return nil, friendlyFSErr(err)
	}
	out := make([]FileEntry, 0, len(infos))
	for _, fi := range infos {
		e := FileEntry{Name: fi.Name(), Size: fi.Size(), Mode: fi.Mode().String(), Dir: fi.IsDir(), MTime: fi.ModTime()}
		if fi.Mode()&os.ModeSymlink != 0 {
			e.Link = true
			if st, err := fc.Stat(path.Join(dir, fi.Name())); err == nil {
				e.Dir = st.IsDir()
				e.Size = st.Size()
			}
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// Remove deletes a file, or a folder (recursive: with everything in it).
func Remove(fc *sftp.Client, p string, recursive bool) error {
	if p == "/" || p == "" {
		return errors.New("won't delete /")
	}
	st, err := fc.Lstat(p)
	if err != nil {
		return friendlyFSErr(err)
	}
	if !st.IsDir() {
		return friendlyFSErr(fc.Remove(p))
	}
	if !recursive {
		return friendlyFSErr(fc.RemoveDirectory(p))
	}
	return friendlyFSErr(fc.RemoveAll(p))
}

func friendlyFSErr(err error) error {
	if err == nil {
		return nil
	}
	var se *sftp.StatusError
	switch {
	case errors.Is(err, os.ErrNotExist):
		return errors.New("not found (it may have been moved or deleted)")
	case errors.Is(err, os.ErrPermission):
		return errors.New("permission denied for this user")
	case errors.As(err, &se) && se.FxCode() == sftp.ErrSSHFxFailure:
		return errors.New("the server refused (not empty, or no permission?)")
	}
	return err
}

// FriendlyFSErr is friendlyFSErr for other packages.
func FriendlyFSErr(err error) error { return friendlyFSErr(err) }
