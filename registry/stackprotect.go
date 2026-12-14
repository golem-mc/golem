package registry

import (
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

// StackGlider reports whether the stack is a glider: its own glider component, else its item's (the elytra's); false when its patch removes it.
func StackGlider(stack protocol.ItemStack) bool {
	return !stack.Removes(protocol.DataComponentGlider) &&
		(stack.HasGlider() || propsOf(stack.ItemID).Glider)
}

// StackDeathProtection returns the stack's death effects: its own death_protection, else its item's.
func StackDeathProtection(stack protocol.ItemStack) ([]ConsumeEffect, bool) {
	if stack.Removes(protocol.DataComponentDeathProtection) {
		return nil, false
	}
	own, ok := stack.DeathProtectionOf()
	if !ok {
		return DeathProtectionOf(stack.ItemID)
	}
	effects := make([]ConsumeEffect, 0, len(own))
	for _, e := range own {
		effects = append(effects, consumeEffectOf(e))
	}
	return effects, true
}

// StackResistsDamage reports whether the stack's damage_resistant (its own, else its item's: the fire and explosion tables) names damageType, so a blow of it cannot hurt the stack's item entity or wear it worn.
func StackResistsDamage(stack protocol.ItemStack, damageType DamageType) bool {
	if stack.Removes(protocol.DataComponentDamageResistant) {
		return false
	}
	if own, ok := stack.DamageResistantOf(); ok {
		if own.Tag != "" {
			return damageType.InTag(DamageTypeTagID(own.TagID))
		}
		id := int32(damageType) - 1
		return id >= 0 && slices.Contains(own.IDs, id)
	}
	if stack.ItemID < 0 || int(stack.ItemID) >= len(Items) {
		return false
	}
	if tag := itemDamageResistance[stack.ItemID]; tag != noDamageTypeTag {
		return damageType.InTag(tag)
	}
	return false
}

// StackSparedHurtWear reports whether a worn piece takes no wear from a blow of damageType: one with no equippable component or damage_on_hurt false, or one resistant to the type.
func StackSparedHurtWear(stack protocol.ItemStack, damageType DamageType) bool {
	if eq, ok := StackEquippable(stack); !ok || !eq.DamageOnHurt {
		return true
	}
	return StackResistsDamage(stack, damageType)
}

func withProtectionTags(components nbt.Compound, stack protocol.ItemStack) {
	death, hasDeath := stack.DeathProtectionOf()
	resistant, hasResistant := stack.DamageResistantOf()
	glider := stack.HasGlider()
	if glider {
		components["minecraft:glider"] = &nbt.OrderedCompound{}
	}
	if hasDeath {
		effects := nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{}}
		for _, e := range death {
			effects.Items = append(effects.Items, consumeEffectTag(e))
		}
		tag := &nbt.OrderedCompound{}
		if len(death) > 0 {
			tag.Set("death_effects", effects)
		}
		components["minecraft:death_protection"] = tag
	}
	if hasResistant {
		tag := nbt.NewOrderedCompound(1)
		tag.Set("types", damageSetTag(resistant))
		components["minecraft:damage_resistant"] = tag
	}
}

func (lookup *TagLookup) readProtectionComponent(stack *protocol.ItemStack, name string, value nbt.Tag, exact bool) (ok, modeled bool) {
	switch name {
	case "minecraft:glider":
		if _, isMap := nbt.CompoundView(value); !isMap {
			return false, true
		}
		if exact || !resetDefaultComponent(stack, protocol.DataComponentGlider, nbt.Compound{}) {
			stack.SetGlider()
		}
	case "minecraft:death_protection":
		entry, isMap := nbt.CompoundView(value)
		if !isMap {
			return false, true
		}
		var effects []protocol.ConsumeEffectComponent
		if field, has := entry["death_effects"]; has {
			if effects, ok = consumeEffectsOf(field); !ok {
				return false, true
			}
		}
		stack.SetDeathProtection(effects)
	case "minecraft:damage_resistant":
		entry, isMap := nbt.CompoundView(value)
		if !isMap {
			return false, true
		}
		field, has := entry["types"]
		if !has {
			return false, true
		}
		set, ok := lookup.damageSetOf(field)
		if !ok {
			return false, true
		}
		stack.SetDamageResistant(set)
	default:
		return false, false
	}
	return true, true
}
