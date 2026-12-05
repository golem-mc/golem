package world

import (
	"cmp"
	"slices"
	"sync"
)

type SectionCell struct{ X, Y, Z uint8 }

type SectionChange struct {
	Section [3]int32
	Cells   []SectionCell
	seen    [64]uint64
}

type SectionChanges struct {
	mu       sync.Mutex
	at       map[[3]int32]int
	sections []SectionChange
}

func (c *SectionChanges) Mark(x, y, z int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mark(x, y, z)
}

func (c *SectionChanges) mark(x, y, z int32) {
	key := [3]int32{x >> 4, z >> 4, y >> 4}
	cell := SectionCell{uint8(x & 15), uint8(y & 15), uint8(z & 15)}
	if c.at == nil {
		c.at = make(map[[3]int32]int)
	}
	i, ok := c.at[key]
	if !ok {
		i = len(c.sections)
		c.at[key] = i
		c.sections = append(c.sections, SectionChange{Section: key})
	}
	s := &c.sections[i]
	bit := uint(cell.Y)<<8 | uint(cell.Z)<<4 | uint(cell.X)
	if s.seen[bit>>6]&(1<<(bit&63)) != 0 {
		return
	}
	s.seen[bit>>6] |= 1 << (bit & 63)
	s.Cells = append(s.Cells, cell)
}

func (c *SectionChanges) Take() []SectionChange {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.sections
	c.sections = nil
	clear(c.at)
	slices.SortFunc(out, func(a, b SectionChange) int {
		return cmp.Or(cmp.Compare(a.Section[0], b.Section[0]),
			cmp.Compare(a.Section[1], b.Section[1]), cmp.Compare(a.Section[2], b.Section[2]))
	})
	return out
}

func (w *World) MarkChanged(x, y, z int32) { w.changed.Mark(x, y, z) }

func (w *World) MarkBlocksChanged(changes []BlockChange) {
	w.changed.mu.Lock()
	defer w.changed.mu.Unlock()
	for _, ch := range changes {
		w.changed.mark(ch.X, ch.Y, ch.Z)
	}
}

func (w *World) TakeChanged() []SectionChange { return w.changed.Take() }

type LightChange struct {
	Pos        ChunkPos
	Sky, Block uint32
}

type LightChanges struct {
	mu    sync.Mutex
	order []LightChange
	index map[ChunkPos]int
}

func (c *LightChanges) Mark(ch LightChange) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if i, ok := c.index[ch.Pos]; ok {
		c.order[i].Sky |= ch.Sky
		c.order[i].Block |= ch.Block
		return
	}
	if c.index == nil {
		c.index = make(map[ChunkPos]int)
	}
	c.index[ch.Pos] = len(c.order)
	c.order = append(c.order, ch)
}

func (c *LightChanges) Take() []LightChange {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.order
	c.order = nil
	clear(c.index)
	return out
}

func (w *World) MarkLightChanged(changes []LightChange) {
	for _, ch := range changes {
		w.lightChanged.Mark(ch)
	}
}

func (w *World) TakeLightChanged() []LightChange { return w.lightChanged.Take() }
