package entity

import (
	"slices"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const (
	LocatedMoved  int32 = 1 << 8
	LocatedLanded int32 = 1 << 9
	LocatedTick   int32 = 1 << 10
)

func ApplyLocatedMods(a *player.Attributes, apply, remove []rules.LocatedAction) {
	for _, act := range remove {
		if m, ok := act.LocatedAttributeModifier(); ok {
			a.RemoveModifier(m.Attribute, m.ID)
		}
	}
	for _, act := range apply {
		if m, ok := act.LocatedAttributeModifier(); ok && act.Became && a.Has(m.Attribute) {
			a.RemoveModifier(m.Attribute, m.ID)
			a.AddModifier(m.Attribute, player.Modifier{ID: m.ID, Amount: m.Amount, Operation: m.Operation})
		}
	}
}

func (m *Mob) Located() *rules.LocatedState { return &m.loc }

func (m *Mob) packLocatedStep(events []MobEvent) []MobEvent {
	revisionMoved := !m.locChecked || m.locRevision != m.EquipmentRevision
	var mask int32
	if revisionMoved {
		for i, p := range m.EnchEquipment() {
			if !p.Stack.Equal(m.locPieces[i]) {
				mask |= 1 << i
			}
			m.locPieces[i] = p.Stack
		}
		m.locChecked, m.locRevision = true, m.EquipmentRevision
	}
	if gen := registry.EnchantmentGeneration(); revisionMoved || gen != m.locGen {
		m.locGen = gen
		m.locEnchanted = rules.HasLocated(m.MainHand) || rules.HasLocated(m.OffHand) ||
			rules.HasLocated(m.Body) || rules.HasLocated(m.SaddleSlot()) || slices.ContainsFunc(m.Worn[:], rules.HasLocated)
	}
	if !m.locEnchanted && m.loc.Empty() {
		m.locSeen = false
		return events
	}
	cell := [3]int32{rules.BlockOf(m.X), rules.BlockOf(m.Y), rules.BlockOf(m.Z)}
	if !m.locSeen || m.locCell != cell {
		mask |= LocatedMoved
	}
	m.locCell, m.locSeen = cell, true
	return append(events, MobEvent{Mob: m, Kind: MobPackLocated, X: m.X, Y: m.Y, Z: m.Z, Level: mask})
}

// Check landing during travel because baseTick runs before fall distance is spent.
func (m *Mob) locatedLanding(events []MobEvent, fell float64) []MobEvent {
	if fell <= 0 || !m.locEnchanted && m.loc.Empty() {
		return events
	}
	return append(events, MobEvent{Mob: m, Kind: MobPackLocated, X: m.X, Y: m.Y, Z: m.Z, Level: LocatedMoved | LocatedLanded})
}
