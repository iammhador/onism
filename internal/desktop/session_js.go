package desktop

import "syscall"

func OwnSession() *syscall.SysProcAttr { return nil } // a browser starts no programs
