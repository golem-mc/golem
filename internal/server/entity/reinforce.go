package entity

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

type ZombieTraits struct {
	ReinforceBase, LeaderBonus, Charge float64
	KnockbackResist                    float64
	FollowBonus                        float64
	LeaderHealth                       float64
}

type zombieState struct {
	ZombieTraits
	callFor int32
}

func (m *Mob) SetTraits(t ZombieTraits) {
	m.MaxHealth = m.MaxHealth / (1 + m.Zombie.LeaderHealth) * (1 + t.LeaderHealth)
	m.SetMetadataHealth(math.Min(m.Health, m.MaxHealth))
	m.Zombie.ZombieTraits = t
	m.syncMaxHealth()
	m.syncZombieTraits(m.attrs)
}

func (m *Mob) syncCharge(a *player.Attributes) {
	if a == nil || !m.is(TypeZombie) {
		return
	}
	if c := m.Zombie.Charge; c != 0 {
		a.AddModifier(registry.AttributeSpawnReinforcements, player.Modifier{ID: modCallerCharge, Amount: c,
			Operation: registry.AttributeAddValue, Persistent: true})
	} else {
		a.RemoveModifier(registry.AttributeSpawnReinforcements, modCallerCharge)
	}
}

func (m *Mob) syncZombieTraits(a *player.Attributes) {
	if a == nil || !m.is(TypeZombie) {
		return
	}
	z := &m.Zombie
	mod := func(attr registry.AttributeID, id string, amount float64, op registry.AttributeOperation) {
		if amount != 0 {
			a.AddModifier(attr, player.Modifier{ID: id, Amount: amount, Operation: op, Persistent: true})
		} else {
			a.RemoveModifier(attr, id)
		}
	}
	if z.ReinforceBase != 0 || a.Has(registry.AttributeSpawnReinforcements) && a.Base(registry.AttributeSpawnReinforcements) != 0 {
		a.SetBase(registry.AttributeSpawnReinforcements, z.ReinforceBase)
	}
	mod(registry.AttributeSpawnReinforcements, modLeaderBonus, z.LeaderBonus, registry.AttributeAddValue)
	m.syncCharge(a)
	mod(registry.AttributeKnockbackResistance, modRandomSpawn, z.KnockbackResist, registry.AttributeAddValue)
	mod(registry.AttributeFollowRange, modZombieSpawn, z.FollowBonus, registry.AttributeAddMultipliedTotal)
}

func (m *Mob) syncFollowSpawnBonus(a *player.Attributes) {
	if m.followSpawnBonus != 0 {
		a.AddModifier(registry.AttributeFollowRange, player.Modifier{ID: modRandomSpawn, Amount: m.followSpawnBonus,
			Operation: registry.AttributeAddMultipliedBase, Persistent: true})
	}
}

const (
	reinforceBaseMax      = float64(float32(0.1))
	knockbackBonusMax     = float64(float32(0.05))
	followBonusScale      = 1.5
	leaderOdds            = float32(0.05)
	leaderChanceBase      = 0.5
	leaderChanceSpread    = 0.25
	leaderHealthBase      = 1.0
	leaderHealthSpread    = 3.0
	breakDoorOdds         = float32(0.1)
	reinforceCallerCharge = 0.05
	calleeCharge          = float64(float32(0.05))

	ReinforcementAttempts = 50
	ReinforcementRangeMin = 7
	ReinforcementRangeMax = 40
)

const attributesSalt = 0x3C6EF372FE94F82A

func (m *Mob) RollEggBabyLootPickup(baby *Mob, special float32) {
	if m.is(TypeZombie) {
		baby.CanPickUpLoot = m.Rand.Float32() < lootPickupOdds*special
	}
}

func (m *Mob) RollConversionAttributes(special float32) { m.handleAttributes(special, true) }

func (m *Mob) handleAttributes(special float32, conversion bool) {
	r := NewDice(m.lootSeed ^ attributesSalt)
	m.Zombie.ReinforceBase = r.Float64() * reinforceBaseMax
	if m.Type == TypeZombifiedPiglin {
		m.Zombie.ReinforceBase = 0
	}
	m.Zombie.KnockbackResist = r.Float64() * knockbackBonusMax
	if follow := r.Float64() * followBonusScale * float64(special); follow > 1 {
		m.Zombie.FollowBonus = follow
	}
	if r.Float32() < special*leaderOdds {
		m.Zombie.LeaderBonus = r.Float64()*leaderChanceSpread + leaderChanceBase
		m.Zombie.LeaderHealth = r.Float64()*leaderHealthSpread + leaderHealthBase
		m.MaxHealth *= 1 + m.Zombie.LeaderHealth
		if !conversion {
			m.SetMetadataHealth(m.MaxHealth)
		}
		m.CanBreakDoors = true
	}
}

func (m *Mob) rollBreakDoors(dice Dice, special float32) {
	m.CanBreakDoors = dice.NextFloat() < special*breakDoorOdds
}

func (m *Mob) ReinforcementChance() float64 {
	if m.attrs != nil && m.attrs.Has(registry.AttributeSpawnReinforcements) {
		return math.Min(1, math.Max(0, m.attrs.Value(registry.AttributeSpawnReinforcements)))
	}
	z := &m.Zombie
	return math.Min(1, math.Max(0, z.ReinforceBase+z.LeaderBonus+z.Charge))
}

func (m *Mob) SetReinforcementBase(v float64) {
	m.Zombie.ReinforceBase = v
	if m.attrs != nil && m.is(TypeZombie) {
		m.attrs.SetBase(registry.AttributeSpawnReinforcements, v)
	}
}

func (m *Mob) SetKnockbackResistance(v float64) {
	m.Zombie.KnockbackResist = v
	m.syncZombieTraits(m.attrs)
}

func (m *Mob) KnockbackResistance() float64 {
	if m.attrs != nil {
		return math.Max(-2, math.Min(1, m.attrs.Value(registry.AttributeKnockbackResistance)))
	}
	if m.Type == TypeSulfurCube {
		return m.sulfurProf().knockbackResist
	}
	gear := rules.EquipmentAttributeValue(m.EnchEquipment(), registry.AttributeKnockbackResistance)
	return math.Max(-2, math.Min(1, m.defaultAttribute(registry.AttributeKnockbackResistance)+m.Zombie.KnockbackResist+gear))
}

func (m *Mob) noteReinforcement(attacker int32) {
	if m.Zombie.callFor != 0 || !m.is(TypeZombie) {
		return
	}
	target := m.TargetID
	if target == 0 {
		target = attacker
	}
	m.Zombie.callFor = target
}

func (m *Mob) reinforcementStep(w World, events []MobEvent) []MobEvent {
	target := m.Zombie.callFor
	if target == 0 {
		return events
	}
	m.Zombie.callFor = 0
	if w.Difficulty() != rules.DifficultyHard || float64(m.Rand.Float32()) >= m.ReinforcementChance() {
		return events
	}
	return append(events, MobEvent{Mob: m, Kind: MobCalledReinforcement, Target: target, Seed: m.Rand.Int63()})
}

func (m *Mob) ChargeReinforcement() {
	m.Zombie.Charge -= reinforceCallerCharge
	m.syncCharge(m.attrs)
}

func (m *Mob) AsReinforcement(target int32) {
	m.SetMetadataTargetID(target)
	m.Zombie.Charge -= calleeCharge
	m.syncCharge(m.attrs)
}

func ReinforcementSpawnArea(t MobType, x, y, z int32) AABB {
	k := kindOf(t)
	hw := k.width / 2
	r := float64(ReinforcementRangeMax)
	return NewAABB(
		float64(x)-r-hw, float64(y)-r, float64(z)-r-hw,
		float64(x)+r+hw, float64(y)+r+k.height, float64(z)+r+hw,
	)
}

func ReinforcementSite(w SpawnWorld, rng *rand.Rand, t MobType, x, y, z int32, players []SpawnPlayer, bodies *SpawnBodies) (sx, sy, sz int32, ok bool) {
	offset := func() int32 {
		return (ReinforcementRangeMin + rng.Int31n(ReinforcementRangeMax-ReinforcementRangeMin+1)) * (rng.Int31n(3) - 1)
	}
	for range ReinforcementAttempts {
		xt, yt, zt := x+offset(), y+offset(), z+offset()
		if !validSpawnPositionAt(w, GoDice{rng}, t, float64(xt), float64(yt), float64(zt), 0, CategoryMonster) {
			continue
		}
		if playerNear(players, xt, yt, zt, 7) || !validPositionAt(w, t, float64(xt), float64(yt), float64(zt), 0, bodies) {
			continue
		}
		return xt, yt, zt, true
	}
	return 0, 0, 0, false
}

func playerNear(players []SpawnPlayer, x, y, z int32, radius float64) bool {
	for i := range players {
		p := &players[i]
		if p.Spectator || p.Dead {
			continue
		}
		if Dist2(p.X, p.Y, p.Z, float64(x), float64(y), float64(z)) < radius*radius {
			return true
		}
	}
	return false
}
