//go:build !linux || android

package cli

import "net"

// Android doesn't let an app see who is connecting (and /proc/net is closed).
// There the token never leaves the app: see Engine.java.
func peerAllowed(net.Conn) bool { return true }
