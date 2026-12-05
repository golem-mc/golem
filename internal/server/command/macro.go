package command

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

const (
	functionInstantiationKey    = "commands.function.instantiationFailure"
	functionMissingArgumentsKey = "commands.function.error.missing_arguments"
	functionMissingArgumentKey  = "commands.function.error.missing_argument"
	functionParseKey            = "commands.function.error.parse"
	functionNotCompoundKey      = "commands.function.error.argument_not_compound"
)

type macroFunction struct {
	mu      sync.Mutex
	id      string
	entries []macroEntry
	args    []string
	cache   []macroInstantiation
}

type macroEntry struct {
	plain    bool
	line     functionLine
	template macroTemplate
}

type macroTemplate struct {
	segments []string
	args     []int
}

type macroInstantiation struct {
	values []string
	fn     *Function
}

const maxMacroCache = 8

func (fn *Function) beginMacro() {
	if fn.macro != nil {
		return
	}
	m := &macroFunction{id: fn.ID}
	for _, line := range fn.lines {
		m.entries = append(m.entries, macroEntry{plain: true, line: line})
	}
	fn.lines, fn.macro = nil, m
}

func (fn *Function) addLine(line functionLine) {
	if m := fn.macro; m != nil {
		m.entries = append(m.entries, macroEntry{plain: true, line: line})
		return
	}
	fn.lines = append(fn.lines, line)
}

func (m *macroFunction) macroArgument(name string) int {
	if i := slices.Index(m.args, name); i >= 0 {
		return i
	}
	m.args = append(m.args, name)
	return len(m.args) - 1
}

func parseMacroTemplate(body string, index func(name string) int) (macroTemplate, error) {
	var t macroTemplate
	start, at := 0, 0
	for {
		dollar := strings.IndexByte(body[at:], '$')
		if dollar < 0 {
			break
		}
		dollar += at
		if dollar+1 == len(body) || body[dollar+1] != '(' {
			at = dollar + 1
			continue
		}
		t.segments = append(t.segments, body[start:dollar])
		end := strings.IndexByte(body[dollar+1:], ')')
		if end < 0 {
			return t, errors.New("unterminated macro variable")
		}
		end += dollar + 1
		name := body[dollar+2 : end]
		if !validMacroName(name) {
			return t, fmt.Errorf("invalid macro variable name '%s'", name)
		}
		t.args = append(t.args, index(name))
		start, at = end+1, end+1
	}
	if start == 0 {
		return t, errors.New("no variables in macro")
	}
	if start != len(body) {
		t.segments = append(t.segments, body[start:])
	}
	return t, nil
}

func validMacroName(name string) bool {
	for _, unit := range utf16.Encode([]rune(name)) {
		if !unicode.IsLetter(rune(unit)) && !unicode.IsDigit(rune(unit)) && unit != '_' {
			return false
		}
	}
	return true
}

func (t macroTemplate) substitute(values []string) string {
	var b strings.Builder
	for i, arg := range t.args {
		b.WriteString(t.segments[i])
		b.WriteString(values[arg])
	}
	if len(t.segments) > len(t.args) {
		b.WriteString(t.segments[len(t.args)])
	}
	return b.String()
}

func stringifyTag(tag nbt.Tag) string {
	switch v := tag.(type) {
	case nbt.Float:
		return macroDecimal(float64(v))
	case nbt.Double:
		return macroDecimal(float64(v))
	case nbt.Byte:
		return strconv.FormatInt(int64(v), 10)
	case nbt.Short:
		return strconv.FormatInt(int64(v), 10)
	case nbt.Long:
		return strconv.FormatInt(int64(v), 10)
	case nbt.String:
		return string(v)
	}
	return nbt.Stringify(tag)
}

func macroDecimal(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "∞"
	case math.IsInf(v, -1):
		return "-∞"
	}
	sign := ""
	if math.Signbit(v) {
		sign, v = "-", math.Abs(v)
	}
	if v == 0 {
		return sign + "0"
	}
	digits, decExp, roundedUp, exact := binaryToDecimalDigits(v)
	digits = strings.TrimRight(digits, "0")
	exp := decExp - 1
	if len(digits)-exp-1 > maxMacroFractionDigits {
		digits, exp = roundMacroDigits(digits, exp, roundedUp, exact)
		if digits == "" {
			return sign + "0"
		}
	}
	if exp >= len(digits)-1 {
		return sign + digits + strings.Repeat("0", exp-len(digits)+1)
	}
	if exp >= 0 {
		return sign + digits[:exp+1] + "." + strings.TrimRight(digits[exp+1:], "0")
	}
	fraction := strings.TrimRight(strings.Repeat("0", -exp-1)+digits, "0")
	if fraction == "" {
		return sign + "0"
	}
	return sign + "." + fraction
}

const maxMacroFractionDigits = 15

func roundMacroDigits(digits string, exp int, roundedUp, exact bool) (string, int) {
	cut := exp + maxMacroFractionDigits + 1
	if cut < 0 {
		return "", exp
	}
	up := false
	switch {
	case digits[cut] > '5':
		up = true
	case digits[cut] == '5' && cut < len(digits)-1:
		up = strings.ContainsAny(digits[cut+1:], "123456789")
	case digits[cut] == '5':
		if exact {
			up = cut > 0 && (digits[cut-1]-'0')%2 == 1
		} else {
			up = !roundedUp
		}
	}
	if !up {
		return strings.TrimRight(digits[:cut], "0"), exp
	}
	if cut == 0 {
		return "1", exp + 1
	}
	b := []byte(digits[:cut])
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] < '9' {
			b[i]++
			return strings.TrimRight(string(b), "0"), exp
		}
		b[i] = '0'
	}
	return "1", exp + 1
}

func nbtTypeName(tag nbt.Tag) string {
	switch tag.(type) {
	case nbt.Byte:
		return "BYTE"
	case nbt.Short:
		return "SHORT"
	case nbt.Int:
		return "INT"
	case nbt.Long:
		return "LONG"
	case nbt.Float:
		return "FLOAT"
	case nbt.Double:
		return "DOUBLE"
	case nbt.ByteArray:
		return "BYTE[]"
	case nbt.String:
		return "STRING"
	case nbt.List:
		return "LIST"
	case nbt.IntArray:
		return "INT[]"
	case nbt.LongArray:
		return "LONG[]"
	default:
		return "COMPOUND"
	}
}

func (fn *Function) instantiate(arguments nbt.Compound) (*Function, *protocol.Text) {
	m := fn.macro
	if m == nil {
		return fn, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if arguments == nil {
		return nil, &protocol.Text{Translate: functionMissingArgumentsKey,
			With: []protocol.Text{{Text: m.id}}}
	}
	var buf [8]string
	values := buf[:0]
	for _, name := range m.args {
		tag, ok := arguments[name]
		if !ok {
			return nil, &protocol.Text{Translate: functionMissingArgumentKey,
				With: []protocol.Text{{Text: m.id}, {Text: name}}}
		}
		values = append(values, stringifyTag(tag))
	}
	for i, hit := range m.cache {
		if !slices.Equal(hit.values, values) {
			continue
		}
		m.cache = append(slices.Delete(m.cache, i, i+1), hit)
		return hit.fn, nil
	}
	if len(m.cache) >= maxMacroCache {
		m.cache = m.cache[1:]
	}
	values = slices.Clone(values)
	out := &Function{ID: m.id}
	for _, entry := range m.entries {
		if entry.plain {
			out.lines = append(out.lines, entry.line)
			continue
		}
		text := entry.template.substitute(values)
		if len(text) > maxFunctionLine {
			return nil, &protocol.Text{Text: fmt.Sprintf("command too long: %d characters", len(text))}
		}
		CacheLineTokens(text)
		tokens := Tokenize(text)
		if node, failure := Match(ForLevel(fn.level), text, tokens, true); node == nil {
			return nil, &protocol.Text{Translate: functionParseKey, With: []protocol.Text{
				{Text: m.id}, {Text: text}, {Text: describeFailure(text, tokens, failure)}}}
		}
		words := make([]string, len(tokens))
		for i, t := range tokens {
			words[i] = t.Text
		}
		out.lines = append(out.lines, functionLine{input: text, words: words})
	}
	m.cache = append(m.cache, macroInstantiation{values: values, fn: out})
	return out, nil
}
