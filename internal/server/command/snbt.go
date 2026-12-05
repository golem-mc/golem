package command

import (
	"slices"
	"strings"

	"github.com/golem-mc/golem/nbt"
)

type nbtRead int

const (
	nbtIsCompound nbtRead = iota
	nbtNotCompound
	nbtTrailing
	nbtMalformed
)

func readSummonNBT(text string) (nbtRead, map[string]string, map[string]string) {
	verdict, entries, spans, _ := readSummonTag(text)
	return verdict, entries, spans
}

func readSummonTag(text string) (nbtRead, map[string]string, map[string]string, nbt.Compound) {
	r := &nbtReader{src: text, scalars: map[string]string{}, values: map[string]string{}, sep: ':', ordered: true}
	r.skipSpace()
	if !r.at('{') {
		return nbtNotCompound, nil, nil, nil
	}
	compound, ok := r.readCompound()
	if !ok {
		return nbtMalformed, nil, nil, nil
	}
	if r.skipSpace() {
		return nbtTrailing, nil, nil, nil
	}
	return nbtIsCompound, r.scalars, r.values, compound
}

func readComponentList(text string) (nbtRead, map[string]string, map[string]string, []string) {
	r := &nbtReader{src: "{" + text + "}", scalars: map[string]string{}, values: map[string]string{}, sep: '=', keyColon: true}
	if _, ok := r.readCompound(); !ok {
		return nbtMalformed, nil, nil, nil
	}
	if r.skipSpace() {
		return nbtTrailing, nil, nil, nil
	}
	return nbtIsCompound, r.scalars, r.values, r.keys
}

type nbtReader struct {
	src      string
	pos      int
	sep      byte
	ordered  bool
	keyColon bool
	scalars  map[string]string
	values   map[string]string
	keys     []string
}

func (r *nbtReader) note(key string) {
	if !slices.Contains(r.keys, key) {
		r.keys = append(r.keys, key)
	}
}

func (r *nbtReader) at(c byte) bool {
	return r.pos < len(r.src) && r.src[r.pos] == c
}

func (r *nbtReader) skipSpace() bool {
	for r.pos < len(r.src) {
		switch r.src[r.pos] {
		case ' ', '\t', '\n', '\r':
			r.pos++
		default:
			return true
		}
	}
	return false
}

func (r *nbtReader) readCompound() (nbt.Compound, bool) {
	out := nbt.Compound{}
	r.pos++
	if !r.skipSpace() {
		return nil, false
	}
	if r.at('}') {
		r.pos++
		return out, true
	}
	for {
		if !r.skipSpace() {
			return nil, false
		}
		removal := r.keyColon && r.at('!')
		if removal {
			r.pos++
		}
		key, ok := r.readKey()
		if !ok || key == "" {
			return nil, false
		}
		if removal {
			r.note("!" + key)
			r.scalars["!"+key] = "!"
			out["!"+key] = nbt.Compound{}
			if !r.skipSpace() {
				return nil, false
			}
			switch {
			case r.at(','):
				r.pos++
				continue
			case r.at('}'):
				r.pos++
				return out, true
			}
			return nil, false
		}
		if !r.skipSpace() || !r.at(r.sep) {
			return nil, false
		}
		r.pos++
		if !r.skipSpace() {
			return nil, false
		}
		start := r.pos
		value, ok := r.readValue()
		if !ok {
			return nil, false
		}
		if text := strings.TrimSpace(r.src[start:r.pos]); text != "" {
			r.note(key)
			if strings.HasPrefix(text, "{") || strings.HasPrefix(text, "[") {
				r.values[key] = text
			} else {
				r.scalars[key] = text
			}
		}
		out[key] = value
		if !r.skipSpace() {
			return nil, false
		}
		switch {
		case r.at(','):
			r.pos++
			if r.skipSpace() && r.at('}') {
				r.pos++
				return out, true
			}
		case r.at('}'):
			r.pos++
			return out, true
		default:
			return nil, false
		}
	}
}

func unquoted(text string) string {
	if len(text) >= 2 && (text[0] == '"' || text[0] == '\'') && text[len(text)-1] == text[0] {
		return text[1 : len(text)-1]
	}
	return text
}

func (r *nbtReader) readKey() (string, bool) {
	if r.at('"') || r.at('\'') {
		return r.readQuotedValue()
	}
	start := r.pos
	ok := r.readUnquoted()
	return r.src[start:r.pos], ok
}

func (r *nbtReader) readValue() (nbt.Tag, bool) {
	if r.keyColon {
		start := r.pos
		r.readUnquoted()
		if text := r.src[start:r.pos]; strings.ContainsRune(text, ':') {
			return nbt.String(text), true
		}
		r.pos = start
	}
	parse := nbt.ParseValueTag
	if r.ordered {
		parse = nbt.ParseOrderedValueTag
	}
	value, n, err := parse(r.src[r.pos:])
	r.pos += n
	return value, err == nil
}

func (r *nbtReader) readQuotedValue() (string, bool) {
	value, ok := r.readValue()
	text, quoted := value.(nbt.String)
	return string(text), ok && quoted
}

func (r *nbtReader) readUnquoted() bool {
	start := r.pos
	for r.pos < len(r.src) {
		c := r.src[r.pos]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			c == '_' || c == '.' || c == '-' || c == '+' || (r.keyColon && (c == ':' || c == '/')) {
			r.pos++
			continue
		}
		break
	}
	return r.pos > start
}
