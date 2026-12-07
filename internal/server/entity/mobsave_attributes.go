package entity

import (
	"slices"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const (
	attrArmor           = "minecraft:armor"
	attrMaxHealth       = "minecraft:max_health"
	attrReinforcements  = "minecraft:spawn_reinforcements"
	attrKnockbackResist = "minecraft:knockback_resistance"
	attrFollowRange     = "minecraft:follow_range"

	modLeaderBonus    = "minecraft:leader_zombie_bonus"
	modCallerCharge   = "minecraft:reinforcement_caller_charge"
	modCalleeCharge   = "minecraft:reinforcement_callee_charge"
	modRandomSpawn    = "minecraft:random_spawn_bonus"
	modZombieSpawn    = "minecraft:zombie_random_spawn_bonus"
	opAddValue        = "add_value"
	opAddMultiplyTot  = "add_multiplied_total"
	opAddMultiplyBase = "add_multiplied_base"
)

func zombieModelled(name string, c nbt.Compound, m *Mob) bool {
	switch name {
	case attrReinforcements:
		return true
	case attrKnockbackResist:
		return onlyOwnedMods(c, 0, modRandomSpawn)
	case attrFollowRange:
		return onlyOwnedMods(c, m.BaseFollowRange(), modRandomSpawn, modZombieSpawn)
	}
	return false
}

func wolfTamingBase(m *Mob, c nbt.Compound) bool {
	if mods, ok := nbt.Get[nbt.List](c, "modifiers"); ok && len(mods.Items) > 0 {
		return false
	}
	return !m.Tamable.Tame || nbt.DoubleFieldOr(c, "base", -1) == 40
}

func (m *Mob) loadWolfMaxHealth(compound nbt.Compound) {
	if m.Type != TypeWolf {
		return
	}
	m.MaxHealth = m.defaultAttribute(registry.AttributeMaxHealth)
	if !m.Tamable.Tame {
		return
	}
	list, _ := nbt.Get[nbt.List](compound, "attributes")
	for _, item := range list.Items {
		c, ok := nbt.CompoundView(item)
		if id, _ := nbt.Get[nbt.String](c, "id"); ok && registry.Qualify(string(id)) == attrMaxHealth {
			m.MaxHealth = nbt.DoubleFieldOr(c, "base", m.MaxHealth)
		}
	}
}

func wolfAttributesTag(m *Mob, kept nbt.Tag) nbt.List {
	base := m.MaxHealth
	return mergeTraits(kept, []*attrTraits{{id: attrMaxHealth, base: &base}}, nil)
}

type attrTraits struct {
	id      string
	base    *float64
	owned   map[string]bool
	written []nbt.Tag
}

func (a *attrTraits) entry(defaultBase float64) *nbt.OrderedCompound {
	if len(a.written) == 0 && a.base == nil {
		return nil
	}
	base := defaultBase
	if a.base != nil {
		base = *a.base
	}
	return a.merge(nbt.Compound{"id": nbt.String(a.id), "base": nbt.Double(base)})
}

func (a *attrTraits) merge(c nbt.Compound) *nbt.OrderedCompound {
	base, _ := nbt.NumberValue(c["base"])
	if a.base != nil {
		base = *a.base
	}
	mods := nbt.List{Elem: nbt.TypeCompound}
	if old, ok := nbt.Get[nbt.List](c, "modifiers"); ok {
		for _, it := range old.Items {
			if mc, ok := nbt.CompoundView(it); ok {
				if id, _ := nbt.Get[nbt.String](mc, "id"); a.owned[registry.Qualify(string(id))] {
					continue
				}
				id, _ := nbt.Get[nbt.String](mc, "id")
				op, _ := nbt.Get[nbt.String](mc, "operation")
				amount, _ := nbt.NumberValue(mc["amount"])
				it = player.AttributeModifierTag(registry.Qualify(string(id)), amount, string(op))
			}
			mods.Items = append(mods.Items, it)
		}
	}
	mods.Items = append(mods.Items, a.written...)
	return player.AttributeTag(a.id, base, mods.Items)
}

func zombieAttributesTag(m *Mob, kept nbt.Tag) nbt.List {
	t := m.Zombie.ZombieTraits
	nonzero := (*attrTraits).nonzero
	reinforce := &attrTraits{id: attrReinforcements, owned: map[string]bool{modLeaderBonus: true, modCallerCharge: true, modCalleeCharge: true}}
	if t.ReinforceBase != 0 {
		reinforce.base = &t.ReinforceBase
	}
	nonzero(reinforce, modLeaderBonus, t.LeaderBonus, opAddValue)
	nonzero(reinforce, modCallerCharge, t.Charge, opAddValue)
	knock := &attrTraits{id: attrKnockbackResist, owned: map[string]bool{modRandomSpawn: true}}
	nonzero(knock, modRandomSpawn, t.KnockbackResist, opAddValue)
	follow := m.followTraits()
	follow.owned[modZombieSpawn] = true
	nonzero(follow, modZombieSpawn, t.FollowBonus, opAddMultiplyTot)
	health := &attrTraits{id: attrMaxHealth, owned: map[string]bool{modLeaderBonus: true}}
	if t.LeaderHealth != 0 {
		base := m.MaxHealth / (1 + t.LeaderHealth)
		health.base = &base
		nonzero(health, modLeaderBonus, t.LeaderHealth, opAddMultiplyTot)
	}
	ours := []*attrTraits{reinforce, knock, follow, health}
	defaults := map[string]float64{attrReinforcements: 0, attrKnockbackResist: 0, attrFollowRange: m.BaseFollowRange(), attrMaxHealth: m.MaxHealth}
	return mergeTraits(kept, ours, defaults)
}

func spawnBonusAttributes(m *Mob, kept nbt.Tag) (nbt.List, bool) {
	list := mergeTraits(kept, []*attrTraits{m.followTraits()}, map[string]float64{attrFollowRange: m.BaseFollowRange()})
	return list, len(list.Items) > 0
}

func (m *Mob) followTraits() *attrTraits {
	follow := &attrTraits{id: attrFollowRange, owned: map[string]bool{modRandomSpawn: true}}
	follow.nonzero(modRandomSpawn, m.followSpawnBonus, opAddMultiplyBase)
	return follow
}

func (a *attrTraits) nonzero(id string, amount float64, op string) {
	if amount != 0 {
		a.written = append(a.written, player.AttributeModifierTag(id, amount, op))
	}
}

func mergeTraits(kept nbt.Tag, ours []*attrTraits, defaults map[string]float64) nbt.List {
	list := nbt.List{Elem: nbt.TypeCompound}
	done := map[string]bool{}
	if old, ok := kept.(nbt.List); ok {
		for _, it := range old.Items {
			c, isC := nbt.CompoundView(it)
			if !isC {
				list.Items = append(list.Items, it)
				continue
			}
			id, _ := nbt.Get[nbt.String](c, "id")
			merged := false
			for _, a := range ours {
				if a.id == registry.Qualify(string(id)) {
					list.Items = append(list.Items, a.merge(c))
					done[a.id] = true
					merged = true
				}
			}
			if !merged {
				list.Items = append(list.Items, it)
			}
		}
	}
	for _, a := range ours {
		if done[a.id] {
			continue
		}
		if e := a.entry(defaults[a.id]); e != nil {
			list.Items = append(list.Items, e)
		}
	}
	return list
}

func zombieTraitsOfTag(compound nbt.Compound) (t ZombieTraits, ok bool) {
	list, ok := nbt.Get[nbt.List](compound, "attributes")
	if !ok {
		return t, false
	}
	for _, it := range list.Items {
		c, isC := nbt.CompoundView(it)
		if !isC {
			continue
		}
		id, _ := nbt.Get[nbt.String](c, "id")
		amount := func(mod string) float64 { return modifierAmount(c, mod) }
		switch registry.Qualify(string(id)) {
		case attrReinforcements:
			t.ReinforceBase = nbt.DoubleFieldOr(c, "base", 0)
			t.LeaderBonus = amount(modLeaderBonus)
			t.Charge = amount(modCallerCharge) + amount(modCalleeCharge)
		case attrKnockbackResist:
			t.KnockbackResist = amount(modRandomSpawn)
		case attrFollowRange:
			t.FollowBonus = amount(modZombieSpawn)
		case attrMaxHealth:
			t.LeaderHealth = amount(modLeaderBonus)
		}
	}
	return t, true
}

func modifierAmount(entry nbt.Compound, mod string) float64 {
	mods, _ := nbt.Get[nbt.List](entry, "modifiers")
	for _, mi := range mods.Items {
		if mc, ok := nbt.CompoundView(mi); ok {
			if mid, _ := nbt.Get[nbt.String](mc, "id"); registry.Qualify(string(mid)) == mod {
				return nbt.DoubleFieldOr(mc, "amount", 0)
			}
		}
	}
	return 0
}

func followRangeEntry(compound nbt.Compound) (nbt.Compound, bool) {
	return savedAttributeEntry(compound, attrFollowRange)
}

func savedAttributeEntry(compound nbt.Compound, name string) (nbt.Compound, bool) {
	list, _ := nbt.Get[nbt.List](compound, "attributes")
	for _, it := range list.Items {
		if c, ok := nbt.CompoundView(it); ok {
			if id, _ := nbt.Get[nbt.String](c, "id"); registry.Qualify(string(id)) == name {
				return c, true
			}
		}
	}
	return nil, false
}

func (m *Mob) readRolledAttributes(compound nbt.Compound) {
	if IsEquine(m.Type) {
		readHorseAttributes(m, compound)
	}
	if m.IsShulker() {
		m.readShulkerArmor(compound)
	}
	if follow, ok := followRangeEntry(compound); ok {
		m.followSpawnBonus = modifierAmount(follow, modRandomSpawn)
	}
}

func onlyOwnedMods(entry nbt.Compound, base float64, owned ...string) bool {
	if nbt.DoubleFieldOr(entry, "base", base) != base {
		return false
	}
	mods, _ := nbt.Get[nbt.List](entry, "modifiers")
	for _, mi := range mods.Items {
		mc, _ := nbt.CompoundView(mi)
		if id, _ := nbt.Get[nbt.String](mc, "id"); !slices.Contains(owned, registry.Qualify(string(id))) {
			return false
		}
	}
	return true
}

func horseAttributesTag(m *Mob) nbt.List {
	entry := func(id string, base float64) nbt.Tag {
		return player.AttributeTag(id, base, nil)
	}
	list := nbt.List{Elem: nbt.TypeCompound}
	if m.Horse.healthSet {
		list.Items = append(list.Items, entry("minecraft:max_health", m.MaxHealth))
	}
	list.Items = append(list.Items, entry("minecraft:movement_speed", m.Horse.Speed))
	if m.Horse.jumpSet {
		list.Items = append(list.Items, entry("minecraft:jump_strength", m.Horse.Jump))
	}
	return list
}

func readHorseAttributes(m *Mob, compound nbt.Compound) {
	list, ok := nbt.Get[nbt.List](compound, "attributes")
	if !ok {
		return
	}
	for _, it := range list.Items {
		c, isC := nbt.CompoundView(it)
		if !isC {
			continue
		}
		id, _ := nbt.Get[nbt.String](c, "id")
		base := nbt.DoubleFieldOr(c, "base", -1)
		if base <= 0 {
			continue
		}
		switch registry.Qualify(string(id)) {
		case "minecraft:max_health":
			m.Horse.healthSet = true
			m.MaxHealth = base
			m.syncMaxHealth()
		case "minecraft:movement_speed":
			m.Horse.Speed = base
		case "minecraft:jump_strength":
			m.Horse.jumpSet = true
			m.Horse.Jump = base
		}
	}
}
