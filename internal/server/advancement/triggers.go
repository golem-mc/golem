package advancement

import (
	"slices"
	"strings"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const (
	TriggerInventoryChanged       = "minecraft:inventory_changed"
	TriggerChangedDimension       = "minecraft:changed_dimension"
	TriggerPlayerKilledEntity     = "minecraft:player_killed_entity"
	TriggerEntityKilledPlayer     = "minecraft:entity_killed_player"
	TriggerLocation               = "minecraft:location"
	TriggerConsumeItem            = "minecraft:consume_item"
	TriggerEnchantedItem          = "minecraft:enchanted_item"
	TriggerBredAnimals            = "minecraft:bred_animals"
	TriggerPlacedBlock            = "minecraft:placed_block"
	TriggerItemUsedOnBlock        = "minecraft:item_used_on_block"
	TriggerTameAnimal             = "minecraft:tame_animal"
	TriggerFilledBucket           = "minecraft:filled_bucket"
	TriggerEffectsChanged         = "minecraft:effects_changed"
	TriggerSummonedEntity         = "minecraft:summoned_entity"
	TriggerSleptInBed             = "minecraft:slept_in_bed"
	TriggerTick                   = "minecraft:tick"
	TriggerShotCrossbow           = "minecraft:shot_crossbow"
	TriggerVillagerTrade          = "minecraft:villager_trade"
	TriggerCuredZombieVillager    = "minecraft:cured_zombie_villager"
	TriggerConstructBeacon        = "minecraft:construct_beacon"
	TriggerBrewedPotion           = "minecraft:brewed_potion"
	TriggerFishingRodHooked       = "minecraft:fishing_rod_hooked"
	TriggerPlayerHurtEntity       = "minecraft:player_hurt_entity"
	TriggerKilledByArrow          = "minecraft:killed_by_arrow"
	TriggerKillMobNearCatalyst    = "minecraft:kill_mob_near_sculk_catalyst"
	TriggerInteractedEntity       = "minecraft:player_interacted_with_entity"
	TriggerShearedEquipment       = "minecraft:player_sheared_equipment"
	TriggerContainerLoot          = "minecraft:player_generates_container_loot"
	TriggerNetherTravel           = "minecraft:nether_travel"
	TriggerFallFromHeight         = "minecraft:fall_from_height"
	TriggerLevitation             = "minecraft:levitation"
	TriggerEnterBlock             = "minecraft:enter_block"
	TriggerUsedTotem              = "minecraft:used_totem"
	TriggerEntityHurtPlayer       = "minecraft:entity_hurt_player"
	TriggerTargetHit              = "minecraft:target_hit"
	TriggerStartedRiding          = "minecraft:started_riding"
	TriggerItemDurability         = "minecraft:item_durability_changed"
	TriggerRideInLava             = "minecraft:ride_entity_in_lava"
	TriggerRecipeCrafted          = "minecraft:recipe_crafted"
	TriggerCrafterRecipe          = "minecraft:crafter_recipe_crafted"
	TriggerSlideDownBlock         = "minecraft:slide_down_block"
	TriggerUsingItem              = "minecraft:using_item"
	TriggerHeroOfTheVillage       = "minecraft:hero_of_the_village"
	TriggerBeeNestDestroyed       = "minecraft:bee_nest_destroyed"
	TriggerAvoidVibration         = "minecraft:avoid_vibration"
	TriggerFallAfterExplosion     = "minecraft:fall_after_explosion"
	TriggerLightningStrike        = "minecraft:lightning_strike"
	TriggerThrownPickedUpByPlayer = "minecraft:thrown_item_picked_up_by_player"
	TriggerThrownPickedUpByEntity = "minecraft:thrown_item_picked_up_by_entity"
	TriggerAllayDropItemOnBlock   = "minecraft:allay_drop_item_on_block"
	TriggerChanneledLightning     = "minecraft:channeled_lightning"
	TriggerSpearMobs              = "minecraft:spear_mobs"
	TriggerRecipeUnlocked         = "minecraft:recipe_unlocked"
	TriggerUsedEnderEye           = "minecraft:used_ender_eye"
	TriggerRaidOmen               = "minecraft:voluntary_exile"
	TriggerDefaultBlockUse        = "minecraft:default_block_use"
	TriggerAnyBlockUse            = "minecraft:any_block_use"
)

func (p *Progress) trigger(trigger string, at time.Time, match func(c *registry.AdvancementCriterion) bool) bool {
	return p.triggerWith(trigger, at, nil, match)
}

type Subjects struct {
	By       map[string]func() rules.LootEntity
	Victims  []func() rules.LootEntity
	Distinct bool
	Blow     *Blow
}

func (p *Progress) triggerWith(trigger string, at time.Time, subj *Subjects, match func(c *registry.AdvancementCriterion) bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.fire(p.tree.byTrigger[trigger], at, subj, match)
}

func (p *Progress) fire(refs []criterionRef, at time.Time, subj *Subjects, match func(c *registry.AdvancementCriterion) bool) bool {
	awarded := false
	var ctx *rules.LootContext
	var rng rules.LootRand
	for _, ref := range refs {
		n, c := ref.n, &ref.n.Criteria[ref.i]
		if p.isDone(n) {
			continue
		}
		if _, ok := p.obtained[n.index][c.Name]; ok {
			continue
		}
		if !match(c) {
			continue
		}
		if len(c.Player) > 0 || len(c.Contexts) > 0 || len(c.VictimConds) > 0 || c.Damage != nil {
			if p.playerContext == nil {
				continue
			}
			if ctx == nil {
				ctx, rng = p.playerContext()
			}
			if !playerHolds(c.Player, ctx, rng) || !subj.hold(c, ctx, rng) {
				continue
			}
		}
		if p.award(n, c.Name, at) {
			awarded = true
		}
	}
	return awarded
}

func playerHolds(conditions []registry.LootCondition, ctx *rules.LootContext, rng rules.LootRand) bool {
	for _, cond := range conditions {
		if !rules.TestLootCondition(cond, ctx, rng) {
			return false
		}
	}
	return true
}

func (s *Subjects) blowHolds(d *registry.AdvancementDamage, player *rules.LootContext, rng rules.LootRand) bool {
	if s == nil || s.Blow == nil {
		return false
	}
	b := s.Blow
	if !d.Dealt.Matches(b.Dealt) || !d.Taken.Matches(b.Taken) || d.Blocked != nil && *d.Blocked != b.Blocked {
		return false
	}
	ec := *player
	ec.DamageType, ec.Indirect = b.Type, b.Indirect
	ec.Attacker, ec.DirectAttacker = rules.LootEntity{}, rules.LootEntity{}
	if b.Attacker != nil {
		ec.Attacker = b.Attacker()
	}
	if b.Direct != nil {
		ec.DirectAttacker = b.Direct()
	}
	return playerHolds(d.Conds, &ec, rng)
}

func (s *Subjects) hold(c *registry.AdvancementCriterion, player *rules.LootContext, rng rules.LootRand) bool {
	in := func(build func() rules.LootEntity) (*rules.LootContext, bool) {
		if build == nil {
			return nil, false
		}
		ec := *player
		ec.This = build()
		return &ec, true
	}
	if c.Damage != nil && !s.blowHolds(c.Damage, player, rng) {
		return false
	}
	for key, conds := range c.Contexts {
		var build func() rules.LootEntity
		if s != nil {
			build = s.By[key]
		}
		ec, ok := in(build)
		if !ok {
			return false
		}
		if !playerHolds(conds, ec, rng) {
			return false
		}
	}
	if len(c.VictimConds) == 0 {
		return true
	}
	if s == nil {
		return false
	}
	var taken []bool
	if s.Distinct {
		taken = make([]bool, len(s.Victims))
	}
	for _, conds := range c.VictimConds {
		i := -1
		for j, build := range s.Victims {
			if s.Distinct && taken[j] {
				continue
			}
			if ec, ok := in(build); ok && playerHolds(conds, ec, rng) {
				i = j
				break
			}
		}
		if i < 0 {
			return false
		}
		if s.Distinct {
			taken[i] = true
		}
	}
	return true
}

type Inventory struct {
	Held                  []int32
	Changed               []int32
	Stacks, ChangedStacks []protocol.ItemStack
	Occupied, Full, Empty int32
}

const inventorySize = 43

func InventoryOf(slots []protocol.ItemStack, buf []int32) Inventory {
	inv := Inventory{Held: buf[:0]}
	for _, stack := range slots {
		if stack.Empty() {
			continue
		}
		inv.Occupied++
		if stack.Count >= registry.StackMaxStackSize(stack) {
			inv.Full++
		}
		if !slices.Contains(inv.Held, stack.ItemID) {
			inv.Held = append(inv.Held, stack.ItemID)
		}
	}
	inv.Empty = inventorySize - inv.Occupied
	return inv
}

func (i Inventory) Same(o Inventory) bool {
	return slices.Equal(i.Held, o.Held) && slices.Equal(i.Changed, o.Changed) && i.Occupied == o.Occupied && i.Full == o.Full
}

func (p *Progress) TestsStacks() bool { return p.tree.stackTests }

func (p *Progress) InventoryChanged(inv Inventory, at time.Time) bool {
	match := func(c *registry.AdvancementCriterion) bool {
		if !c.Occupied.Matches(float64(inv.Occupied)) || !c.Full.Matches(float64(inv.Full)) ||
			!c.Empty.Matches(float64(inv.Empty)) {
			return false
		}
		items, stacks := inv.Held, inv.Stacks
		if len(c.Items) == 1 {
			items, stacks = inv.Changed, inv.ChangedStacks
		}
		for i, predicate := range c.Items {
			if i < len(c.ItemTests) && c.ItemTests[i] != nil {
				test := c.ItemTests[i]
				if !slices.ContainsFunc(stacks, test.Matches) {
					return false
				}
			} else if !slices.ContainsFunc(items, func(id int32) bool { return slices.Contains(predicate, id) }) {
				return false
			}
		}
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	awarded := p.fire(p.tree.heldAny, at, nil, match)
	for _, id := range inv.Changed {
		if p.fire(p.tree.heldBy[id], at, nil, match) {
			awarded = true
		}
	}
	return awarded
}

func (p *Progress) ChangedDimension(from, to string, at time.Time) bool {
	return p.trigger(TriggerChangedDimension, at, func(c *registry.AdvancementCriterion) bool {
		return (c.From == "" || c.From == from) && (c.To == "" || c.To == to)
	})
}

type Entity struct {
	Type, Dimension, Direct string
	Captain                 bool
	Baby                    bool
	Distance                float64
	Loot                    func() rules.LootEntity
	Blow                    *Blow
}

type Blow struct {
	Dealt, Taken     float64
	Blocked          bool
	Type             registry.DamageType
	Attacker, Direct func() rules.LootEntity
	Indirect         bool
}

func (e Entity) subjects() *Subjects {
	return &Subjects{By: map[string]func() rules.LootEntity{"entity": e.Loot}, Blow: e.Blow}
}

func typeMatches(want, got string) bool {
	if want == "" {
		return true
	}
	tag, isTag := strings.CutPrefix(want, "#")
	if !isTag {
		return want == got
	}
	id, ok := registry.EntityTypeID(got)
	return ok && registry.EntityTypeInTag(id, tag)
}

func (p *Progress) PlayerKilledEntity(victim Entity, at time.Time) bool {
	return p.triggerWith(TriggerPlayerKilledEntity, at, victim.subjects(), func(c *registry.AdvancementCriterion) bool {
		return typeMatches(c.Entity, victim.Type) && (c.Dimension == "" || c.Dimension == victim.Dimension) &&
			(c.Direct == "" || victim.Direct != "" && typeMatches(c.Direct, victim.Direct)) &&
			(!c.Captain || victim.Captain) && (!c.Projectile || victim.Direct != "") &&
			victim.Distance >= c.MinDistance
	})
}

func (p *Progress) HeroOfTheVillage(at time.Time) bool {
	return p.trigger(TriggerHeroOfTheVillage, at, func(*registry.AdvancementCriterion) bool { return true })
}

func (p *Progress) BeeNestDestroyed(block string, enchantments map[int32]int32, bees int, at time.Time) bool {
	return p.trigger(TriggerBeeNestDestroyed, at, func(c *registry.AdvancementCriterion) bool {
		return (c.Block == "" || c.Block == block) &&
			(c.Enchantment == "" || hasEnchantment(enchantments, c.Enchantment)) &&
			(c.Bees == 0 || int(c.Bees) == bees)
	})
}

func hasEnchantment(enchantments map[int32]int32, name string) bool {
	id, ok := registry.EnchantmentID(name)
	return ok && enchantments[id] >= 1
}

func (p *Progress) AvoidVibration(at time.Time) bool {
	return p.trigger(TriggerAvoidVibration, at, func(*registry.AdvancementCriterion) bool { return true })
}

func (p *Progress) SlideDownBlock(at time.Time) bool {
	return p.trigger(TriggerSlideDownBlock, at, func(*registry.AdvancementCriterion) bool { return true })
}

func (p *Progress) KillMobNearSculkCatalyst(at time.Time) bool {
	return p.trigger(TriggerKillMobNearCatalyst, at, func(*registry.AdvancementCriterion) bool { return true })
}

func (p *Progress) EntityKilledPlayer(killer Entity, at time.Time) bool {
	return p.triggerWith(TriggerEntityKilledPlayer, at, killer.subjects(), func(*registry.AdvancementCriterion) bool { return true })
}

type Standing struct {
	Feet     int32
	OnGround bool
	On       uint16
}

func (p *Progress) Location(biome string, inStructure func([]string) bool, s Standing, at time.Time) bool {
	return p.trigger(TriggerLocation, at, func(c *registry.AdvancementCriterion) bool {
		return (c.Biome == "" || c.Biome == biome) &&
			(c.Structures == nil || inStructure != nil && inStructure(c.Structures)) &&
			(c.Feet == nil || slices.Contains(c.Feet, s.Feet)) &&
			(c.SteppingOn == nil || s.OnGround && blockNamed(c.SteppingOn, s.On))
	})
}

func (p *Progress) ConsumeItem(item protocol.ItemStack, at time.Time) bool {
	return p.trigger(TriggerConsumeItem, at, func(c *registry.AdvancementCriterion) bool {
		return itemPasses(c, item)
	})
}

func (p *Progress) EnchantedItem(item protocol.ItemStack, levels int32, at time.Time) bool {
	return p.trigger(TriggerEnchantedItem, at, func(c *registry.AdvancementCriterion) bool {
		return itemPasses(c, item) && c.Levels.Matches(float64(levels))
	})
}

func (p *Progress) BredAnimals(parent, partner, child string, subj *Subjects, at time.Time) bool {
	return p.triggerWith(TriggerBredAnimals, at, subj, func(c *registry.AdvancementCriterion) bool {
		if c.Child != "" && !typeMatches(c.Child, child) {
			return false
		}
		return typeMatches(c.Parent, parent) && typeMatches(c.Partner, partner) ||
			typeMatches(c.Parent, partner) && typeMatches(c.Partner, parent)
	})
}

type Blocks struct {
	At     func(dx, dy, dz int32) uint16
	Loaded func(dx, dy, dz int32) bool
}

func blockNamed(blocks []string, state uint16) bool {
	name, _, ok := registry.BlockStateName(state)
	return ok && slices.ContainsFunc(blocks, func(want string) bool {
		tag, isTag := strings.CutPrefix(want, "#")
		return want == name || isTag && registry.BlockOf(state).InTag(registry.BlockTagOf(tag))
	})
}

func holds(cond *registry.AdvancementCondition, at Blocks) bool {
	switch {
	case len(cond.All) > 0:
		return !slices.ContainsFunc(cond.All, func(t registry.AdvancementCondition) bool { return !holds(&t, at) })
	case len(cond.Any) > 0:
		return slices.ContainsFunc(cond.Any, func(t registry.AdvancementCondition) bool { return holds(&t, at) })
	}
	state := at.At(cond.Offset[0], cond.Offset[1], cond.Offset[2])
	if !blockNamed(cond.Blocks, state) {
		return false
	}
	if cond.Smokey != nil {
		if at.Loaded != nil && !at.Loaded(cond.Offset[0], cond.Offset[1], cond.Offset[2]) ||
			rules.HiveSedated(at.At, cond.Offset[0], cond.Offset[1], cond.Offset[2]) != *cond.Smokey {
			return false
		}
	}
	for key, want := range cond.State {
		if p, known := registry.PropNamed(key); !known || !registry.StateHas(state, p) || registry.StateValue(state, p) != want {
			return false
		}
	}
	return true
}

func allHold(conds []registry.AdvancementCondition, at Blocks) bool {
	for i := range conds {
		if !holds(&conds[i], at) {
			return false
		}
	}
	return true
}

func (p *Progress) PlacedBlock(at Blocks, tool protocol.ItemStack, when time.Time) bool {
	return p.trigger(TriggerPlacedBlock, when, func(c *registry.AdvancementCriterion) bool {
		return itemPasses(c, tool) && allHold(c.Where, at)
	})
}

func (p *Progress) ItemUsedOnBlock(at Blocks, tool protocol.ItemStack, biome string, when time.Time) bool {
	return p.trigger(TriggerItemUsedOnBlock, when, func(c *registry.AdvancementCriterion) bool {
		return itemPasses(c, tool) && (c.WhereBiome == "" || c.WhereBiome == biome) &&
			allHold(c.Where, at)
	})
}

func (p *Progress) DefaultBlockUse(at Blocks, when time.Time) bool {
	return p.trigger(TriggerDefaultBlockUse, when, func(c *registry.AdvancementCriterion) bool {
		return len(c.Items) == 0 && allHold(c.Where, at)
	})
}

func (p *Progress) AnyBlockUse(at Blocks, tool protocol.ItemStack, when time.Time) bool {
	return p.trigger(TriggerAnyBlockUse, when, func(c *registry.AdvancementCriterion) bool {
		return itemPasses(c, tool) && allHold(c.Where, at)
	})
}

func (p *Progress) RecipeUnlocked(recipe string, at time.Time) bool {
	return p.trigger(TriggerRecipeUnlocked, at, func(c *registry.AdvancementCriterion) bool {
		return c.RecipeID == recipe
	})
}

func (p *Progress) UsedEnderEye(sqrDist float64, at time.Time) bool {
	return p.trigger(TriggerUsedEnderEye, at, func(c *registry.AdvancementCriterion) bool {
		r := c.Distance.Horizontal
		return (!r.HasMin || sqrDist >= r.Min*r.Min) && (!r.HasMax || sqrDist <= r.Max*r.Max)
	})
}

func (p *Progress) RaidOmen(at time.Time) bool {
	return p.trigger(TriggerRaidOmen, at, func(*registry.AdvancementCriterion) bool { return true })
}

func (p *Progress) AllayDropItemOnBlock(at Blocks, item protocol.ItemStack, when time.Time) bool {
	return p.trigger(TriggerAllayDropItemOnBlock, when, func(c *registry.AdvancementCriterion) bool {
		return itemPasses(c, item) && allHold(c.Where, at)
	})
}

func (p *Progress) ThrownItemPickedUp(byEntity bool, item protocol.ItemStack, other Entity, worn []int32, at time.Time) bool {
	trigger := TriggerThrownPickedUpByPlayer
	if byEntity {
		trigger = TriggerThrownPickedUpByEntity
	}
	return p.triggerWith(trigger, at, other.subjects(), func(c *registry.AdvancementCriterion) bool {
		return itemPasses(c, item) && typeMatches(c.Entity, other.Type) &&
			(!c.Adult || !other.Baby) && !slices.ContainsFunc(worn, func(id int32) bool { return slices.Contains(c.NotWearing, id) })
	})
}

func (p *Progress) TameAnimal(animal, variant string, subj *Subjects, at time.Time) bool {
	return p.triggerWith(TriggerTameAnimal, at, subj, func(c *registry.AdvancementCriterion) bool {
		return typeMatches(c.Entity, animal) && (c.Variant == "" || c.Variant == variant)
	})
}

type EntityInteraction struct {
	Type       string
	Baby       bool
	Variant    string
	Body       int32
	BodyDamage int32
	Loot       func() rules.LootEntity
}

func (e EntityInteraction) subjects() *Subjects {
	return &Subjects{By: map[string]func() rules.LootEntity{"entity": e.Loot}}
}

func (e EntityInteraction) matches(c *registry.AdvancementCriterion, item protocol.ItemStack, worn []int32) bool {
	return itemPasses(c, item) && typeMatches(c.Entity, e.Type) &&
		(!c.Baby || e.Baby) && (!c.Adult || !e.Baby) && (c.Variant == "" || c.Variant == e.Variant) &&
		(len(c.Body) == 0 || slices.Contains(c.Body, e.Body)) && (!c.BodyUndamaged || e.BodyDamage == 0) &&
		!slices.ContainsFunc(worn, func(id int32) bool { return slices.Contains(c.NotWearing, id) })
}

func (p *Progress) InteractedWithEntity(e EntityInteraction, held protocol.ItemStack, worn []int32, at time.Time) bool {
	return p.triggerWith(TriggerInteractedEntity, at, e.subjects(), func(c *registry.AdvancementCriterion) bool {
		return e.matches(c, held, worn)
	})
}

func (p *Progress) ShearedEquipment(e EntityInteraction, item protocol.ItemStack, worn []int32, at time.Time) bool {
	return p.triggerWith(TriggerShearedEquipment, at, e.subjects(), func(c *registry.AdvancementCriterion) bool {
		return e.matches(c, item, worn)
	})
}

func (p *Progress) FilledBucket(item protocol.ItemStack, at time.Time) bool {
	return p.trigger(TriggerFilledBucket, at, func(c *registry.AdvancementCriterion) bool {
		return itemPasses(c, item)
	})
}

func (p *Progress) EffectsChanged(active []rules.LootEffect, source string, subj *Subjects, at time.Time) bool {
	return p.triggerWith(TriggerEffectsChanged, at, subj, func(c *registry.AdvancementCriterion) bool {
		if c.Entity != "" && (source == "" || !typeMatches(c.Entity, source)) {
			return false
		}
		for _, want := range c.Effects {
			if !slices.ContainsFunc(active, func(e rules.LootEffect) bool { return e.Name == want }) {
				return false
			}
		}
		return rules.EffectsMatch(c.EffectStates, active)
	})
}

func (p *Progress) SummonedEntity(kind string, subj *Subjects, at time.Time) bool {
	return p.triggerWith(TriggerSummonedEntity, at, subj, func(c *registry.AdvancementCriterion) bool {
		return typeMatches(c.Entity, kind)
	})
}

func (p *Progress) SleptInBed(at time.Time) bool {
	return p.trigger(TriggerSleptInBed, at, func(*registry.AdvancementCriterion) bool { return true })
}

func (p *Progress) Tick(at time.Time) bool {
	return p.trigger(TriggerTick, at, func(*registry.AdvancementCriterion) bool { return true })
}

func (p *Progress) ShotCrossbow(item protocol.ItemStack, at time.Time) bool {
	return p.trigger(TriggerShotCrossbow, at, func(c *registry.AdvancementCriterion) bool {
		return itemPasses(c, item)
	})
}

func (p *Progress) VillagerTrade(playerY float64, at time.Time) bool {
	return p.trigger(TriggerVillagerTrade, at, func(c *registry.AdvancementCriterion) bool {
		return !c.HasMinY || playerY >= c.MinY
	})
}

func (p *Progress) CuredZombieVillager(subj *Subjects, at time.Time) bool {
	return p.triggerWith(TriggerCuredZombieVillager, at, subj, func(*registry.AdvancementCriterion) bool { return true })
}

func (p *Progress) ConstructBeacon(level int32, at time.Time) bool {
	return p.trigger(TriggerConstructBeacon, at, func(c *registry.AdvancementCriterion) bool {
		return level >= c.LevelMin && (c.LevelMax == 0 || level <= c.LevelMax)
	})
}

func (p *Progress) BrewedPotion(potion int32, at time.Time) bool {
	return p.trigger(TriggerBrewedPotion, at, func(c *registry.AdvancementCriterion) bool {
		return c.Potions == nil || slices.Contains(c.Potions, potion)
	})
}

func (p *Progress) FishingRodHooked(caught []protocol.ItemStack, at time.Time) bool {
	return p.trigger(TriggerFishingRodHooked, at, func(c *registry.AdvancementCriterion) bool {
		if len(c.Items) == 0 {
			return true
		}
		return slices.ContainsFunc(caught, func(stack protocol.ItemStack) bool { return predicateAccepts(c, 0, stack) })
	})
}

func (p *Progress) PlayerHurtProjectile(direct string, at time.Time) bool {
	return p.trigger(TriggerPlayerHurtEntity, at, func(c *registry.AdvancementCriterion) bool {
		return c.Direct != "" && typeMatches(c.Direct, direct)
	})
}

func (p *Progress) PlayerHurtEntity(victim Entity, at time.Time) bool {
	return p.triggerWith(TriggerPlayerHurtEntity, at, victim.subjects(), func(c *registry.AdvancementCriterion) bool {
		return c.Damage != nil
	})
}

func (p *Progress) PlayerHurtSmash(held int32, damage float64, at time.Time) bool {
	return p.trigger(TriggerPlayerHurtEntity, at, func(c *registry.AdvancementCriterion) bool {
		return c.SmashMin > 0 && damage >= c.SmashMin &&
			(len(c.Items) == 0 || slices.Contains(c.Items[0], held))
	})
}

func (p *Progress) KilledByArrow(victims []string, weapon protocol.ItemStack, subj *Subjects, at time.Time) bool {
	unique := map[string]bool{}
	for _, v := range victims {
		unique[v] = true
	}
	return p.triggerWith(TriggerKilledByArrow, at, subj, func(c *registry.AdvancementCriterion) bool {
		if !itemPasses(c, weapon) {
			return false
		}
		rest := slices.Clone(victims)
		for _, want := range c.Victims {
			i := slices.IndexFunc(rest, func(got string) bool { return typeMatches(want, got) })
			if i < 0 {
				return false
			}
			rest = slices.Delete(rest, i, i+1)
		}
		n := int32(len(unique))
		return n >= c.UniqueMin && (c.UniqueMax == 0 || n <= c.UniqueMax)
	})
}

func TypeOnly(names []string) []func() rules.LootEntity {
	out := make([]func() rules.LootEntity, len(names))
	for i, name := range names {
		out[i] = func() rules.LootEntity { return rules.LootEntity{Type: name} }
	}
	return out
}

func (p *Progress) ChanneledLightning(struck []string, subj *Subjects, at time.Time) bool {
	return p.triggerWith(TriggerChanneledLightning, at, subj, func(c *registry.AdvancementCriterion) bool {
		for _, want := range c.Victims {
			if !slices.ContainsFunc(struck, func(got string) bool { return typeMatches(want, got) }) {
				return false
			}
		}
		return true
	})
}

func (p *Progress) SpearMobs(stabbed int, at time.Time) bool {
	return p.trigger(TriggerSpearMobs, at, func(c *registry.AdvancementCriterion) bool {
		return stabbed >= int(c.Count)
	})
}

func (p *Progress) GeneratedContainerLoot(table string, at time.Time) bool {
	return p.trigger(TriggerContainerLoot, at, func(c *registry.AdvancementCriterion) bool {
		return c.LootTable == table
	})
}

func (p *Progress) RecipeCrafted(recipe string, used []protocol.ItemStack, at time.Time) bool {
	return p.recipeCrafted(TriggerRecipeCrafted, recipe, used, at)
}

func (p *Progress) CrafterRecipeCrafted(recipe string, used []protocol.ItemStack, at time.Time) bool {
	return p.recipeCrafted(TriggerCrafterRecipe, recipe, used, at)
}

func (p *Progress) recipeCrafted(trigger, recipe string, used []protocol.ItemStack, at time.Time) bool {
	return p.trigger(trigger, at, func(c *registry.AdvancementCriterion) bool {
		if c.RecipeID != recipe {
			return false
		}
		remaining := slices.Clone(used)
		for k := range c.Items {
			i := slices.IndexFunc(remaining, func(stack protocol.ItemStack) bool { return predicateAccepts(c, k, stack) })
			if i < 0 {
				return false
			}
			remaining = slices.Delete(remaining, i, i+1)
		}
		return true
	})
}

func (p *Progress) UsingItem(item protocol.ItemStack, lookingAt func() string, at time.Time) bool {
	var looked *string
	return p.trigger(TriggerUsingItem, at, func(c *registry.AdvancementCriterion) bool {
		if !itemPasses(c, item) {
			return false
		}
		if c.LookingAt == "" {
			return true
		}
		if looked == nil {
			name := lookingAt()
			looked = &name
		}
		return *looked == c.LookingAt
	})
}

func apart(d registry.AdvancementDistance, a, b [3]float64) bool {
	return d.Matches(float32(a[0]-b[0]), float32(a[1]-b[1]), float32(a[2]-b[2]))
}

func (p *Progress) Moved(trigger string, start, now [3]float64, at time.Time) bool {
	return p.trigger(trigger, at, func(c *registry.AdvancementCriterion) bool {
		return c.StartY.Matches(start[1]) && c.PlayerY.Matches(now[1]) && apart(c.Distance, start, now)
	})
}

func (p *Progress) FallAfterExplosion(impact, now [3]float64, cause string, at time.Time) bool {
	return p.trigger(TriggerFallAfterExplosion, at, func(c *registry.AdvancementCriterion) bool {
		return c.StartY.Matches(impact[1]) && apart(c.Distance, impact, now) && typeMatches(c.Entity, cause)
	})
}

func (p *Progress) LightningStrike(pos, bolt [3]float64, fires int, bystanders []string, at time.Time) bool {
	return p.trigger(TriggerLightningStrike, at, func(c *registry.AdvancementCriterion) bool {
		return c.Fires.Matches(float64(fires)) && apart(c.Distance, pos, bolt) &&
			(c.Entity == "" || slices.ContainsFunc(bystanders, func(t string) bool { return typeMatches(c.Entity, t) }))
	})
}

func (p *Progress) EnterBlock(at Blocks, when time.Time) bool {
	return p.trigger(TriggerEnterBlock, when, func(c *registry.AdvancementCriterion) bool {
		return allHold(c.Where, at)
	})
}

func itemPasses(c *registry.AdvancementCriterion, stack protocol.ItemStack) bool {
	return len(c.Items) == 0 || predicateAccepts(c, 0, stack)
}

func predicateAccepts(c *registry.AdvancementCriterion, i int, stack protocol.ItemStack) bool {
	if i < len(c.ItemTests) && c.ItemTests[i] != nil {
		return c.ItemTests[i].Matches(stack)
	}
	return slices.Contains(c.Items[i], stack.ItemID)
}

func (p *Progress) UsedTotem(item protocol.ItemStack, at time.Time) bool {
	return p.trigger(TriggerUsedTotem, at, func(c *registry.AdvancementCriterion) bool {
		return itemPasses(c, item)
	})
}

func (p *Progress) EntityHurtPlayer(b Blow, at time.Time) bool {
	projectile := b.Type.InTag(registry.DamageTypeTagIDIsProjectile)
	return p.triggerWith(TriggerEntityHurtPlayer, at, &Subjects{Blow: &b}, func(c *registry.AdvancementCriterion) bool {
		return c.Damage != nil || (!c.Projectile || projectile) && (!c.Blocked || b.Blocked)
	})
}

func (p *Progress) TargetHit(signal int32, from, hit [3]float64, at time.Time) bool {
	return p.trigger(TriggerTargetHit, at, func(c *registry.AdvancementCriterion) bool {
		return c.Signal.Matches(float64(signal)) && apart(c.Distance, from, hit)
	})
}

type Rider struct {
	Dimension, Vehicle string
	Passengers         []string
}

func (r Rider) holds(c *registry.AdvancementCriterion) bool {
	if c.Dimension != "" && c.Dimension != r.Dimension {
		return false
	}
	if c.Vehicle != "" && (r.Vehicle == "" || !typeMatches(c.Vehicle, r.Vehicle)) {
		return false
	}
	return c.Passenger == "" || slices.ContainsFunc(r.Passengers, func(t string) bool { return typeMatches(c.Passenger, t) })
}

func (p *Progress) StartedRiding(who Rider, at time.Time) bool {
	return p.trigger(TriggerStartedRiding, at, who.holds)
}

func (p *Progress) ItemDurabilityChanged(item protocol.ItemStack, durability, delta int32, who Rider, at time.Time) bool {
	return p.trigger(TriggerItemDurability, at, func(c *registry.AdvancementCriterion) bool {
		return itemPasses(c, item) && c.Durability.Matches(float64(durability)) && c.Delta.Matches(float64(delta)) && who.holds(c)
	})
}

func (p *Progress) RodeInLava(who Rider, start, now [3]float64, at time.Time) bool {
	return p.trigger(TriggerRideInLava, at, func(c *registry.AdvancementCriterion) bool {
		return who.holds(c) && apart(c.Distance, start, now)
	})
}
