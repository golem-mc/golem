package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const (
	skeletonTrapInvulnerable = 60
	skeletonTrapPush         = 1.1485
)

func (m *Mob) TrapPushes() [3][2]float64 {
	var out [3][2]float64
	for i := range out {
		out[i][0] = skeletonTrapPush * (m.Rand.Float64() - m.Rand.Float64())
		out[i][1] = skeletonTrapPush * (m.Rand.Float64() - m.Rand.Float64())
	}
	return out
}

func (m *Mob) ReadyTrapHorse() {
	m.InvulnTicks = skeletonTrapInvulnerable
	m.Persistence = true
	m.SetMetadataHorseTame(true)
	m.SetMetadataBabyAge(0)
}

func (m *Mob) ArmTrapRider(local rules.LocalDifficulty) {
	m.InvulnTicks = skeletonTrapInvulnerable
	m.Persistence = true
	if m.Worn[wornHead].Empty() {
		m.SetEquipment(protocol.EquipFeet+wornHead, protocol.ItemStack{ItemID: int32(registry.ItemIronHelmet), Count: 1})
	}
	r := rules.NewJavaRandom(m.Rand.Int63())
	for _, slot := range [2]int{protocol.EquipMainHand, protocol.EquipHead} {
		stack := m.EquipmentSlot(slot)
		stack.SetEnchantments(false, nil)
		if !stack.Empty() {
			enchantForSpawn(r, &stack, local)
		}
		m.SetEquipment(slot, stack)
	}
}
