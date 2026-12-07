package world

import "github.com/golem-mc/golem/nbt"

func (t SignText) Lines() (lines [4]nbt.Tag) {
	for i, text := range t.Messages {
		if t.raw[i] != nil {
			lines[i] = nbt.Copy(t.raw[i])
		} else {
			lines[i] = nbt.String(text)
		}
	}
	return
}

func (t *SignText) SetLines(lines [4]nbt.Tag) {
	t.filtered = nil
	for i, line := range lines {
		t.raw[i] = nbt.Copy(line)
		t.Messages[i], _ = signLiteral(line)
	}
}
