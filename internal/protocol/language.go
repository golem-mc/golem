package protocol

import (
	"strconv"
	"strings"

	"github.com/golem-mc/golem/nbt"
)

func (t Text) Plain() string {
	w := textWriter{}
	w.component(t, style{})
	return w.String()
}

const LogComponentKey = "component"

func (t Text) ANSI() string {
	w := textWriter{ansi: true}
	w.component(t, style{})
	return w.String()
}

type style struct {
	color             string
	italic, underline bool
}

func (s style) with(t Text) style {
	if t.Color != "" {
		s.color = t.Color
	}
	s.italic = s.italic || t.Italic
	s.underline = s.underline || t.Underline
	return s
}

type textWriter struct {
	b     strings.Builder
	ansi  bool
	drawn style
}

func (w *textWriter) write(s string, st style) {
	if s == "" {
		return
	}
	if !w.ansi {
		w.b.WriteString(s)
		return
	}
	if st != w.drawn {
		w.b.WriteString(sgr(st))
		w.drawn = st
	}
	w.b.WriteString(EscapeControls(s))
}

func (w *textWriter) String() string {
	if w.ansi && w.drawn != (style{}) {
		return w.b.String() + "\x1b[0m"
	}
	return w.b.String()
}

func (w *textWriter) component(t Text, inherited style) {
	st := inherited.with(t)
	switch {
	case t.Translate != "":
		w.translation(t, st)
	case t.Float != nil:
		w.write(javaFloat(*t.Float), st)
	case t.Number != nil:
		w.write(strconv.FormatInt(*t.Number, 10), st)
	case t.Long != nil:
		w.write(strconv.FormatInt(*t.Long, 10), st)
	case t.Raw != nil:
		w.write(PlainTextOf(t.Raw), st)
	default:
		w.write(t.Text, st)
	}
	for _, extra := range t.Extra {
		w.component(extra, st)
	}
}

func (w *textWriter) translation(t Text, st style) {
	w.template(translationTemplate(t.Translate, t.Translate), t.With, st)
}

func translationTemplate(key, fallback string) string {
	template, ok := vanillaLanguage[key]
	if !ok {
		return fallback
	}
	return template
}

func nextTemplateArg(t string) (start, end int, index string, kind string, ok bool) {
	start = strings.IndexByte(t, '%')
	if start < 0 {
		return
	}
	end = start + 1
	digits := end
	for end < len(t) && t[end] >= '0' && t[end] <= '9' {
		end++
	}
	if end > digits && end < len(t) && t[end] == '$' {
		index = t[digits:end]
		end++
	} else {
		end = digits
	}
	if end == len(t) {
		ok = true
		return
	}
	c := t[end]
	if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '%' {
		kind = t[end : end+1]
		end++
		ok = true
	}
	return
}

func (w *textWriter) template(template string, args []Text, st style) {
	out := textWriter{ansi: w.ansi, drawn: w.drawn}
	refuse := func() { w.write(template, st) }
	next, pos := 0, 0
	for pos < len(template) {
		start, end, argIndex, kind, ok := nextTemplateArg(template[pos:])
		if !ok {
			break
		}
		start, end = pos+start, pos+end
		prefix := template[pos:start]
		if strings.Contains(prefix, "%") {
			refuse()
			return
		}
		out.write(prefix, st)
		switch kind {
		case "%":
			if template[start:end] != "%%" {
				refuse()
				return
			}
			out.write("%", st)
		case "s":
			index := next
			if argIndex != "" {
				index, _ = strconv.Atoi(argIndex)
				index--
			} else {
				next++
			}
			if index < 0 || index >= len(args) {
				refuse()
				return
			}
			out.component(args[index], st)
		default:
			refuse()
			return
		}
		pos = end
	}
	tail := template[pos:]
	if strings.Contains(tail, "%") {
		refuse()
		return
	}
	out.write(tail, st)
	w.b.WriteString(out.b.String())
	w.drawn = out.drawn
}

func javaFloat(f float32) string { return nbt.JavaFloatText(float64(f), 32) }

func javaDouble(f float64) string { return nbt.JavaFloatText(f, 64) }
