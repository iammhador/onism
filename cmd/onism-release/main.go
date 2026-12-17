// Command onism-release makes the release key, and signs and checks the
// SHA256SUMS of a release. scripts/release.sh uses it.
//
//	onism-release keygen                 make the key, once
//	onism-release pubkey                 print its public key
//	onism-release sign SHA256SUMS        write SHA256SUMS.sig
//	onism-release verify SHA256SUMS      check it as ONISM does
//
// --key FILE uses another private key, --pub KEY another public key.
package main

import (
	"flag"
	"fmt"
	"os"

	"vault/internal/release"
)

const usage = "usage: onism-release keygen|pubkey|sign FILE|verify FILE [--key FILE] [--pub KEY]"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "onism-release: "+err.Error())
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", usage)
	}
	fs := flag.NewFlagSet("onism-release", flag.ContinueOnError)
	key := fs.String("key", release.DefaultKeyPath(), "private key file")
	pub := fs.String("pub", release.PublicKey, "public key")
	cmd, rest, file := args[0], args[1:], ""
	if cmd == "sign" || cmd == "verify" {
		if len(rest) == 0 {
			return fmt.Errorf("%s", usage)
		}
		file, rest = rest[0], rest[1:]
	}
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("%s", usage)
	}
	switch cmd {
	case "keygen":
		p, err := release.NewKey(*key)
		if os.IsExist(err) {
			return fmt.Errorf("%s is already there: every installed ONISM trusts that key, so it stays", *key)
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "The private key is %s. Keep a copy offline: without it no installed ONISM accepts another update.\nPut this public key in PublicKey, in internal/release/release.go:\n", *key)
		fmt.Println(p)
		return nil
	case "pubkey":
		k, err := release.ReadKey(*key)
		if err != nil {
			return err
		}
		fmt.Println(release.PublicOf(k))
		return nil
	case "sign":
		k, err := release.ReadKey(*key)
		if err != nil {
			return err
		}
		// Signed with another key, every installed copy would refuse it.
		if release.PublicOf(k) != *pub {
			return fmt.Errorf("the key in %s doesn't belong to the public key in internal/release/release.go", *key)
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		return os.WriteFile(file+".sig", release.Sign(k, data), 0o644)
	case "verify":
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		sig, err := os.ReadFile(file + ".sig")
		if err != nil {
			return err
		}
		if err := release.Verify(*pub, data, sig); err != nil {
			return err
		}
		fmt.Println(file + ": signature OK")
		return nil
	}
	return fmt.Errorf("%s", usage)
}
