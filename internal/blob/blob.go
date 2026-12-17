// Package blob stores attachments (photos, PDFs, any file) encrypted with
// their workspace key, one file each:
//
//	$VAULT_HOME/files/<workspace id hex>/<blob id hex>.vf
//	bucket:   v1/files/<workspace id hex>/<blob id hex>.vf
//
// File layout: magic "VLF1" | version 1 | wsid (16) | blob id (16) |
// nonce (24) | AEAD(WK, plaintext, AD = the 37 header bytes before the
// nonce). The plaintext is an 8-byte big-endian length, the file's bytes,
// then zero padding to a multiple of 4096 so the stored size only roughly
// reveals the real one. A blob is written once and never changed; an item
// refers to it by id (entry.FileRef), so a blob can't be swapped for another
// item's or another workspace's.
package blob

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"vault/internal/fsutil"
	"vault/internal/keys"
	"vault/internal/vcrypto"
)

const (
	Magic   = "VLF1"
	version = 1
	hdrSize = 4 + 1 + 16 + 16
	pad     = 4096
	// MaxSize is the largest attachment (the bucket objects stay under 16 MiB).
	MaxSize = 15 << 20
)

var (
	ErrFormat  = errors.New("not an attachment file")
	ErrTooBig  = errors.New("the file is too big (15 MB at most)")
	ErrMissing = errors.New("this file hasn't synced to this device yet: sync and try again")
	idRe       = regexp.MustCompile(`^[0-9a-f]{32}$`)
	NameRe     = regexp.MustCompile(`^([0-9a-f]{32})/([0-9a-f]{32})\.vf$`)
)

// ValidID reports whether s looks like a blob id.
func ValidID(s string) bool { return idRe.MatchString(s) }

// Path is where blob id of workspace w lives locally.
func Path(home string, wsHex, id string) string {
	return filepath.Join(home, "files", wsHex, id+".vf")
}

func header(ws [16]byte, id []byte) []byte {
	h := make([]byte, 0, hdrSize)
	h = append(h, Magic...)
	h = append(h, version)
	h = append(h, ws[:]...)
	return append(h, id...)
}

// Write encrypts data for workspace w under a new random id and stores it.
// It returns the id.
func Write(home string, w keys.Workspace, data []byte) (string, error) {
	id := vcrypto.Random(16)
	idHex := hex.EncodeToString(id)
	if err := writeWithID(home, w, idHex, data); err != nil {
		return "", err
	}
	return idHex, nil
}

func writeWithID(home string, w keys.Workspace, idHex string, data []byte) error {
	if len(data) > MaxSize {
		return ErrTooBig
	}
	id, err := hex.DecodeString(idHex)
	if err != nil || len(id) != 16 {
		return ErrFormat
	}
	n := 8 + len(data)
	if r := n % pad; r != 0 {
		n += pad - r
	}
	pt := make([]byte, n)
	binary.BigEndian.PutUint64(pt, uint64(len(data)))
	copy(pt[8:], data)
	h := header(w.ID, id)
	nonce, ct, err := vcrypto.Seal(w.Key, pt, h)
	vcrypto.Wipe(pt)
	if err != nil {
		return err
	}
	out := make([]byte, 0, len(h)+len(nonce)+len(ct))
	out = append(out, h...)
	out = append(out, nonce...)
	out = append(out, ct...)
	return fsutil.WriteNew(Path(home, w.IDHex(), idHex), out, 0o600)
}

// Read decrypts blob id of workspace w.
func Read(home string, w keys.Workspace, idHex string) ([]byte, error) {
	if !ValidID(idHex) {
		return nil, ErrFormat
	}
	b, err := os.ReadFile(Path(home, w.IDHex(), idHex))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrMissing
	}
	if err != nil {
		return nil, err
	}
	out, err := Open(b, w, idHex)
	if err != nil {
		// Damaged (a cut-off download): set it aside so the next sync
		// fetches a good copy again.
		p := Path(home, w.IDHex(), idHex)
		_ = os.Rename(p, p+".bad")
		return nil, ErrMissing
	}
	return out, nil
}

// Open decrypts the bytes of a blob file, checking it belongs to w and id.
func Open(b []byte, w keys.Workspace, idHex string) ([]byte, error) {
	id, _ := hex.DecodeString(idHex)
	if len(b) < hdrSize+vcrypto.NonceSize || !bytes.Equal(b[:hdrSize], header(w.ID, id)) {
		return nil, ErrFormat
	}
	pt, err := vcrypto.Open(w.Key, b[hdrSize:hdrSize+vcrypto.NonceSize], b[hdrSize+vcrypto.NonceSize:], b[:hdrSize])
	if err != nil {
		return nil, err
	}
	if len(pt) < 8 {
		return nil, ErrFormat
	}
	n := binary.BigEndian.Uint64(pt)
	if n > uint64(len(pt)-8) {
		return nil, ErrFormat
	}
	return pt[8 : 8+n], nil
}

// Valid reports whether b is shaped like a blob file for wsHex/idHex (no
// key needed); sync uses it before storing a downloaded file.
func Valid(b []byte, wsHex, idHex string) bool {
	ws, err1 := hex.DecodeString(wsHex)
	id, err2 := hex.DecodeString(idHex)
	if err1 != nil || err2 != nil || len(ws) != 16 || len(id) != 16 || len(b) < hdrSize+vcrypto.NonceSize+16 {
		return false
	}
	var w [16]byte
	copy(w[:], ws)
	return bytes.Equal(b[:hdrSize], header(w, id))
}

// Rekey copies every blob of old into neu (same ids, new key), for a
// workspace rename or `onism rekey`. Blobs already there are skipped.
func Rekey(home string, old, neu keys.Workspace) (int, error) {
	ents, err := os.ReadDir(filepath.Join(home, "files", old.IDHex()))
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range ents {
		name := e.Name()
		if len(name) != 35 || filepath.Ext(name) != ".vf" || !ValidID(name[:32]) {
			continue
		}
		id := name[:32]
		if _, err := os.Stat(Path(home, neu.IDHex(), id)); err == nil {
			continue
		}
		data, err := Read(home, old, id)
		if err != nil {
			continue // unreadable: nothing to carry over
		}
		err = writeWithID(home, neu, id, data)
		vcrypto.Wipe(data)
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
