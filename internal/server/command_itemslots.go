package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/inventory"
	"github.com/golem-mc/golem/registry"
)

const mobInventoryBase command.ItemSlot = 300

func (s *Server) cartItemIn(ref *minecartEntity, slot command.ItemSlot) (protocol.ItemStack, bool) {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	if slot < 0 || int(slot) >= len(ref.cargo.slots) {
		return protocol.ItemStack{}, false
	}
	s.unpackVehicleLoot(ref.w, ref.cart.X, ref.cart.Y, ref.cart.Z, &ref.cargo, lootOpener{})
	return ref.cargo.slots[slot], true
}

func (s *Server) cartSetItemIn(ref *minecartEntity, slot command.ItemSlot, stack protocol.ItemStack) bool {
	s.minecartsMu.Lock()
	if slot < 0 || int(slot) >= len(ref.cargo.slots) {
		s.minecartsMu.Unlock()
		return false
	}
	s.unpackVehicleLoot(ref.w, ref.cart.X, ref.cart.Y, ref.cart.Z, &ref.cargo, lootOpener{})
	stack.Count = min(stack.Count, registry.StackMaxStackSize(stack))
	cartCargo{it: ref}.Put(int(slot), stack)
	s.minecartsMu.Unlock()
	s.syncCartViewers(ref)
	return true
}

// The caller holds the mob lock.
func mobStorageIn(ref *mobEntity, slot command.ItemSlot) (protocol.ItemStack, bool) {
	m := ref.mob
	if slot == command.ItemSlotCursor && m.Chested() {
		if m.Horse.Chest {
			return protocol.ItemStack{Count: 1, ItemID: int32(registry.ItemChest)}, true
		}
		return protocol.ItemStack{}, true
	}
	if i := int(slot - command.ItemSlotHorseBase); i >= 0 && i < len(m.Horse.Items) && int32(i) < 3*m.ChestColumns() {
		return m.Horse.Items[i], true
	}
	if carried := m.CarrierInventory(); slot >= mobInventoryBase && int(slot-mobInventoryBase) < len(carried) {
		return carried[slot-mobInventoryBase], true
	}
	return protocol.ItemStack{}, false
}

func (s *Server) mobSetStorage(ref *mobEntity, slot command.ItemSlot, stack protocol.ItemStack) (handled, ok bool) {
	s.mobsMu.Lock()
	m := ref.mob
	if slot == command.ItemSlotCursor && m.Chested() {
		defer s.mobsMu.Unlock()
		switch {
		case stack.Empty():
			m.SetChest(false)
		case registry.Item(stack.ItemID) == registry.ItemChest:
			m.SetChest(true)
		default:
			return true, false
		}
		return true, true
	}
	if _, has := mobStorageIn(ref, slot); !has {
		s.mobsMu.Unlock()
		return false, false
	}
	stack.Count = min(stack.Count, registry.StackMaxStackSize(stack))
	if slot < command.ItemSlotHorseBase {
		m.CarrierInventory()[slot-mobInventoryBase] = stack
		s.mobsMu.Unlock()
		return true, true
	}
	i := int(slot - command.ItemSlotHorseBase)
	m.Horse.Items[i] = stack
	s.mobsMu.Unlock()
	s.broadcastMountSlot(ref, int32(inventory.HorseBaseSlots+i), nil)
	return true, true
}
