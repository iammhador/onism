// Package testutil lowers Argon2 cost so tests run fast.
package testutil

import "vault/internal/vcrypto"

func FastKDF() {
	vcrypto.DefaultKDF.MemKiB = 64
	vcrypto.DefaultKDF.Time = 1
	vcrypto.MinMemKiB = 64
}
