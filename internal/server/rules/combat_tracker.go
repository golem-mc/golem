package rules

import (
	"reflect"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

const (
	resetDamageTicks = 100
	resetCombatTicks = 300
)

const fallSignificantDistance = 5

const killCreditTicks = 100

type FallLocation string

const (
	FallLocationGeneric       FallLocation = "generic"
	FallLocationLadder        FallLocation = "ladder"
	FallLocationVines         FallLocation = "vines"
	FallLocationWeepingVines  FallLocation = "weeping_vines"
	FallLocationTwistingVines FallLocation = "twisting_vines"
	FallLocationScaffolding   FallLocation = "scaffolding"
	FallLocationOtherClimb    FallLocation = "other_climbable"
	FallLocationWater         FallLocation = "water"
)

func BlockFallLocation(state uint16) FallLocation {
	block := registry.BlockOf(state)
	switch block {
	case registry.BlockLadder:
		return FallLocationLadder
	case registry.BlockVine:
		return FallLocationVines
	case registry.BlockWeepingVines, registry.BlockWeepingVinesPlant:
		return FallLocationWeepingVines
	case registry.BlockTwistingVines, registry.BlockTwistingVinesPlant:
		return FallLocationTwistingVines
	case registry.BlockScaffolding:
		return FallLocationScaffolding
	}
	if block.InGroup(registry.GroupTrapdoor) {
		return FallLocationLadder
	}
	return FallLocationOtherClimb
}

type CombatEntry struct {
	DamageType registry.DamageType

	Attacker *Killer

	DirectOnly bool

	AttackerID   int32
	Damage       float64
	FallDistance float64
	Location     FallLocation

	Tick int
}

type CombatTracker struct {
	entries        []CombatEntry
	lastDamageTick int
	inCombat       bool
	takingDamage   bool
}

func (t *CombatTracker) Record(tick int, entry CombatEntry) {
	t.recheck(tick)
	entry.Tick = tick
	t.entries = append(t.entries, entry)
	t.lastDamageTick = tick
	t.takingDamage = true
	if !t.inCombat && entry.Attacker != nil && !entry.DirectOnly {
		t.inCombat = true
	}
}

func (t *CombatTracker) Clear() {
	*t = CombatTracker{}
}

func (t *CombatTracker) WithAttackers(name func(attackerID int32) *Killer) CombatTracker {
	c := *t
	c.entries = slices.Clone(t.entries)
	for i := range c.entries {
		if id := c.entries[i].AttackerID; id != 0 {
			c.entries[i].Attacker = name(id)
		}
	}
	return c
}

func (t *CombatTracker) Attackers(tick int) []int32 {
	t.recheck(tick)
	var ids []int32
	for _, v := range t.entries {
		if id := v.AttackerID; id != 0 {
			ids = append(ids, id)
		}
	}
	return ids
}

func (t *CombatTracker) KillCredit(tick int, player *Killer, remembered bool, alive func(attackerID int32) bool) *CombatEntry {
	t.recheck(tick)
	credit := func(e *CombatEntry) *CombatEntry {
		if tick-e.Tick <= killCreditTicks && (alive == nil || alive(e.AttackerID)) {
			return e
		}
		return nil
	}
	if player != nil {
		return &CombatEntry{Attacker: player}
	}
	if remembered {
		return nil
	}

	for i := len(t.entries) - 1; i >= 0; i-- {
		if e := &t.entries[i]; e.Attacker != nil && !e.DirectOnly && !e.DamageType.InTag(registry.DamageTypeTagIDNoAnger) {
			return credit(e)
		}
	}
	return nil
}

func (t *CombatTracker) recheck(tick int) {
	reset := resetDamageTicks
	if t.inCombat {
		reset = resetCombatTicks
	}
	if t.takingDamage && tick-t.lastDamageTick > reset {
		t.Clear()
	}
}

func isFallVariantType(damageType registry.DamageType) bool {
	return damageType.Info().DeathMessage == registry.DeathMessageFallVariants
}

func isFallTagType(damageType registry.DamageType) bool {
	return isFallVariantType(damageType) || damageType == DamageTypeStalagmite
}

func (t *CombatTracker) mostSignificantFall() *CombatEntry {
	var result, alternative *CombatEntry
	var altDamage, bestFall float64
	for i := range t.entries {
		entry := &t.entries[i]
		if isFallTagType(entry.DamageType) && entry.FallDistance > 0 &&
			(result == nil || entry.FallDistance > bestFall) {
			result = entry
			if i > 0 {
				result = &t.entries[i-1]
			}
			bestFall = entry.FallDistance
		}
		if entry.Location == "" || alternative != nil && entry.Damage <= altDamage {
			continue
		}
		alternative = entry
		altDamage = entry.Damage
	}
	if bestFall > fallSignificantDistance && result != nil {
		return result
	}
	if altDamage > fallSignificantDistance && alternative != nil {
		return alternative
	}
	return nil
}

func (t *CombatTracker) DeathMessage(victim protocol.Text) protocol.Text {
	tick := 0
	if len(t.entries) > 0 {
		tick = t.entries[len(t.entries)-1].Tick
	}
	return t.DeathMessageAlive(victim, tick, nil, false, nil)
}

func (t *CombatTracker) DeathMessageAlive(victim protocol.Text, tick int, player *Killer, remembered bool, alive func(attackerID int32) bool) protocol.Text {
	if len(t.entries) == 0 {
		return protocol.Text{Translate: "death.attack.generic", With: []protocol.Text{victim}}
	}
	last := t.entries[len(t.entries)-1]
	if isFallVariantType(last.DamageType) {
		if knockOff := t.mostSignificantFall(); knockOff != nil {
			killer := last.Attacker
			if last.DirectOnly {
				killer = nil
			}
			return fallMessage(*knockOff, killer, victim)
		}
	}
	if last.Attacker == nil && last.DamageType.Info().DeathMessage != registry.DeathMessageIntentionalGameDesign {

		if credit := t.KillCredit(tick, player, remembered, alive); credit != nil {
			return KillCreditMessage(last.DamageType, victim, credit.Attacker)
		}
	}
	if isFallVariantType(last.DamageType) {

		return namedDeath("death.attack.fall", victim, last.Attacker)
	}
	return DeathMessage(last.DamageType, victim, last.Attacker)
}

func fallMessage(knockOff CombatEntry, killer *Killer, victim protocol.Text) protocol.Text {
	if isFallTagType(knockOff.DamageType) {
		location := knockOff.Location
		if location == "" {
			location = FallLocationGeneric
		}
		return protocol.Text{Translate: "death.fell.accident." + string(location), With: []protocol.Text{victim}}
	}
	attacker := knockOff.Attacker
	if knockOff.DirectOnly {
		attacker = nil
	}
	if attacker != nil && (killer == nil || !reflect.DeepEqual(attacker.Name, killer.Name)) {
		return assistedFall(victim, attacker, "death.fell.assist")
	}
	if killer != nil {
		return assistedFall(victim, killer, "death.fell.finish")
	}
	return protocol.Text{Translate: "death.fell.killer", With: []protocol.Text{victim}}
}

func assistedFall(victim protocol.Text, by *Killer, key string) protocol.Text {
	if item, ok := by.weaponText(); ok {
		return protocol.Text{Translate: key + ".item", With: []protocol.Text{victim, by.Name, item}}
	}
	return protocol.Text{Translate: key, With: []protocol.Text{victim, by.Name}}
}
