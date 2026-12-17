//go:build !linux

package vcrypto

// Harden is a no-op outside Linux.
func Harden() {}
