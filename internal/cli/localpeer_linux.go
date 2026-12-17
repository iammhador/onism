//go:build linux && !android

package cli

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
)

// peerAllowed: is the program at the other end run by the same user as this
// one, or by root? Root can read everything anyway, and a proxy such as
// tailscaled runs as root.
func peerAllowed(c net.Conn) bool {
	from, ok1 := c.RemoteAddr().(*net.TCPAddr)
	to, ok2 := c.LocalAddr().(*net.TCPAddr)
	if !ok1 || !ok2 {
		return false
	}
	readable := false
	for _, p := range []string{"/proc/net/tcp", "/proc/net/tcp6"} { // tcp6: IPv4 through an IPv6 socket
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		uid, found := socketUID(f, from, to)
		f.Close()
		readable = true
		if found {
			return uid == 0 || uid == os.Getuid()
		}
	}
	return !readable // a system without /proc/net: there is nothing to go by
}

// socketUID finds the open connection from→to in a /proc/net/tcp table, and
// the user it belongs to. Only established ones count: a closed socket is
// listed as root's.
func socketUID(table io.Reader, from, to *net.TCPAddr) (int, bool) {
	a, b := procAddr(from), procAddr(to)
	if a == "" || b == "" {
		return 0, false
	}
	sc := bufio.NewScanner(table)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 8 || f[3] != "01" || !sameAddr(f[1], a) || !sameAddr(f[2], b) {
			continue
		}
		if uid, err := strconv.Atoi(f[7]); err == nil {
			return uid, true
		}
	}
	return 0, false
}

// procAddr writes an IPv4 address as /proc/net/tcp does: 0100007F:2253.
func procAddr(a *net.TCPAddr) string {
	ip := a.IP.To4()
	if ip == nil {
		return ""
	}
	return fmt.Sprintf("%02X%02X%02X%02X:%04X", ip[3], ip[2], ip[1], ip[0], a.Port)
}

func sameAddr(row, want string) bool {
	return row == want || row == "0000000000000000FFFF0000"+want
}
