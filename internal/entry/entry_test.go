package entry

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"vault/internal/vcrypto"
)

func sample() (*Payload, [16]byte, []byte, Position) {
	var ws [16]byte
	copy(ws[:], vcrypto.Random(16))
	pos := Position{Seq: 7}
	copy(pos.Device[:], vcrypto.Random(8))
	p := &Payload{Op: OpPut, ItemID: "abc", TS: 1, Item: &Item{Type: "login", Title: "cPanel",
		Fields: []Field{{K: "pass", V: "hunter2-very-secret", Secret: true}}}}
	return p, ws, vcrypto.Random(32), pos
}

func TestRoundTripAndNoPlaintext(t *testing.T) {
	p, ws, key, pos := sample()
	data, err := Encode(ws, key, pos, p)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("hunter2")) || bytes.Contains(data, []byte("cPanel")) {
		t.Fatal("plaintext visible in entry file")
	}
	if (len(data)-HeaderSize-16)%PadBlock != 0 {
		t.Fatalf("not padded: %d", len(data))
	}
	got, err := Decode(data, key, pos)
	if err != nil || got.Item.Fields[0].V != "hunter2-very-secret" {
		t.Fatalf("decode: %v %+v", err, got)
	}
	if id, _ := PeekWorkspace(data); id != ws {
		t.Fatal("peek mismatch")
	}
}

func TestTamperAndMoveFail(t *testing.T) {
	p, ws, key, pos := sample()
	data, _ := Encode(ws, key, pos, p)
	for i := 0; i < len(data); i += 13 {
		bad := bytes.Clone(data)
		bad[i] ^= 1
		if _, err := Decode(bad, key, pos); err == nil {
			t.Fatalf("flipped byte %d accepted", i)
		}
	}
	moved := pos
	moved.Seq++
	if _, err := Decode(data, key, moved); !errors.Is(err, vcrypto.ErrDecrypt) {
		t.Fatal("entry accepted at another sequence number")
	}
	other := pos
	other.Device[0] ^= 1
	if _, err := Decode(data, key, other); err == nil {
		t.Fatal("entry accepted under another device")
	}
	if _, err := Decode(data, vcrypto.Random(32), pos); err == nil {
		t.Fatal("wrong key accepted")
	}
}

func TestItemKeepsUnknownFields(t *testing.T) {
	in := []byte(`{"type":"note","title":"x","future":{"a":1},"files":[{"id":"00000000000000000000000000000000","name":"a.png","size":3}]}`)
	var it Item
	if err := json.Unmarshal(in, &it); err != nil {
		t.Fatal(err)
	}
	it.Pinned = true
	out, err := json.Marshal(it)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]json.RawMessage
	_ = json.Unmarshal(out, &back)
	if string(back["future"]) != `{"a":1}` || back["pin"] == nil || back["files"] == nil {
		t.Fatalf("lost fields: %s", out)
	}
	var plain Item
	b, _ := json.Marshal(Item{Type: "note", Title: "y"})
	if err := json.Unmarshal(b, &plain); err != nil || plain.Extra != nil || plain.Title != "y" {
		t.Fatalf("plain item: %+v %v", plain, err)
	}
}
