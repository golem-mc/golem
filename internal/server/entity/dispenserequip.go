package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func (m *Mob) DispenserEquip(stack protocol.ItemStack) bool { return m.dispenserEquip(stack, true) }

func (m *Mob) CanDispenserEquip(stack protocol.ItemStack) bool { return m.dispenserEquip(stack, false) }

func (m *Mob) dispenserEquip(stack protocol.ItemStack, commit bool) bool {
	if !m.Alive() {
		return false
	}
	item, ok := registry.StackEquippable(stack)
	if !ok || !item.AllowsEntity(m.Type.Name()) {
		return false
	}
	if m.Type == TypeDolphin && item.Slot != "mainhand" {
		return false
	}
	one := stack
	one.Count = 1
	switch item.Slot {
	case "body":
		tamedHorse := IsEquine(m.Type) && m.Horse.Tame
		if !m.CanUseSlot("body") || !m.Body.Empty() || (!m.NautilusCanEquip() && !m.canTakeHarness() && !tamedHorse && !m.pickUpLootEquips(false)) {
			return false
		}
		if commit {
			m.SetEquipment(6, one)
			m.BodyDropChance = guaranteedDropChance
		}
	case "saddle":
		tamedHorse := IsEquine(m.Type) && m.Horse.Tame
		if !m.CanUseSlot("saddle") || !m.SaddleSlot().Empty() || (!m.NautilusCanEquip() && !m.StriderCanTakeSaddle() && !tamedHorse && !m.pickUpLootEquips(true)) {
			return false
		}
		if commit {
			m.SetEquipment(protocol.EquipSaddle, one)
			m.SaddleDropChance = guaranteedDropChance
		}
	default:
		slot := lootSlotIndex(item.Slot)
		if slot < 0 || !m.CanPickUpLoot || m.Type == TypeFox || !m.slotStack(slot).Empty() {
			return false
		}
		if commit {
			m.setSlotStack(slot, one)
			m.DropChances[slot] = guaranteedDropChance
		}
	}
	if commit {
		m.Persistence = true
	}
	return true
}

func (m *Mob) pickUpLootEquips(saddle bool) bool {
	switch m.Type {
	case TypeFox, TypePanda, TypeAllay:
		return false
	case TypeSulfurCube, TypeHappyGhast:
		return !saddle
	}
	return m.CanPickUpLoot
}

func (m *Mob) EquipSoundOverride(slot string) registry.Sound {
	if slot == "saddle" && IsNautilus(m.Type) {
		if m.waterFluid.eyesIn {
			return registry.SoundItemNautilusSaddleUnderwaterEquip
		}
		return registry.SoundItemNautilusSaddleEquip
	}
	if slot == "saddle" && m.Type == TypePig {
		return registry.SoundEntityPigSaddle
	}
	if slot == "saddle" && m.IsStrider() {
		return registry.SoundEntityStriderSaddle
	}
	return registry.SoundNone
}

func (m *Mob) EquipOnInteract(stack protocol.ItemStack) (registry.EquippableItem, bool) {
	item, ok := registry.StackEquippable(stack)
	if !ok || !item.EquipOnInteract || !m.Alive() {
		return item, false
	}
	fits := m.CanUseSlot(item.Slot) && item.AllowsEntity(m.Type.Name())
	if m.Type == TypeSulfurCube && item.Slot == "body" {
		fits = registry.Item(stack.ItemID).InTag(registry.ItemTagIDSulfurCubeSwallowable)
	}
	if !fits {
		return item, false
	}
	one := stack
	one.Count = 1
	if item.Slot == "body" {
		if !m.Body.Empty() {
			return item, false
		}
		m.SetEquipment(6, one)
		m.BodyDropChance = guaranteedDropChance
		return item, true
	}
	if item.Slot == "saddle" {
		if !m.SaddleSlot().Empty() {
			return item, false
		}
		m.SetEquipment(protocol.EquipSaddle, one)
		m.SaddleDropChance = guaranteedDropChance
		return item, true
	}
	i := lootSlotIndex(item.Slot)
	if i < 0 || !m.slotStack(i).Empty() {
		return item, false
	}
	m.setSlotStack(i, one)
	m.DropChances[i] = guaranteedDropChance
	return item, true
}
