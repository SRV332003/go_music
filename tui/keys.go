package tui

import (
	"bytes"
	"os"
	"unicode/utf8"
)

// key is one input event read from the terminal.
type key struct {
	r    rune   // printable rune, or 0
	ctrl byte   // control byte (0x00-0x1f, 0x7f), or 0
	seq  string // escape sequence without ESC, e.g. "[A"; "" for Esc alone
	apc  string // an APC sequence's body (the terminal's answer to a query)
	esc  bool
}

// readKeys reads stdin (in raw mode) and sends the keys on out. It closes
// out when stdin ends.
func readKeys(out chan<- key) {
	defer close(out)
	var pending []byte
	in := make([]byte, 256)
	for {
		n, err := os.Stdin.Read(in)
		if n > 0 {
			pending = append(pending, in[:n]...)
			// An Esc press arrives alone; an escape sequence in one read.
			if len(pending) == 1 && pending[0] == 0x1b {
				pending = pending[:0]
				out <- key{esc: true}
			}
			for {
				k, size, ok := parse(pending)
				if !ok {
					break
				}
				pending = pending[size:]
				out <- k
			}
		}
		if err != nil {
			return
		}
	}
}

// parse takes the first key from b. ok is false when b holds no complete key.
func parse(b []byte) (k key, n int, ok bool) {
	if len(b) == 0 {
		return key{}, 0, false
	}
	c := b[0]
	switch {
	case c == 0x1b:
		if len(b) == 1 {
			return key{}, 0, false // Esc alone is handled by readKeys
		}
		switch b[1] {
		case '[': // CSI: ESC [ params final
			for i := 2; i < len(b); i++ {
				if b[i] >= 0x40 && b[i] <= 0x7e {
					return key{esc: true, seq: string(b[1 : i+1])}, i + 1, true
				}
			}
			return key{}, 0, false
		case '_': // APC: ESC _ G ... ESC \ (the terminal answering a picture query)
			if len(b) < 3 || b[2] != 'G' {
				return key{esc: true, seq: "_"}, 2, true // Alt+_
			}
			if i := bytes.Index(b[2:], []byte("\x1b\\")); i >= 0 {
				return key{esc: true, apc: string(b[2 : 2+i])}, 2 + i + 2, true
			}
			if len(b) > 1<<16 { // never ended: drop it
				return key{esc: true, apc: "?"}, len(b), true
			}
			return key{}, 0, false
		case 'O': // SS3: ESC O x
			if len(b) < 3 {
				return key{}, 0, false
			}
			return key{esc: true, seq: string(b[1:3])}, 3, true
		default: // Alt+key
			return key{esc: true, seq: string(b[1:2])}, 2, true
		}
	case c < 0x20 || c == 0x7f:
		return key{ctrl: c}, 1, true
	default:
		if !utf8.FullRune(b) {
			return key{}, 0, false
		}
		r, size := utf8.DecodeRune(b)
		return key{r: r}, size, true
	}
}
