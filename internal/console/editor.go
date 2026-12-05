package console

type editor struct {
	line    []rune
	cursor  int
	history []string
	histPos int
	draft   string
}

type editAction uint8

const (
	editDraw editAction = iota
	editSubmit
	editComplete
	editInterrupt
	editIgnore
)

func (e *editor) Key(k Key) editAction {
	switch k.Kind {
	case KeyRune:
		e.insert(k.Rune)
		return editDraw
	case KeyEnter:
		return editSubmit
	case KeyTab:
		return editComplete
	case KeyBackspace:
		if e.cursor == 0 {
			return editIgnore
		}
		e.delete(e.cursor-1, e.cursor)
		return editDraw
	case KeyDelete:
		if e.cursor == len(e.line) {
			return editIgnore
		}
		e.delete(e.cursor, e.cursor+1)
		return editDraw
	case KeyLeft:
		if e.cursor == 0 {
			return editIgnore
		}
		e.cursor--
		return editDraw
	case KeyRight:
		if e.cursor == len(e.line) {
			return editIgnore
		}
		e.cursor++
		return editDraw
	case KeyUp:
		if e.histPos == 0 {
			return editIgnore
		}
		if e.histPos == len(e.history) {
			e.draft = e.Text()
		}
		e.histPos--
		e.setLine(e.history[e.histPos])
		return editDraw
	case KeyDown:
		if e.histPos >= len(e.history) {
			return editIgnore
		}
		e.histPos++
		if e.histPos == len(e.history) {
			e.setLine(e.draft)
		} else {
			e.setLine(e.history[e.histPos])
		}
		return editDraw
	case KeyHome:
		if e.cursor == 0 {
			return editIgnore
		}
		e.cursor = 0
		return editDraw
	case KeyEnd:
		if e.cursor == len(e.line) {
			return editIgnore
		}
		e.cursor = len(e.line)
		return editDraw
	case KeyClear:
		if len(e.line) == 0 {
			return editIgnore
		}
		e.line = e.line[:0]
		e.cursor = 0
		return editDraw
	case KeyKill:
		if e.cursor == len(e.line) {
			return editIgnore
		}
		e.line = e.line[:e.cursor]
		return editDraw
	case KeyCtrlD:
		if e.cursor == len(e.line) {
			return editIgnore
		}
		e.delete(e.cursor, e.cursor+1)
		return editDraw
	case KeyCtrlC:
		return editInterrupt
	}
	return editIgnore
}

func (e *editor) Text() string { return string(e.line) }

func (e *editor) Accept() {
	if text := e.Text(); text != "" && (len(e.history) == 0 || e.history[len(e.history)-1] != text) {
		e.history = append(e.history, text)
	}
	e.histPos = len(e.history)
	e.draft = ""
	e.line = e.line[:0]
	e.cursor = 0
}

func (e *editor) ReplaceText(from, to int, text string) {
	replacement := []rune(text)
	line := make([]rune, 0, len(e.line)-(to-from)+len(replacement))
	line = append(line, e.line[:from]...)
	line = append(line, replacement...)
	line = append(line, e.line[to:]...)
	e.line = line
	e.cursor = from + len(replacement)
}

func (e *editor) insert(r rune) {
	e.line = append(e.line, 0)
	copy(e.line[e.cursor+1:], e.line[e.cursor:])
	e.line[e.cursor] = r
	e.cursor++
}

func (e *editor) delete(from, to int) {
	copy(e.line[from:], e.line[to:])
	e.line = e.line[:len(e.line)-(to-from)]
	e.cursor = from
}

func (e *editor) setLine(text string) {
	e.line = []rune(text)
	e.cursor = len(e.line)
}
