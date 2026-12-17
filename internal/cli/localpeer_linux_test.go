//go:build linux && !android

package cli

import (
	"net"
	"strings"
	"testing"
)

func TestPeerAllowed(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	for _, network := range []string{"tcp4", "tcp"} {
		c, err := net.Dial(network, ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		s, err := ln.Accept()
		if err != nil {
			t.Fatal(err)
		}
		if !peerAllowed(s) {
			t.Errorf("%s: my own connection was refused", network)
		}
		// Gone before anyone looked: then the kernel lists it as root's.
		c.Close()
		if peerAllowed(s) {
			t.Errorf("%s: a closed connection was allowed", network)
		}
		s.Close()
	}
}

func TestSocketUID(t *testing.T) {
	from := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0xA000}
	to := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8787}
	head := "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
	row := func(local, rem, st, uid string) string {
		return "   0: " + local + " " + rem + " " + st + " 00000000:00000000 00:00000000 00000000  " + uid + "        0 1\n"
	}
	for name, c := range map[string]struct {
		table string
		uid   int
		ok    bool
	}{
		"another user":       {row("0100007F:A000", "0100007F:2253", "01", "1001"), 1001, true},
		"the server's side":  {row("0100007F:2253", "0100007F:A000", "01", "1000"), 0, false},
		"closed, so as root": {row("0100007F:A000", "0100007F:2253", "05", "0"), 0, false},
		"another port":       {row("0100007F:A001", "0100007F:2253", "01", "1000"), 0, false},
		"over IPv6": {row("0000000000000000FFFF00000100007F:A000", "0000000000000000FFFF00000100007F:2253", "01", "1002"),
			1002, true},
	} {
		uid, ok := socketUID(strings.NewReader(head+c.table), from, to)
		if uid != c.uid || ok != c.ok {
			t.Errorf("%s: got %d %v, want %d %v", name, uid, ok, c.uid, c.ok)
		}
	}
}
