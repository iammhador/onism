//go:build !linux

package session

import "net"

// Outside Linux the socket's 0600 mode inside a 0700 directory is the check.
func samePeer(net.Conn, int) bool { return true }
