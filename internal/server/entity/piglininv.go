package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const (
	piglinInventorySize = 8
	piglinEatCooldown   = 200
)

func isLoved(stack protocol.ItemStack) bool {
	return !stack.Empty() && registry.Item(stack.ItemID).InTag(registry.ItemTagIDPiglinLoved)
}

func (m *Mob) inventorySlots() []protocol.ItemStack {
	switch m.Type {
	case TypeAllay:
		return m.barter.Inventory[:1]
	case TypePillager:
		return m.barter.Inventory[:5]
	}
	return m.barter.Inventory[:]
}

func (m *Mob) CarrierInventory() []protocol.ItemStack {
	switch m.Type {
	case TypeVillager, TypeWanderingTrader, TypePiglin, TypePillager:
		return m.inventorySlots()
	}
	return nil
}

func (m *Mob) canAddToInventory(stack protocol.ItemStack) bool {
	for _, held := range m.inventorySlots() {
		if held.Empty() || held.Same(stack) && held.Count < registry.StackMaxStackSize(held) {
			return true
		}
	}
	return false
}

func (m *Mob) addToInventory(stack protocol.ItemStack) protocol.ItemStack {
	inv := m.inventorySlots()
	for i := range inv {
		if stack.Empty() {
			return stack
		}
		if held := &inv[i]; !held.Empty() && held.Same(stack) {
			n := min(stack.Count, registry.StackMaxStackSize(*held)-held.Count)
			if n > 0 {
				held.Count += n
				stack.Count -= n
			}
		}
	}
	for i := range inv {
		if stack.Empty() {
			break
		}
		if inv[i].Empty() {
			inv[i] = stack
			inv[i].Count = min(stack.Count, registry.StackMaxStackSize(stack))
			stack.Count -= inv[i].Count
		}
	}
	if stack.Empty() {
		return protocol.ItemStack{}
	}
	return stack
}

func (m *Mob) stow(t *tickView, stack protocol.ItemStack) {
	if rest := m.addToInventory(stack); !rest.Empty() {
		tx, ty, tz := m.randomThrowTarget()
		m.throwToward(t, rest, tx, ty, tz)
	}
}

func (m *Mob) wearLoved(t *tickView, stack protocol.ItemStack) bool {
	slot := lootSlotOf(stack)
	if !equippableInMobSlot(stack, slot) {
		return false
	}
	staged := stagedSlots{main: m.MainHand, off: m.OffHand, worn: m.Worn}
	current := staged.currentOf(slot)
	replace := replaceLoot(m, stack, current, slot)
	if isArmourSlot(slot) && !replace {
		slot = "mainhand"
		current = staged.currentOf(slot)
		replace = current.Empty()
	}
	if !replace {
		return false
	}
	if isArmourSlot(slot) {
		stack.Count = 1
	}
	i := lootSlotIndex(slot)
	if !current.Empty() {
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobThrewItem, Stack: current, X: m.X, Y: m.Y, Z: m.Z, VY: 0.2})
	}
	m.setSlotStack(i, stack)
	m.DropChances[i] = guaranteedDropChance
	m.Persistence = true
	return true
}

func (m *Mob) inventoryDrops() []protocol.ItemStack {
	if m.Type == TypeVillager {
		return nil
	}
	var drops []protocol.ItemStack
	for i, stack := range m.barter.Inventory {
		if !stack.Empty() {
			drops = append(drops, stack)
		}
		m.barter.Inventory[i] = protocol.ItemStack{}
	}
	return drops
}

func (m *Mob) putInventory(out nbt.CompoundTag) {
	var items []nbt.Tag
	for _, stack := range m.barter.Inventory {
		if !stack.Empty() {
			items = append(items, registry.StackTag(stack))
		}
	}
	out.Set("Inventory", nbt.List{Elem: nbt.TypeCompound, Items: items})
}

func (m *Mob) loadInventory(tag nbt.Compound) {
	list, ok := nbt.Get[nbt.List](tag, "Inventory")
	if !ok {
		return
	}
	m.barter.Inventory = [piglinInventorySize]protocol.ItemStack{}
	for _, entry := range list.Items {
		if item, ok := nbt.CompoundView(entry); ok {
			if stack, ok := registry.StoredStack(item); ok {
				m.addToInventory(stack)
			}
		}
	}
}

func (m *Mob) CarriedInventory() []protocol.ItemStack {
	var out []protocol.ItemStack
	for _, stack := range m.barter.Inventory {
		if !stack.Empty() {
			out = append(out, stack)
		}
	}
	return out
}
