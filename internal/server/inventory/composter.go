package inventory

import "github.com/golem-mc/golem/internal/protocol"

type ComposterMoves struct {
	Received *protocol.ItemStack
	Emptied  bool
}

func (m *ComposterMoves) Input() Block { return composterInput{m} }

func (m *ComposterMoves) Output(meal protocol.ItemStack) Block {
	return &composterOutput{m: m, meal: meal}
}

type composterInput struct{ m *ComposterMoves }

func (b composterInput) Slot(int) protocol.ItemStack { return protocol.ItemStack{} }

func (b composterInput) Put(_ int, stack protocol.ItemStack) {
	one := stack
	one.Count = min(one.Count, 1)
	b.m.Received = &one
}

func (b composterInput) Stored(int) bool { return b.m.Received != nil }

func (b composterInput) Stacks() []protocol.ItemStack { return nil }

func (b composterInput) Len() int { return 1 }

func (b composterInput) Kind() Kind { return KindComposterInput }

type composterOutput struct {
	m    *ComposterMoves
	meal protocol.ItemStack
}

func (b *composterOutput) Slot(int) protocol.ItemStack { return b.meal }

func (b *composterOutput) Put(_ int, stack protocol.ItemStack) {
	if stack.Empty() {
		b.m.Emptied = true
	}
}

func (b *composterOutput) Stacks() []protocol.ItemStack { return nil }

func (b *composterOutput) Len() int { return 1 }

func (b *composterOutput) Kind() Kind { return KindComposterOutput }

type ComposterFull struct{}

func (b ComposterFull) Slot(int) protocol.ItemStack { return protocol.ItemStack{} }

func (b ComposterFull) Put(int, protocol.ItemStack) {}

func (b ComposterFull) Stacks() []protocol.ItemStack { return nil }

func (b ComposterFull) Len() int { return 0 }

func (b ComposterFull) Kind() Kind { return KindComposterFull }

func (b composterInput) Peek(slot int) (itemID, count int32) {
	st := b.Slot(slot)
	return st.ItemID, st.Count
}

func (b *composterOutput) Peek(slot int) (itemID, count int32) {
	st := b.Slot(slot)
	return st.ItemID, st.Count
}

func (b ComposterFull) Peek(slot int) (itemID, count int32) {
	st := b.Slot(slot)
	return st.ItemID, st.Count
}

func (b composterInput) StackPtr(int) *protocol.ItemStack { return nil }

func (b *composterOutput) StackPtr(slot int) *protocol.ItemStack {
	if slot != 0 {
		return nil
	}
	return &b.meal
}

func (b ComposterFull) StackPtr(int) *protocol.ItemStack { return nil }

func (b composterInput) AdjustCount(int, int32) {}

func (b *composterOutput) AdjustCount(int, int32) {}

func (b ComposterFull) AdjustCount(int, int32) {}

func (b composterInput) Filled() uint64 { return 0 }

func (b *composterOutput) Filled() uint64 {
	if b.meal.Count > 0 {
		return 1
	}
	return 0
}

func (b ComposterFull) Filled() uint64 { return 0 }
