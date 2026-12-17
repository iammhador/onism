// Package entry defines one encrypted log entry (.ve file) and the item model
// carried inside it.
//
// File layout (all integers big-endian):
//
//	magic   "VLT1"      4 bytes
//	version 0x01        1 byte
//	wsid                16 bytes   random workspace id (never a name)
//	nonce               24 bytes   XChaCha20-Poly1305 nonce
//	ciphertext          rest       AEAD(WK, padded payload, AD)
//
// AD = header(45 bytes) || device id (8 bytes) || seq (8 bytes). Because the
// entry's position (device + sequence number) is authenticated, a file that is
// renamed, moved to another device's folder or replayed elsewhere fails to
// decrypt.
//
// The plaintext is a 4-byte length, the JSON payload, then zero padding up to a
// multiple of 256 bytes, so file sizes don't reveal "password" vs "long note".
package entry

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"

	"vault/internal/vcrypto"
)

const (
	Magic      = "VLT1"
	Version    = 1
	HeaderSize = 4 + 1 + 16 + vcrypto.NonceSize
	PadBlock   = 256
)

// Ops.
const (
	OpPut    = "put"
	OpDel    = "del"
	OpAppend = "append"
)

// Item types.
var Types = []string{"note", "meeting", "login", "server", "env", "reminder", "link", "sshkey", "snippet"}

func IsType(s string) bool {
	for _, t := range Types {
		if t == s {
			return true
		}
	}
	return false
}

// Field is a key/value pair. Secret values are masked in output and never
// searched.
type Field struct {
	K      string `json:"k"`
	V      string `json:"v"`
	Secret bool   `json:"s,omitempty"`
}

// Item is the user-visible record, stored as a full snapshot in each put.
type Item struct {
	Type    string   `json:"type"`
	Project string   `json:"project,omitempty"`
	Title   string   `json:"title"`
	Body    string   `json:"body,omitempty"`
	Fields  []Field  `json:"fields,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	Due     string   `json:"due,omitempty"` // RFC 3339 with offset; a meeting's start
	Done    bool     `json:"done,omitempty"`
	// Pinned items come first on TODAY and in lists. Archived items are
	// kept but hidden from lists, the calendar and reminders.
	Pinned   bool `json:"pin,omitempty"`
	Archived bool `json:"arch,omitempty"`
	// Files are attachments, stored encrypted apart from the log (package blob).
	Files []FileRef `json:"files,omitempty"`
	// Extra keeps fields written by a newer app version, so editing an item
	// here never drops what a newer device added.
	Extra map[string]json.RawMessage `json:"-"`
}

var knownItemKeys = map[string]bool{"type": true, "project": true, "title": true, "body": true, "fields": true, "tags": true,
	"due": true, "done": true, "pin": true, "arch": true, "files": true}

func (it *Item) UnmarshalJSON(b []byte) error {
	type plain Item
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	for k, v := range all {
		if !knownItemKeys[k] {
			if p.Extra == nil {
				p.Extra = map[string]json.RawMessage{}
			}
			p.Extra[k] = v
		}
	}
	*it = Item(p)
	return nil
}

func (it Item) MarshalJSON() ([]byte, error) {
	type plain Item
	b, err := json.Marshal(plain(it))
	if err != nil || len(it.Extra) == 0 {
		return b, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	for k, v := range it.Extra {
		if _, ok := m[k]; !ok && !knownItemKeys[k] {
			m[k] = v
		}
	}
	return json.Marshal(m)
}

// FileRef points at an attachment of the item's workspace.
type FileRef struct {
	ID   string `json:"id"` // blob id, 32 hex
	Name string `json:"name"`
	Mime string `json:"mime,omitempty"`
	Size int64  `json:"size"`
}

// Field returns the value of key k and whether it exists.
func (it *Item) Field(k string) (Field, bool) {
	for _, f := range it.Fields {
		if f.K == k {
			return f, true
		}
	}
	return Field{}, false
}

// SetField replaces or adds a field.
func (it *Item) SetField(f Field) {
	for i := range it.Fields {
		if it.Fields[i].K == f.K {
			it.Fields[i] = f
			return
		}
	}
	it.Fields = append(it.Fields, f)
}

// Payload is the decrypted content of one entry.
type Payload struct {
	Op     string   `json:"op"`
	ItemID string   `json:"id"`
	Prev   []string `json:"prev,omitempty"`   // entry ids this put/del supersedes
	Absorb []string `json:"absorb,omitempty"` // append entry ids folded into this put's body
	TS     int64    `json:"ts"`               // unix milliseconds
	Item   *Item    `json:"item,omitempty"`   // put
	Text   string   `json:"text,omitempty"`   // append
	// Purge on a del takes the item out of the trash too (it still exists
	// in the encrypted log until its workspace is re-keyed or deleted).
	Purge bool `json:"purge,omitempty"`
	// Created (unix ms) on a put copied into another workspace (a rename
	// or re-key): when the item was first made, which the copy would
	// otherwise lose. Older builds ignore it.
	Created int64 `json:"created,omitempty"`
}

// Position identifies where an entry lives: the device that wrote it and its
// sequence number on that device. The entry id is "<device>-<seq>".
type Position struct {
	Device [8]byte
	Seq    uint64
}

func (p Position) ID() string { return fmt.Sprintf("%x-%d", p.Device, p.Seq) }

var ErrFormat = errors.New("not a vault entry")

func ad(header []byte, pos Position) []byte {
	b := make([]byte, 0, len(header)+16)
	b = append(b, header...)
	b = append(b, pos.Device[:]...)
	return binary.BigEndian.AppendUint64(b, pos.Seq)
}

// Encode encrypts p for workspace wsid under key wk at position pos.
func Encode(wsid [16]byte, wk []byte, pos Position, p *Payload) ([]byte, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	js, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	n := 4 + len(js)
	padded := make([]byte, (n+PadBlock-1)/PadBlock*PadBlock)
	binary.BigEndian.PutUint32(padded, uint32(len(js)))
	copy(padded[4:], js)
	vcrypto.Wipe(js)
	defer vcrypto.Wipe(padded)

	header := make([]byte, 0, HeaderSize)
	header = append(header, Magic...)
	header = append(header, Version)
	header = append(header, wsid[:]...)
	nonce := vcrypto.Random(vcrypto.NonceSize)
	header = append(header, nonce...)

	ct, err := vcrypto.SealNonce(wk, nonce, padded, ad(header, pos))
	if err != nil {
		return nil, err
	}
	return append(header, ct...), nil
}

// PeekWorkspace returns the workspace id from a file's header without
// decrypting, so entries for locked workspaces can be skipped.
func PeekWorkspace(data []byte) ([16]byte, error) {
	var id [16]byte
	if len(data) < HeaderSize || !bytes.Equal(data[:4], []byte(Magic)) {
		return id, ErrFormat
	}
	if data[4] != Version {
		return id, fmt.Errorf("unsupported entry version %d", data[4])
	}
	copy(id[:], data[5:21])
	return id, nil
}

// Decode authenticates and decrypts an entry at pos with workspace key wk.
func Decode(data []byte, wk []byte, pos Position) (*Payload, error) {
	if _, err := PeekWorkspace(data); err != nil {
		return nil, err
	}
	header := data[:HeaderSize]
	nonce := data[21:HeaderSize]
	pt, err := vcrypto.Open(wk, nonce, data[HeaderSize:], ad(header, pos))
	if err != nil {
		return nil, err
	}
	defer vcrypto.Wipe(pt)
	if len(pt) < 4 || len(pt)%PadBlock != 0 {
		return nil, ErrFormat
	}
	n := int(binary.BigEndian.Uint32(pt))
	if n > len(pt)-4 {
		return nil, ErrFormat
	}
	var p Payload
	if err := json.Unmarshal(pt[4:4+n], &p); err != nil {
		return nil, ErrFormat
	}
	if err := p.validate(); err != nil {
		return nil, err
	}
	return &p, nil
}

func (p *Payload) validate() error {
	if p.ItemID == "" {
		return errors.New("entry: missing item id")
	}
	switch p.Op {
	case OpPut:
		if p.Item == nil {
			return errors.New("entry: put without item")
		}
	case OpDel:
	case OpAppend:
		if p.Text == "" {
			return errors.New("entry: empty append")
		}
	default:
		return fmt.Errorf("entry: unknown op %q", p.Op)
	}
	return nil
}
