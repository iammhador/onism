package cli

import (
	"net"
	"sync/atomic"
	"time"
)

// ownListener drops connections that other users of this computer make to
// the app. The app listens on 127.0.0.1, which every user can reach, so
// without this a leaked token would open it for them.
type ownListener struct {
	net.Listener
	warn func(string)
	last atomic.Int64
}

func (l *ownListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil || peerAllowed(c) {
			return c, err
		}
		c.Close()
		if now := time.Now().Unix(); l.warn != nil && now-l.last.Swap(now) > 60 {
			l.warn("refused a connection from another user of this computer")
		}
	}
}
