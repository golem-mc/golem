package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type LivingEffects struct {
	effects  effect.Set
	revision uint64
	// Absorption is the extra hearts spent before health.
	Absorption float64
	ambience   bool
}

const (
	mobEffectAbsorption    = registry.MobEffectAbsorption
	mobEffectPoison        = registry.MobEffectPoison
	mobEffectWither        = registry.MobEffectWither
	mobEffectRegeneration  = registry.MobEffectRegeneration
	mobEffectInstantHealth = registry.MobEffectInstantHealth
	mobEffectInstantDamage = registry.MobEffectInstantDamage
	mobEffectSpeed         = registry.MobEffectSpeed
	mobEffectSlowness      = registry.MobEffectSlowness
	mobEffectStrength      = registry.MobEffectStrength
	mobEffectWeakness      = registry.MobEffectWeakness
)

func (m *Mob) effectSpeed(speed float64) float64 {
	return math.Max(0, speed*m.effectFactor())
}

func (m *Mob) effectFactor() float64 {
	f := 1.0
	if amp, ok := m.effects.Amplifier(mobEffectSpeed); ok {
		f *= 1 + 0.2*float64(amp+1)
	}
	if amp, ok := m.effects.Amplifier(mobEffectSlowness); ok {
		f *= 1 + -0.15*float64(amp+1)
	}
	return f
}

func (m *Mob) effectLevel(id int32) int {
	if amp, ok := m.effects.Amplifier(id); ok {
		return int(amp) + 1
	}
	return 0
}

func (m *Mob) effectAttackDamage(damage float64) float64 {
	if amp, ok := m.effects.Amplifier(mobEffectStrength); ok {
		damage += 3 * float64(amp+1)
	}
	if amp, ok := m.effects.Amplifier(mobEffectWeakness); ok {
		damage -= 4 * float64(amp+1)
	}
	return math.Max(0, damage)
}

func (m *Mob) effectsStep(events []MobEvent) []MobEvent {
	events = m.totemEvents(events)
	changes := m.effects.Tick(int32(m.Age), func(in *effect.Instance) bool {
		return m.applyEffectTick(in, &events)
	})
	for _, ch := range changes {
		events = append(events, MobEvent{Mob: m, Kind: MobEffectChanged, EffectChange: ch})
	}
	if len(changes) > 0 {
		m.effectsChanged()
		for _, ch := range changes {
			if !ch.DurationOnly {
				m.effectChanged(ch, false)
			}
		}
		m.clampAbsorption()
	}
	return events
}

func (m *Mob) applyEffectTick(in *effect.Instance, events *[]MobEvent) bool {
	return applyLivingEffect(in, m.typeID(), m.Health, m.healthCap(), m.Absorption, m.heal, func(amount float64, typ registry.DamageType) { m.effectBite(events, typ, amount) })
}

func applyLivingEffect(in *effect.Instance, typ int32, health, cap, absorption float64, heal func(float64), hurt func(float64, registry.DamageType)) bool {
	switch in.ID {
	case mobEffectPoison:
		if health > 1 {
			hurt(1, rules.DamageTypeMagic)
		}
	case mobEffectWither:
		hurt(1, rules.DamageTypeWither)
	case mobEffectRegeneration:
		if health < cap {
			heal(1)
		}
	case mobEffectInstantHealth, mobEffectInstantDamage:
		amount, harmful := rules.InstantEffect(typ, in.ID, in.Amplifier, 1)
		if harmful {
			hurt(amount, rules.DamageTypeMagic)
		} else {
			heal(amount)
		}
	case mobEffectAbsorption:
		return absorption > 0
	}
	return true
}

func (m *Mob) effectBite(events *[]MobEvent, damageType registry.DamageType, amount float64) {
	hurt := m.plainHurt(amount, damageType, false)
	if !hurt.BodyHurt {
		return
	}
	m.noteLastDamage(damageType)
	if !hurt.Softened {
		*events = append(*events, MobEvent{Mob: m, Kind: MobBurned, DamageType: damageType})
	}
}

func (m *Mob) Heal(amount float64) { m.heal(amount) }

func (m *Mob) heal(amount float64) {
	if m.Health > 0 {
		m.SetMetadataHealth(math.Min(m.healthCap(), m.Health+amount))
	}
}

func (m *Mob) typeID() int32 {
	id, _ := m.typeIDOK()
	return id
}

func (m *Mob) TypeID() int32 { return m.typeID() }

func (m *Mob) AddEffect(in effect.Instance) (effect.Change, bool) {
	if m.Type == TypeWither || m.Type == TypeEnderDragon || !rules.CanBeAffected(m.typeID(), in.ID) {
		m.EffectCause = effect.CauseOther
		return effect.Change{}, false
	}
	cause := m.takeEffectCause()
	if m.EffectGate != nil && m.EffectGate.Listening() {
		old, had := m.effects.Get(in.ID)
		var oldp *effect.Instance
		if had {
			oldp = &old
		}
		edited, ok := m.askEffect(oldp, &in, cause)
		if !ok {
			return effect.Change{}, false
		}
		in = edited
	}
	change, ok := m.LivingEffects.AddEffect(in)
	if ok {
		m.effectChanged(change, true)
	}
	return change, ok
}

func (m *Mob) effectChanged(ch effect.Change, mayBuild bool) {
	if !rules.HasEffectModifier(ch.Instance.ID) {
		return
	}
	if m.attrs == nil {
		if !mayBuild || ch.Kind == effect.Removed {
			return
		}
		m.SetAttributes(m.BuildAttributes(nbt.List{}))
	}
	rules.ApplyEffectChange(m.attrs, ch)
	if cap := m.healthCap(); m.Health > cap {
		m.SetMetadataHealth(cap)
	}
}

// AddEffect gives a living body an effect after its type immunity check.
func (m *LivingEffects) AddEffect(in effect.Instance) (effect.Change, bool) {
	change, changed := m.effects.Add(in)
	if changed {
		m.effectsChanged()
	}
	if in.ID == mobEffectAbsorption {
		m.Absorption = math.Max(m.Absorption, float64(4*(1+in.Amplifier)))
	}
	m.clampAbsorption()
	return change, changed
}

func (m *LivingEffects) clampAbsorption() {
	m.Absorption = math.Max(0, math.Min(m.Absorption, rules.MaxAbsorption(&m.effects)))
}

func (m *LivingEffects) absorb(damage float64) float64 {
	left := math.Max(damage-m.Absorption, 0)
	m.Absorption = math.Max(0, m.Absorption-(damage-left))
	return left
}

func (m *LivingEffects) RemoveEffect(id int32) (effect.Change, bool) {
	change, ok := m.effects.Remove(id)
	if ok {
		m.effectsChanged()
	}
	m.clampAbsorption()
	return change, ok
}

func (m *LivingEffects) ClearEffects() []effect.Change {
	changes := m.effects.Clear()
	if len(changes) > 0 {
		m.effectsChanged()
	}
	m.clampAbsorption()
	return changes
}

func (m *LivingEffects) AllEffects() []effect.Instance {
	return m.effects.All()
}

func (m *LivingEffects) RestoreEffects(e effect.Set) {
	m.effects = e
	m.effectsChanged()
}

func (m *LivingEffects) effectsChanged() {
	m.ambience = m.effects.ParticleAmbience(m.ambience)
	m.revision++
}

func (m *Mob) InheritEffects(old *Mob) {
	cloned := old.effects.Clone()
	for _, in := range cloned.All() {
		m.AddEffect(in)
	}
	m.Absorption = old.Absorption
	m.clampAbsorption()
}

func (m *Mob) HurtByInstantMagic(amount, fromX, fromZ float64, owner HurtSource, thrown bool) HurtResult {
	if m.Dead || m.InvulnerableTo(rules.DamageTypeIndirectMagic, owner.Creative) {
		return HurtResult{}
	}
	if thrown {
		m.repeatedlyTryToTeleport()
		if m.Type == TypeEnderman {
			return HurtResult{}
		}
	}
	hurt := m.hurtVia(amount, rules.DamageTypeIndirectMagic, owner, uuid.Nil, fromX-m.X, fromZ-m.Z, nil)
	if owner.ID == 0 && !thrown {
		m.endermanHurtRoll(rules.DamageTypeIndirectMagic, owner.Creative)
	}
	return hurt
}

func (m *LivingEffects) EffectRevision() uint64 { return m.revision }

func (m *LivingEffects) EffectAmbience() bool { return m.ambience }

func (m *LivingEffects) HasEffect(id int32) bool { _, ok := m.effects.Amplifier(id); return ok }

func (m *LivingEffects) travelEffects(fallDistance *float64) (slowFalling bool, lift float64, levitating bool) {
	slowFalling = m.HasEffect(registry.MobEffectSlowFalling)
	amplifier, levitating := m.effects.Amplifier(registry.MobEffectLevitation)
	if levitating {
		lift = rules.LevitationTarget(amplifier)
	}
	if slowFalling || levitating {
		*fallDistance = 0
	}
	return slowFalling, lift, levitating
}
