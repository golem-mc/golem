package console

import "unicode/utf8"

type KeyKind uint8

const (
	KeyRune KeyKind = iota
	KeyEnter
	KeyTab
	KeyBackspace
	KeyDelete
	KeyLeft
	KeyRight
	KeyUp
	KeyDown
	KeyHome
	KeyEnd
	KeyClear
	KeyKill
	KeyCtrlC
	KeyCtrlD
	KeyUnknown
)

type Key struct {
	Kind KeyKind
	Rune rune
}

type keyReader struct {
	pending []byte
}

func (k *keyReader) Keys(b []byte) []Key {
	k.pending = append(k.pending, b...)
	var keys []Key
	for {
		key, n, ok := decodeKey(k.pending)
		if !ok {
			break
		}
		k.pending = k.pending[n:]
		keys = append(keys, key)
	}
	return keys
}

func (k *keyReader) waiting() bool {
	return len(k.pending) > 0 && k.pending[0] == 0x1b
}

func (k *keyReader) Flush() []Key {
	if !k.waiting() {
		return nil
	}
	k.pending = k.pending[1:]
	return append([]Key{{Kind: KeyUnknown}}, k.Keys(nil)...)
}

func decodeKey(b []byte) (Key, int, bool) {
	if len(b) == 0 {
		return Key{}, 0, false
	}
	c := b[0]
	switch {
	case c == 0x1b:
		return decodeEscape(b)
	case c == 0x0d || c == 0x0a:
		return Key{Kind: KeyEnter}, 1, true
	case c == 0x7f || c == 0x08:
		return Key{Kind: KeyBackspace}, 1, true
	case c == 0x09:
		return Key{Kind: KeyTab}, 1, true
	case c == 0x03:
		return Key{Kind: KeyCtrlC}, 1, true
	case c == 0x04:
		return Key{Kind: KeyCtrlD}, 1, true
	case c == 0x15:
		return Key{Kind: KeyClear}, 1, true
	case c == 0x0b:
		return Key{Kind: KeyKill}, 1, true
	case c == 0x01:
		return Key{Kind: KeyHome}, 1, true
	case c == 0x05:
		return Key{Kind: KeyEnd}, 1, true
	case c < 0x20:
		return Key{Kind: KeyUnknown}, 1, true
	case c < 0x80:
		return Key{Kind: KeyRune, Rune: rune(c)}, 1, true
	}
	need := utf8SeqLen(c)
	if need == 0 {
		return Key{Kind: KeyUnknown}, 1, true
	}
	if len(b) < need {
		return Key{}, 0, false
	}
	r, size := utf8.DecodeRune(b[:need])
	if r == utf8.RuneError {
		return Key{Kind: KeyUnknown}, 1, true
	}
	return Key{Kind: KeyRune, Rune: r}, size, true
}

func utf8SeqLen(c byte) int {
	switch {
	case c&0xE0 == 0xC0:
		return 2
	case c&0xF0 == 0xE0:
		return 3
	case c&0xF8 == 0xF0:
		return 4
	}
	return 0
}

func decodeEscape(b []byte) (Key, int, bool) {
	if len(b) == 1 {
		return Key{}, 0, false
	}
	switch b[1] {
	case 0x1b:
		return Key{Kind: KeyUnknown}, 1, true
	case '[':
		for i := 2; i < len(b); i++ {
			if b[i] < 0x40 || b[i] > 0x7e {
				continue
			}
			switch string(b[:i+1]) {
			case "\x1b[A":
				return Key{Kind: KeyUp}, i + 1, true
			case "\x1b[B":
				return Key{Kind: KeyDown}, i + 1, true
			case "\x1b[C":
				return Key{Kind: KeyRight}, i + 1, true
			case "\x1b[D":
				return Key{Kind: KeyLeft}, i + 1, true
			case "\x1b[H", "\x1b[1~":
				return Key{Kind: KeyHome}, i + 1, true
			case "\x1b[F", "\x1b[4~":
				return Key{Kind: KeyEnd}, i + 1, true
			case "\x1b[3~":
				return Key{Kind: KeyDelete}, i + 1, true
			}
			return Key{Kind: KeyUnknown}, i + 1, true
		}
		return Key{}, 0, false
	case 'O':
		if len(b) < 3 {
			return Key{}, 0, false
		}
		switch b[2] {
		case 'A':
			return Key{Kind: KeyUp}, 3, true
		case 'B':
			return Key{Kind: KeyDown}, 3, true
		case 'C':
			return Key{Kind: KeyRight}, 3, true
		case 'D':
			return Key{Kind: KeyLeft}, 3, true
		case 'H':
			return Key{Kind: KeyHome}, 3, true
		case 'F':
			return Key{Kind: KeyEnd}, 3, true
		}
		return Key{Kind: KeyUnknown}, 3, true
	}
	return Key{Kind: KeyUnknown}, 2, true
}
