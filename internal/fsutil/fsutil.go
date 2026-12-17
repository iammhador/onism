// Package fsutil holds small file helpers: atomic writes and a store lock.
package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// WriteAtomic writes data to a temp file in the same directory, fsyncs it and
// renames it into place, so readers never see a half-written file.
func WriteAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(perm); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// WriteNew is WriteAtomic but fails if path already exists. Entry files are
// immutable, so overwriting one is always a bug.
func WriteNew(path string, data []byte, perm os.FileMode) error {
	if _, err := os.Stat(path); err == nil {
		return os.ErrExist
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	_ = f.Chmod(perm)
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	f.Close()
	// link(2) fails if the target exists, unlike rename(2).
	err = os.Link(tmp, path)
	if err == nil || !linkForbidden(err) {
		return err
	}
	// Android's SELinux policy forbids hard links for apps (Termux is
	// exempt; the Android app is not). Fall back to check-then-rename: the
	// writers that could race on one path (sync pull, import) write the same
	// bytes, and entry writes are serialised by the store lock.
	if _, err := os.Lstat(path); err == nil {
		return os.ErrExist
	}
	return os.Rename(tmp, path)
}

func linkForbidden(err error) bool {
	return errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.ENOSYS)
}

// Lock takes an exclusive flock on <dir>/.lock. Call the returned func to
// release it. It serialises writers such as the menu and a terminal.
func Lock(dir string) (func(), error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := flock(f, true); err != nil {
		f.Close()
		return nil, err
	}
	return func() {
		_ = funlock(f)
		f.Close()
	}, nil
}

// ErrBusy is returned by TryLock when another process holds the lock.
var ErrBusy = errors.New("another sync is running")

// TryLock takes an exclusive flock on path without waiting.
func TryLock(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := flock(f, false); err != nil {
		f.Close()
		return nil, ErrBusy
	}
	return func() {
		_ = funlock(f)
		f.Close()
	}, nil
}
