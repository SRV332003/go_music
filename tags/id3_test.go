package tags

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func frame23(id string, data []byte) []byte {
	b := []byte(id)
	b = binary.BigEndian.AppendUint32(b, uint32(len(data)))
	b = append(b, 0, 0)
	return append(b, data...)
}

func tag(major byte, frames ...[]byte) []byte {
	body := bytes.Join(frames, nil)
	n := len(body)
	h := []byte{'I', 'D', '3', major, 0, 0,
		byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
	return append(h, body...)
}

func TestParseV23(t *testing.T) {
	img := []byte{0xff, 0xd8, 0xff, 0xe0, 1, 2, 3}
	apic := append([]byte{0}, "image/jpeg\x00"...)
	apic = append(apic, 3)              // front cover
	apic = append(apic, "cover\x00"...) // description
	apic = append(apic, img...)
	// UTF-16 with a BOM.
	artist := []byte{1, 0xff, 0xfe, 'A', 0, 'b', 0}
	b := tag(3,
		frame23("TIT2", append([]byte{3}, "Song ✓"...)),
		frame23("TPE1", artist),
		frame23("APIC", apic),
	)
	got, err := Parse(bytes.NewReader(append(b, 0xff, 0xfb)))
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Song ✓" || got.Artist != "Ab" {
		t.Errorf("title/artist = %q/%q", got.Title, got.Artist)
	}
	if !bytes.Equal(got.Picture, img) || got.PictureMIME != "image/jpeg" {
		t.Errorf("picture = %v %q", got.Picture, got.PictureMIME)
	}
}

func TestNoTag(t *testing.T) {
	if _, err := Parse(bytes.NewReader([]byte{0xff, 0xfb, 0x90, 0})); err != ErrNoTag {
		t.Errorf("err = %v, want ErrNoTag", err)
	}
}

func TestUnsync(t *testing.T) {
	got := unsync([]byte{1, 0xff, 0, 2, 0xff, 0xe0})
	if !bytes.Equal(got, []byte{1, 0xff, 2, 0xff, 0xe0}) {
		t.Errorf("unsync = %v", got)
	}
}

// yt-dlp writes the video's page as a TXXX frame described "purl".
func TestURL(t *testing.T) {
	b := tag(4,
		frame23("TXXX", append([]byte{3}, "comment-ish\x00not this"...)),
		frame23("TXXX", append([]byte{3}, "purl\x00https://www.youtube.com/watch?v=2Ly4pU-nqFY"...)),
	)
	got, err := Parse(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if got.URL != "https://www.youtube.com/watch?v=2Ly4pU-nqFY" {
		t.Errorf("URL = %q", got.URL)
	}
}
