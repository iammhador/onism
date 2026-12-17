package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"

	"vault/internal/sshx"
)

// Snippets, Docker and services, the security check, and the file browser.

// xSnippetRun runs one command on several servers at once.
func (a *App) xSnippetRun(r *http.Request) (any, error) {
	var b struct {
		Command string   `json:"command"`
		Servers []string `json:"servers"`
		Login   bool     `json:"login"` // run in a login shell (PATH from the profile)
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	cmd := strings.TrimSpace(b.Command)
	if cmd == "" || len(cmd) > 16<<10 {
		return nil, badReq("no command to run")
	}
	if len(b.Servers) == 0 || len(b.Servers) > 50 {
		return nil, badReq("pick the servers to run it on")
	}
	if b.Login {
		cmd = `exec "${SHELL:-/bin/sh}" -lc ` + sshx.ShellQuote(cmd)
	}
	type result struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		Code      int    `json:"code"`
		Output    string `json:"output"`
		Error     string `json:"error,omitempty"`
		Truncated bool   `json:"truncated,omitempty"`
		Ms        int    `json:"ms"`
	}
	res := make([]result, len(b.Servers))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, id := range b.Servers {
		i, id := i, id
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			start := time.Now()
			out := result{ID: id, Code: -1}
			defer func() { out.Ms = int(time.Since(start).Milliseconds()); res[i] = out }()
			c, err := a.sshCreds(id)
			if err != nil {
				out.Error = err.Error()
				return
			}
			out.Title = c.title
			ctx, cancel := context.WithTimeout(r.Context(), 75*time.Second)
			defer cancel()
			cl, release, err := a.connect(ctx, c)
			if err != nil {
				out.Error = sshErr(err).Error()
				return
			}
			defer release()
			const max = 256 << 10
			o, code, err := sshx.Exec(ctx, cl, cmd, nil, max, 60*time.Second)
			out.Output, out.Code, out.Truncated = string(o), code, len(o) >= max
			if err != nil {
				out.Error = err.Error()
			}
		}()
	}
	wg.Wait()
	return map[string]any{"results": res}, nil
}

// serverRun runs a fixed command on one server.
func (a *App) serverRun(r *http.Request, id, cmd string, timeout time.Duration) (string, sshCred, error) {
	c, err := a.sshCreds(id)
	if err != nil {
		return "", c, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout+20*time.Second)
	defer cancel()
	cl, release, err := a.connect(ctx, c)
	if err != nil {
		return "", c, err
	}
	defer release()
	out, _, err := sshx.Exec(ctx, cl, cmd, nil, 1<<20, timeout)
	return string(out), c, err
}

// xServerInfo: docker, services or security for one server.
func (a *App) xServerInfo(r *http.Request, what string) (any, error) {
	var b struct {
		ID string `json:"id"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	switch what {
	case "docker":
		out, _, err := a.serverRun(r, b.ID, sshx.DockerCommand, 30*time.Second)
		if err != nil {
			return nil, err
		}
		cs, msg := sshx.ParseDocker(out)
		return map[string]any{"containers": cs, "message": msg}, nil
	case "services":
		out, _, err := a.serverRun(r, b.ID, sshx.ServicesCommand, 30*time.Second)
		if err != nil {
			return nil, err
		}
		ss, msg := sshx.ParseServices(out)
		return map[string]any{"services": ss, "message": msg}, nil
	case "security":
		out, c, err := a.serverRun(r, b.ID, sshx.SecurityCommand, 60*time.Second)
		if err != nil {
			return nil, err
		}
		keyOK := false
		if len(c.auth.Keys) > 0 { // can ONISM log in with only the key?
			ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
			defer cancel()
			if cl, err := sshx.Dial(ctx, c.target, sshx.Auth{Keys: c.auth.Keys}, sshx.Options{Dial: a.ssh.dial, HostKeys: a.ssh.hostKeys, Pinned: c.pinned, Keepalive: -1}); err == nil {
				cl.Close()
				keyOK = true
			}
		}
		s, ok := sshx.ParseSecurity(out, keyOK)
		if !ok {
			return nil, badReq("the server didn't answer the check (is it Linux?)")
		}
		return map[string]any{"security": s, "key_login": keyOK}, nil
	}
	return nil, badReq("unknown")
}

// xProcesses: what is running on a server, the busiest first.
func (a *App) xProcesses(r *http.Request) (any, error) {
	var b struct {
		ID string `json:"id"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	out, _, err := a.serverRun(r, b.ID, sshx.ProcessCommand, 30*time.Second)
	if err != nil {
		return nil, err
	}
	pl, err := sshx.ParseProcesses(out, 25)
	if err != nil {
		return nil, badReq(err.Error())
	}
	return pl, nil
}

// xKill stops one process on a server: asked to finish, or (force) ended
// at once. ok=false with sudo=true means this user isn't allowed to.
func (a *App) xKill(r *http.Request) (any, error) {
	var b struct {
		ID    string `json:"id"`
		PID   int    `json:"pid"`
		Start string `json:"start"`
		Force bool   `json:"force"`
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	cmd, err := sshx.KillCommand(b.PID, b.Start, b.Force)
	if err != nil {
		return nil, badReq(err.Error())
	}
	c, err := a.sshCreds(b.ID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	cl, release, err := a.connect(ctx, c)
	if err != nil {
		return nil, err
	}
	defer release()
	out, code, err := sshx.Exec(ctx, cl, cmd, nil, 16<<10, 20*time.Second)
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(string(out))
	switch {
	case strings.Contains(text, "ONISM-GONE"), strings.Contains(text, "No such process"):
		return map[string]any{"ok": true, "gone": true}, nil // it ended by itself meanwhile
	case code == 0:
		return map[string]any{"ok": true}, nil
	}
	return map[string]any{"ok": false, "sudo": true, "message": "This user isn't allowed to stop it."}, nil
}

// xDockerAction: start, stop or restart a container.
func (a *App) xDockerAction(r *http.Request) (any, error) {
	var b struct {
		ID, Name, Action string
	}
	if err := decode(r, &b); err != nil {
		return nil, err
	}
	if !sshx.UnitNameOK(b.Name) || (b.Action != "start" && b.Action != "stop" && b.Action != "restart") {
		return nil, badReq("bad container or action")
	}
	cmd := "docker " + b.Action + " " + b.Name + " 2>&1 || sudo -n docker " + b.Action + " " + b.Name + " 2>&1"
	out, _, err := a.serverRun(r, b.ID, cmd, 60*time.Second)
	if err != nil {
		return nil, err
	}
	cs, _ := sshx.ParseDocker(func() string { o, _, _ := a.serverRun(r, b.ID, sshx.DockerCommand, 30*time.Second); return o }())
	return map[string]any{"output": strings.TrimSpace(out), "containers": cs}, nil
}

// ---------- files (SFTP) ----------

func textSum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// remoteSum is textSum of a file on the server, or "" if it can't be read.
func remoteSum(fc *sftp.Client, p string) string {
	f, err := fc.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil {
		return ""
	}
	return textSum(b)
}

func (a *App) xFiles(w http.ResponseWriter, r *http.Request, op string) (any, error) {
	q := r.URL.Query()
	var b struct {
		ID        string `json:"id"`
		Path      string `json:"path"`
		To        string `json:"to"`
		Mode      string `json:"mode"`
		Recursive bool   `json:"recursive"`
		Text      string `json:"text"`
		Was       string `json:"was"` // write: the sum "read" gave; "" replaces whatever is there
	}
	if r.Method == http.MethodPost && op != "put" {
		if err := decode(r, &b); err != nil {
			return nil, err
		}
	} else {
		b.ID, b.Path = q.Get("id"), q.Get("path")
	}
	c, err := a.sshCreds(b.ID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	cl, release, err := a.connect(ctx, c)
	cancel()
	if err != nil {
		return nil, err
	}
	defer release()
	fc, err := sshx.SFTP(cl)
	if err != nil {
		return nil, err
	}
	defer fc.Close()
	p, err := sshx.CleanRemote(fc, b.Path)
	if err != nil {
		return nil, badReq(err.Error())
	}
	switch op {
	case "ls":
		es, err := sshx.List(fc, p)
		if err != nil {
			return nil, badReq(err.Error())
		}
		return map[string]any{"path": p, "entries": es}, nil
	case "get":
		f, err := fc.Open(p)
		if err != nil {
			return nil, badReq(sshx.FriendlyFSErr(err).Error())
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			return nil, badReq("that's a folder")
		}
		name := path.Base(p)
		ct := mime.TypeByExtension(path.Ext(name))
		if ct == "" {
			ct = "application/octet-stream"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": safeFileName(name)}))
		w.WriteHeader(200)
		_, _ = io.Copy(w, f)
		return nil, nil
	case "read": // a text file to view or edit (up to 1 MB)
		f, err := fc.Open(p)
		if err != nil {
			return nil, badReq(sshx.FriendlyFSErr(err).Error())
		}
		defer f.Close()
		st, _ := f.Stat()
		if st != nil && st.Size() > 1<<20 {
			return nil, badReq("too big to open here (over 1 MB): download it instead")
		}
		data, err := io.ReadAll(io.LimitReader(f, 1<<20))
		if err != nil {
			return nil, err
		}
		if strings.ContainsRune(string(data[:min(len(data), 8000)]), 0) {
			return nil, badReq("this isn't a text file: download it instead")
		}
		return map[string]any{"path": p, "text": string(data), "mode": st.Mode().String(), "sum": textSum(data)}, nil
	case "write": // save an edited text file (keeps its permissions)
		if len(b.Text) > 1<<20 {
			return nil, badReq("too big")
		}
		mode := os.FileMode(0o644)
		if st, err := fc.Stat(p); err == nil {
			mode = st.Mode().Perm()
			if b.Was != "" && remoteSum(fc, p) != b.Was {
				return nil, &apiErr{409, "file_changed", "this file changed on the server since you opened it", nil}
			}
		}
		tmp := p + ".onism-tmp"
		f, err := fc.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
		if err != nil {
			return nil, badReq(sshx.FriendlyFSErr(err).Error())
		}
		_, err = f.Write([]byte(b.Text))
		f.Close()
		if err == nil {
			_ = fc.Chmod(tmp, mode)
			err = fc.PosixRename(tmp, p)
		}
		if err != nil {
			_ = fc.Remove(tmp)
			return nil, badReq(sshx.FriendlyFSErr(err).Error())
		}
		return map[string]any{"ok": true}, nil
	case "put": // upload: ?id=&path=<folder>&name=<file>; the body is the file
		name := safeFileName(q.Get("name"))
		if name == "" || name == "." || name == ".." {
			return nil, badReq("no file name")
		}
		dst := path.Join(p, name)
		f, err := fc.OpenFile(dst+".onism-part", os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
		if err != nil {
			return nil, badReq(sshx.FriendlyFSErr(err).Error())
		}
		n, err := io.Copy(f, r.Body)
		f.Close()
		if err == nil {
			_ = fc.Remove(dst)
			err = fc.PosixRename(dst+".onism-part", dst)
		}
		if err != nil {
			_ = fc.Remove(dst + ".onism-part")
			return nil, badReq("upload failed: " + sshx.FriendlyFSErr(err).Error())
		}
		return map[string]any{"ok": true, "path": dst, "size": n}, nil
	case "mkdir":
		if err := fc.MkdirAll(p); err != nil {
			return nil, badReq(sshx.FriendlyFSErr(err).Error())
		}
		return map[string]any{"ok": true, "path": p}, nil
	case "rename":
		to, err := sshx.CleanRemote(fc, b.To)
		if err != nil || to == "/" {
			return nil, badReq("bad new name")
		}
		if err := fc.PosixRename(p, to); err != nil {
			if err2 := fc.Rename(p, to); err2 != nil {
				return nil, badReq(sshx.FriendlyFSErr(err2).Error())
			}
		}
		return map[string]any{"ok": true, "path": to}, nil
	case "rm":
		if err := sshx.Remove(fc, p, b.Recursive); err != nil {
			return nil, badReq(err.Error())
		}
		return map[string]any{"ok": true}, nil
	case "chmod":
		m, err := strconv.ParseUint(b.Mode, 8, 32)
		if err != nil || m > 0o7777 {
			return nil, badReq("permissions are 3 or 4 octal digits, e.g. 644")
		}
		if err := fc.Chmod(p, os.FileMode(m)); err != nil {
			return nil, badReq(sshx.FriendlyFSErr(err).Error())
		}
		return map[string]any{"ok": true}, nil
	}
	return nil, badReq("unknown file operation")
}

// safeFileName: a name without folders or control characters.
func safeFileName(s string) string {
	s = path.Base(strings.ReplaceAll(strings.TrimSpace(s), "\\", "/"))
	var b strings.Builder
	for _, r := range s {
		if r < 32 || r == 127 || r == '"' {
			continue
		}
		b.WriteRune(r)
	}
	if b.Len() > 255 {
		return b.String()[:255]
	}
	return b.String()
}

var _ = fmt.Sprintf
