package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// ShearedEquipment is a piece shears took off a mob.
type ShearedEquipment struct {
	Stack protocol.ItemStack
	// Sound is the equippable's shearing_sound.
	Sound protocol.SoundHolder
	// DropOffset is the offset from the mob's feet in world axes.
	DropOffset [3]float64
}

// ShearEquipment removes the first eligible stack in equipment slot order.
// vanilla: Mob.canShearEquipment, Mob.attemptToShearEquipment
func (m *Mob) ShearEquipment(clicker uuid.UUID, creative bool) (ShearedEquipment, bool) {
	if !m.Alive() {
		return ShearedEquipment{}, false
	}
	if m.Type == TypeWolf {
		if !m.IsOwnedBy(clicker) {
			return ShearedEquipment{}, false
		}
	} else if len(m.PassengerIDs()) > 0 {
		return ShearedEquipment{}, false
	}
	for slot := range protocol.EquipSaddle + 1 {
		stack := m.EquipmentSlot(slot)
		if stack.Empty() {
			continue
		}
		eq, ok := registry.StackEquippable(stack)
		if !ok || !eq.CanBeSheared {
			continue
		}
		if !creative && player.HasBindingCurse(stack) {
			continue
		}
		offset := m.averagePassengerAttachment()
		m.SetEquipment(slot, protocol.ItemStack{})
		return ShearedEquipment{Stack: stack, Sound: eq.ShearingSound, DropOffset: offset}, true
	}
	return ShearedEquipment{}, false
}
