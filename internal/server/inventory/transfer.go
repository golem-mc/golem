package inventory

import (
	"math/bits"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

type Block interface {
	Container
	Stacks() []protocol.ItemStack
	Len() int
	Peek(slot int) (itemID, count int32)
	StackPtr(slot int) *protocol.ItemStack
	Filled() uint64
	AdjustCount(slot int, delta int32)
	Kind() Kind
}

type Pair[B Block] struct {
	First, Second B
}

type Compound = Pair[Block]

func (c Pair[B]) Slot(slot int) protocol.ItemStack {
	if n := c.First.Len(); slot >= n {
		return c.Second.Slot(slot - n)
	}
	return c.First.Slot(slot)
}

func (c Pair[B]) Peek(slot int) (itemID, count int32) {
	if n := c.First.Len(); slot >= n {
		return c.Second.Peek(slot - n)
	}
	return c.First.Peek(slot)
}

func (c Pair[B]) StackPtr(slot int) *protocol.ItemStack {
	if n := c.First.Len(); slot >= n {
		return c.Second.StackPtr(slot - n)
	}
	return c.First.StackPtr(slot)
}

func (c Pair[B]) Filled() uint64 { return c.First.Filled() | c.Second.Filled()<<c.First.Len() }

func (c Pair[B]) AdjustCount(slot int, delta int32) {
	if n := c.First.Len(); slot >= n {
		c.Second.AdjustCount(slot-n, delta)
		return
	}
	c.First.AdjustCount(slot, delta)
}

func (c Pair[B]) Put(slot int, stack protocol.ItemStack) {
	if n := c.First.Len(); slot >= n {
		c.Second.Put(slot-n, stack)
		return
	}
	c.First.Put(slot, stack)
}

func (c Pair[B]) Stacks() []protocol.ItemStack {
	return append(slices.Clone(c.First.Stacks()), c.Second.Stacks()...)
}

func (c Pair[B]) Len() int { return c.First.Len() + c.Second.Len() }

func (c Pair[B]) Kind() Kind { return KindDoubleChest }

var slotRange = func() []int {
	r := make([]int, 54)
	for i := range r {
		r[i] = i
	}
	return r
}()

var (
	furnaceTop    = []int{0}
	furnaceBottom = []int{2, 1}
	furnaceSides  = []int{1}

	brewingTop    = []int{3}
	brewingBottom = []int{0, 1, 2, 3}
	brewingSides  = []int{0, 1, 2, 4}

	composterTop    = []int{0}
	composterBottom = []int{0}
)

func allSlots[B Block](b B) []int {
	n := b.Len()
	if n <= len(slotRange) {
		return slotRange[:n]
	}
	slots := make([]int, n)
	for i := range slots {
		slots[i] = i
	}
	return slots
}

func isWorldly(kind Kind) bool {
	return kind.Cooking() || kind == KindBrewingStand || kind == KindShulker ||
		kind == KindComposterInput || kind == KindComposterOutput || kind == KindComposterFull
}

func slotsForFace[B Block](b B, face int32) []int {
	switch {
	case b.Kind().Cooking():
		switch face {
		case protocol.FaceTop:
			return furnaceTop
		case protocol.FaceBottom:
			return furnaceBottom
		default:
			return furnaceSides
		}
	case b.Kind() == KindBrewingStand:
		switch face {
		case protocol.FaceTop:
			return brewingTop
		case protocol.FaceBottom:
			return brewingBottom
		default:
			return brewingSides
		}
	case b.Kind() == KindComposterInput:
		if face == protocol.FaceTop {
			return composterTop
		}
		return nil
	case b.Kind() == KindComposterOutput:
		if face == protocol.FaceBottom {
			return composterBottom
		}
		return nil
	case b.Kind() == KindComposterFull:
		return nil
	}
	return allSlots(b)
}

type storedBlock interface {
	Stored(slot int) bool
}

func CanPlaceItem[B Block](b B, stack protocol.ItemStack, slot int) bool {
	switch b.Kind() {
	case KindBrewingStand:
		return canPlaceThroughFace(b, &stack, slot)
	case KindJukebox:
		_, ok := registry.JukeboxSongForStack(stack)
		_, count := b.Peek(slot)
		return ok && count <= 0
	case KindCrafter:
		return crafterCanPlace(b, slot)
	case KindShelf:
		if s, ok := any(b).(storedBlock); ok && s.Stored(slot) {
			return false
		}
		_, count := b.Peek(slot)
		return count <= 0 || count < registry.StackMaxStackSizePtr(&stack)
	case KindShulker, KindComposterInput, KindComposterOutput, KindComposterFull:
		return true
	}
	return canPlaceThroughFace(b, &stack, slot)
}

func crafterCanPlace[B Block](b B, slot int) bool {
	if blockSlotDisabled(b, slot) {
		return false
	}
	in := b.StackPtr(slot)
	if in == nil || in.Count <= 0 {
		return true
	}
	if in.Count >= registry.StackMaxStackSizePtr(in) {
		return false
	}
	for i := slot + 1; i < b.Len() && i < 9; i++ {
		if blockSlotDisabled(b, i) {
			continue
		}
		other := b.StackPtr(i)
		if other == nil || other.Count <= 0 || (other.Count < in.Count && other.SamePtr(in)) {
			return false
		}
	}
	return true
}

func isPlainContainer(kind Kind) bool {
	switch kind {
	case KindHopper, KindChest, KindDoubleChest, KindBarrel, KindDispenser, KindDropper:
		return true
	}
	return false
}

func canPlaceThroughFace[B Block](b B, stack *protocol.ItemStack, slot int) bool {
	if isPlainContainer(b.Kind()) {
		return true
	}
	switch b.Kind() {
	case KindFurnace, KindBlastFurnace, KindSmoker:
		switch slot {
		case 0:
			return true
		case 1:
			if IsCookingFuel(*stack) {
				return true
			}
			id, _ := b.Peek(1)
			return registry.Item(stack.ItemID) == registry.ItemBucket && registry.Item(id) != registry.ItemBucket
		default:
			return false
		}
	case KindBrewingStand:
		switch slot {
		case 0, 1, 2:
			_, count := b.Peek(slot)
			return isPotionBottle(*stack) && count <= 0
		case 3:
			return isBrewingIngredient(registry.Item(stack.ItemID))
		case 4:
			return IsBrewingFuel(*stack)
		}
		return false
	case KindCrafter:
		return crafterAccepts(b, slot, stack)
	case KindShulker:
		return !isShulkerBoxItem(*stack)
	case KindJukebox:
		_, ok := registry.JukeboxSongForStack(*stack)
		return ok
	case KindChiseledBookshelf:
		if s, ok := any(b).(storedBlock); ok && s.Stored(slot) {
			return false
		}
		_, count := b.Peek(slot)
		return registry.Item(stack.ItemID).InTag(registry.ItemTagIDBookshelfBooks) && count <= 0
	case KindComposterInput:
		if s, ok := any(b).(storedBlock); ok && s.Stored(slot) {
			return false
		}
		return isCompostable(*stack)
	case KindComposterOutput, KindComposterFull:
		return false
	default:
		return true
	}
}

func crafterAccepts[B Block](b B, slot int, stack *protocol.ItemStack) bool {
	return crafterTarget(b, stack) == slot
}

func crafterTarget[B Block](b B, stack *protocol.ItemStack) int {
	best := -1
	var bestCount int32
	for i := 0; i < b.Len(); i++ {
		if blockSlotDisabled(b, i) {
			continue
		}
		in := b.StackPtr(i)
		if in == nil || in.Count <= 0 {
			return i
		}
		if in.SamePtr(stack) && (best < 0 || in.Count < bestCount) {
			best = i
			bestCount = in.Count
		}
	}
	return best
}

func blockSlotDisabled[B Block](b B, slot int) bool {
	if d, ok := any(b).(disabledContainer); ok {
		return d.SlotDisabled(slot)
	}
	return false
}

func canTakeThroughFace[B Block](b B, stack *protocol.ItemStack, slot int, face int32) bool {
	if b.Kind().Cooking() && face == protocol.FaceBottom && slot == 1 {
		return registry.Item(stack.ItemID) == registry.ItemWaterBucket || registry.Item(stack.ItemID) == registry.ItemBucket
	}
	if b.Kind() == KindBrewingStand && slot == 3 {
		return registry.Item(stack.ItemID) == registry.ItemGlassBottle
	}
	if b.Kind() == KindComposterOutput {
		return face == protocol.FaceBottom && registry.Item(stack.ItemID) == registry.ItemBoneMeal
	}
	if b.Kind() == KindComposterInput || b.Kind() == KindComposterFull {
		return false
	}
	return true
}

func isCompostable(stack protocol.ItemStack) bool {
	_, ok := registry.StackCompostable(stack)
	return ok
}

func Full[B Block](b B, face int32) bool {
	if !isWorldly(b.Kind()) {
		if n := b.Len(); n > 0 && n <= 64 {
			allMask := ^uint64(0) >> (64 - n)
			if b.Filled()&allMask != allMask {
				return false
			}
		}
	}
	for _, slot := range slotsForFace(b, face) {
		s := b.StackPtr(slot)
		if s == nil || s.Count <= 0 || s.Count < registry.StackMaxStackSizePtr(s) {
			return false
		}
	}
	return true
}

func Empty[B Block](b B) bool {
	if b.Len() <= 64 {
		return b.Filled() == 0
	}
	for i := 0; i < b.Len(); i++ {
		if _, count := b.Peek(i); count > 0 {
			return false
		}
	}
	return true
}

func AddItem[B Block](dest B, stack protocol.ItemStack, face int32, throughFace bool) (left protocol.ItemStack, intoEmpty bool) {
	intoEmpty = addItemPtr(dest, &stack, face, throughFace)
	return stack, intoEmpty
}

func addItemPtr[B Block](dest B, stack *protocol.ItemStack, face int32, throughFace bool) (intoEmpty bool) {
	slots := allSlots(dest)
	if throughFace && isWorldly(dest.Kind()) {
		slots = slotsForFace(dest, face)
	}
	wasEmpty := Empty(dest)
	plain := isPlainContainer(dest.Kind())
	changed := false
	for _, slot := range slots {
		if stack.Count <= 0 {
			break
		}
		if tryMoveInItem(dest, stack, slot, plain) {
			changed = true
		}
	}
	return wasEmpty && changed
}

func addOneItem[B Block](dest B, stack *protocol.ItemStack, face int32, throughFace bool) (moved, intoEmpty bool) {
	kind := dest.Kind()
	slots := allSlots(dest)
	if throughFace && isWorldly(kind) {
		slots = slotsForFace(dest, face)
	}
	checkPlacement := !isPlainContainer(kind)
	if kind == KindCrafter {
		target := crafterTarget(dest, stack)
		if target < 0 {
			return false, false
		}
		slots = slots[target : target+1]
		checkPlacement = false
	}
	for _, slot := range slots {
		if checkPlacement && !canPlaceThroughFace(dest, stack, slot) {
			continue
		}
		item := dest.StackPtr(slot)
		if item == nil || item.Count <= 0 {
			one := *stack
			one.Count = 1
			wasEmpty := Empty(dest)
			dest.Put(slot, one)
			return true, wasEmpty
		}
		if item.ItemID != stack.ItemID {
			continue
		}
		if item.Count >= registry.StackMaxStackSizePtr(item) || !item.SamePtr(stack) {
			continue
		}
		dest.AdjustCount(slot, 1)
		return true, false
	}
	return false, false
}

func tryMoveInItem[B Block](dest B, stack *protocol.ItemStack, slot int, plain bool) bool {
	if !plain && !canPlaceThroughFace(dest, stack, slot) {
		return false
	}
	item := dest.StackPtr(slot)
	if item == nil || item.Count <= 0 {
		put := *stack
		if put.Count > 1 {
			put.Count = min(put.Count, containerStackLimit(dest, put))
		}
		dest.Put(slot, put)
		*stack = protocol.ItemStack{}
		return true
	}
	if item.ItemID != stack.ItemID {
		return false
	}
	move := min(registry.StackMaxStackSizePtr(item)-item.Count, stack.Count)
	if move <= 0 || !item.SamePtr(stack) {
		return false
	}
	stack.Count -= move
	if dest.Kind() == KindHopper {
		if stored, ok := any(dest).(storedBlock); !ok || !stored.Stored(slot) {
			dest.AdjustCount(slot, move)
			return true
		}
	}
	updated := *item
	updated.Count += move
	dest.Put(slot, updated)
	return true
}

type Gate interface {
	Check(one protocol.ItemStack) (replacement protocol.ItemStack, ok bool)
}

func Eject[S, D Block](src S, dest D, face int32) (moved, intoEmpty bool) {
	return EjectGated(src, dest, face, nil)
}

func EjectGated[S, D Block](src S, dest D, face int32, gate Gate) (moved, intoEmpty bool) {
	filled, n := src.Filled(), src.Len()
	if filled == 0 && n <= 64 {
		return false, false
	}
	single := gate == nil && n <= 64 && bits.OnesCount64(filled) == 1 && isPlainContainer(dest.Kind())
	if !single && Full(dest, face) {
		return false, false
	}
	for i := range n {
		if i < 64 && filled&(1<<i) == 0 {
			continue
		}
		stack := src.StackPtr(i)
		if stack == nil || stack.Count <= 0 {
			continue
		}
		var ok, into bool
		if gate != nil {
			one := *stack
			one.Count = 1
			if one, ok = gate.Check(one); !ok {
				return false, false
			}
			into = addItemPtr(dest, &one, face, true)
			ok = one.Count <= 0
		} else {
			ok, into = addOneItem(dest, stack, face, true)
		}
		if !ok {
			continue
		}
		shrinkSlot(src, i, stack)
		return true, into
	}
	return false, false
}

func Suck[S, D Block](src S, hopper D) (moved, intoEmpty bool) {
	return SuckGated(src, hopper, nil)
}

func SuckGated[S, D Block](src S, hopper D, gate Gate) (moved, intoEmpty bool) {
	filled := src.Filled()
	if filled == 0 && src.Len() <= 64 {
		return false, false
	}
	if src.Len() <= 64 && isPlainContainer(src.Kind()) {
		for rest := filled; rest != 0; rest &= rest - 1 {
			done, moved, into := suckSlot(src, hopper, bits.TrailingZeros64(rest), gate, false)
			if done {
				return moved, into
			}
		}
		return false, false
	}
	for _, slot := range slotsForFace(src, protocol.FaceBottom) {
		if slot < 64 && filled&(1<<slot) == 0 {
			continue
		}
		if done, moved, into := suckSlot(src, hopper, slot, gate, true); done {
			return moved, into
		}
	}
	return false, false
}

func suckSlot[S, D Block](src S, hopper D, slot int, gate Gate, checkFace bool) (done, moved, intoEmpty bool) {
	stack := src.StackPtr(slot)
	if stack == nil || stack.Count <= 0 {
		return false, false, false
	}
	if checkFace && !canTakeThroughFace(src, stack, slot, protocol.FaceBottom) {
		return false, false, false
	}
	var ok, into bool
	if gate != nil {
		one := *stack
		one.Count = 1
		if one, ok = gate.Check(one); !ok {
			return true, false, false
		}
		into = addItemPtr(hopper, &one, 0, false)
		ok = one.Count <= 0
	} else {
		ok, into = addOneItem(hopper, stack, 0, false)
	}
	if !ok {
		return false, false, false
	}
	shrinkSlot(src, slot, stack)
	return true, true, into
}

func shrinkSlot[B Block](b B, slot int, stack *protocol.ItemStack) {
	if stack.Count <= 1 {
		b.Put(slot, protocol.ItemStack{})
		return
	}
	b.AdjustCount(slot, -1)
}
