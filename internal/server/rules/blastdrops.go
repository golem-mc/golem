package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

type BlastDrop struct {
	Pos   [3]int32
	Stack protocol.ItemStack
}

type BlastDrops struct {
	drops []BlastDrop

	byItem map[int32][]int
}

const blastStackCap = 16

func (d *BlastDrops) Add(stack protocol.ItemStack, pos [3]int32) {
	if stack.Empty() {
		return
	}
	for _, i := range d.byItem[stack.ItemID] {
		c := &d.drops[i].Stack
		if c.Count+stack.Count > registry.StackMaxStackSize(stack) || !c.Same(stack) {
			continue
		}
		delta := min(min(registry.StackMaxStackSize(*c), blastStackCap)-c.Count, stack.Count)
		c.Count += delta
		stack.Count -= delta
		if stack.Empty() {
			return
		}
	}
	if d.byItem == nil {
		d.byItem = map[int32][]int{}
	}
	d.byItem[stack.ItemID] = append(d.byItem[stack.ItemID], len(d.drops))
	d.drops = append(d.drops, BlastDrop{Pos: pos, Stack: stack})
}

func (d *BlastDrops) Drops() []BlastDrop { return d.drops }
