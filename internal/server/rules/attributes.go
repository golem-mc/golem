package rules

import (
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func EquipmentModifiers(stack protocol.ItemStack, slot string) []registry.AttributeModifier {
	if stack.Empty() || broken(stack) {
		return nil
	}
	var out []registry.AttributeModifier
	for _, m := range registry.StackModifiers(stack) {
		if registry.SlotGroupHolds(m.Slot, slot) {
			out = append(out, m)
		}
	}
	for _, ench := range enchantsOn(stack) {
		if !ench.def.MatchesSlot(slot) {
			continue
		}
		for _, attr := range ench.def.Effects.Attributes {
			op, ok := registry.AttributeOperationByName(attr.Operation)
			target, known := registry.AttributeByName(attr.Attribute)
			if !ok || !known {
				continue
			}
			out = append(out, registry.AttributeModifier{
				Attribute: registry.AttributeID(target.ID),
				ID:        attr.ID + "/" + slot,
				Amount:    enchLevelValue(attr.Amount, ench.level),
				Operation: op,
				Slot:      slot,
			})
		}
	}
	return out
}

func EquipmentAttributeValue(pieces []EnchPiece, id registry.AttributeID) float64 {
	attr := id.Attribute()
	in := player.AttributeInstance{Attribute: attr, Base: attr.Default}
	for _, p := range pieces {
		for _, m := range EquipmentModifiers(p.Stack, p.Slot) {
			if m.Attribute == id {
				in.Modifiers = append(in.Modifiers, player.Modifier{ID: m.ID, Amount: m.Amount, Operation: m.Operation})
			}
		}
	}
	return in.Value()
}

const BurningTimeAttribute = registry.AttributeBurningTime

const ExplosionKnockbackResistanceAttribute = registry.AttributeExplosionKnockbackResistance

func ApproximateAttributeWith(stack protocol.ItemStack, attribute registry.AttributeID, slot string, base float64) float64 {
	if stack.Empty() {
		return base
	}
	value := base
	for _, mod := range registry.StackModifiers(stack) {
		if mod.Attribute != attribute || !registry.SlotGroupHolds(mod.Slot, slot) {
			continue
		}
		switch mod.Operation {
		case registry.AttributeAddValue:
			value += mod.Amount
		case registry.AttributeAddMultipliedBase:
			value += mod.Amount * base
		case registry.AttributeAddMultipliedTotal:
			value += mod.Amount * value
		}
	}
	return value
}

func broken(stack protocol.ItemStack) bool {
	return registry.StackDamageable(stack) && stack.Damage >= registry.StackMaxDamage(stack)
}

func UpdateEquipmentAttributes(a *player.Attributes, now player.Equipment) {
	var changed [len(player.EquipmentSlots)]bool
	for i, slot := range player.EquipmentSlots {

		if now[i].Empty() && a.Worn[i].Empty() || now[i].Equal(a.Worn[i]) {
			continue
		}
		changed[i] = true
		for _, m := range EquipmentModifiers(a.Worn[i], slot) {
			a.RemoveModifier(m.Attribute, m.ID)
		}
	}
	for i, slot := range player.EquipmentSlots {
		if !changed[i] {
			continue
		}
		for _, m := range EquipmentModifiers(now[i], slot) {
			a.RemoveModifier(m.Attribute, m.ID)
			a.AddModifier(m.Attribute, player.Modifier{ID: m.ID, Amount: m.Amount, Operation: m.Operation})
		}
		a.Worn[i] = now[i]
	}
}

var (
	creativeBlockRange  = player.Modifier{ID: "minecraft:creative_mode_block_range", Amount: 0.5}
	creativeEntityRange = player.Modifier{ID: "minecraft:creative_mode_entity_range", Amount: 2}
	sprintingSpeed      = player.Modifier{ID: "minecraft:sprinting", Amount: float64(float32(0.3)),
		Operation: registry.AttributeAddMultipliedTotal}

	crouchHide = player.Modifier{ID: "minecraft:waypoint_transmit_range_crouch", Amount: -1,
		Operation: registry.AttributeAddMultipliedTotal}
)

func UpdateStateAttributes(a *player.Attributes, creative, sprinting, crouching bool) {
	toggle(a, registry.AttributeBlockInteractionRange, creativeBlockRange, creative)
	toggle(a, registry.AttributeEntityInteractionRange, creativeEntityRange, creative)
	toggle(a, registry.AttributeMovementSpeed, sprintingSpeed, sprinting)

	a.Instance(registry.AttributeWaypointTransmitRange)
	toggle(a, registry.AttributeWaypointTransmitRange, crouchHide, crouching)
}

func toggle(a *player.Attributes, attribute registry.AttributeID, m player.Modifier, on bool) {
	if on {
		a.AddModifier(attribute, m)
	} else {
		a.RemoveModifier(attribute, m.ID)
	}
}

var freezeSlowModifier = player.Modifier{ID: "minecraft:powder_snow", Operation: registry.AttributeAddValue}

func UpdateFreezeAttributes(a *player.Attributes, ticksFrozen int, underfootAir bool) {
	if ticksFrozen <= 0 || underfootAir {
		a.RemoveModifier(registry.AttributeMovementSpeed, freezeSlowModifier.ID)
		return
	}
	m := freezeSlowModifier
	m.Amount = FreezeSpeedAmount(ticksFrozen)
	a.AddModifier(registry.AttributeMovementSpeed, m)
}

var effectModifiers = []effectModifier{
	{registry.MobEffectSpeed, registry.AttributeMovementSpeed, "minecraft:effect.speed", float64(float32(0.2)), registry.AttributeAddMultipliedTotal},
	{registry.MobEffectSlowness, registry.AttributeMovementSpeed, "minecraft:effect.slowness", float64(float32(-0.15)), registry.AttributeAddMultipliedTotal},
	{registry.MobEffectStrength, registry.AttributeAttackDamage, "minecraft:effect.strength", 3, registry.AttributeAddValue},
	{registry.MobEffectWeakness, registry.AttributeAttackDamage, "minecraft:effect.weakness", -4, registry.AttributeAddValue},
	{registry.MobEffectJumpBoost, registry.AttributeSafeFallDistance, "minecraft:effect.jump_boost", 1, registry.AttributeAddValue},
	{registry.MobEffectHaste, registry.AttributeAttackSpeed, "minecraft:effect.haste", float64(float32(0.1)), registry.AttributeAddMultipliedTotal},
	{registry.MobEffectMiningFatigue, registry.AttributeAttackSpeed, "minecraft:effect.mining_fatigue", float64(float32(-0.1)), registry.AttributeAddMultipliedTotal},
	{registry.MobEffectInvisibility, registry.AttributeWaypointTransmitRange, "minecraft:effect.waypoint_transmit_range_hide", -1, registry.AttributeAddMultipliedTotal},
	{registry.MobEffectHealthBoost, registry.AttributeMaxHealth, "minecraft:effect.health_boost", 4, registry.AttributeAddValue},
	{registry.MobEffectAbsorption, registry.AttributeMaxAbsorption, "minecraft:effect.absorption", 4, registry.AttributeAddValue},
	{registry.MobEffectLuck, registry.AttributeLuck, "minecraft:effect.luck", 1, registry.AttributeAddValue},
	{registry.MobEffectUnluck, registry.AttributeLuck, "minecraft:effect.unluck", -1, registry.AttributeAddValue},
}

var healthBoost = effectModifiers[slices.IndexFunc(effectModifiers, func(em effectModifier) bool {
	return em.effect == registry.MobEffectHealthBoost
})]

type effectModifier struct {
	effect    int32
	attribute registry.AttributeID
	id        string
	perLevel  float64
	operation registry.AttributeOperation
}

func UpdateEffectAttributes(a *player.Attributes, active []effect.Instance) {
	updateEffectAttributes(a, active, func(effectModifier) bool { return true })
}

func UpdateSupportedEffectAttributes(a *player.Attributes, active []effect.Instance) {
	updateEffectAttributes(a, active, func(em effectModifier) bool { return a.Has(em.attribute) })
}

func HasEffectModifier(id int32) bool { return modifierOf(id) != nil }

var effectModifierByID = func() (t [64]*effectModifier) {
	for i, em := range effectModifiers {
		t[em.effect] = &effectModifiers[i]
	}
	return t
}()

func modifierOf(id int32) *effectModifier {
	if uint32(id) >= uint32(len(effectModifierByID)) {
		return nil
	}
	return effectModifierByID[id]
}

func ApplyEffectChange(a *player.Attributes, ch effect.Change) {
	em := modifierOf(ch.Instance.ID)
	if em == nil || !a.Has(em.attribute) {
		return
	}
	switch ch.Kind {
	case effect.Removed:
		a.Instance(em.attribute)
		em.apply(a, ch.Instance, false)
	default:
		a.RemoveModifier(em.attribute, em.id)
		em.apply(a, ch.Instance, true)
	}
}

func updateEffectAttributes(a *player.Attributes, active []effect.Instance, want func(effectModifier) bool) {
	for _, em := range effectModifiers {
		if !want(em) {
			continue
		}
		i := slices.IndexFunc(active, func(in effect.Instance) bool { return in.ID == em.effect })
		if i < 0 {
			em.apply(a, effect.Instance{}, false)
		} else {
			em.apply(a, active[i], true)
		}
	}
}

func (em effectModifier) apply(a *player.Attributes, in effect.Instance, on bool) {
	if !on {
		a.RemoveModifier(em.attribute, em.id)
		return
	}
	a.ReplaceModifier(em.attribute, player.Modifier{
		ID: em.id, Amount: em.perLevel * float64(in.Amplifier+1), Operation: em.operation, Persistent: true,
	})
}

func ArmourValue(a *player.Attributes) (points, toughness float64) {
	return math.Floor(a.Value(registry.AttributeArmor)), a.Value(registry.AttributeArmorToughness)
}

func KnockbackScale(a *player.Attributes) float64 {
	return max(0, 1-a.Value(registry.AttributeKnockbackResistance))
}
