package player

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"slices"
)

const (
	inventorySlots = 46

	EnderSlots = 27

	craftingSlots  = 5
	ArmorSlot      = 5
	ArmorSlots     = 4
	MainSlot       = 9
	mainSlots      = 27
	HotbarSlot     = 36
	HotbarSlots    = 9
	OffHandSlot    = 45
	playerWindowID = 0

	MainInvSlots = mainSlots + HotbarSlots
)

type Inventory struct {
	CanCraftRecipe func(string) bool
	CraftOverride  *CraftOverride
	MapScalable    func(id int32) bool
	ScaleMap       func(id int32) (int32, bool)
	MapState       func(id int32) (scale int8, locked, ok bool)
	LockMap        func(id int32) (int32, bool)

	Slots [inventorySlots]protocol.ItemStack

	Stored map[int]nbt.Compound

	Body, Saddle protocol.ItemStack

	Ender       [EnderSlots]protocol.ItemStack
	EnderStored map[int]nbt.Compound

	Selected int32

	states map[int32]int32
}

const (
	BodyStored   = -1
	SaddleStored = -2
)

func (inv *Inventory) Set(slot int, stack protocol.ItemStack) {
	inv.Slots[slot] = stack
	delete(inv.Stored, slot)
}

func ValidSlot(slot int32) bool {
	return slot >= 0 && slot < inventorySlots
}

func HasBindingCurse(stack protocol.ItemStack) bool {
	for id, level := range stack.Enchantments {
		if def, ok := registry.EnchantmentEffectsByID(id); ok && level > 0 && def.Effects.PreventArmorChange {
			return true
		}
	}
	return false
}

func (inv *Inventory) Equip(from int, creative bool) (worn int, stow protocol.ItemStack, ok bool) {
	if inv.Slots[from].Empty() {
		return 0, stow, false
	}
	item, ok := registry.StackEquippable(inv.Slots[from])
	if !ok || !item.Swappable || !item.AllowsEntity("minecraft:player") {
		return 0, stow, false
	}
	worn, ok = EquipmentSlotOf(item.Slot)
	if !ok || worn == from {
		return 0, stow, false
	}
	if !creative && HasBindingCurse(inv.Slots[worn]) || inv.Slots[from].Same(inv.Slots[worn]) {
		return 0, stow, false
	}

	if held := inv.Slots[from]; held.Count > 1 {
		stow = inv.Slots[worn]
		one := held
		one.Count = 1
		inv.Slots[worn] = one
		if !creative {
			inv.Slots[from].Count--
		}
	} else if creative {
		held := inv.Slots[from]
		if !inv.Slots[worn].Empty() {
			inv.Slots[from] = inv.Slots[worn]
		}
		inv.Slots[worn] = held
	} else {
		inv.Slots[from], inv.Slots[worn] = inv.Slots[worn], inv.Slots[from]
	}
	delete(inv.Stored, from)
	delete(inv.Stored, worn)
	return worn, stow, true
}

func (inv *Inventory) swapSlots(a, b int) {
	inv.Slots[a], inv.Slots[b] = inv.Slots[b], inv.Slots[a]
	aStored, bStored := inv.Stored[a], inv.Stored[b]
	delete(inv.Stored, a)
	delete(inv.Stored, b)
	if bStored != nil {
		inv.Stored[a] = bStored
	}
	if aStored != nil {
		inv.Stored[b] = aStored
	}
}

func (inv *Inventory) SwapHands() (main, off int) {
	main = HotbarSlot + int(inv.Selected)
	off = OffHandSlot
	inv.swapSlots(main, off)
	return main, off
}

func (inv *Inventory) Pick(itemID int32, creative bool) (a, b int, ok bool) {
	return inv.PickStack(protocol.ItemStack{ItemID: itemID, Count: 1}, creative)
}

func (inv *Inventory) PickStack(pick protocol.ItemStack, creative bool) (a, b int, ok bool) {
	for i := range HotbarSlots {
		if s := inv.Slots[HotbarSlot+i]; !s.Empty() && s.Same(pick) {
			inv.Selected = int32(i)
			return -1, -1, false
		}
	}
	for i := MainSlot; i < MainSlot+mainSlots; i++ {
		if s := inv.Slots[i]; !s.Empty() && s.Same(pick) {
			inv.Selected = int32(inv.suitableHotbarSlot())
			a = HotbarSlot + int(inv.Selected)
			inv.swapSlots(a, i)
			return a, i, true
		}
	}
	if !creative {
		return -1, -1, false
	}
	inv.Selected = int32(inv.suitableHotbarSlot())
	a = HotbarSlot + int(inv.Selected)
	b = -1
	if !inv.slotFree(a) {
		forEachFreeSlot(func(slot int) {
			if b < 0 && inv.slotFree(slot) {
				b = slot
			}
		})
		if b >= 0 {
			inv.swapSlots(b, a)
		}
	}
	inv.Set(a, pick)
	return a, b, true
}

func (inv *Inventory) slotFree(slot int) bool {
	_, stored := inv.Stored[slot]
	return inv.Slots[slot].Empty() && !stored
}

func (inv *Inventory) slotEnchanted(slot int) bool {
	if inv.Slots[slot].Enchanted() {
		return true
	}
	components, _ := nbt.CompoundView(inv.Stored[slot]["components"])
	_, ok := components["minecraft:enchantments"]
	return ok
}

func (inv *Inventory) suitableHotbarSlot() int {
	for j := range HotbarSlots {
		i := (int(inv.Selected) + j) % HotbarSlots
		if inv.slotFree(HotbarSlot + i) {
			return i
		}
	}
	for j := range HotbarSlots {
		i := (int(inv.Selected) + j) % HotbarSlots
		if !inv.slotEnchanted(HotbarSlot + i) {
			return i
		}
	}
	return int(inv.Selected)
}

func (inv *Inventory) Add(stack protocol.ItemStack) (left int32, slots []int) {
	if stack.Empty() {
		return 0, nil
	}
	max := registry.StackMaxStackSize(stack)
	left = stack.Count
	inv.forEachRemainingSpaceSlot(func(slot int) {
		if left == 0 {
			return
		}
		into := &inv.Slots[slot]
		if into.Empty() || !into.Same(stack) ||
			into.Count >= registry.StackMaxStackSize(*into) {
			return
		}
		n := min(registry.StackMaxStackSize(*into)-into.Count, left)
		into.Count += n
		left -= n
		slots = append(slots, slot)
		if inv.Stored != nil {
			delete(inv.Stored, slot)
		}
	})
	forEachFreeSlot(func(slot int) {
		if left == 0 || !inv.Slots[slot].Empty() {
			return
		}
		n := min(max, left)
		landed := stack
		landed.Count = n
		inv.Slots[slot] = landed
		left -= n
		slots = append(slots, slot)
		if inv.Stored != nil {
			delete(inv.Stored, slot)
		}
	})
	return left, slots
}

func (inv *Inventory) forEachRemainingSpaceSlot(visit func(int)) {
	visit(HotbarSlot + int(inv.Selected))
	visit(OffHandSlot)
	forEachFreeSlot(visit)
}

func forEachFreeSlot(visit func(int)) {
	for i := HotbarSlot; i < HotbarSlot+HotbarSlots; i++ {
		visit(i)
	}
	for i := MainSlot; i < MainSlot+mainSlots; i++ {
		visit(i)
	}
}

func VisibleSlot(inv *Inventory, slot int) bool {
	return slot >= ArmorSlot && slot < ArmorSlot+ArmorSlots ||
		slot == OffHandSlot ||
		slot == HotbarSlot+int(inv.Selected)
}

func (inv *Inventory) Clear() {
	for i := range inv.Slots {
		inv.Slots[i] = protocol.ItemStack{}
	}
	inv.Body, inv.Saddle = protocol.ItemStack{}, protocol.ItemStack{}
	inv.Stored = nil
}

func (inv *Inventory) StateID(windowID int32) int32 { return inv.states[windowID] }

func (inv *Inventory) ForgetState(windowID int32) { delete(inv.states, windowID) }

func (inv *Inventory) ContainerContent() []byte {
	return inv.ContainerContentWith(protocol.ItemStack{})
}

func (inv *Inventory) ContainerContentWith(carried protocol.ItemStack) []byte {
	var slots [inventorySlots]protocol.ItemStack
	copy(slots[:], inv.Slots[:])
	_, slots[0] = inv.CraftMatch(inv.Slots[playerCraftingGrid:playerCraftingGrid+playerGridSlots], playerGridWidth)
	return inv.WindowContent(playerWindowID, slots[:], carried)
}

type CraftOverride struct {
	Cells  []protocol.ItemStack
	Width  int32
	Result protocol.ItemStack
}

func (o *CraftOverride) matches(cells []protocol.ItemStack, width int32) bool {
	return o.Width == width && slices.EqualFunc(o.Cells, cells, protocol.ItemStack.Equal)
}

func (inv *Inventory) CraftMatch(cells []protocol.ItemStack, width int32) (string, protocol.ItemStack) {
	id, result := registry.CraftMatch(cells, width)
	if o := inv.CraftOverride; o != nil && o.matches(cells, width) {
		return id, o.Result
	}
	if id != "" && !registry.CraftingRecipeIsSpecial(id) && inv.CanCraftRecipe != nil && !inv.CanCraftRecipe(id) {
		return "", protocol.ItemStack{}
	}
	if inv.MapScalable != nil && !MapCraftable(result, inv.MapScalable) {
		return "", protocol.ItemStack{}
	}
	return id, result
}

func (inv *Inventory) TakeCraft(result protocol.ItemStack) protocol.ItemStack {
	return PostProcessMap(result, inv.ScaleMap, inv.LockMap)
}

func MapCraftable(result protocol.ItemStack, scalable func(int32) bool) bool {
	if op, marked := result.MapPostProcessingOf(); !marked || op != protocol.MapPostProcessingScale {
		return true
	}
	mapID, ok := result.MapIDOf()
	return ok && scalable(mapID)
}

func PostProcessMap(result protocol.ItemStack, scale, lock func(int32) (int32, bool)) protocol.ItemStack {
	op, marked := result.MapPostProcessingOf()
	if !marked {
		return result
	}
	result.RemoveMapPostProcessing()
	post := scale
	if op == protocol.MapPostProcessingLock {
		post = lock
	}
	if mapID, ok := result.MapIDOf(); ok && post != nil {
		if copied, ok := post(mapID); ok {
			result.SetMapID(copied)
		}
	}
	return result
}

const (
	playerCraftingGrid = 1
	playerGridSlots    = 4
	playerGridWidth    = 2
)

func (inv *Inventory) WindowContent(windowID int32, slots []protocol.ItemStack, carried protocol.ItemStack) []byte {
	state := inv.states[windowID] + 1
	if inv.states == nil {
		inv.states = map[int32]int32{}
	}
	inv.states[windowID] = state
	var b protocol.Buffer
	b.PutVarInt(windowID)
	b.PutVarInt(state)
	b.PutVarInt(int32(len(slots)))
	for _, stack := range slots {
		b.PutSlot(stack)
	}
	b.PutSlot(carried)
	return b.Bytes()
}

func (inv *Inventory) WindowSlot(windowID int32, slot int32, stack protocol.ItemStack) []byte {
	state := inv.states[windowID] + 1
	if inv.states == nil {
		inv.states = map[int32]int32{}
	}
	inv.states[windowID] = state
	var b protocol.Buffer
	b.PutVarInt(windowID)
	b.PutVarInt(state)
	b.PutI16(int16(slot))
	b.PutSlot(stack)
	return b.Bytes()
}

func HeldItem(selected int32) []byte {
	var b protocol.Buffer
	b.PutVarInt(selected)
	return b.Bytes()
}
