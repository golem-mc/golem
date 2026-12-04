package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type ShearedEquipment struct {
	Stack      protocol.ItemStack
	Sound      protocol.SoundHolder
	DropOffset [3]float64
}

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
