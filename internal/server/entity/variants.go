package entity

import "github.com/golem-mc/golem/internal/server/rules"

// The caller holds the mob lock.
func (m *Mob) IgnitesBlow() bool {
	return m.is(TypeZombie) && m.MainHand.Empty() && m.OnFire()
}

func BlowIgniteSeconds(effective, roll float32) int32 {
	if roll >= effective*0.3 {
		return 0
	}
	return 2 * int32(effective)
}

func (m *Mob) BlowEffect(difficulty uint8, effective float32) (effect string, ticks int32, ok bool) {
	switch m.Type {
	case TypeHusk:
		if !m.MainHand.Empty() {
			return "", 0, false
		}
		ticks = 140 * int32(effective)
		return "minecraft:hunger", ticks, ticks > 0
	case TypeBee:
		switch difficulty {
		case rules.DifficultyNormal:
			return "minecraft:poison", 10 * 20, true
		case rules.DifficultyHard:
			return "minecraft:poison", 18 * 20, true
		}
	case TypeWitherSkeleton:
		return "minecraft:wither", 200, true
	case TypeCaveSpider:
		switch difficulty {
		case rules.DifficultyNormal:
			return "minecraft:poison", 7 * 20, true
		case rules.DifficultyHard:
			return "minecraft:poison", 15 * 20, true
		}
	}
	return "", 0, false
}
