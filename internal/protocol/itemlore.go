package protocol

import ()

const maxLoreLines = 256

const registrySizeAttribute = 40

type AttributeModifierEntry struct {
	Attribute int32
	ID        string
	Amount    float64
	Operation int32
	Slot      int32
	Display   int32
}

func (s *ItemStack) SetLore(lines []Text) {
	s.setRaw(DataComponentLore, func(value *Buffer) {
		value.PutVarInt(int32(len(lines)))
		for _, l := range lines {
			value.PutText(l)
		}
	})
}

func (s ItemStack) LoreOf() []Text {
	r, ok := s.rawReader(DataComponentLore)
	if !ok {
		return nil
	}
	n := r.ReadVarInt()
	if r.Err() != nil || n < 0 || n > maxLoreLines {
		return nil
	}
	lines := make([]Text, 0, n)
	for range n {
		t, ok := ReadText(r)
		if !ok {
			return nil
		}
		lines = append(lines, t)
	}
	return lines
}

func readLore(r *Reader) bool {
	n := r.ReadVarInt()
	if r.Err() != nil || n < 0 || n > maxLoreLines {
		return false
	}
	for range n {
		if _, ok := ReadText(r); !ok {
			return false
		}
	}
	return true
}

func (s *ItemStack) SetAttributeModifiers(entries []AttributeModifierEntry) {
	s.setRaw(DataComponentAttributeModifiers, func(value *Buffer) {
		value.PutVarInt(int32(len(entries)))
		for _, e := range entries {
			value.PutVarInt(e.Attribute)
			value.PutString(e.ID)
			value.PutF64(e.Amount)
			value.PutVarInt(e.Operation)
			value.PutVarInt(e.Slot)
			value.PutVarInt(e.Display)
		}
	})
}

func (s ItemStack) AttributeModifiersOf() ([]AttributeModifierEntry, bool) {
	r, ok := s.rawReader(DataComponentAttributeModifiers)
	if !ok {
		return nil, false
	}
	return readAttributeModifierEntries(r, false)
}

func (s ItemStack) AttributeModifiersEffective() ([]AttributeModifierEntry, bool) {
	r, ok := s.rawReader(DataComponentAttributeModifiers)
	if !ok {
		return nil, false
	}
	return readAttributeModifierEntries(r, true)
}

func readAttributeModifierEntries(r *Reader, skipText bool) ([]AttributeModifierEntry, bool) {
	n := r.ReadVarInt()
	if r.Err() != nil || n < 0 || n > 4096 {
		return nil, false
	}
	entries := make([]AttributeModifierEntry, 0, n)
	for range n {
		e := AttributeModifierEntry{Attribute: r.ReadVarInt(), ID: r.ReadString(32767),
			Amount: r.ReadF64(), Operation: r.ReadVarInt(), Slot: r.ReadVarInt(), Display: r.ReadVarInt()}
		if r.Err() != nil || e.Attribute < 0 || e.Attribute >= registrySizeAttribute ||
			e.Operation < 0 || e.Operation > 2 || e.Slot < 0 || e.Slot > 10 {
			return nil, false
		}
		switch e.Display {
		case 0, 1:
		case 2:
			if !skipText {
				return nil, false
			}
			if _, ok := ReadText(r); !ok {
				return nil, false
			}
		default:
			return nil, false
		}
		entries = append(entries, e)
	}
	return entries, true
}

func readAttributeModifiers(r *Reader) bool {
	_, ok := readAttributeModifierEntries(r, true)
	return ok
}

func (s ItemStack) HiddenTooltipOf() (hide bool, components []int32) {
	r, ok := s.rawReader(DataComponentTooltipDisplay)
	if !ok {
		return false, nil
	}
	hide = r.ReadBool()
	n := r.ReadVarInt()
	if r.Err() != nil || n < 0 || n > maxHiddenComponents {
		return false, nil
	}
	for range n {
		components = append(components, r.ReadVarInt())
	}
	return hide, components
}

func (s *ItemStack) SetTooltipDisplay(hide bool, components []int32) {
	s.setRaw(DataComponentTooltipDisplay, func(value *Buffer) {
		value.PutBool(hide)
		value.PutVarInt(int32(len(components)))
		for _, id := range components {
			value.PutVarInt(id)
		}
	})
}
