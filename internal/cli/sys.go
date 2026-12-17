//go:build !js

package cli

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// What the browser demo (sys_js.go) doesn't have.

var errTextBusy error = syscall.ETXTBSY

func canWrite(dir string) error { return unix.Access(dir, unix.W_OK) }

// execProgram replaces this process with another program.
func execProgram(path string, argv, env []string) error { return syscall.Exec(path, argv, env) }
