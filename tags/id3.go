// Package tags reads the ID3v2 tag of an mp3 file: title, artist and the
// embedded picture (the cover; yt-dlp embeds the video's thumbnail there).
// It is pure Go with no dependencies and reads only the tag, not the audio.
package tags

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
	"unicode/utf16"
)

// Tags is what the player shows from a file's tag. Any field may be empty.
type Tags struct {
	Title, Artist string
	URL           string // where it came from (yt-dlp writes the video's page as TXXX "purl")
	Picture       []byte // the image file's bytes (JPEG or PNG, usually)
	PictureMIME   string
}

// ErrNoTag means the file has no ID3v2 tag.
var ErrNoTag = errors.New("no ID3v2 tag")

// maxTag is the largest tag read (a cover is rarely more than a few MB).
const maxTag = 16 << 20

// Read reads the tag at the start of the mp3 file at path.
func Read(path string) (Tags, error) {
	f, err := os.Open(path)
	if err != nil {
		return Tags{}, err
	}
	defer f.Close()
	return Parse(f)
}

// Parse reads a tag from r, which starts where the file does.
func Parse(r io.Reader) (Tags, error) {
	var h [10]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return Tags{}, ErrNoTag
	}
	if string(h[:3]) != "ID3" {
		return Tags{}, ErrNoTag
	}
	major, flags := h[3], h[5]
	if major < 2 || major > 4 {
		return Tags{}, errors.New("unsupported ID3v2 version")
	}
	size := syncsafe(h[6:10])
	if size > maxTag {
		return Tags{}, errors.New("ID3 tag too large")
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(r, body); err != nil {
		return Tags{}, err
	}
	if flags&0x80 != 0 && major < 4 { // the whole tag is unsynchronised
		body = unsync(body)
	}
	if flags&0x40 != 0 && major >= 3 { // skip the extended header
		if len(body) < 4 {
			return Tags{}, errors.New("bad extended header")
		}
		n := int(binary.BigEndian.Uint32(body[:4])) + 4
		if major == 4 {
			n = syncsafe(body[:4])
		}
		if n > len(body) {
			return Tags{}, errors.New("bad extended header")
		}
		body = body[n:]
	}

	var t Tags
	picType := -1
	for len(body) > 0 {
		var id string
		var data []byte
		var fflags uint16
		if major == 2 {
			if len(body) < 6 || body[0] == 0 {
				break
			}
			id = string(body[:3])
			n := int(body[3])<<16 | int(body[4])<<8 | int(body[5])
			if 6+n > len(body) {
				break
			}
			data, body = body[6:6+n], body[6+n:]
		} else {
			if len(body) < 10 || body[0] == 0 {
				break
			}
			id = string(body[:4])
			n := int(binary.BigEndian.Uint32(body[4:8]))
			if major == 4 {
				n = syncsafe(body[4:8])
			}
			fflags = binary.BigEndian.Uint16(body[8:10])
			if n < 0 || 10+n > len(body) {
				break
			}
			data, body = body[10:10+n], body[10+n:]
		}
		data, ok := frameData(data, major, fflags, flags)
		if !ok {
			continue
		}
		switch id {
		case "TIT2", "TT2":
			t.Title = text(data)
		case "TPE1", "TP1":
			t.Artist = text(data)
		case "TXXX", "TXX":
			// A user text frame: a description, then the value.
			if len(data) > 1 {
				desc, rest := decode(data[0], data[1:])
				val, _ := decode(data[0], rest)
				if strings.EqualFold(desc, "purl") {
					t.URL = strings.TrimSpace(val)
				}
			}
		case "APIC", "PIC":
			mime, kind, pic := picture(data, id == "PIC")
			// The front cover (type 3) wins over any other picture.
			if pic != nil && (picType < 0 || (kind == 3 && picType != 3)) {
				t.Picture, t.PictureMIME, picType = pic, mime, int(kind)
			}
		}
	}
	return t, nil
}

// frameData undoes a v2.3/v2.4 frame's own encoding, or reports false for
// a frame that cannot be read (compressed or encrypted).
func frameData(data []byte, major byte, fflags uint16, tagFlags byte) ([]byte, bool) {
	switch major {
	case 3:
		if fflags&0x00c0 != 0 { // compressed or encrypted
			return nil, false
		}
		if fflags&0x0020 != 0 && len(data) > 0 { // a group id byte
			data = data[1:]
		}
	case 4:
		if fflags&0x000c != 0 { // compressed or encrypted
			return nil, false
		}
		if fflags&0x0040 != 0 && len(data) > 0 { // a group id byte
			data = data[1:]
		}
		if fflags&0x0001 != 0 && len(data) >= 4 { // a data length indicator
			data = data[4:]
		}
		if fflags&0x0002 != 0 || tagFlags&0x80 != 0 {
			data = unsync(data)
		}
	}
	return data, true
}

func syncsafe(b []byte) int {
	return int(b[0]&0x7f)<<21 | int(b[1]&0x7f)<<14 | int(b[2]&0x7f)<<7 | int(b[3]&0x7f)
}

// unsync undoes unsynchronisation: each FF 00 was an FF.
func unsync(b []byte) []byte {
	if !bytes.Contains(b, []byte{0xff, 0x00}) {
		return b
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		out = append(out, b[i])
		if b[i] == 0xff && i+1 < len(b) && b[i+1] == 0x00 {
			i++
		}
	}
	return out
}

// text decodes a text frame: an encoding byte, then the text (several
// values are separated by NULs; the first is kept).
func text(data []byte) string {
	if len(data) < 1 {
		return ""
	}
	s, _ := decode(data[0], data[1:])
	return strings.TrimSpace(s)
}

// decode reads a NUL-terminated string in encoding enc from b, returning
// it and the bytes after its terminator.
func decode(enc byte, b []byte) (string, []byte) {
	switch enc {
	case 1, 2: // UTF-16 (with a BOM) or UTF-16BE
		end := len(b)
		rest := []byte(nil)
		for i := 0; i+1 < len(b); i += 2 {
			if b[i] == 0 && b[i+1] == 0 {
				end, rest = i, b[i+2:]
				break
			}
		}
		u := b[:end]
		big := enc == 2
		if len(u) >= 2 {
			switch {
			case u[0] == 0xff && u[1] == 0xfe:
				big, u = false, u[2:]
			case u[0] == 0xfe && u[1] == 0xff:
				big, u = true, u[2:]
			}
		}
		codes := make([]uint16, len(u)/2)
		for i := range codes {
			if big {
				codes[i] = binary.BigEndian.Uint16(u[2*i:])
			} else {
				codes[i] = binary.LittleEndian.Uint16(u[2*i:])
			}
		}
		return string(utf16.Decode(codes)), rest
	default: // 0: Latin-1, 3: UTF-8
		end := bytes.IndexByte(b, 0)
		rest := []byte(nil)
		if end < 0 {
			end = len(b)
		} else {
			rest = b[end+1:]
		}
		if enc == 0 {
			r := make([]rune, end)
			for i, c := range b[:end] {
				r[i] = rune(c)
			}
			return string(r), rest
		}
		return string(b[:end]), rest
	}
}

// picture reads an APIC frame (or v2.2 PIC): its MIME type, picture type
// and image bytes.
func picture(data []byte, v22 bool) (mime string, kind byte, img []byte) {
	if len(data) < 2 {
		return "", 0, nil
	}
	enc := data[0]
	data = data[1:]
	if v22 {
		if len(data) < 4 {
			return "", 0, nil
		}
		switch strings.ToUpper(string(data[:3])) {
		case "JPG":
			mime = "image/jpeg"
		case "PNG":
			mime = "image/png"
		}
		data = data[3:]
	} else {
		i := bytes.IndexByte(data, 0)
		if i < 0 {
			return "", 0, nil
		}
		mime, data = strings.ToLower(string(data[:i])), data[i+1:]
	}
	if len(data) < 1 {
		return "", 0, nil
	}
	kind, data = data[0], data[1:]
	_, data = decode(enc, data) // the description
	if len(data) == 0 {
		return "", 0, nil
	}
	if mime == "" || mime == "image/jpg" {
		mime = "image/jpeg"
	}
	return mime, kind, data
}
