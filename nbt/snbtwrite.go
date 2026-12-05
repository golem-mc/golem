package nbt

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Stringify renders a tag the way the codec error messages read it back.
func Stringify(tag Tag) string {
	if tag == nil {
		return ""
	}
	switch v := tag.(type) {
	case Byte:
		return strconv.FormatInt(int64(v), 10) + "b"
	case Short:
		return strconv.FormatInt(int64(v), 10) + "s"
	case Int:
		return strconv.FormatInt(int64(v), 10)
	case Long:
		return strconv.FormatInt(int64(v), 10) + "L"
	case Float:
		return JavaFloatText(dropZeroSign(float64(v)), 32) + "f"
	case Double:
		return JavaFloatText(dropZeroSign(float64(v)), 64) + "d"
	case String:
		return quoteNBTString(string(v))
	case ByteArray:
		parts := make([]string, len(v))
		for i, b := range v {
			parts[i] = strconv.FormatInt(int64(int8(b)), 10) + "B"
		}
		return "[B;" + strings.Join(parts, ",") + "]"
	case IntArray:
		parts := make([]string, len(v))
		for i, b := range v {
			parts[i] = strconv.FormatInt(int64(b), 10)
		}
		return "[I;" + strings.Join(parts, ",") + "]"
	case LongArray:
		parts := make([]string, len(v))
		for i, b := range v {
			parts[i] = strconv.FormatInt(b, 10) + "L"
		}
		return "[L;" + strings.Join(parts, ",") + "]"
	case List:
		parts := make([]string, len(v.Items))
		for i, item := range v.Items {
			// A list whose elements do not share a type is held as {"":x} wrappers on disk.
			parts[i] = Stringify(ListElement(item))
		}
		return "[" + strings.Join(parts, ",") + "]"
	case CompoundTag:
		keys := slices.Sorted(maps.Keys(v.Entries()))
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = StringifyKey(k) + ":" + Stringify(v.Entries()[k])
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
	return ""
}

// StringifyKey writes a compound key the way the writer does.
func StringifyKey(key string) string {
	if key != "" {
		i := 0
		for ; i < len(key); i++ {
			if !isNBTKeyHead(key[i]) {
				break
			}
		}
		if i > 0 {
			for ; i < len(key); i++ {
				if !isNBTKeyTail(key[i]) {
					break
				}
			}
			if i == len(key) && !strings.EqualFold(key, "true") && !strings.EqualFold(key, "false") {
				return key
			}
		}
	}
	return quoteNBTString(key)
}

// isNBTKeyHead reports whether c may open the bare form of a compound key.
func isNBTKeyHead(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '.' || c == '_'
}

// isNBTKeyTail reports whether c may continue the bare form of a compound key.
func isNBTKeyTail(c byte) bool {
	return isNBTKeyHead(c) || c >= '0' && c <= '9' || c == '+' || c == '-'
}

// quoteNBTString quotes and escapes a string the way the writer does.
func quoteNBTString(s string) string {
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '\'':
			if quote == 0 {
				if s[i] == '"' {
					quote = '\''
				} else {
					quote = '"'
				}
			}
		}
	}
	if quote == 0 {
		quote = '"'
	}
	var b strings.Builder
	b.WriteByte(quote)
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\':
			b.WriteString(`\\`)
		case '"', '\'':
			if c == quote {
				b.WriteByte('\\')
			}
			b.WriteByte(c)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte(quote)
	return b.String()
}

// dropZeroSign turns a negative zero into the zero the SNBT reader keeps.
func dropZeroSign(f float64) float64 {
	if f == 0 {
		return 0
	}
	return f
}

// JavaFloatText renders a float as Java's Float.toString and Double.toString do.
func JavaFloatText(f float64, bits int) string {
	if bits == 32 {
		f = float64(float32(f))
	}
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	var buf [40]byte
	out := buf[:0]
	if math.Signbit(f) {
		out = append(out, '-')
	}
	f = math.Abs(f)
	if f == 0 || (f >= 1e-3 && f < 1e7) {
		out = strconv.AppendFloat(out, f, 'f', -1, bits)
		if !slices.Contains(out, '.') {
			out = append(out, '.', '0')
		}
		return string(out)
	}
	start := len(out)
	out = strconv.AppendFloat(out, f, 'E', -1, bits)
	if !slices.Contains(out[start:], '.') {
		out = strconv.AppendFloat(out[:start], f, 'E', 1, bits)
	}
	i := bytes.IndexByte(out[start:], 'E') + start + 1
	exp := out[i:]
	out = out[:i]
	if exp[0] == '-' {
		out = append(out, '-')
	}
	digits := bytes.TrimLeft(exp[1:], "0")
	if len(digits) == 0 {
		digits = exp[len(exp)-1:]
	}
	out = append(out, digits...)
	return string(out)
}
