//go:build linux

package vcrypto

import "golang.org/x/sys/unix"

// Harden keeps keys out of core dumps (systemd-coredump is on by default on
// Arch/Omarchy) and stops other same-user processes from ptracing vault.
func Harden() {
	_ = unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{Cur: 0, Max: 0})
	_ = unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
}
