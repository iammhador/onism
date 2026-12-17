package demo

import (
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// term is the visitor's side of a terminal.
type term struct {
	w     io.Writer
	mu    sync.Mutex
	shown string // since the last clear, for resized
}

func (t *term) print(s string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s = strings.ReplaceAll(s, "\n", "\r\n")
	if i := strings.LastIndex(s, "\x1b[2J"); i >= 0 {
		t.shown = s[i:]
	} else {
		t.shown += s
	}
	if n := len(t.shown) - 16<<10; n > 0 {
		t.shown = t.shown[n+strings.IndexByte(t.shown[n:], '\n')+1:]
	}
	_, _ = io.WriteString(t.w, s)
}

// resized draws the screen again, as tmux does: ONISM counts on it.
func (t *term) resized() {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, _ = io.WriteString(t.w, "\x1b[H\x1b[2J\x1b[3J"+t.shown)
}

// shell is a few everyday commands on a made-up server. It is an imitation:
// it runs nothing.
type shell struct {
	h    *Host
	cwd  string
	hist []string
	done bool
}

const (
	green  = "\x1b[1;32m"
	blue   = "\x1b[1;34m"
	yellow = "\x1b[33m"
	dim    = "\x1b[2m"
	off    = "\x1b[0m"
)

func (s *shell) short() string {
	if s.cwd == s.h.Home || strings.HasPrefix(s.cwd, s.h.Home+"/") {
		return "~" + strings.TrimPrefix(s.cwd, s.h.Home)
	}
	return s.cwd
}

func (s *shell) prompt() string {
	return green + s.h.User + "@" + s.h.Name + off + ":" + blue + s.short() + off + "$ "
}

func (s *shell) abs(p string) string {
	switch {
	case p == "" || p == "~":
		return s.h.Home
	case strings.HasPrefix(p, "~/"):
		return path.Join(s.h.Home, p[2:])
	case strings.HasPrefix(p, "/"):
		return path.Clean(p)
	}
	return path.Join(s.cwd, p)
}

func tmux(cmd string) bool { return strings.Contains(cmd, "attach-session") }

// terminal runs a shell until the visitor leaves it.
func (h *Host) terminal(in io.Reader, t *term, cmd string) int {
	s := &shell{h: h, cwd: h.Home}
	switch {
	case cmd != "" && !tmux(cmd): // one command (a snippet, or a fix from the security check)
		if i := strings.Index(cmd, "export COLORTERM; "); i >= 0 {
			cmd = cmd[i+len("export COLORTERM; "):]
		}
		out, code := s.run(cmd)
		t.print(out)
		return code
	case strings.Contains(cmd, "claude"):
		if n, err := h.disk.get(s.abs("booking")); err == nil && n.dir {
			s.cwd = s.abs("booking")
		}
		t.print(claudeSample)
	default:
		t.print(dim + "A demo server, inside your browser.\nTry: ls, df -h, cd harbour-cafe, git log, help" + off + "\n")
	}
	s.edit(in, t)
	return 0
}

// edit reads keys: typing, backspace, the arrows, Tab and the usual Ctrl keys.
func (s *shell) edit(in io.Reader, t *term) {
	t.print(s.prompt())
	var line []rune
	at, histAt := 0, 0
	draw := func() {
		t.print("\r\x1b[K" + s.prompt() + string(line))
		if n := len(line) - at; n > 0 {
			t.print(fmt.Sprintf("\x1b[%dD", n))
		}
	}
	set := func(v string) { line = []rune(v); at = len(line); draw() }
	buf := make([]byte, 4096)
	var rest []byte
	for !s.done {
		n, err := in.Read(buf)
		if err != nil {
			return
		}
		b := append(rest, buf[:n]...)
		rest = nil
		for len(b) > 0 && !s.done {
			if b[0] == 0x1b {
				k, size := arrow(b)
				b = b[size:]
				switch k {
				case 'A', 'B':
					if k == 'A' && histAt < len(s.hist) {
						histAt++
					} else if k == 'B' && histAt > 0 {
						histAt--
					} else {
						continue
					}
					if histAt == 0 {
						set("")
					} else {
						set(s.hist[len(s.hist)-histAt])
					}
				case 'C':
					if at < len(line) {
						at++
						draw()
					}
				case 'D':
					if at > 0 {
						at--
						draw()
					}
				case 'H':
					at = 0
					draw()
				case 'F':
					at = len(line)
					draw()
				}
				continue
			}
			if !utf8.FullRune(b) {
				rest = append([]byte(nil), b...)
				break
			}
			r, size := utf8.DecodeRune(b)
			b = b[size:]
			switch {
			case r == '\r' || r == '\n':
				cmd := strings.TrimSpace(string(line))
				line, at, histAt = nil, 0, 0
				t.print("\n")
				if cmd != "" {
					s.hist = append(s.hist, cmd)
					out, _ := s.run(cmd)
					if out != "" && !strings.HasSuffix(out, "\n") && !strings.HasSuffix(out, "\x1b[H") {
						out += "\n"
					}
					t.print(out)
				}
				if !s.done {
					t.print(s.prompt())
				}
			case r == 0x7f || r == 8:
				if at > 0 {
					line = append(line[:at-1], line[at:]...)
					at--
					draw()
				}
			case r == 3: // Ctrl-C
				line, at = nil, 0
				t.print("^C\n" + s.prompt())
			case r == 4: // Ctrl-D
				if len(line) == 0 {
					t.print("logout\n")
					return
				}
			case r == 12: // Ctrl-L
				t.print("\x1b[2J\x1b[H")
				draw()
			case r == 21: // Ctrl-U
				line = line[at:]
				at = 0
				draw()
			case r == 1:
				at = 0
				draw()
			case r == 5:
				at = len(line)
				draw()
			case r == '\t':
				if at == len(line) {
					set(s.complete(string(line)))
				}
			case r >= 32 && len(line) < 2000:
				line = append(line[:at], append([]rune{r}, line[at:]...)...)
				at++
				if at == len(line) {
					t.print(string(r))
				} else {
					draw()
				}
			}
		}
	}
}

// arrow reads an escape sequence: its last letter, and its length.
func arrow(b []byte) (byte, int) {
	if len(b) < 2 || (b[1] != '[' && b[1] != 'O') {
		return 0, 1
	}
	for i := 2; i < len(b); i++ {
		if b[i] >= 0x40 && b[i] <= 0x7e {
			return b[i], i + 1
		}
	}
	return 0, len(b)
}

func (s *shell) complete(line string) string {
	i := strings.LastIndexByte(line, ' ') + 1
	word := line[i:]
	if i == 0 {
		return line
	}
	dir, pre := "", word
	if j := strings.LastIndexByte(word, '/'); j >= 0 {
		dir, pre = word[:j+1], word[j+1:]
	}
	look := s.cwd
	if dir != "" {
		look = s.abs(dir)
	}
	var hit []string
	for _, f := range s.h.disk.list(look) {
		if strings.HasPrefix(f.Name(), pre) && (pre != "" || !strings.HasPrefix(f.Name(), ".")) {
			n := f.Name()
			if f.IsDir() {
				n += "/"
			}
			hit = append(hit, n)
		}
	}
	if len(hit) != 1 {
		return line
	}
	return line[:i] + dir + hit[0]
}

// words splits a line as a shell does, for quotes and backslashes.
func words(s string) []string {
	var out []string
	var cur strings.Builder
	in, q := false, rune(0)
	esc := false
	for _, r := range s {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\' && q != '\'':
			esc, in = true, true
		case q != 0:
			if r == q {
				q = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			q, in = r, true
		case r == ' ' || r == '\t':
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}

// run does one line: commands joined with ; or &&, pipes to a few filters,
// and > or >> into a file.
func (s *shell) run(line string) (string, int) {
	var all strings.Builder
	code := 0
	for _, part := range strings.Split(strings.ReplaceAll(line, "&&", "\x00&"), ";") {
		for i, c := range strings.Split(part, "\x00") {
			and := strings.HasPrefix(c, "&")
			c = strings.TrimSpace(strings.TrimPrefix(c, "&"))
			if c == "" || i > 0 && and && code != 0 {
				continue
			}
			out, n := s.one(c)
			code = n
			if out != "" && !strings.HasSuffix(out, "\n") && !strings.HasPrefix(out, "\x1b[2J") {
				out += "\n"
			}
			all.WriteString(out)
			if s.done {
				return all.String(), code
			}
		}
	}
	return all.String(), code
}

func (s *shell) one(c string) (string, int) {
	into, add := "", false
	if i := strings.LastIndex(c, ">"); i > 0 && !strings.ContainsAny(c[i:], "'\"&") && c[i-1] != '2' {
		into = strings.TrimSpace(c[i+1:])
		c = c[:i]
		if strings.HasSuffix(c, ">") {
			add, c = true, c[:len(c)-1]
		}
	}
	c = strings.NewReplacer(" 2>&1", "", " 2>/dev/null", "").Replace(c)
	pipes := strings.Split(c, "|")
	out, code := s.cmd(words(pipes[0]))
	for _, p := range pipes[1:] {
		out, code = filter(words(p), out)
	}
	if into == "" {
		return out, code
	}
	p := s.abs(into)
	if add {
		if n, err := s.h.disk.get(p); err == nil {
			out = string(n.data) + out
		}
	}
	if err := s.h.disk.put(p, []byte(strip(out))); err != nil {
		return "bash: " + into + ": No such file or directory", 1
	}
	return "", 0
}

// strip takes the colours out.
func strip(s string) string {
	for {
		i := strings.Index(s, "\x1b[")
		if i < 0 {
			return s
		}
		_, n := arrow([]byte(s[i:]))
		s = s[:i] + s[i+n:]
	}
}

func lines(s string) []string {
	if s = strings.TrimSuffix(s, "\n"); s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func filter(a []string, in string) (string, int) {
	if len(a) == 0 {
		return in, 0
	}
	ls := lines(in)
	switch a[0] {
	case "grep":
		inv, ci, word := false, false, ""
		for _, x := range a[1:] {
			if strings.HasPrefix(x, "-") {
				inv, ci = inv || strings.Contains(x, "v"), ci || strings.Contains(x, "i")
			} else {
				word = x
			}
		}
		var out []string
		for _, l := range ls {
			x, y := l, word
			if ci {
				x, y = strings.ToLower(l), strings.ToLower(word)
			}
			if strings.Contains(x, y) != inv {
				out = append(out, l)
			}
		}
		if out == nil {
			return "", 1
		}
		return strings.Join(out, "\n"), 0
	case "head", "tail":
		n := count(a[1:])
		if n < len(ls) {
			if a[0] == "head" {
				ls = ls[:n]
			} else {
				ls = ls[len(ls)-n:]
			}
		}
	case "sort":
		sort.Strings(ls)
	case "wc":
		return fmt.Sprint(len(ls)), 0
	case "less", "more", "cat":
	default:
		return notHere(a[0]), 127
	}
	return strings.Join(ls, "\n"), 0
}

func count(a []string) int {
	n := 10
	for _, x := range a {
		_, _ = fmt.Sscan(strings.TrimLeft(x, "-n"), &n)
	}
	return max(n, 0)
}

func notHere(c string) string {
	return c + ": not in this demo. Type help to see what is."
}

func (s *shell) cmd(a []string) (string, int) {
	h := s.h
	for len(a) > 0 && (a[0] == "sudo" || a[0] == "-n" || a[0] == "command") {
		a = a[1:]
	}
	if len(a) == 0 {
		return "", 0
	}
	args := a[1:]
	var names []string
	flags := ""
	for _, x := range args {
		if strings.HasPrefix(x, "-") {
			flags += x[1:]
		} else {
			names = append(names, x)
		}
	}
	first := ""
	if len(names) > 0 {
		first = names[0]
	}
	missing := func(p string) (string, int) {
		return a[0] + ": " + p + ": No such file or directory", 1
	}
	switch a[0] {
	case "help":
		return "In this demo: ls, cd, cat, head, tail, grep, echo, mkdir, touch, rm, mv, cp, pwd, whoami,\nhostname, uname, uptime, date, df, free, ps, docker ps, docker logs NAME, systemctl status NAME,\ngit status, git log, python3 check.py, history, clear, exit. Nothing here is a real computer.", 0
	case "exit", "logout":
		s.done = true
		return "logout", 0
	case "clear":
		return "\x1b[2J\x1b[H", 0
	case "true", ":", "export", "sleep", "cd":
		if a[0] != "cd" {
			return "", 0
		}
		p := s.abs(first)
		n, err := h.disk.get(p)
		if err != nil {
			return "bash: cd: " + first + ": No such file or directory", 1
		}
		if !n.dir {
			return "bash: cd: " + first + ": Not a directory", 1
		}
		s.cwd = p
		return "", 0
	case "pwd":
		return s.cwd, 0
	case "whoami":
		return h.User, 0
	case "id":
		return "uid=1000(" + h.User + ") gid=1000(" + h.User + ") groups=1000(" + h.User + "),27(sudo),998(docker)", 0
	case "hostname":
		return h.Name, 0
	case "uname":
		if strings.Contains(flags, "a") {
			return "Linux " + h.Name + " " + h.Kernel + " x86_64 GNU/Linux", 0
		}
		return "Linux", 0
	case "date":
		return time.Now().Format("Mon _2 Jan 15:04:05 MST 2006"), 0
	case "echo":
		return strings.NewReplacer("$USER", h.User, "$HOME", h.Home, "$HOSTNAME", h.Name, "$PWD", s.cwd).Replace(strings.Join(args, " ")), 0
	case "history":
		var b strings.Builder
		for i, l := range s.hist {
			fmt.Fprintf(&b, "%5d  %s\n", i+1, l)
		}
		return b.String(), 0
	case "uptime":
		return h.uptimeLine(), 0
	case "df":
		return h.df(), 0
	case "free":
		return h.free(), 0
	case "ps", "top", "htop":
		return h.psText(), 0
	case "ls", "ll":
		p := s.cwd
		if first != "" {
			p = s.abs(first)
		}
		n, err := h.disk.get(p)
		if err != nil {
			return missing(first)
		}
		list := h.disk.list(p)
		if !n.dir {
			list = infos{&n}
		}
		return listing(list, h.User, a[0] == "ll" || strings.Contains(flags, "l"), strings.Contains(flags, "a")), 0
	case "cat", "less", "more", "head", "tail":
		if (a[0] == "head" || a[0] == "tail") && len(names) > 1 { // head -n 5 file
			first = names[len(names)-1]
		}
		if first == "" {
			return "", 0
		}
		n, err := h.disk.get(s.abs(first))
		if err != nil {
			return missing(first)
		}
		if n.dir {
			return a[0] + ": " + first + ": Is a directory", 1
		}
		if a[0] == "head" || a[0] == "tail" {
			return filter(append([]string{a[0]}, args[:len(args)-1]...), string(n.data))
		}
		return string(n.data), 0
	case "grep":
		if len(names) < 2 {
			return "usage: grep WORD FILE", 2
		}
		n, err := h.disk.get(s.abs(names[1]))
		if err != nil {
			return missing(names[1])
		}
		return filter([]string{"grep", "-" + flags, names[0]}, string(n.data))
	case "mkdir", "touch", "rm", "mv", "cp":
		return s.change(a[0], flags, names)
	case "git":
		return h.git(s.cwd, args)
	case "docker":
		return h.docker(args)
	case "systemctl", "journalctl":
		return h.systemd(a[0], args)
	case "python3", "node", "npm", "./check.py":
		if strings.Contains(strings.Join(a, " "), "check.py") {
			return checkRun, 0
		}
		return notHere(a[0]), 127
	case "nano", "vim", "vi":
		return "There is no editor in this demo's terminal. In ONISM, open Files on this server and edit the file there.", 127
	case "claude":
		return claudeSample, 0
	}
	return notHere(a[0]), 127
}

func (s *shell) change(c, flags string, names []string) (string, int) {
	d := s.h.disk
	if len(names) == 0 || (c == "mv" || c == "cp") && len(names) < 2 {
		return c + ": missing a name", 1
	}
	fail := func(n string, err error) (string, int) { return c + ": " + n + ": " + err.Error(), 1 }
	if c == "mv" || c == "cp" {
		from, to := s.abs(names[0]), s.abs(names[1])
		if n, err := d.get(to); err == nil && n.dir {
			to = path.Join(to, path.Base(from))
		}
		if c == "mv" {
			if err := d.rename(from, to); err != nil {
				return fail(names[0], err)
			}
			return "", 0
		}
		n, err := d.get(from)
		if err != nil || n.dir {
			return "cp: " + names[0] + ": not a file", 1
		}
		if err := d.put(to, n.data); err != nil {
			return fail(names[1], err)
		}
		return "", 0
	}
	for _, n := range names {
		p := s.abs(n)
		var err error
		switch c {
		case "mkdir":
			err = d.mkdir(p)
		case "touch":
			if _, e := d.get(p); e != nil {
				err = d.put(p, nil)
			}
		case "rm":
			err = d.remove(p, strings.Contains(flags, "r"))
		}
		if err != nil {
			return fail(n, err)
		}
	}
	return "", 0
}
