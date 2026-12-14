package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const (
	wolfRepairFraction = 0.125
	wolfWhineHealth    = 20
)

var wolfCrackFractions = [3]float32{0.95, 0.69, 0.32}

func (m *Mob) WearsWolfArmor() bool {
	return !m.Body.Empty() && registry.Item(m.Body.ItemID) == registry.ItemWolfArmor
}

func (m *Mob) WearsBodyArmor() bool {
	return !m.Body.Empty() && m.CanUseSlot("body") && m.Wears("body", m.Body)
}

func (m *Mob) EquipWolfArmor(stack protocol.ItemStack, owner bool) bool {
	if !owner || m.IsBaby() || m.WearsBodyArmor() || !m.CanUseSlot("body") || !m.Wears("body", stack) {
		return false
	}
	stack.Count = 1
	m.SetEquipment(6, stack)
	m.BodyDropChance = guaranteedDropChance
	return true
}

func (m *Mob) RepairWolfArmor(item int32, owner bool) bool {
	if !m.Tamable.SittingPose || !m.WearsBodyArmor() || !owner || !registry.StackDamageable(m.Body) || m.Body.Damage <= 0 ||
		!registry.StackRepairs(m.Body, item) {
		return false
	}
	maxDamage := registry.StackMaxDamage(m.Body)
	unit := int32(float32(maxDamage) * wolfRepairFraction)
	stack := m.Body
	stack.Damage = max(0, registry.ClampDamage(stack.Damage, maxDamage)-unit)
	m.SetEquipment(6, stack)
	return true
}

func armorCrackLevel(s protocol.ItemStack) int {
	limit := registry.StackMaxDamage(s)
	if s.Empty() || limit <= 0 {
		return 0
	}
	fraction := float32(limit-s.Damage) / float32(limit)
	switch {
	case fraction < wolfCrackFractions[2]:
		return 3
	case fraction < wolfCrackFractions[1]:
		return 2
	case fraction < wolfCrackFractions[0]:
		return 1
	}
	return 0
}

func (m *Mob) wolfArmorTakes(amount float64, damageType registry.DamageType) bool {
	if m.Type != TypeWolf || !m.WearsWolfArmor() {
		return false
	}
	absorbs := !damageType.InTag(registry.DamageTypeTagIDBypassesWolfArmor)
	if !absorbs && damageType.InTag(registry.DamageTypeTagIDBypassesArmor) {
		return false
	}
	wear := int32(math.Ceil(amount))
	if !absorbs {
		wear = int32(max(1, float32(amount)/4))
	}
	before := armorCrackLevel(m.Body)
	worn, broke := rules.Wear(m.Body, rules.ProcessDurabilityChange(m.Body, wear, m.Rand))
	m.SetEquipment(6, worn)
	m.armorCracked = m.armorCracked || armorCrackLevel(worn) != before
	m.armorBroke = m.armorBroke || broke
	return absorbs
}

func (m *Mob) wolfArmorStep(events []MobEvent) []MobEvent {
	if m.armorCracked {
		events = append(events, MobEvent{Mob: m, Kind: MobWolfArmorCracked})
	}
	if m.armorBroke {
		events = append(events, MobEvent{Mob: m, Kind: MobWolfArmorBroke})
	}
	m.armorCracked, m.armorBroke = false, false
	return events
}

func (m *Mob) wolfSounds() MobSounds {
	p := m.variantSounds()
	s := MobSounds{Ambient: p.Ambient, Hurt: p.Hurt, Death: p.Death, Step: p.Step}
	if m.WearsWolfArmor() && !m.lastDamageType.InTag(registry.DamageTypeTagIDBypassesWolfArmor) {
		s.Hurt = registry.SoundItemWolfArmorDamage
	}
	return s
}

func (m *Mob) wolfAmbient() registry.Sound {
	p := m.variantSounds()
	if m.Angry() {
		return p.Growl
	}
	if m.Rand.Intn(3) == 0 {
		if m.Tamable.Tame && m.Health < wolfWhineHealth {
			return p.Whine
		}
		return p.Pant
	}
	return p.Ambient
}

type begGoal struct {
	m        *Mob
	player   int32
	lookTime int
}

const begRange = 8.0

func begInteresting(p *Player) bool {
	for _, s := range [2]protocol.ItemStack{p.HeldItem, p.OffHandItem} {
		if !s.Empty() && (registry.Item(s.ItemID) == registry.ItemBone || IsWolfFood(s.ItemID)) {
			return true
		}
	}
	return false
}

func (g *begGoal) CanStart(t *tickView) bool {
	p := g.m.nearestPlayerWithin(t, begRange, true)
	if p == nil || !begInteresting(p) {
		return false
	}
	g.player = p.EntityID
	return true
}

func (g *begGoal) ShouldContinue(t *tickView) bool {
	p := t.playerByID(g.player)
	return p != nil && !p.Dead && g.m.distanceToPlayer(p) <= begRange && g.lookTime > 0 && begInteresting(p)
}

func (g *begGoal) Start(*tickView) {
	g.m.SetMetadataBegging(true)
	g.lookTime = reducedTickDelay(40 + g.m.Rand.Intn(40))
}

func (g *begGoal) Stop(*tickView) { g.m.SetMetadataBegging(false) }

func (g *begGoal) Tick(t *tickView) {
	g.lookTime--
	if p := t.playerByID(g.player); p != nil {
		dx, dz := p.X-g.m.X, p.Z-g.m.Z
		g.m.HeadYaw = float32(yawToward(dx, dz))
		g.m.Pitch = float32(pitchToward(dx, p.Y+p.eyeHeight()-(g.m.Y+g.m.BbHeight()*0.85), dz))
	}
}
