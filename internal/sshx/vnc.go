package sshx

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// A computer's screen over SSH (VNC). Two ways:
//
//   - a VNC server already listens there (TigerVNC, x11vnc, macOS Screen
//     Sharing…): ONISM reaches its port through the SSH connection, so the
//     port never has to be open to the network;
//   - a Wayland desktop wayvnc can show (Hyprland, Sway…): ONISM starts
//     wayvnc for as long as someone watches, on a socket in a private folder
//     only that login can open. No port, and nothing left running after.

// VNCProbeCommand looks at what could show the screen. Sections: @os, @way
// (Wayland sockets), @desk (running desktops), @have (programs), @ports
// (listening TCP ports), @end.
const VNCProbeCommand = `echo @os; uname -s; R=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}; ` +
	`echo @way; for s in "$R"/wayland-*; do [ -S "$s" ] && echo "${s##*/}"; done; ` +
	`echo @desk; ps -u "$(id -u)" -o comm= 2>/dev/null | sed 's|.*/||' | grep -xiE 'hyprland|sway|river|wayfire|labwc|niri|gnome-shell|kwin_wayland|plasmashell|cosmic-comp|xorg|xfwm4|cinnamon|marco' | sort -u; ` +
	`ps -A -o comm= 2>/dev/null | grep -xE 'Xorg|WindowServer|.*/WindowServer' | sort -u; ` +
	`echo @have; for p in wayvnc x11vnc pacman apt-get dnf zypper; do command -v $p >/dev/null 2>&1 && echo $p; done; ` +
	`echo @ports; { ss -ltnH 2>/dev/null | awk '{print $4}'; netstat -an 2>/dev/null | awk '/LISTEN/ {print $4}'; } | sort -u | head -n 400; ` +
	`echo @end`

// VNCProbe is what VNCProbeCommand found.
type VNCProbe struct {
	OS      string
	Wayland []string        // socket names, "wayland-1"
	Desktop map[string]bool // lower case: "hyprland", "gnome-shell"
	Have    map[string]bool
	Ports   []int // listening VNC ports (5900 to 5999), in order
}

var waylandName = regexp.MustCompile(`^wayland-[A-Za-z0-9_-]{1,32}$`)

// ParseVNCProbe reads VNCProbeCommand's output.
func ParseVNCProbe(out string) VNCProbe {
	p := VNCProbe{Desktop: map[string]bool{}, Have: map[string]bool{}}
	sec := ""
	seen := map[int]bool{}
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if l[0] == '@' {
			sec = l
			continue
		}
		switch sec {
		case "@os":
			p.OS = l
		case "@way":
			if waylandName.MatchString(l) {
				p.Wayland = append(p.Wayland, l)
			}
		case "@desk":
			if i := strings.LastIndexByte(l, '/'); i >= 0 {
				l = l[i+1:]
			}
			p.Desktop[strings.ToLower(l)] = true
		case "@have":
			p.Have[l] = true
		case "@ports":
			// "127.0.0.1:5900", "[::]:5901", and macOS's "*.5900"
			i := strings.LastIndexAny(l, ":.")
			if i < 0 {
				continue
			}
			if n, err := strconv.Atoi(l[i+1:]); err == nil && n >= 5900 && n <= 5999 && !seen[n] {
				seen[n] = true
				p.Ports = append(p.Ports, n)
			}
		}
	}
	sort.Ints(p.Ports)
	return p
}

// wayvncDesktop: a running desktop wayvnc can show (the ones with the
// wlroots screen and input protocols).
func (p VNCProbe) wayvncDesktop() bool {
	for _, d := range []string{"hyprland", "sway", "river", "wayfire", "labwc", "niri"} {
		if p.Desktop[d] {
			return len(p.Wayland) > 0
		}
	}
	return false
}

// VNCPlan is how to reach the screen: start wayvnc, use a port, or what's
// missing (Why, with a command to type when there is one).
type VNCPlan struct {
	Wayvnc  bool
	Display string // the Wayland socket for wayvnc
	Port    int
	Why     string
	Command string
}

// Plan picks the way. wayvnc wins over a port: it needs no password and
// shows the real desktop, not a virtual one beside it.
func (p VNCProbe) Plan() VNCPlan {
	if p.wayvncDesktop() && p.Have["wayvnc"] {
		return VNCPlan{Wayvnc: true, Display: p.Wayland[0]}
	}
	if len(p.Ports) > 0 {
		return VNCPlan{Port: p.Ports[0]}
	}
	install := func(pkg string) string {
		switch {
		case p.Have["pacman"]:
			return "sudo pacman -S --needed " + pkg
		case p.Have["apt-get"]:
			return "sudo apt-get install " + pkg
		case p.Have["dnf"]:
			return "sudo dnf install " + pkg
		case p.Have["zypper"]:
			return "sudo zypper install " + pkg
		}
		return ""
	}
	d := p.Desktop
	switch {
	case p.OS == "Darwin":
		return VNCPlan{Why: "Turn on Screen Sharing on that Mac (System Settings, General, Sharing), then try again. Log in with the Mac's user and password."}
	case p.wayvncDesktop():
		return VNCPlan{Why: "Showing this desktop needs a small program there, wayvnc. ONISM runs it only while you're watching.", Command: install("wayvnc")}
	case d["kwin_wayland"] || d["plasmashell"]:
		return VNCPlan{Why: "On KDE, turn on desktop sharing there with Krfb (it's a VNC server), then try again."}
	case d["gnome-shell"]:
		return VNCPlan{Why: "GNOME shares its own screen over RDP, not VNC. A VNC server such as TigerVNC can give this computer a second, virtual desktop."}
	case d["xorg"]:
		pl := VNCPlan{Why: "This computer's desktop (X11) needs a VNC server, x11vnc. The command sets a password for it and starts it, reachable only through SSH."}
		run := "x11vnc -storepasswd && x11vnc -display :0 -localhost -rfbauth ~/.vnc/passwd -forever -bg"
		if p.Have["x11vnc"] {
			pl.Command = run
		} else if c := install("x11vnc"); c != "" {
			pl.Command = c + " && " + run
		}
		return pl
	}
	return VNCPlan{Why: "No desktop is running for this login, and no VNC server is listening there. Log in on the computer's own screen first, or start a VNC server such as TigerVNC on it."}
}

// wayvncScript starts wayvnc and prints the socket's path, then stays until
// its input ends or goes quiet for a minute (ONISM sends a byte now and
// then): a phone that lost its network leaves nothing running.
// The user's own wayvnc settings stay out of it (they may ask for a
// password or certificates), apart from the keyboard layout.
// $W: the Wayland socket's name.
const wayvncScript = `umask 077; R=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}; export XDG_RUNTIME_DIR="$R" WAYLAND_DISPLAY="$W"
T=$(mktemp -d "$R/onism-vnc.XXXXXX") || { echo "ONISM-ERR no private folder"; exit 1; }
P=
done_() { trap - EXIT HUP INT TERM PIPE; [ -n "$P" ] && kill "$P" 2>/dev/null && wait "$P" 2>/dev/null; rm -f "$T/vnc" "$T/ctl" "$T/config" "$T/log"; rmdir "$T" 2>/dev/null; exit 0; }
trap done_ EXIT HUP INT TERM PIPE
grep -h '^xkb_' "${XDG_CONFIG_HOME:-$HOME/.config}/wayvnc/config" > "$T/config" 2>/dev/null
if wayvnc --help 2>&1 | grep -q -- --unix-socket; then set -- -u "$T/vnc"; else set -- "unix:$T/vnc"; fi
wayvnc -C "$T/config" -S "$T/ctl" "$@" > "$T/log" 2>&1 < /dev/null &
P=$!
i=0
while [ ! -S "$T/vnc" ]; do
  if ! kill -0 "$P" 2>/dev/null || [ $i -ge 80 ]; then echo "ONISM-ERR $(tail -n 3 "$T/log" | tr '\n' ' ' | cut -c1-300)"; exit 1; fi
  i=$((i+1)); sleep 0.1
done
echo "ONISM-VNC $T"
while [ -n "$(timeout 60 head -c 1)" ]; do :; done`

var vncDir = regexp.MustCompile(`^/[A-Za-z0-9/._-]{1,200}/onism-vnc\.[A-Za-z0-9]{6}$`)

// VNC is one open screen.
type VNC struct {
	ID     string
	ItemID string
	Wayvnc bool

	c       *ssh.Client
	conn    io.ReadWriteCloser
	piped   bool   // through a program there, not a forwarded socket
	hello   []byte // the server's first bytes, read to check it is VNC
	dir     string // wayvnc's private folder there
	helper  *ssh.Session
	stdin   io.WriteCloser
	release func()
	stop    chan struct{}
	once    sync.Once
	reg     *VNCs

	mu     sync.Mutex
	used   bool
	gone   bool
	sound  *Sound
	sounds int // how many were asked for; the newest wins
}

// VNCs holds the open screens.
type VNCs struct {
	mu      sync.Mutex
	m       map[string]*VNC
	opening int // being opened: not in m until they work
	// Wait is how long an opened screen waits for its viewer.
	Wait time.Duration
}

func NewVNCs() *VNCs { return &VNCs{m: map[string]*VNC{}, Wait: 30 * time.Second} }

const maxVNC = 8

// within runs fn (which can block on a dead link) for at most d; a result
// that comes later is handed to late.
func within[T any](ctx context.Context, d time.Duration, fn func() (T, error), late func(T)) (T, error) {
	type res struct {
		v   T
		err error
	}
	ch := make(chan res, 1)
	go func() { v, err := fn(); ch <- res{v, err} }()
	t := time.NewTimer(d)
	defer t.Stop()
	var zero T
	var err error
	select {
	case r := <-ch:
		return r.v, r.err
	case <-t.C:
		err = ErrTimeout
	case <-ctx.Done():
		err = ctx.Err()
	}
	go func() {
		if r := <-ch; r.err == nil {
			late(r.v)
		}
	}()
	return zero, err
}

func closeConn(c net.Conn) { c.Close() }

// Open connects to the screen the plan leads to. It owns release from here:
// called once the screen is closed, or here on failure.
func (vs *VNCs) Open(ctx context.Context, c *ssh.Client, release func(), itemID string, p VNCPlan) (*VNC, error) {
	v := &VNC{ID: newID(), ItemID: itemID, Wayvnc: p.Wayvnc, c: c, release: release, stop: make(chan struct{}), reg: vs}
	vs.mu.Lock()
	full := len(vs.m)+vs.opening >= maxVNC
	if !full {
		vs.opening++
		defer func() { vs.mu.Lock(); vs.opening--; vs.mu.Unlock() }()
	}
	vs.mu.Unlock()
	if full {
		release()
		return nil, errors.New("too many screens are open: close one first")
	}
	var err error
	if p.Wayvnc {
		err = v.startWayvnc(ctx, p.Display)
	} else {
		to := net.JoinHostPort("localhost", strconv.Itoa(p.Port))
		v.conn, err = within(ctx, 12*time.Second, func() (net.Conn, error) { return c.Dial("tcp", to) }, closeConn)
		if err != nil && !errors.Is(err, ErrTimeout) && ctx.Err() == nil {
			err = fmt.Errorf("nothing answers on port %d there: is the VNC server running?", p.Port)
		}
	}
	if err == nil {
		v.hello, err = within(ctx, 10*time.Second, func() ([]byte, error) {
			b := make([]byte, 12)
			_, err := io.ReadFull(v.conn, b)
			return b, err
		}, func([]byte) {})
		switch {
		case err == nil && !strings.HasPrefix(string(v.hello), "RFB "):
			err = fmt.Errorf("port %d there isn't a VNC server", p.Port)
		case err != nil && v.piped:
			err = errNoSocket
		case err != nil:
			err = errors.New("the VNC server there didn't answer")
		}
	}
	if err != nil {
		v.Close()
		return nil, err
	}
	vs.mu.Lock()
	vs.m[v.ID] = v
	vs.mu.Unlock()
	time.AfterFunc(vs.Wait, func() { // nobody came for it
		v.mu.Lock()
		used := v.used
		v.mu.Unlock()
		if !used {
			v.Close()
		}
	})
	return v, nil
}

func (v *VNC) startWayvnc(ctx context.Context, display string) error {
	if !waylandName.MatchString(display) {
		return errors.New("no Wayland desktop found there")
	}
	s, err := within(ctx, 12*time.Second, v.c.NewSession, func(s *ssh.Session) { s.Close() })
	if err != nil {
		return err
	}
	v.helper = s
	if v.stdin, err = s.StdinPipe(); err != nil {
		return err
	}
	out, err := s.StdoutPipe()
	if err != nil {
		return err
	}
	// sh, whatever the login's own shell is (fish reads none of this).
	if err := s.Start("exec env W=" + ShellQuote(display) + " sh -c " + ShellQuote(wayvncScript)); err != nil {
		return err
	}
	line, err := within(ctx, 15*time.Second, func() (string, error) {
		br := bufio.NewReader(io.LimitReader(out, 4096))
		for {
			l, err := br.ReadString('\n')
			if strings.HasPrefix(l, "ONISM-") || err != nil {
				return strings.TrimSpace(l), err
			}
		}
	}, func(string) {})
	if why, bad := strings.CutPrefix(line, "ONISM-ERR"); bad {
		if why = strings.TrimSpace(why); why == "" {
			why = "it gave no reason"
		}
		return errors.New("wayvnc didn't start there: " + why)
	}
	dir, ok := strings.CutPrefix(line, "ONISM-VNC ")
	if !ok || !vncDir.MatchString(dir) {
		return errors.New("wayvnc didn't start there")
	}
	v.dir = dir
	go beatTo(v.stdin, v.stop)
	v.conn, err = within(ctx, 10*time.Second, func() (net.Conn, error) { return v.c.Dial("unix", dir+"/vnc") }, closeConn)
	if err == nil {
		return nil
	}
	// Socket forwarding is off there (or it's an SSH server without it):
	// through a program that can open the socket instead.
	v.piped = true
	v.conn, err = within(ctx, 10*time.Second, func() (*stdioConn, error) { return dialStdio(v.c, dir+"/vnc") }, func(c *stdioConn) { c.Close() })
	if err != nil {
		v.conn = nil
		return errNoSocket
	}
	return nil
}

var errNoSocket = errors.New("wayvnc runs there, but its socket can't be reached: the SSH server doesn't allow socket forwarding (AllowStreamLocalForwarding)")

// beatTo tells a script there that someone is still watching.
func beatTo(w io.Writer, stop <-chan struct{}) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			if _, err := w.Write([]byte(".")); err != nil {
				return
			}
		}
	}
}

// stdioConn is a remote program's input and output as one connection.
type stdioConn struct {
	io.Reader
	io.WriteCloser
	s *ssh.Session
}

func (c *stdioConn) Close() error {
	c.WriteCloser.Close()
	return c.s.Close()
}

func dialStdio(c *ssh.Client, path string) (*stdioConn, error) {
	s, err := c.NewSession()
	if err != nil {
		return nil, err
	}
	in, err := s.StdinPipe()
	if err != nil {
		s.Close()
		return nil, err
	}
	out, err := s.StdoutPipe()
	if err != nil {
		s.Close()
		return nil, err
	}
	q := ShellQuote(path)
	err = s.Start("exec sh -c " + ShellQuote(`if command -v socat >/dev/null 2>&1; then exec socat - UNIX-CONNECT:`+q+`; else exec nc -U `+q+`; fi`))
	if err != nil {
		s.Close()
		return nil, err
	}
	return &stdioConn{Reader: out, WriteCloser: in, s: s}, nil
}

// Get: an open screen, or nil.
func (vs *VNCs) Get(id string) *VNC {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	return vs.m[id]
}

// Take is Get for its one viewer: the second call for a screen gets nil.
func (vs *VNCs) Take(id string) *VNC {
	v := vs.Get(id)
	if v == nil {
		return nil
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.used {
		return nil
	}
	v.used = true
	return v
}

// CloseAll closes every screen.
func (vs *VNCs) CloseAll() {
	vs.mu.Lock()
	var all []*VNC
	for _, v := range vs.m {
		all = append(all, v)
	}
	vs.mu.Unlock()
	for _, v := range all {
		v.Close()
	}
}

// Bridge carries the screen to its viewer until either side ends.
func (v *VNC) Bridge(viewer io.ReadWriteCloser) {
	defer v.Close()
	defer viewer.Close()
	if _, err := viewer.Write(v.hello); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(viewer, v.conn); done <- struct{}{} }()
	go func() { _, _ = io.Copy(v.conn, viewer); done <- struct{}{} }()
	select {
	case <-done:
	case <-v.stop:
	}
}

// NextOutput shows the computer's next monitor (wayvnc only).
func (v *VNC) NextOutput(ctx context.Context) error {
	if !v.Wayvnc || v.dir == "" {
		return errors.New("only a screen ONISM started itself can switch monitors")
	}
	out, code, err := Exec(ctx, v.c, "wayvncctl -S "+ShellQuote(v.dir+"/ctl")+" output-cycle", nil, 2048, 10*time.Second)
	if err != nil {
		return err
	}
	if code != 0 {
		return errors.New("couldn't switch monitors: " + strings.TrimSpace(string(out)))
	}
	return nil
}

// Close ends the screen: the connection, and wayvnc when ONISM started it.
func (v *VNC) Close() {
	v.once.Do(func() {
		close(v.stop)
		v.reg.mu.Lock()
		delete(v.reg.m, v.ID)
		v.reg.mu.Unlock()
		v.mu.Lock()
		v.gone = true
		snd := v.sound
		v.mu.Unlock()
		if snd != nil {
			snd.Close()
		}
		if v.conn != nil {
			v.conn.Close()
		}
		if v.helper != nil {
			// The end of its input stops wayvnc and removes its folder. The
			// session is closed a moment later, so the clean-up can finish.
			if v.stdin != nil {
				v.stdin.Close()
			}
			h, rel := v.helper, v.release
			go func() {
				gone := make(chan struct{})
				go func() { _ = h.Wait(); close(gone) }()
				select {
				case <-gone:
				case <-time.After(5 * time.Second):
				}
				h.Close()
				if snd != nil {
					<-snd.ended
				}
				rel()
			}()
			return
		}
		v.release()
	})
}
