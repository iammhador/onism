package demo

import (
	"errors"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
)

// tree is one made-up server's disk, in memory. The shell and the file
// browser (SFTP) both use it.
type tree struct {
	mu sync.Mutex
	m  map[string]*node
}

type node struct {
	name string
	dir  bool
	data []byte
	mode os.FileMode
	mod  time.Time
}

func (n *node) Name() string       { return n.name }
func (n *node) Size() int64        { return int64(len(n.data)) }
func (n *node) ModTime() time.Time { return n.mod }
func (n *node) IsDir() bool        { return n.dir }
func (n *node) Sys() any           { return nil }
func (n *node) Mode() os.FileMode {
	if n.dir {
		return n.mode | os.ModeDir
	}
	return n.mode
}

var errFull = errors.New("the demo's disk is full")

const maxDisk = 32 << 20

func newTree() *tree {
	return &tree{m: map[string]*node{"/": {name: "/", dir: true, mode: 0o755, mod: time.Now()}}}
}

func (t *tree) mkdirLocked(p string, at time.Time) {
	for q := path.Clean(p); t.m[q] == nil; q = path.Dir(q) {
		t.m[q] = &node{name: path.Base(q), dir: true, mode: 0o755, mod: at}
	}
}

// add puts a file there while the server is being set up.
func (t *tree) add(p, text string, age time.Duration) {
	at := time.Now().Add(-age)
	t.mkdirLocked(path.Dir(p), at)
	t.m[p] = &node{name: path.Base(p), data: []byte(text), mode: 0o644, mod: at}
}

func (t *tree) get(p string) (node, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := t.m[path.Clean(p)]
	if n == nil {
		return node{}, os.ErrNotExist
	}
	return *n, nil
}

func (t *tree) put(p string, data []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	p = path.Clean(p)
	if d := t.m[path.Dir(p)]; d == nil || !d.dir {
		return os.ErrNotExist
	}
	if n := t.m[p]; n != nil && n.dir {
		return errors.New("is a directory")
	}
	used := len(data)
	for q, n := range t.m {
		if q != p {
			used += len(n.data)
		}
	}
	if used > maxDisk {
		return errFull
	}
	mode := os.FileMode(0o644)
	if n := t.m[p]; n != nil {
		mode = n.mode
	}
	t.m[p] = &node{name: path.Base(p), data: data, mode: mode, mod: time.Now()}
	return nil
}

func (t *tree) mkdir(p string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	p = path.Clean(p)
	if t.m[p] != nil {
		return os.ErrExist
	}
	if t.m[path.Dir(p)] == nil {
		return os.ErrNotExist
	}
	t.mkdirLocked(p, time.Now())
	return nil
}

func (t *tree) list(p string) []os.FileInfo {
	t.mu.Lock()
	defer t.mu.Unlock()
	p = path.Clean(p)
	var out []os.FileInfo
	for q, n := range t.m {
		if q != "/" && path.Dir(q) == p {
			c := *n
			out = append(out, &c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

func (t *tree) remove(p string, all bool) error {
	p = path.Clean(p)
	n, err := t.get(p)
	if err != nil {
		return err
	}
	if n.dir && !all && len(t.list(p)) > 0 {
		return errors.New("directory not empty")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for q := range t.m {
		if q == p || strings.HasPrefix(q, strings.TrimSuffix(p, "/")+"/") {
			if q != "/" {
				delete(t.m, q)
			}
		}
	}
	return nil
}

func (t *tree) rename(from, to string) error {
	from, to = path.Clean(from), path.Clean(to)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.m[from] == nil || t.m[path.Dir(to)] == nil {
		return os.ErrNotExist
	}
	if to == from {
		return nil
	}
	if from == "/" || strings.HasPrefix(to, from+"/") {
		return os.ErrInvalid
	}
	moved := map[string]*node{}
	for q, n := range t.m {
		if q == from || strings.HasPrefix(q, from+"/") {
			moved[to+strings.TrimPrefix(q, from)] = n
			delete(t.m, q)
		}
	}
	for q, n := range moved {
		n.name = path.Base(q)
		t.m[q] = n
	}
	return nil
}

func (t *tree) chmod(p string, m os.FileMode) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := t.m[path.Clean(p)]
	if n == nil {
		return os.ErrNotExist
	}
	n.mode = m.Perm()
	return nil
}

// ---------- the same disk over SFTP ----------

type sftpDisk struct{ t *tree }

func (d sftpDisk) handlers() sftp.Handlers {
	return sftp.Handlers{FileGet: d, FilePut: d, FileCmd: d, FileList: d}
}

func (d sftpDisk) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	n, err := d.t.get(r.Filepath)
	if err != nil {
		return nil, err
	}
	return strings.NewReader(string(n.data)), nil
}

// upload keeps what arrives, in any order, and writes the file at the end.
type upload struct {
	mu   sync.Mutex
	t    *tree
	path string
	data []byte
}

func (u *upload) WriteAt(p []byte, off int64) (int, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	end := off + int64(len(p))
	if off < 0 || end > maxDisk {
		return 0, errFull
	}
	if int64(len(u.data)) < end {
		u.data = append(u.data, make([]byte, end-int64(len(u.data)))...)
	}
	return copy(u.data[off:], p), nil
}

func (u *upload) Close() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.t.put(u.path, u.data)
}

func (d sftpDisk) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	if err := d.t.put(r.Filepath, nil); err != nil {
		return nil, err
	}
	return &upload{t: d.t, path: r.Filepath}, nil
}

func (d sftpDisk) Filecmd(r *sftp.Request) error {
	switch r.Method {
	case "Setstat":
		if r.AttrFlags().Permissions {
			return d.t.chmod(r.Filepath, r.Attributes().FileMode())
		}
		return nil
	case "Rename", "PosixRename":
		return d.t.rename(r.Filepath, r.Target)
	case "Remove", "Rmdir":
		return d.t.remove(r.Filepath, false)
	case "Mkdir":
		return d.t.mkdir(r.Filepath)
	}
	return sftp.ErrSSHFxOpUnsupported
}

// PosixRename: ONISM saves an edited file beside the old one, then swaps them.
func (d sftpDisk) PosixRename(r *sftp.Request) error { return d.t.rename(r.Filepath, r.Target) }

type infos []os.FileInfo

func (l infos) ListAt(out []os.FileInfo, off int64) (int, error) {
	if off >= int64(len(l)) {
		return 0, io.EOF
	}
	n := copy(out, l[off:])
	if n < len(out) {
		return n, io.EOF
	}
	return n, nil
}

func (d sftpDisk) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	n, err := d.t.get(r.Filepath)
	if err != nil {
		return nil, err
	}
	if r.Method == "List" {
		return infos(d.t.list(r.Filepath)), nil
	}
	return infos{&n}, nil
}
