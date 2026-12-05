package player

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const (
	storedHotbar = 0
	storedMain   = 9
	storedSlots  = 36
)

var equipmentSlots = []struct {
	window int
	name   string
	stored int
}{
	{ArmorSlot, "head", 103},
	{ArmorSlot + 1, "chest", 102},
	{ArmorSlot + 2, "legs", 101},
	{ArmorSlot + 3, "feet", 100},
	{OffHandSlot, "offhand", -106},
	{BodyStored, "body", legacyNone},
	{SaddleStored, "saddle", legacyNone},
}

const legacyNone = 1 << 20

func (inv *Inventory) equipmentStack(window int) *protocol.ItemStack {
	switch window {
	case BodyStored:
		return &inv.Body
	case SaddleStored:
		return &inv.Saddle
	}
	return &inv.Slots[window]
}

func WindowSlotOf(stored int) (int, bool) {
	switch {
	case stored >= storedHotbar && stored < storedHotbar+HotbarSlots:
		return HotbarSlot + stored - storedHotbar, true
	case stored >= storedMain && stored < storedSlots:
		return stored, true
	default:
		return 0, false
	}
}

func legacyEquipmentWindow(stored int) (int, bool) {
	for _, slot := range equipmentSlots {
		if slot.stored == stored && slot.window >= 0 {
			return slot.window, true
		}
	}
	return 0, false
}

func LoadInventory(root nbt.Compound) Inventory {
	inv := Inventory{Stored: map[int]nbt.Compound{}}

	if selected, ok := nbt.Get[nbt.Int](root, "SelectedItemSlot"); ok &&
		selected >= 0 && selected < HotbarSlots {
		inv.Selected = int32(selected)
	}

	LoadEquipment(root, &inv)

	items, ok := nbt.Get[nbt.List](root, "Inventory")
	if !ok {
		return inv
	}
	for _, item := range items.Items {
		entry, ok := nbt.CompoundView(item)
		if !ok {
			continue
		}
		stored, ok := nbt.Get[nbt.Byte](entry, "Slot")
		if !ok {
			continue
		}
		slot, ok := WindowSlotOf(int(stored))
		if !ok {
			if window, ok := legacyEquipmentWindow(int(stored)); ok {
				if stack, ok := registry.StoredStack(entry); ok {
					inv.Slots[window] = stack
				} else {
					inv.Stored[window] = entry
				}
			}
			continue
		}
		if stack, ok := registry.StoredStack(entry); ok {
			inv.Slots[slot] = stack
		} else {
			inv.Stored[slot] = entry
		}
	}
	ender, ok := nbt.Get[nbt.List](root, "EnderItems")
	if !ok {
		return inv
	}
	for _, item := range ender.Items {
		entry, ok := nbt.CompoundView(item)
		if !ok {
			continue
		}
		stored, ok := nbt.Get[nbt.Byte](entry, "Slot")
		if !ok || int(stored) < 0 || int(stored) >= EnderSlots {
			continue
		}
		slot := int(stored)
		if stack, ok := registry.StoredStack(entry); ok {
			inv.Ender[slot] = stack
		} else {
			if inv.EnderStored == nil {
				inv.EnderStored = map[int]nbt.Compound{}
			}
			inv.EnderStored[slot] = entry
		}
	}
	return inv
}

func LoadEquipment(root nbt.Compound, inv *Inventory) {
	equipment, ok := nbt.Get[nbt.Compound](root, "equipment")
	if !ok {
		return
	}
	for _, slot := range equipmentSlots {
		entry, ok := nbt.Get[nbt.CompoundTag](equipment, slot.name)
		if !ok {
			continue
		}
		if stack, ok := registry.StoredStack(entry); ok {
			*inv.equipmentStack(slot.window) = stack
		} else {
			inv.Stored[slot.window] = entry.Entries()
		}
	}
}

func storeItem(stored int, stack protocol.ItemStack, setSlot bool) *nbt.OrderedCompound {
	if setSlot {
		return registry.SlottedStackTag(stored, stack)
	}
	return registry.StackTag(stack)
}

func (inv *Inventory) StoreInventory(root nbt.Compound) {
	inv.StoreSlots(root)
	root["SelectedItemSlot"] = nbt.Int(inv.Selected)
	inv.StoreEquipment(root)
	inv.StoreEnder(root)
}

func (inv *Inventory) StoreSlots(root nbt.CompoundTag) {
	items := make([]nbt.Tag, 0, storedSlots)
	for stored := range storedSlots {
		slot, ok := WindowSlotOf(stored)
		if !ok {
			continue
		}
		if entry, ok := inv.Stored[slot]; ok {
			items = append(items, entry)
			continue
		}
		stack := inv.Slots[slot]
		if stack.Empty() {
			continue
		}
		if _, ok := registry.ItemName(stack.ItemID); !ok {
			continue
		}
		items = append(items, storeItem(stored, stack, true))
	}

	root.Set("Inventory", nbt.List{Elem: nbt.TypeCompound, Items: items})
}

func (inv *Inventory) StoreEnder(root nbt.CompoundTag) {
	items := make([]nbt.Tag, 0, EnderSlots)
	for slot := range EnderSlots {
		if entry, ok := inv.EnderStored[slot]; ok {
			items = append(items, entry)
			continue
		}
		stack := inv.Ender[slot]
		if stack.Empty() {
			continue
		}
		if _, ok := registry.ItemName(stack.ItemID); !ok {
			continue
		}
		items = append(items, storeItem(slot, stack, true))
	}
	root.Set("EnderItems", nbt.List{Elem: nbt.TypeCompound, Items: items})
}

func (inv *Inventory) StoreEquipment(root nbt.CompoundTag) {
	equipment := &nbt.OrderedCompound{}
	for _, index := range [...]int{4, 3, 2, 1, 0, 5, 6} {
		slot := equipmentSlots[index]
		if entry, ok := inv.Stored[slot.window]; ok {
			equipment.Set(slot.name, entry)
			continue
		}
		stack := *inv.equipmentStack(slot.window)
		if stack.Empty() {
			continue
		}
		if _, ok := registry.ItemName(stack.ItemID); !ok {
			continue
		}
		equipment.Set(slot.name, storeItem(0, stack, false))
	}

	if len(equipment.Entries()) == 0 && inv.Slots[HotbarSlot+int(inv.Selected)].Empty() {
		root.Delete("equipment")
		return
	}
	root.Set("equipment", equipment)
}

func (inv *Inventory) StoreLegacyEquipment(root nbt.CompoundTag) {
	equipment, ok := nbt.Get[nbt.Compound](root.Entries(), "equipment")
	if ok {
		items, _ := nbt.Get[nbt.List](root.Entries(), "Inventory")
		for _, slot := range equipmentSlots {
			entry, ok := nbt.Get[nbt.CompoundTag](equipment, slot.name)
			if !ok || slot.stored == legacyNone {
				continue
			}
			moved := nbt.Copy(entry).(nbt.CompoundTag)
			moved.Set("Slot", nbt.Byte(slot.stored))
			items.Items = append(items.Items, moved)
		}
		root.Set("Inventory", items)
	}
	root.Delete("equipment")
}

func EquipmentSlotOf(name string) (int, bool) {
	for _, slot := range equipmentSlots {
		if slot.name == name && slot.window >= 0 {
			return slot.window, true
		}
	}
	return 0, false
}
