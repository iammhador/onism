// Package words makes passphrases out of random ordinary words.
package words

import (
	"crypto/rand"
	_ "embed"
	"math/big"
	"strings"
)

// The 2048 English words of BIP-39 (MIT licence): short, common, and no two
// start with the same four letters, so they are easy to write down and to
// read back. Each word adds 11 bits: six make 66, behind Argon2id.
//
//go:embed words.txt
var list string

// Passphrase returns n random words with a space between them.
func Passphrase(n int) string {
	all := strings.Fields(list)
	max := big.NewInt(int64(len(all)))
	out := make([]string, n)
	for i := range out {
		x, err := rand.Int(rand.Reader, max)
		if err != nil {
			panic(err) // no randomness: never hand out a weak passphrase
		}
		out[i] = all[x.Int64()]
	}
	return strings.Join(out, " ")
}
