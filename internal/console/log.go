package console

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/golem-mc/golem/internal/protocol"
)

type LogHandler struct {
	w      io.Writer
	level  slog.Leveler
	colour bool
	file   io.Writer
	mu     *sync.Mutex
	attrs  string
	group  string
}

func NewLogHandler(w io.Writer, level slog.Leveler, colour bool) *LogHandler {
	return &LogHandler{w: w, level: level, colour: colour, mu: &sync.Mutex{}}
}

func (h *LogHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level.Level()
}

func (h *LogHandler) Handle(_ context.Context, r slog.Record) error {
	message := protocol.EscapeControls(r.Message)
	plain := message
	var attrs strings.Builder
	attrs.WriteString(h.attrs)
	var stacks []string
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == protocol.LogComponentKey {
			if t, ok := a.Value.Any().(protocol.Text); ok {
				if h.colour {
					message = t.ANSI()
				}
				return true
			}
		}
		if trace, ok := stackOf(a); ok {
			stacks = append(stacks, trace)
			if a.Key == StackKey {
				return true
			}
		}
		appendAttr(&attrs, h.group, a)
		return true
	})
	var trailer strings.Builder
	for _, trace := range stacks {
		for line := range strings.SplitSeq(strings.TrimRight(trace, "\n"), "\n") {
			frame := strings.TrimLeft(line, "\t")
			indent := line[:len(line)-len(frame)]
			trailer.WriteString("\t" + indent + protocol.EscapeControls(frame) + "\n")
		}
	}

	var file string
	if h.file != nil {
		file = logPrefix(r.Time, r.Level, false) + plain + attrs.String() + "\n" + trailer.String()
	}

	var b strings.Builder
	b.WriteString(logPrefix(r.Time, r.Level, h.colour))
	switch {
	case !h.colour:
		b.WriteString(message + attrs.String())
	case r.Level >= slog.LevelWarn:
		b.WriteString(levelColour(r.Level) + message + attrs.String() + ansiReset)
	default:
		b.WriteString(message)
		if attrs.Len() > 0 {
			b.WriteString(ansiDim + attrs.String() + ansiReset)
		}
	}
	b.WriteByte('\n')
	b.WriteString(trailer.String())
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := io.WriteString(h.w, b.String())
	if h.file != nil {
		if _, fileErr := io.WriteString(h.file, file); err == nil {
			err = fileErr
		}
	}
	return err
}

func (h *LogHandler) WithFile(file io.Writer) *LogHandler {
	clone := *h
	clone.file = file
	return &clone
}

func (h *LogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	var b strings.Builder
	for _, a := range attrs {
		appendAttr(&b, h.group, a)
	}
	clone := *h
	clone.attrs += b.String()
	return &clone
}

func (h *LogHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	clone := *h
	clone.group += name + "."
	return &clone
}

const (
	ansiReset  = "\x1b[0m"
	ansiDim    = "\x1b[2m"
	ansiYellow = "\x1b[33m"
	ansiRed    = "\x1b[31m"
)

func levelColour(level slog.Level) string {
	switch {
	case level >= slog.LevelError:
		return ansiRed
	case level >= slog.LevelWarn:
		return ansiYellow
	}
	return ""
}

func logPrefix(t time.Time, level slog.Level, colour bool) string {
	if t.IsZero() {
		t = time.Now()
	}
	stamp := "[" + t.Format(time.TimeOnly) + "] [Server thread/"
	if !colour {
		return stamp + level.String() + "]: "
	}
	name := level.String()
	if c := levelColour(level); c != "" {
		name = c + name + ansiReset
	}
	return ansiDim + stamp + ansiReset + name + ansiDim + "]:" + ansiReset + " "
}

func Colourful(w io.Writer) bool {
	return isTerminal(w) && os.Getenv("NO_COLOR") == ""
}

func appendAttr(b *strings.Builder, group string, a slog.Attr) {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return
	}
	if a.Value.Kind() == slog.KindGroup {
		prefix := group
		if a.Key != "" {
			prefix += a.Key + "."
		}
		for _, member := range a.Value.Group() {
			appendAttr(b, prefix, member)
		}
		return
	}
	b.WriteByte(' ')
	b.WriteString(group + a.Key)
	b.WriteByte('=')
	value := a.Value.String()
	if needsQuoting(value) {
		value = strconv.Quote(value)
	}
	b.WriteString(value)
}

func needsQuoting(s string) bool {
	if s == "" {
		return true
	}
	for _, r := range s {
		if r == '=' || r == '"' || r == utf8.RuneError || unicode.IsSpace(r) || !unicode.IsPrint(r) {
			return true
		}
	}
	return false
}

const StackKey = "stack"

func stackOf(a slog.Attr) (string, bool) {
	v := a.Value.Resolve()
	if a.Key == StackKey && v.Kind() == slog.KindString {
		return v.String(), true
	}
	if v.Kind() == slog.KindAny {
		if st, ok := v.Any().(interface{ Stack() string }); ok {
			return st.Stack(), true
		}
	}
	return "", false
}
