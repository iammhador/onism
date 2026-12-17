//go:build linux

package session

import (
	"net"

	"golang.org/x/sys/unix"
)

// samePeer checks SO_PEERCRED: only processes of our own uid may talk to the
// agent.
func samePeer(conn net.Conn, uid int) bool {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return false
	}
	var cred *unix.Ucred
	var cerr error
	_ = raw.Control(func(fd uintptr) {
		cred, cerr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	})
	return cerr == nil && cred != nil && int(cred.Uid) == uid
}
