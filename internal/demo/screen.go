package demo

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"errors"
	"image/jpeg"
	"io"
)

//go:embed desk.jpg
var desk []byte

// serveScreen is the smallest VNC server there can be: one picture of a
// desktop. Keys and clicks arrive, and change nothing.
func serveScreen(c io.ReadWriter) error {
	conf, err := jpeg.DecodeConfig(bytes.NewReader(desk))
	if err != nil {
		return err
	}
	w, h := uint16(conf.Width), uint16(conf.Height)
	read := func(n int) ([]byte, error) {
		if n < 0 || n > 1<<20 {
			return nil, errors.New("too long")
		}
		b := make([]byte, n)
		_, err := io.ReadFull(c, b)
		return b, err
	}
	be := binary.BigEndian
	if _, err := io.WriteString(c, "RFB 003.008\n"); err != nil {
		return err
	}
	if _, err := read(12); err != nil {
		return err
	}
	_, _ = c.Write([]byte{1, 1}) // one way to log in: none
	if _, err := read(1); err != nil {
		return err
	}
	_, _ = c.Write([]byte{0, 0, 0, 0})
	if _, err := read(1); err != nil {
		return err
	}
	name := "studio"
	hello := be.AppendUint16(be.AppendUint16(nil, w), h)
	hello = append(hello, 32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 16, 8, 0, 0, 0, 0)
	hello = append(be.AppendUint32(hello, uint32(len(name))), name...)
	if _, err := c.Write(hello); err != nil {
		return err
	}
	for {
		t, err := read(1)
		if err != nil {
			return err
		}
		switch t[0] {
		case 0: // pixel format: a JPEG doesn't need it
			_, err = read(19)
		case 2: // encodings
			var b []byte
			if b, err = read(3); err == nil {
				_, err = read(4 * int(be.Uint16(b[1:])))
			}
		case 3: // asks for the picture: all of it, or only what changed (nothing)
			var b []byte
			if b, err = read(9); err == nil && b[0] == 0 {
				_, err = c.Write(picture(w, h))
			}
		case 4: // a key
			_, err = read(7)
		case 5: // the mouse
			_, err = read(5)
		case 6: // text for the clipboard (a negative length: the newer form)
			var b []byte
			if b, err = read(7); err == nil {
				n := int(int32(be.Uint32(b[3:])))
				_, err = read(max(n, -n))
			}
		default:
			err = errors.New("unknown message")
		}
		if err != nil {
			return err
		}
	}
}

// picture is the whole screen as one JPEG, in the Tight encoding.
func picture(w, h uint16) []byte {
	be := binary.BigEndian
	b := []byte{0, 0, 0, 1, 0, 0, 0, 0}
	b = be.AppendUint32(be.AppendUint16(be.AppendUint16(b, w), h), 7)
	n := len(desk)
	return append(append(b, 0x90, byte(n)|0x80, byte(n>>7)|0x80, byte(n>>14)), desk...)
}
