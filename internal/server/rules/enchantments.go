package rules

import (
	"math"
	"math/rand"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/registry"
)

type EnchContext struct {
	Thundering, CanSeeSky bool
	Block                 registry.Block
	DamageType            registry.DamageType

	Direct bool

	Victim, Attacker, DirectAttacker int32

	DirectAttackerFlying       bool
	DirectAttackerFallDistance float64

	Tool protocol.ItemStack

	User EnchUser

	Level int32
	Rand  *rand.Rand

	Active *bool

	Body  *LootEntity
	World BlockReader
	Place func(this bool) EnchPlace

	BodyOf func() *LootEntity

	AttackerOf, DirectAttackerOf func() *LootEntity

	LootWorld func(*LootContext)
}

type EnchPlace struct {
	Thundering, CanSeeSky bool
	Block                 registry.Block
}

type EnchUser struct {
	Riding, FallFlying, InWater, IsPlayer bool

	GameMode string
	Food     int32
}

type EnchPiece struct {
	Stack protocol.ItemStack
	Slot  string
}

type enchInstance struct {
	def   *registry.EnchantmentDef
	level int32
}

func enchantsOn(stack protocol.ItemStack) []enchInstance {
	return enchantsOnInto(nil, stack)
}

func enchantsOnInto(out []enchInstance, stack protocol.ItemStack) []enchInstance {
	if len(stack.Enchantments) == 0 {
		return out
	}
	var idBuf [8]int32
	ids := idBuf[:0]
	for id := range stack.Enchantments {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		level := stack.Enchantments[id]
		def, ok := registry.EnchantmentEffectsByID(id)
		if !ok || level <= 0 {
			continue
		}
		out = append(out, enchInstance{def: def, level: level})
	}
	return out
}

func enchLevelValue(v *registry.EnchLevelValue, level int32) float64 {
	if v == nil {
		return 0
	}
	switch v.Kind {
	case registry.EnchValueConstant:
		return float64(v.Constant)
	case registry.EnchValueLinear:

		return float64(v.Base + float32(v.PerLevel*float32(level-1)))
	case registry.EnchValueFraction:
		den := enchLevelValue(v.Den, level)
		if den == 0 {
			return 0
		}
		return float64(float32(enchLevelValue(v.Num, level)) / float32(den))
	case registry.EnchValueLevelsSquared:
		return float64(float32(level*level) + v.Added)
	case registry.EnchValueClamped:
		return float64(min(max(float32(enchLevelValue(v.Value, level)), v.Min), v.Max))
	case registry.EnchValueLookup:
		if int(level) <= len(v.Values) && level >= 1 {
			return float64(v.Values[level-1])
		}
		return enchLevelValue(v.Fallback, level)
	case registry.EnchValueExponent:
		return float64(float32(math.Pow(enchLevelValue(v.ExpBase, level), enchLevelValue(v.ExpPower, level))))
	}
	return 0
}

func enchProcessValue(e registry.EnchEffect, level int32, rng *rand.Rand, value float64) float64 {
	switch e.Kind {
	case registry.EnchAdd:
		return value + enchLevelValue(e.Value, level)
	case registry.EnchMultiply:
		return value * enchLevelValue(e.Value, level)
	case registry.EnchExponential:

		return float64(float32(value * math.Pow(enchLevelValue(e.Value, level), enchLevelValue(e.Exponent, level))))
	case registry.EnchSet:
		return enchLevelValue(e.Value, level)
	case registry.EnchAllOf:
		for _, sub := range e.Effects {
			value = enchProcessValue(sub, level, rng, value)
		}
		return value
	case registry.EnchRemoveBinomial:
		if rng == nil {
			return value
		}
		chance := enchLevelValue(e.Value, level)
		dropped := 0
		for point := 0; point < int(value); point++ {
			if rng.Float64() < chance {
				dropped++
			}
		}
		return value - float64(dropped)
	}
	return value
}

func enchCondition(c *registry.EnchCondition, ctx *EnchContext) bool {
	if c == nil {
		return true
	}
	switch c.Kind {
	case registry.EnchCondWeatherCheck:
		return c.Thundering == nil || *c.Thundering == ctx.place(false).Thundering
	case registry.EnchCondLocationCheck:
		return enchLocationMatches(c, ctx.place(false))
	case registry.EnchCondMatchTool:

		if ctx.Tool.Empty() {
			return false
		}
		if len(c.ToolItems) == 0 && c.ToolTag == "" {
			return true
		}
		if slices.Contains(c.ToolItems, registry.Item(ctx.Tool.ItemID)) {
			return true
		}
		return c.ToolTag != "" && registry.Item(ctx.Tool.ItemID).InTag(registry.ItemTagOf(c.ToolTag))
	case registry.EnchCondActive:
		return ctx.Active != nil && *ctx.Active == c.Active
	case registry.EnchCondLoot:
		return enchLootConditions(c.Loot, ctx)
	case registry.EnchCondBody:
		if ctx.Body == nil && ctx.BodyOf != nil {
			ctx.Body = ctx.BodyOf()
		}
		if ctx.Body == nil {
			return false
		}
		loot := &LootContext{HasOrigin: true}
		if ctx.World != nil {
			loot.BlockAt = ctx.World.BlockAt
		}
		return entityPredicate(*c.Body, *ctx.Body, loot)
	case registry.EnchCondEntityState:
		return c.Entity == "this" && enchEntityStateMatches(c.State, &ctx.User)
	case registry.EnchCondEntityProperties:
		entity := int32(-1)
		switch c.Entity {
		case "this":
			entity = ctx.Victim
		case "attacker":
			entity = ctx.Attacker
		case "direct_attacker":
			entity = ctx.DirectAttacker
		}
		if entity < 0 {
			return false
		}
		if c.IsFlying != nil || c.MinFallDistance != nil {
			return c.Entity == "direct_attacker" &&
				(c.IsFlying == nil || *c.IsFlying == ctx.DirectAttackerFlying) &&
				(c.MinFallDistance == nil || ctx.DirectAttackerFallDistance >= *c.MinFallDistance)
		}
		if c.CanSeeSky != nil || c.BlockTag != "" {

			return c.Entity == "this" && enchLocationMatches(c, ctx.place(true))
		}
		if c.EntityTypeTag != "" {
			return registry.EntityTypeInTag(entity, c.EntityTypeTag)
		}
		if c.EntityTypeID != "" {
			id, ok := registry.EntityTypeID(c.EntityTypeID)
			return ok && id == entity
		}
		return false
	case registry.EnchCondDamageSource:
		for _, expect := range c.DamageTags {
			if expect.Types.Contains(ctx.DamageType) != expect.Expected {
				return false
			}
		}
		if c.Direct >= 0 && ctx.Direct != (c.Direct == 1) {
			return false
		}
		return true
	case registry.EnchCondRandomChance:

		return ctx.Rand != nil &&
			ctx.Rand.Float32() < float32(enchLevelValue(c.Chance, ctx.Level))
	case registry.EnchCondAllOf:
		for _, term := range c.Terms {
			if !enchCondition(term, ctx) {
				return false
			}
		}
		return true
	case registry.EnchCondAnyOf:
		for _, term := range c.Terms {
			if enchCondition(term, ctx) {
				return true
			}
		}
		return false
	case registry.EnchCondInverted:
		return !enchCondition(c.Term, ctx)
	}
	return false
}

func enchEntityStateMatches(s *registry.EnchEntityState, u *EnchUser) bool {
	if s.Vehicle && !u.Riding || s.Player && !u.IsPlayer {
		return false
	}
	if s.FallFlying != nil && *s.FallFlying != u.FallFlying || s.InWater != nil && *s.InWater != u.InWater {
		return false
	}
	if len(s.Gamemodes) > 0 && !slices.Contains(s.Gamemodes, u.GameMode) {
		return false
	}
	return s.FoodMin == nil || u.Food >= *s.FoodMin
}

func (ctx *EnchContext) place(this bool) EnchPlace {
	if ctx.Place != nil {
		return ctx.Place(this)
	}
	return EnchPlace{Thundering: ctx.Thundering, CanSeeSky: ctx.CanSeeSky, Block: ctx.Block}
}

func enchLocationMatches(c *registry.EnchCondition, at EnchPlace) bool {
	return (c.CanSeeSky == nil || *c.CanSeeSky == at.CanSeeSky) &&
		(c.BlockTag == "" || at.Block.InTag(registry.BlockTagOf(c.BlockTag)))
}

func TridentHitEffects(weapon protocol.ItemStack, ctx *EnchContext, block bool) []registry.EnchEntityEffect {
	var effects []registry.EnchEntityEffect
	if !block {
		for _, a := range PostAttackEffects(weapon, nil, ctx, ctx.Rand) {
			if e := a.Effect; a.Target == "victim" && (e.SummonEntity != "" || e.PlaySound != nil) {
				effects = append(effects, e)
			}
		}
		return effects
	}
	for _, ench := range enchantsOn(weapon) {
		for _, hit := range ench.def.Effects.HitBlock {
			if !enchCondition(hit.Requires, ctx) {
				continue
			}
			hit.Effect.Each(func(e registry.EnchEntityEffect) {
				if e.SummonEntity != "" || e.PlaySound != nil {
					effects = append(effects, e)
				}
			})
		}
	}
	return effects
}

func enchValueEffects(list []registry.EnchConditional, level int32, rng *rand.Rand, ctx *EnchContext, value float64) float64 {
	ctx.Level = level
	for _, conditional := range list {
		if !enchCondition(conditional.Requires, ctx) {
			continue
		}
		value = enchProcessValue(conditional.Effect, level, rng, value)
	}
	return value
}

func EnchantedDamage(weapon protocol.ItemStack, ctx *EnchContext, damage float64) float64 {
	for _, ench := range enchantsOn(weapon) {
		damage = enchValueEffects(ench.def.Effects.Damage, ench.level, nil, ctx, damage)
	}
	return damage
}

func SmashDamagePerFallenBlock(weapon protocol.ItemStack, ctx *EnchContext) float64 {
	var perBlock float64
	for _, ench := range enchantsOn(weapon) {
		perBlock = enchValueEffects(ench.def.Effects.SmashDamagePerFallenBlock, ench.level, nil, ctx, perBlock)
	}
	return perBlock
}

func EnchantedKnockback(weapon protocol.ItemStack, ctx *EnchContext, knockback float64) float64 {
	for _, ench := range enchantsOn(weapon) {
		knockback = enchValueEffects(ench.def.Effects.Knockback, ench.level, nil, ctx, knockback)
	}
	return knockback
}

func ArmourEffectiveness(weapon protocol.ItemStack, ctx *EnchContext) float64 {
	var delta float64
	for _, ench := range enchantsOn(weapon) {
		delta = enchValueEffects(ench.def.Effects.ArmorEffectiveness, ench.level, nil, ctx, delta)
	}
	return delta
}

func DamageProtection(pieces []EnchPiece, ctx *EnchContext, rng *rand.Rand) float64 {
	var total float64
	for _, piece := range pieces {
		for _, ench := range enchantsOn(piece.Stack) {
			if !ench.def.MatchesSlot(piece.Slot) {
				continue
			}
			total = enchValueEffects(ench.def.Effects.DamageProtection, ench.level, rng, ctx, total)
		}
	}
	return float64(float32(total))
}

func ScaledIgniteTicks(ticks int, scale float64) int {
	return int(math.Ceil(float64(ticks) * scale))
}

func ProcessDurabilityChange(stack protocol.ItemStack, n int32, rng *rand.Rand) int32 {
	if !registry.StackDamageable(stack) {
		return 0
	}
	if n <= 0 || len(stack.Enchantments) == 0 {
		return n
	}
	ctx := &EnchContext{Tool: stack}
	value := float64(n)
	for _, ench := range enchantsOn(stack) {
		value = enchValueEffects(ench.def.Effects.ItemDamage, ench.level, rng, ctx, value)
	}
	return int32(value)
}

func ProcessDurabilityChangeWithoutBreaking(stack protocol.ItemStack, n int32, rng *rand.Rand) int32 {
	return min(ProcessDurabilityChange(stack, n, rng), registry.StackMaxDamage(stack)-1-stack.Damage)
}

func DurabilityFromXp(stack protocol.ItemStack, xp int) int32 {
	value := float64(xp)
	ctx := &EnchContext{Tool: stack}
	for _, ench := range enchantsOn(stack) {
		value = enchValueEffects(ench.def.Effects.RepairWithXp, ench.level, nil, ctx, value)
	}
	if value < 0 {
		return 0
	}
	return int32(value)
}

func BlockExperience(tool LootTool, amount int32) int32 {
	if len(tool.Enchantments) == 0 {
		return amount
	}
	value := float64(amount)
	ctx := &EnchContext{}
	for name, level := range tool.Enchantments {
		id, ok := registry.EnchantmentID(name)
		if !ok || level <= 0 {
			continue
		}
		if def, ok := registry.EnchantmentEffectsByID(id); ok {
			value = enchValueEffects(def.Effects.BlockExperience, level, nil, ctx, value)
		}
	}
	return int32(max(value, 0))
}

func equipmentValue(pieces []EnchPiece, owner string, ctx *EnchContext, rng *rand.Rand, value float64) float64 {
	for _, piece := range pieces {
		for _, ench := range enchantsOn(piece.Stack) {
			if !ench.def.MatchesSlot(piece.Slot) {
				continue
			}
			here := *ctx
			here.Level, here.Rand = ench.level, rng
			for _, e := range ench.def.Effects.EquipmentDrops {
				if e.Enchanted == owner && enchCondition(e.Requires, &here) {
					value = enchProcessValue(e.Effect, ench.level, rng, value)
				}
			}
		}
	}
	return value
}

func EquipmentDropChance(victimPieces, attackerPieces []EnchPiece, ctx *EnchContext, rng *rand.Rand, chance float32) float32 {
	value := equipmentValue(victimPieces, "victim", ctx, rng, float64(chance))
	return float32(equipmentValue(attackerPieces, "attacker", ctx, rng, value))
}

func MobExperience(killerPieces []EnchPiece, ctx *EnchContext, rng *rand.Rand, xp int) int {
	value := float64(xp)
	for _, piece := range killerPieces {
		for _, ench := range enchantsOn(piece.Stack) {
			if ench.def.MatchesSlot(piece.Slot) {
				value = enchValueEffects(ench.def.Effects.MobExperience, ench.level, rng, ctx, value)
			}
		}
	}
	return int(value)
}

func PreventsEquipmentDrop(stack protocol.ItemStack) bool {
	for _, ench := range enchantsOn(stack) {
		if ench.def.Effects.PreventEquipmentDrop {
			return true
		}
	}
	return false
}

func ImmuneToDamage(pieces []EnchPiece, ctx *EnchContext) bool {
	for _, piece := range pieces {
		for _, ench := range enchantsOn(piece.Stack) {
			if !ench.def.MatchesSlot(piece.Slot) {
				continue
			}
			here := *ctx
			here.Level = ench.level
			for _, e := range ench.def.Effects.DamageImmunity {
				if enchCondition(e.Requires, &here) {
					return true
				}
			}
		}
	}
	return false
}

func highestLevel[T any](stack protocol.ItemStack, component func(*registry.EnchantmentEffects) []T) (list []T, level int32) {
	for _, ench := range enchantsOn(stack) {
		if l := component(&ench.def.Effects); l != nil && ench.level > level {
			list, level = l, ench.level
		}
	}
	return list, level
}

func ChargingSounds(stack protocol.ItemStack) registry.EnchChargingSounds {
	if list, level := highestLevel(stack, func(e *registry.EnchantmentEffects) []registry.EnchChargingSounds { return e.CrossbowChargingSounds }); len(list) > 0 {
		return list[min(level, int32(len(list)))-1]
	}
	return registry.EnchChargingSounds{
		Start: registry.SoundItemCrossbowLoadingStart.Holder(),
		Mid:   registry.SoundItemCrossbowLoadingMiddle.Holder(),
		End:   registry.SoundItemCrossbowLoadingEnd.Holder(),
	}
}

func TridentSound(stack protocol.ItemStack) protocol.SoundHolder {
	if list, level := highestLevel(stack, func(e *registry.EnchantmentEffects) []protocol.SoundHolder { return e.TridentSound }); len(list) > 0 {
		return list[min(level, int32(len(list)))-1]
	}
	return registry.SoundItemTridentThrow.Holder()
}

func ProcessAmmoUse(weapon, ammo protocol.ItemStack) int32 {
	if len(weapon.Enchantments) == 0 {
		return 1
	}
	ctx := &EnchContext{Tool: ammo}
	value := float64(1)
	for _, ench := range enchantsOn(weapon) {
		value = enchValueEffects(ench.def.Effects.AmmoUse, ench.level, nil, ctx, value)
	}
	return int32(value)
}

func IgniteTicks(seconds float64) int32 {
	return int32(math.Floor(seconds * 20))
}

type AttackExplosion struct {
	Radius, Knockback float64
	Interaction       ExplosionInteraction
}

type PostAttackAction struct {
	Target string
	Piece  int
	Level  int32
	Effect registry.EnchEntityEffect
}

func PostAttackEffects(weapon protocol.ItemStack, victimPieces []EnchPiece, ctx *EnchContext, rng *rand.Rand) []PostAttackAction {
	var out []PostAttackAction
	walk := func(stack protocol.ItemStack, slot, owner string, piece int) {
		for _, ench := range enchantsOn(stack) {
			if !ench.def.MatchesSlot(slot) {
				continue
			}
			here := *ctx
			here.Level, here.Rand = ench.level, rng
			for _, targeted := range ench.def.Effects.PostAttack {
				if targeted.Enchanted == owner && enchCondition(targeted.Requires, &here) {
					targeted.Effect.Each(func(e registry.EnchEntityEffect) {
						out = append(out, PostAttackAction{Target: targeted.Affected, Piece: piece, Level: ench.level, Effect: e})
					})
				}
			}
		}
	}
	for i, piece := range victimPieces {
		walk(piece.Stack, piece.Slot, "victim", i)
	}
	walk(weapon, "mainhand", "attacker", -1)
	return out
}

func (a PostAttackAction) Explosion() (AttackExplosion, bool) {
	e := a.Effect.Explode
	if e == nil || !e.WindBurst() {
		return AttackExplosion{}, false
	}
	return AttackExplosion{Radius: max(0, enchLevelValue(e.Radius, a.Level)), Knockback: enchLevelValue(e.KnockbackMultiplier, a.Level), Interaction: ExplosionTrigger}, true
}

func PostAttackExplosions(weapon protocol.ItemStack, ctx *EnchContext) []AttackExplosion {
	var out []AttackExplosion
	for _, a := range PostAttackEffects(weapon, nil, ctx, ctx.Rand) {
		if e, ok := a.Explosion(); ok && a.Target == "attacker" {
			out = append(out, e)
		}
	}
	return out
}

func (a PostAttackAction) MobEffects(rng *rand.Rand) []effect.Instance {
	m := a.Effect.MobEffect
	if m == nil {
		return nil
	}
	id, ok := pickMobEffect(m, rng)
	if !ok {
		return nil
	}
	seconds := enchRollBetween(rng, enchLevelValue(m.MinDuration, a.Level), enchLevelValue(m.MaxDuration, a.Level))
	amplifier := enchRollBetween(rng, enchLevelValue(m.MinAmplifier, a.Level), enchLevelValue(m.MaxAmplifier, a.Level))
	return []effect.Instance{effect.New(id, int32(math.Round(seconds*20)), max(0, int32(math.Round(amplifier))), false, true, true)}
}

func pickMobEffect(m *registry.EnchMobEffect, rng *rand.Rand) (int32, bool) {
	pick := func(n int) int {
		if rng == nil {
			return 0
		}
		return rng.Intn(n)
	}
	switch {
	case m.Tag != "":
		ids, ok := registry.MobEffectTagMembers(m.Tag)
		if !ok || len(ids) == 0 {
			return 0, false
		}
		return ids[pick(len(ids))], true
	case len(m.Names) > 0:
		return registry.MobEffectID(m.Names[pick(len(m.Names))])
	case m.Name != "":
		return registry.MobEffectID(m.Name)
	}
	return 0, false
}

type Retaliation struct {
	Piece      int
	Damage     float64
	DamageType registry.DamageType
	ItemWear   int32
}

func (a PostAttackAction) Retaliation(rng *rand.Rand) Retaliation {
	r := Retaliation{Piece: a.Piece, ItemWear: int32(enchLevelValue(a.Effect.ChangeItemDamage, a.Level))}
	if hit := a.Effect.DamageEntity; hit != nil {
		r.Damage = enchRollBetween(rng, enchLevelValue(hit.Min, a.Level), enchLevelValue(hit.Max, a.Level))
		r.DamageType = hit.DamageType
	}
	return r
}

func enchRollBetween(rng *rand.Rand, min, max float64) float64 {
	if rng == nil {
		return min
	}
	return float64(rng.Float32()*float32(max-min) + float32(min))
}

type LeveledEffect struct {
	Level  int32
	Effect registry.EnchEntityEffect
}

func VisitProjectileSpawned(item protocol.ItemStack, ctxOf func() *EnchContext, visit func(LeveledEffect)) {
	var enchBuf [4]enchInstance
	for _, ench := range enchantsOnInto(enchBuf[:0], item) {
		entries := ench.def.Effects.ProjectileSpawned
		var ctx *EnchContext
		if slices.ContainsFunc(entries, func(e registry.EnchSpawned) bool { return e.Requires != nil }) {
			ctx = ctxOf()
			ctx.Level = ench.level
		}
		for _, spawned := range entries {
			if spawned.Requires != nil {
				ctx.Body = nil
				if !enchCondition(spawned.Requires, ctx) {
					continue
				}
			}
			spawned.Effect.Each(func(e registry.EnchEntityEffect) {
				visit(LeveledEffect{ench.level, e})
			})
		}
	}
}

func HitBlockEffects(weapon protocol.ItemStack, ctx *EnchContext) []LeveledEffect {
	var out []LeveledEffect
	for _, ench := range enchantsOn(weapon) {
		here := *ctx
		here.Level = ench.level
		for _, hit := range ench.def.Effects.HitBlock {
			if enchCondition(hit.Requires, &here) {
				hit.Effect.Each(func(e registry.EnchEntityEffect) {
					out = append(out, LeveledEffect{ench.level, e})
				})
			}
		}
	}
	return out
}

func Disenchant(stack *protocol.ItemStack) int {
	levels := cloneEnchantments(anvilEnchantmentsOf(*stack))
	for id := range levels {
		if !registry.EnchantmentInTag(id, "minecraft:curse") {
			delete(levels, id)
		}
	}
	kept := len(levels)
	if kept == 0 {
		levels = nil
	}
	stack.SetEnchantments(isEnchantedBook(*stack), levels)
	return kept
}

func EnchLevelValueAt(v *registry.EnchLevelValue, level int32) float32 {
	return float32(enchLevelValue(v, level))
}

func enchLevelValueThrows(v *registry.EnchLevelValue, level int32) bool {
	if v == nil || level >= 1 {
		return false
	}
	switch v.Kind {
	case registry.EnchValueLookup:
		return true
	case registry.EnchValueClamped:
		return enchLevelValueThrows(v.Value, level)
	case registry.EnchValueFraction:
		if enchLevelValueThrows(v.Den, level) {
			return true
		}
		return enchLevelValue(v.Den, level) != 0 && enchLevelValueThrows(v.Num, level)
	case registry.EnchValueExponent:
		return enchLevelValueThrows(v.ExpBase, level) || enchLevelValueThrows(v.ExpPower, level)
	}
	return false
}

func itemEnchValue(stack protocol.ItemStack, contexts []*EnchContext, component func(*registry.EnchantmentEffects) []registry.EnchConditional, value float64) float64 {
	ctx := EnchContext{Victim: -1, Attacker: -1, DirectAttacker: -1}
	if len(contexts) > 0 && contexts[0] != nil {
		ctx = *contexts[0]
	}
	for _, ench := range enchantsOn(stack) {
		ctx.Level = ench.level
		value = enchValueEffects(component(&ench.def.Effects), ench.level, ctx.Rand, &ctx, value)
	}
	return value
}

func unfilteredEnchValue(stack protocol.ItemStack, contexts []*EnchContext, component func(*registry.EnchantmentEffects) *registry.EnchEffect, value float64) float64 {
	var rng *rand.Rand
	if len(contexts) > 0 && contexts[0] != nil {
		rng = contexts[0].Rand
	}
	for _, ench := range enchantsOn(stack) {
		if effect := component(&ench.def.Effects); effect != nil {
			value = enchProcessValue(*effect, ench.level, rng, value)
		}
	}
	return value
}

func TridentReturnAcceleration(stack protocol.ItemStack, ctx ...*EnchContext) int32 {
	value := itemEnchValue(stack, ctx, func(e *registry.EnchantmentEffects) []registry.EnchConditional { return e.TridentReturnAcceleration }, 0)
	return max(0, int32(value))
}

type LocatedAction struct {
	Slot        string
	Enchantment string
	Level       int32
	Entry       registry.EnchLocated

	Became bool
}

func HasLocated(stack protocol.ItemStack) bool {
	return HasLocatedPtr(&stack)
}

func HasLocatedPtr(stack *protocol.ItemStack) bool {
	if len(stack.Enchantments) == 0 {
		return false
	}
	for id := range stack.Enchantments {
		if def, ok := registry.EnchantmentEffectsByID(id); ok && (len(def.Effects.LocationChanged) > 0 || len(def.Effects.Tick) > 0) {
			return true
		}
	}
	return false
}

func LocatedEffects(stack protocol.ItemStack, slot string, tick bool, ctx *EnchContext, rng *rand.Rand) []LocatedAction {
	if stack.Empty() || broken(stack) {
		return nil
	}
	var out []LocatedAction
	var enchBuf [4]enchInstance
	for _, ench := range enchantsOnInto(enchBuf[:0], stack) {
		if !ench.def.MatchesSlot(slot) {
			continue
		}
		list := ench.def.Effects.LocationChanged
		if tick {
			list = ench.def.Effects.Tick
		}
		here := *ctx
		here.Level, here.Rand, here.Tool = ench.level, rng, stack
		for _, entry := range list {
			if enchCondition(entry.Requires, &here) {
				entry.Effect.Each(func(e registry.EnchEntityEffect) {
					one := entry
					one.Effect = e
					out = append(out, LocatedAction{Slot: slot, Level: ench.level, Entry: one})
				})
			}
		}
	}
	return out
}

func (a LocatedAction) LocatedAttributeModifier() (registry.AttributeModifier, bool) {
	attr := a.Entry.Attribute
	if attr == nil {
		return registry.AttributeModifier{}, false
	}
	op, ok := registry.AttributeOperationByName(attr.Operation)
	target, known := registry.AttributeByName(attr.Attribute)
	if !ok || !known {
		return registry.AttributeModifier{}, false
	}
	return registry.AttributeModifier{
		Attribute: registry.AttributeID(target.ID),
		ID:        attr.ID + "/" + a.Slot,
		Amount:    enchLevelValue(attr.Amount, a.Level),
		Operation: op,
		Slot:      a.Slot,
	}, true
}

func (a LocatedAction) MobEffects(rng *rand.Rand) []effect.Instance {
	return PostAttackAction{Level: a.Level, Effect: a.Entry.Effect}.MobEffects(rng)
}

func enchLootConditions(conds []registry.LootCondition, ctx *EnchContext) bool {
	loot := LootContext{Tool: ToolOf(ctx.Tool), DamageType: ctx.DamageType, EnchantmentActive: ctx.Active, EnchantmentLevel: ctx.Level}
	if ctx.Body == nil && ctx.BodyOf != nil {
		ctx.Body = ctx.BodyOf()
	}

	loot.This = bodyOrType(ctx.Body, ctx.Victim)
	loot.Attacker = bodyOrType(callBody(ctx.AttackerOf), ctx.Attacker)
	loot.DirectAttacker = bodyOrType(callBody(ctx.DirectAttackerOf), ctx.DirectAttacker)
	if ctx.LootWorld != nil {
		ctx.LootWorld(&loot)
	}
	rng := ctx.Rand
	if rng == nil {
		rng = rand.New(rand.NewSource(0))
	}
	for _, c := range conds {
		if !TestLootCondition(c, &loot, rng) {
			return false
		}
	}
	return true
}

func callBody(f func() *LootEntity) *LootEntity {
	if f == nil {
		return nil
	}
	return f()
}

func bodyOrType(e *LootEntity, typeID int32) LootEntity {
	switch {
	case e != nil:
		return *e
	case typeID >= 0:
		return LootEntity{Type: registry.EntityType(typeID).Name()}
	}
	return LootEntity{}
}
