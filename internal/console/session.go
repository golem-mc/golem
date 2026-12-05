package console

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/golem-mc/golem/internal/protocol"
	"golang.org/x/term"
)

const prompt = "> "

const escapeTimeout = 30 * time.Millisecond

const defaultColumns = 80

type Session struct {
	in   io.Reader
	out  io.Writer
	logs io.Writer
	file io.Writer
	host ConsoleHost

	interactive bool

	mu sync.Mutex
	ed editor
	kr keyReader

	columns    func() int
	row        int
	drawn      []rune
	drawnAt    int
	drawnBreak bool

	rawFd    int
	rawState *term.State
	closed   bool

	now    func() time.Time
	colour bool
}

func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.rawState == nil {
		return
	}
	s.wipeLine()
	_ = term.Restore(s.rawFd, s.rawState)
	s.rawState = nil
}

func put(w io.Writer, s string) { _, _ = io.WriteString(w, s) }

func New(in io.Reader, out, logs io.Writer, host ConsoleHost) *Session {
	s := newSession(in, out, logs, host, isTerminal(in) && isTerminal(out))
	if f, ok := out.(*os.File); ok {
		s.columns = func() int {
			width, _, err := term.GetSize(int(f.Fd()))
			if err != nil || width <= 0 {
				return defaultColumns
			}
			return width
		}
	}
	s.colour = Colourful(out)
	return s
}

func isTerminal(v any) bool {
	f, ok := v.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

func newSession(in io.Reader, out, logs io.Writer, host ConsoleHost, interactive bool) *Session {
	return &Session{in: in, out: out, logs: logs, host: host, interactive: interactive,
		columns: func() int { return defaultColumns }, now: time.Now}
}

func (s *Session) reply(component protocol.Text) string {
	if s.colour {
		return logPrefix(s.now(), slog.LevelInfo, true) + component.ANSI()
	}
	return s.replyLine(component)
}

func (s *Session) replyLine(component protocol.Text) string {
	return logPrefix(s.now(), slog.LevelInfo, false) + protocol.EscapeControls(component.Plain())
}

func (s *Session) SetLogFile(w io.Writer) { s.file = w }

func (s *Session) logReply(component protocol.Text) {
	if s.file == nil {
		return
	}
	put(s.file, s.replyLine(component)+"\n")
}

func (s *Session) LogColour() bool {
	if s.interactive {
		return s.colour
	}
	return Colourful(s.logs)
}

func (s *Session) Serve() {
	if !s.interactive {
		s.servePlain()
		return
	}
	s.serveEditing()
}

func (s *Session) servePlain() {
	buf := make([]byte, 4096)
	var pending []byte
	for {
		n, err := s.in.Read(buf)
		if n > 0 {
			pending = append(pending, buf[:n]...)
			for {
				i := bytes.IndexByte(pending, '\n')
				if i < 0 {
					break
				}
				line := strings.TrimSuffix(string(pending[:i]), "\r")
				pending = pending[i+1:]
				for _, component := range s.host.RunLine(line) {
					put(s.out, s.reply(component)+"\n")
					s.logReply(component)
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *Session) serveEditing() {
	defer s.Close()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	// Raw mode is taken under s.mu so a racing Close cannot leave the terminal raw.
	if f, ok := s.in.(*os.File); ok {
		if state, err := term.MakeRaw(int(f.Fd())); err == nil {
			s.rawFd, s.rawState = int(f.Fd()), state
			keepOutputProcessing(s.rawFd)
		}
	}
	s.draw()
	s.mu.Unlock()

	reads := make(chan inputRead)
	done := make(chan struct{})
	defer close(done)
	go s.readInput(reads, done)

	var timeout <-chan time.Time
	for {
		var keys []Key
		var err error
		select {
		case r := <-reads:
			keys, err = s.kr.Keys(r.b), r.err
			if err != nil {
				keys = append(keys, s.kr.Flush()...)
			}
		case <-timeout:
			keys = s.kr.Flush()
		}
		if slices.ContainsFunc(keys, s.handleKey) {
			return
		}
		if err != nil {
			return
		}
		timeout = nil
		if s.kr.waiting() {
			timeout = time.After(escapeTimeout)
		}
	}
}

type inputRead struct {
	b   []byte
	err error
}

func (s *Session) readInput(reads chan<- inputRead, done <-chan struct{}) {
	for {
		buf := make([]byte, 256)
		n, err := s.in.Read(buf)
		select {
		case reads <- inputRead{b: buf[:n], err: err}:
		case <-done:
			return
		}
		if err != nil {
			return
		}
	}
}

// Never hold s.mu across a host call (run, complete, Stop): a log line takes it to draw above the prompt.
func (s *Session) handleKey(key Key) bool {
	s.mu.Lock()
	if key.Kind == KeyCtrlD && len(s.ed.line) == 0 {
		s.wipeLine()
		s.writeLine("Console input closed")
		s.mu.Unlock()
		return true
	}

	switch s.ed.Key(key) {
	case editDraw:
		s.draw()
	case editSubmit:
		text := s.ed.Text()
		s.leaveLine()
		s.ed.Accept()
		s.mu.Unlock()
		s.run(text)
		s.mu.Lock()
		s.draw()
	case editComplete:
		s.mu.Unlock()
		s.complete()
		return false
	case editInterrupt:
		s.wipeLine()
		put(s.out, "\r\n")
		s.draw()
		s.mu.Unlock()
		s.host.Stop()
		return false
	case editIgnore:
	}
	s.mu.Unlock()
	return false
}

func (s *Session) run(line string) {
	for _, component := range s.host.RunLine(line) {
		s.mu.Lock()
		s.wipeLine()
		s.writeLine(s.reply(component))
		s.mu.Unlock()
		s.logReply(component)
	}
}

func (s *Session) complete() {
	s.mu.Lock()
	text := "/" + string(s.ed.line[:s.ed.cursor])
	s.mu.Unlock()
	start, matches := s.host.Suggest(text)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(matches) == 0 {
		return
	}
	from := utf8.RuneCountInString(text[:start]) - 1
	if len(matches) == 1 {
		match := matches[0]
		if s.ed.cursor == len(s.ed.line) && !strings.HasSuffix(match, "=") {
			match += " "
		}
		s.ed.ReplaceText(from, s.ed.cursor, match)
		s.draw()
		return
	}
	s.ed.ReplaceText(from, s.ed.cursor, commonPrefix(matches))
	s.wipeLine()
	for _, match := range matches {
		s.writeLine(match)
	}
	s.draw()
}

func commonPrefix(matches []string) string {
	prefix := matches[0]
	for _, match := range matches[1:] {
		for !strings.HasPrefix(match, prefix) {
			prefix = prefix[:len(prefix)-1]
		}
	}
	return prefix
}

func (s *Session) draw() {
	s.wipeLine()
	text := []rune(prompt + s.ed.Text())
	put(s.out, string(text))
	width := s.columns()
	endRow, endCol := place(text, len(text), width)
	if endCol == 0 {
		put(s.out, "\r\n")
	}
	s.row = endRow
	at := len([]rune(prompt)) + s.ed.cursor
	s.moveTo(place(text, at, width))
	s.drawn, s.drawnAt, s.drawnBreak = text, at, endCol == 0
}

func (s *Session) leaveLine() {
	text := []rune(prompt + s.ed.Text())
	width := s.columns()
	s.row = s.cursorRow(width)
	row, col := place(text, len(text), width)
	s.moveTo(row, col)
	if col > 0 {
		put(s.out, "\r\n")
	}
	s.row, s.drawn = 0, nil
}

func (s *Session) wipeLine() {
	if row := s.cursorRow(s.columns()); row > 0 {
		put(s.out, fmt.Sprintf("\x1b[%dA", row))
	}
	put(s.out, "\r\x1b[J")
	s.row, s.drawn = 0, nil
}

func (s *Session) cursorRow(width int) int {
	if s.drawn == nil {
		return 0
	}
	if s.drawnAt < len(s.drawn) {
		row, _ := place(s.drawn, s.drawnAt, width)
		return row
	}
	row, col := place(s.drawn, len(s.drawn), width)
	if col > 0 && s.drawnBreak {
		row++
	}
	return row
}

func (s *Session) moveTo(row, col int) {
	switch {
	case row < s.row:
		put(s.out, fmt.Sprintf("\x1b[%dA", s.row-row))
	case row > s.row:
		put(s.out, fmt.Sprintf("\x1b[%dB", row-s.row))
	}
	put(s.out, "\r")
	if col > 0 {
		put(s.out, fmt.Sprintf("\x1b[%dC", col))
	}
	s.row = row
}

func place(text []rune, i, width int) (row, col int) {
	for j, r := range text {
		w := runeWidth(r)
		if col+w > width || col == width {
			row, col = row+1, 0
		}
		if j == i {
			return row, col
		}
		col += w
	}
	if col >= width {
		row, col = row+1, 0
	}
	return row, col
}

func (s *Session) writeLine(text string) {
	put(s.out, text+"\r\n")
}

func (s *Session) LogWriter() io.Writer {
	return &logWriter{session: s}
}

type logWriter struct {
	session *Session

	mu      sync.Mutex
	pending []byte
}

func (w *logWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	w.pending = append(w.pending, b...)
	var lines [][]byte
	for {
		i := bytes.IndexByte(w.pending, '\n')
		if i < 0 {
			break
		}
		lines = append(lines, w.pending[:i])
		w.pending = w.pending[i+1:]
	}
	w.mu.Unlock()

	for _, line := range lines {
		w.session.writeLog(string(line))
	}
	return len(b), nil
}

func (s *Session) writeLog(line string) {
	if !s.interactive {
		put(s.logs, line+"\n")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		put(s.out, line+"\n")
		return
	}
	s.wipeLine()
	s.writeLine(line)
	s.draw()
}
