package entity

import (
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

type witchState struct {
	drinking     bool
	usingTime    int
	healCooldown int
}

const (
	witchDrinkTicks      = 32
	witchDrinkSpeed      = -0.25
	witchSwiftnessRange2 = 121.0
	witchSparkleChance   = 7.5e-4
	witchAttackInterval  = 60
	witchAttackRadius    = 10.0
	witchSeeTicks        = 5

	witchNearThrow      = 2.0
	witchNearPower      = 0.45
	witchFarPower       = 0.75
	witchInaccuracy     = 8.0
	witchAimBelowEyes   = 1.1
	witchAimLiftPerDist = 0.2
	witchSlowRange      = 8.0
	witchWeakRange      = 3.0
	witchPoisonHealth   = 8.0
	witchHealCooldown   = 200
	witchHealingHealth  = 4.0
)

const (
	mobEffectWaterBreathing = registry.MobEffectWaterBreathing
	mobEffectFireResistance = registry.MobEffectFireResistance
)

func (m *Mob) hasEffect(id int32) bool {
	_, ok := m.effects.Get(id)
	return ok
}

func (m *Mob) DrinkingPotion() bool { return m.Type == TypeWitch && m.witch.drinking }

var witchRaiderKinds = slices.DeleteFunc(slices.Clone(raiderKinds), func(kind MobType) bool { return kind == TypeWitch })

func witchGoals(m *Mob) []Goal {
	return withRaidGoals(m, []Goal{
		newFloatGoal(m),
		&hurtByGoal{m: m, priority: 1, ignore: isRaiderType},
		&witchAttackGoal{m: m},
		&randomStroll{m: m, priority: 2},
		&mobTargetGoal{m: m, priority: 2, eager: true, kinds: witchRaiderKinds,
			gate:    func() bool { return m.witch.healCooldown <= 0 && m.Rand.Intn(2) == 0 && m.InRaid },
			started: func() { m.witch.healCooldown = reducedTickDelay(witchHealCooldown) },
		},
		&nearestTargetGoal{m: m, priority: 3, refuse: func() bool { return m.witch.healCooldown > 0 }},
		&lookAtPlayer{m: m, priority: 3},
		&randomLookAround{m: m, priority: 3},
	})
}

func witchEye(p *Player) float64 {
	if p.Sneaking {
		return p.Y + 1.27
	}
	return p.Y + p.eyeHeight()
}

type witchAttackGoal struct {
	m          *Mob
	attackTime int
	seeTime    int
}

func (g *witchAttackGoal) Priority() int    { return 2 }
func (g *witchAttackGoal) Flags() GoalFlags { return GoalMove | GoalLook }

func (g *witchAttackGoal) CanStart(t *tickView) bool {
	return g.m.TargetID != 0 && g.m.targetIn(t) != nil
}

func (g *witchAttackGoal) Start(*tickView) { g.attackTime = -1 }

func (g *witchAttackGoal) ShouldContinue(t *tickView) bool {
	return g.CanStart(t) || g.m.targetIn(t) != nil && len(g.m.navOf().nav.path) > 0
}

func (g *witchAttackGoal) Stop(*tickView) {
	g.seeTime = 0
	g.attackTime = -1
}

func (g *witchAttackGoal) RequiresEveryTick() bool { return true }

func (g *witchAttackGoal) Tick(t *tickView) {
	g.tick(t, witchAttackInterval, g.m.witchThrow)
}

func (g *witchAttackGoal) tick(t *tickView, interval int, shoot func(*tickView, *Player)) {
	m := g.m
	p := m.targetIn(t)
	if p == nil {
		return
	}
	dx, dy, dz := p.X-m.X, p.Y-m.Y, p.Z-m.Z
	distSq := dx*dx + dy*dy + dz*dz
	seen := m.seesTarget(t.w, p)
	if seen {
		g.seeTime++
	} else {
		g.seeTime = 0
	}
	if distSq > witchAttackRadius*witchAttackRadius || g.seeTime < witchSeeTicks {
		m.seekTo(t.w, p.X, p.Y, p.Z, 1.0, navReach)
	} else {
		m.stopSeeking()
	}
	if dx != 0 || dz != 0 {
		m.HeadYaw = turnToward(m.HeadYaw, float32(yawToward(dx, dz)), headTurnSpeed)
	}
	m.Pitch = turnToward(m.Pitch, float32(pitchToward(dx, witchEye(p)-(m.Y+m.eyeHeight()), dz)), headTurnSpeed)

	g.attackTime--
	if g.attackTime == 0 {
		if !seen {
			return
		}
		shoot(t, p)
		g.attackTime = interval
	} else if g.attackTime < 0 {
		g.attackTime = interval
	}
}

func witchPotionFor(p *Player, dist float64, roll float32) string {
	switch {
	case dist >= witchSlowRange && !p.Slowed:
		return "minecraft:slowness"
	case p.Health >= witchPoisonHealth && !p.Poisoned:
		return "minecraft:poison"
	case dist <= witchWeakRange && !p.Weakened && roll < 0.25:
		return "minecraft:weakness"
	}
	return "minecraft:harming"
}

func (m *Mob) witchThrow(t *tickView, p *Player) {
	if m.witch.drinking {
		return
	}
	xd := p.X + p.VX - m.X
	yd := witchEye(p) - float64(float32(witchAimBelowEyes)) - m.Y
	zd := p.Z + p.VZ - m.Z
	dist := math.Sqrt(xd*xd + zd*zd)
	var potion string
	if o := t.mobByID(p.EntityID); o != nil && isRaiderType(o.Type) {
		potion = "minecraft:regeneration"
		if o.Health <= witchHealingHealth {
			potion = "minecraft:healing"
		}
		m.SetMetadataTargetID(0)
	} else {
		potion = witchPotionFor(p, dist, float32(m.Rand.Float64()))
	}
	power := witchFarPower
	if dist <= witchNearThrow {
		power = witchNearPower
	}
	vx, vy, vz := ShootVelocity(xd, yd+dist*witchAimLiftPerDist, zd, float64(float32(power)), witchInaccuracy, m.Rand)
	t.events = append(t.events, MobEvent{
		Mob: m, Kind: MobThrewPotion, Potion: potion,
		X: m.X, Y: m.Y + m.eyeHeight() - ThrownSpawnBelow, Z: m.Z,
		VX: vx, VY: vy, VZ: vz,
		Pitch: float32(0.8 + m.Rand.Float64()*0.4),
	})
}

func (m *Mob) witchStep(w World, players []Player, others []*Mob, events []MobEvent) []MobEvent {
	if m.Dead {
		return events
	}
	m.witch.healCooldown--
	if m.witch.drinking {
		due := m.witch.usingTime <= 0
		m.witch.usingTime--
		if due {
			events = m.witchFinishDrink(events)
		}
	} else if potion := m.witchPickPotion(&tickView{w: w, players: players, others: others}); potion != "" {
		var stack protocol.ItemStack
		stack.ItemID, stack.Count = int32(registry.ItemPotion), 1
		stack.SetPotion(registry.MustPotion(potion))
		m.SetEquipment(protocol.EquipMainHand, stack)
		m.witch.usingTime = witchDrinkTicks
		m.SetMetadataWitchDrinking(true)
		events = append(events, MobEvent{Mob: m, Kind: MobWitchDrank, Pitch: float32(0.8 + m.Rand.Float64()*0.4)})
	}
	if float64(float32(m.Rand.Float64())) < witchSparkleChance {
		events = append(events, MobEvent{Mob: m, Kind: MobWitchSparkled})
	}
	return events
}

func (m *Mob) witchPickPotion(t *tickView) string {
	roll := func() float32 { return float32(m.Rand.Float64()) }
	fireDamage := m.lastDamageSource() != 0 && m.lastDamageSource().InTag(registry.DamageTypeTagIDIsFire)
	switch {
	case roll() < 0.15 && m.waterFluid.eyesIn && !m.hasEffect(mobEffectWaterBreathing):
		return "minecraft:water_breathing"
	case roll() < 0.15 && (m.OnFire() || fireDamage) && !m.hasEffect(mobEffectFireResistance):
		return "minecraft:fire_resistance"
	case roll() < 0.05 && m.Health < m.healthCap():
		return "minecraft:healing"
	case roll() < 0.5:
		if p := m.targetIn(t); m.TargetID != 0 && p != nil && !m.hasEffect(mobEffectSpeed) &&
			Dist2(p.X, p.Y, p.Z, m.X, m.Y, m.Z) > witchSwiftnessRange2 {
			return "minecraft:swiftness"
		}
	}
	return ""
}

func (m *Mob) witchFinishDrink(events []MobEvent) []MobEvent {
	m.SetMetadataWitchDrinking(false)
	stack := m.MainHand
	m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{})
	if stack.ItemID == int32(registry.ItemPotion) {
		events = m.drinkPotion(stack, events)
	}
	return append(events, MobEvent{Mob: m, Kind: MobWitchDrankUp})
}

func (m *Mob) drinkPotion(stack protocol.ItemStack, events []MobEvent) []MobEvent {
	contents, ok := stack.PotionContentsOf()
	if !ok {
		return events
	}
	for _, in := range rules.PotionInstances(contents) {
		if change, ok := m.AddEffect(rules.ScaledDuration(in, stack.PotionDurationScaleOf())); ok {
			events = append(events, MobEvent{Mob: m, Kind: MobEffectChanged, EffectChange: change})
		}
	}
	return events
}

const witchMagicFactor = float64(float32(0.15))

func (m *Mob) OwnsHarming(in effect.Instance, throwerID int32) bool {
	return m.Type == TypeWitch && in.ID == mobEffectInstantDamage && throwerID == m.ID
}
