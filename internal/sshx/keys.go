package sshx

import (
	"crypto/ed25519"
	"encoding/pem"
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"
)

// KeyPair is a private key (OpenSSH PEM, no passphrase: ONISM encrypts it)
// and its public half.
type KeyPair struct {
	Private     string `json:"-"`
	Public      string `json:"public_key"`  // "ssh-ed25519 AAAA… comment"
	Fingerprint string `json:"fingerprint"` // SHA256:…
	Type        string `json:"type"`
}

// GenerateKey makes a new ed25519 key.
func GenerateKey(comment string) (KeyPair, error) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		return KeyPair{}, err
	}
	blk, err := ssh.MarshalPrivateKey(priv, comment)
	if err != nil {
		return KeyPair{}, err
	}
	pk, err := ssh.NewPublicKey(pub)
	if err != nil {
		return KeyPair{}, err
	}
	return pair(string(pem.EncodeToMemory(blk)), pk, comment), nil
}

func pair(private string, pk ssh.PublicKey, comment string) KeyPair {
	line := KeyLine(pk)
	if c := strings.Join(strings.Fields(comment), "-"); c != "" {
		line += " " + c
	}
	return KeyPair{Private: private, Public: line, Fingerprint: ssh.FingerprintSHA256(pk), Type: pk.Type()}
}

// ImportKey reads a private key (OpenSSH or PEM, with its passphrase if it
// has one) and returns it re-encoded without the passphrase.
func ImportKey(text, passphrase, comment string) (KeyPair, error) {
	b := []byte(strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")) + "\n")
	var raw any
	var err error
	if passphrase != "" {
		raw, err = ssh.ParseRawPrivateKeyWithPassphrase(b, []byte(passphrase))
	} else {
		raw, err = ssh.ParseRawPrivateKey(b)
	}
	if err != nil {
		var pm *ssh.PassphraseMissingError
		switch {
		case errors.As(err, &pm):
			return KeyPair{}, errors.New("this key has a passphrase: type it too")
		case errors.Is(err, x509IncorrectPassword) || strings.Contains(err.Error(), "decryption password incorrect") || strings.Contains(err.Error(), "bcrypt_pbkdf"):
			return KeyPair{}, errors.New("wrong passphrase for this key")
		}
		return KeyPair{}, errors.New("that isn't a private key ONISM can read (paste the whole file, including the BEGIN and END lines)")
	}
	signer, err := ssh.NewSignerFromKey(raw)
	if err != nil {
		return KeyPair{}, errors.New("this key type isn't supported")
	}
	blk, err := ssh.MarshalPrivateKey(raw, comment)
	if err != nil {
		return KeyPair{}, err
	}
	return pair(string(pem.EncodeToMemory(blk)), signer.PublicKey(), comment), nil
}

var x509IncorrectPassword = errors.New("x509: decryption password incorrect")

// PublicOf returns the public half of a saved private key.
func PublicOf(private string) (KeyPair, error) {
	s, err := ssh.ParsePrivateKey([]byte(private))
	if err != nil {
		return KeyPair{}, errors.New("the saved key can't be read")
	}
	return pair(private, s.PublicKey(), ""), nil
}

// InstallKeyCommand adds the public key on stdin to ~/.ssh/authorized_keys
// once (running it twice changes nothing). The key never appears in the
// command, so nothing in it can be run by the shell.
const InstallKeyCommand = `umask 077; mkdir -p "$HOME/.ssh" && f="$HOME/.ssh/authorized_keys" && touch "$f" && k=$(cat) && ` +
	`{ grep -qxF "$k" "$f" || { if [ -s "$f" ] && [ -n "$(tail -c1 "$f")" ]; then echo >> "$f"; fi; printf '%s\n' "$k" >> "$f"; }; } && echo ONISM-KEY-OK`

// CheckPublicLine: one public key line, nothing that could add options.
func CheckPublicLine(line string) (string, error) {
	line = strings.TrimSpace(line)
	if strings.ContainsAny(line, "\n\r") {
		return "", errors.New("one key at a time")
	}
	pk, comment, opts, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || len(opts) > 0 {
		return "", errors.New("not a plain public key")
	}
	out := KeyLine(pk)
	if c := strings.Join(strings.Fields(comment), "-"); c != "" {
		out += " " + c
	}
	return out, nil
}
