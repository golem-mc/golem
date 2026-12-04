package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

const TypeZombieNautilus = registry.EntityTypeZombieNautilus

func IsNautilus(t MobType) bool { return t == TypeNautilus || t == TypeZombieNautilus }

func (m *Mob) finalizeDrowned(dice Dice, biome registry.Biome, group *SpawnGroup, structure bool) {
	if m.OffHand.Empty() && dice.NextFloat() < drownedShellOdds {
		m.SetEquipment(protocol.EquipOffHand, protocol.ItemStack{ItemID: int32(registry.ItemNautilusShell), Count: 1})
		m.DropChances[1] = guaranteedDropChance
	}
	m.rollNautilusJockey(dice, biome, group, structure)
}

func (m *Mob) rollNautilusJockey(dice Dice, biome registry.Biome, group *SpawnGroup, structure bool) {
	if (!structure && (group == nil || !group.natural)) || registry.Item(m.MainHand.ItemID) != registry.ItemTrident || dice.NextFloat() >= 0.5 || m.IsBaby() || biome.InTag(registry.BiomeTagIDMoreFrequentDrownedSpawns) {
		return
	}
	m.Jockey = JockeyZombieNautilus
	if structure {
		m.Jockey = JockeyStructureNautilus
	}
}
