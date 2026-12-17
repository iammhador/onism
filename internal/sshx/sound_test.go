package sshx

import (
	"bytes"
	"strings"
	"testing"
)

func oggPage(lace []byte, data string) string {
	h := make([]byte, 27)
	copy(h, "OggS")
	h[26] = byte(len(lace))
	return string(h) + string(lace) + data
}

func TestOggPackets(t *testing.T) {
	long := strings.Repeat("x", 300) // goes on in a second page
	s := oggPage([]byte{8}, "OpusHead") + oggPage([]byte{8}, "OpusTags") +
		oggPage([]byte{3, 2}, "abcde") +
		oggPage([]byte{255}, long[:255]) + oggPage([]byte{45, 1}, long[255:]+"z")
	var got []string
	err := oggPackets(bytes.NewReader([]byte(s)), func(b []byte) { got = append(got, string(b)) })
	if err == nil || len(got) != 4 || got[0] != "abc" || got[1] != "de" || got[2] != long || got[3] != "z" {
		t.Fatalf("%v %q", err, got)
	}
	if err := oggPackets(strings.NewReader(strings.Repeat("no ogg ", 9)), func([]byte) { t.Fatal("a packet") }); err == nil || !strings.Contains(err.Error(), "not an Ogg") {
		t.Fatal(err)
	}
}

func TestSoundNeeds(t *testing.T) {
	if n := soundNeeds("Linux pacman"); n.Command != "sudo pacman -S --needed libpulse" {
		t.Fatalf("%+v", n)
	}
	if n := soundNeeds("Linux"); n.Command != "" || !strings.Contains(n.Message, "parec") {
		t.Fatalf("%+v", n)
	}
	if n := soundNeeds("Darwin"); !strings.Contains(n.Message, "Linux computers only") {
		t.Fatalf("%+v", n)
	}
}
