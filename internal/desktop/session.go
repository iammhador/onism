//go:build !js

package desktop

import "syscall"

// OwnSession starts a helper program in a session of its own, so it outlives
// the terminal that onism runs in.
func OwnSession() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }
