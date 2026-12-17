package sshx

import (
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Websites running on a computer: the TCP ports it listens on, from the
// stats command's last section (ss -tlnp, then each listening process's
// folder, then $HOME). Without root, ss names only the monitor user's own
// processes: a dev server (npm run dev, rails s, python -m http.server…)
// is one of those. Ports of other users' programs are kept only on the
// usual web ports (a web server or a container).

// WebPort is one listening port that looks like a website.
type WebPort struct {
	Port int    `json:"port"`
	Proc string `json:"proc,omitempty"` // "node", "python3"; empty: not this user's
	PID  int    `json:"pid,omitempty"`
	Dir  string `json:"dir,omitempty"` // its folder, "~/projects/shop"
	// Public: it listens on every address (or a non-loopback one), so other
	// devices can open it directly, over Tailscale for one. Otherwise only
	// the computer itself can, and ONISM opens it through SSH.
	Public bool   `json:"public"`
	Addr   string `json:"addr,omitempty"` // the one address it listens on, when not all
}

// Programs that listen but aren't websites to look at.
var notWeb = map[string]bool{
	"sshd": true, "ssh": true, "ssh-agent": true, "tailscaled": true, "systemd": true, "systemd-resolve": true, "cupsd": true,
	"dnsmasq": true, "avahi-daemon": true, "postgres": true, "mysqld": true, "mariadbd": true, "redis-server": true,
	"mongod": true, "memcached": true, "vault": true, "onism": true, "libvault.so": true, "code": true, "cursor": true,
	"Discord": true, "discord": true, "spotify": true, "steam": true, "kdeconnectd": true, "chrome": true, "chromium": true,
	"brave": true, "firefox": true, "adb": true, "qemu-system-x86": true, "emulator": true, "containerd": true,
	"dockerd": true, "rpcbind": true, "smbd": true, "nmbd": true, "exim4": true, "master": true, "chronyd": true,
	"java-language-s": true, "gopls": true, "language_server": true, "Xwayland": true, "pipewire": true,
	"claude": true, "localsend": true, "localsend-contr": true, "Xorg": true, "obs": true,
}

// The usual web ports, kept even when the program isn't the user's own.
func webPort(p int) bool {
	switch {
	case p == 80, p == 443, p == 8443, p == 8888:
		return true
	case p >= 3000 && p <= 3099, p >= 4000 && p <= 4299, p >= 5000 && p <= 5199, p >= 5173 && p <= 5179,
		p >= 8000 && p <= 8099, p >= 9000 && p <= 9099:
		return true
	}
	return false
}

// procName tidies what ss shows: "next-server (v1" → "next-server",
// "node-MainThread" → "node".
func procName(s string) string {
	if i := strings.Index(s, " ("); i > 0 {
		s = s[:i]
	}
	return strings.TrimSuffix(s, "-MainThread")
}

// tailnet: a Tailscale address (100.64.0.0/10, fd7a:115c:a1e0::/48).
func tailnet(ip net.IP) bool {
	if v4 := ip.To4(); v4 != nil {
		return v4[0] == 100 && v4[1]&0xc0 == 64
	}
	return len(ip) == 16 && ip[0] == 0xfd && ip[1] == 0x7a && ip[2] == 0x11 && ip[3] == 0x5c
}

var ssUsers = regexp.MustCompile(`users:\(\("([^"]+)",pid=([0-9]+)`)

// parsePorts reads the ports section: ss lines, "@@@", "pid folder" lines,
// "@@@", the home folder.
func parsePorts(sec string) []WebPort {
	parts := strings.Split(sec, "@@@")
	dirs := map[int]string{}
	home := ""
	if len(parts) >= 3 {
		home = strings.TrimSpace(parts[2])
	}
	if len(parts) >= 2 {
		for _, l := range strings.Split(parts[1], "\n") {
			f := strings.Fields(l)
			if len(f) < 2 {
				continue
			}
			pid, err := strconv.Atoi(f[0])
			if err != nil {
				continue
			}
			d := strings.TrimSuffix(strings.Join(f[1:], " "), " (deleted)") // a folder since removed
			if home != "" && home != "/" && (d == home || strings.HasPrefix(d, home+"/")) {
				d = "~" + d[len(home):]
			}
			dirs[pid] = d
		}
	}
	byPort := map[int]*WebPort{}
	handBound := map[int]bool{} // ports bound address by address (see below)
	for _, l := range strings.Split(parts[0], "\n") {
		f := strings.Fields(l)
		if len(f) < 4 || f[0] != "LISTEN" {
			continue
		}
		host, port := splitListen(f[3])
		if port <= 0 || port > 65535 {
			continue
		}
		w := WebPort{Port: port}
		if m := ssUsers.FindStringSubmatch(l); m != nil {
			w.Proc = procName(m[1])
			w.PID, _ = strconv.Atoi(m[2])
			w.Dir = dirs[w.PID]
		}
		if (w.Proc != "" && notWeb[w.Proc]) || (w.Proc == "" && !webPort(port)) {
			continue
		}
		// The ports a program gets by chance (32768 and up) are its own
		// plumbing, not a site someone started.
		if port >= 32768 && !webPort(port) {
			continue
		}
		loop, all := hostKind(host)
		if !loop && !all {
			// One address only: useful from other devices only if it's
			// the Tailscale one (not a Docker bridge or another network),
			// and then only on a usual web port (tailscale serve's 443):
			// a program binding each address by hand (a torrent client's
			// peer port) isn't serving a page.
			if ip := net.ParseIP(host); ip == nil || !tailnet(ip) || !webPort(port) {
				handBound[port] = true // its loopback line goes too
				continue
			}
		}
		w.Public = !loop
		if !loop && !all {
			w.Addr = host
		}
		old := byPort[port]
		switch {
		case old == nil:
			byPort[port] = &w
		default: // the same port on IPv4 and IPv6: open from anywhere if either is
			if w.Public && !old.Public {
				old.Public, old.Addr = true, w.Addr
			} else if w.Public && old.Public && w.Addr == "" {
				old.Addr = ""
			}
			if old.Proc == "" {
				old.Proc, old.PID, old.Dir = w.Proc, w.PID, w.Dir
			}
		}
	}
	out := make([]WebPort, 0, len(byPort))
	for p, w := range byPort {
		if handBound[p] && !w.Public {
			continue
		}
		out = append(out, *w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	if len(out) > 20 {
		out = out[:20]
	}
	return out
}

// splitListen: "0.0.0.0:3000", "*:3000", "[::]:3000", "[::1]:5173",
// "127.0.0.53%lo:53" → host, port.
func splitListen(s string) (string, int) {
	i := strings.LastIndexByte(s, ':')
	if i < 0 {
		return "", 0
	}
	port, err := strconv.Atoi(s[i+1:])
	if err != nil {
		return "", 0
	}
	host := strings.Trim(s[:i], "[]")
	if k := strings.IndexByte(host, '%'); k >= 0 {
		host = host[:k]
	}
	return host, port
}

// hostKind: loop (only the computer itself can connect), all (every address).
func hostKind(h string) (loop, all bool) {
	if h == "*" || h == "" || h == "0.0.0.0" || h == "::" {
		return false, true
	}
	if h == "localhost" {
		return true, false
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return false, false
	}
	return ip.IsLoopback(), ip.IsUnspecified()
}
