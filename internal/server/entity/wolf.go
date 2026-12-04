package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

// WolfDefaultCollar is the colour a collar starts as.
// vanilla: Wolf.DEFAULT_COLLAR_COLOR
const WolfDefaultCollar = "red"

// wolfFoodHeal is the health a meal restores when the item has no food
// component.
// vanilla: Wolf.mobInteract's feed(player, hand, itemStack, 2.0f, 2.0f)
const wolfFoodHeal = 2.0

// wolfGround marks the wolves_spawnable_on tag.
var wolfGround = registry.BlockTagOf("minecraft:wolves_spawnable_on")

// finalizeWolfVariant gives the wolf its pack's variant, the first member
// choosing it by the spawn context for the rest.
// vanilla: Wolf.finalizeSpawn
func (m *Mob) finalizeWolfVariant(dice Dice, ctx rules.SpawnContext, group *SpawnGroup) {
	if group != nil && group.wolfVariant != "" {
		m.Variant = group.wolfVariant
		return
	}
	if v, ok := rules.SelectVariantToSpawn("minecraft:wolf_variant", ctx, dice); ok {
		m.Variant = v
	}
	if group != nil {
		group.wolfVariant = m.Variant
	}
}

// IsWolfFood is the wolf_food item tag.
// vanilla: Wolf.isFood
func IsWolfFood(item int32) bool { return registry.Item(item).InTag(registry.ItemTagIDWolfFood) }

// FeedWolf heals a hurt tame wolf by a meal: twice the stack's nutrition, two
// when it has none. It reports false for a wolf at full health.
// vanilla: Wolf.mobInteract, TamableAnimal.feed
func (m *Mob) FeedWolf(stack protocol.ItemStack) bool {
	if !m.Tamable.Tame || m.Health >= m.healthCap() || !IsWolfFood(stack.ItemID) {
		return false
	}
	m.feedHeal(stack, 2, wolfFoodHeal)
	return true
}

// DyeCollar sets the collar to the colour a dye names and reports whether it
// changed.
// vanilla: Wolf.mobInteract
func (m *Mob) DyeCollar(colour string) bool {
	if colour == "" || colour == m.Collar {
		return false
	}
	m.SetMetadataCollar(colour)
	return true
}

// wolfCanMate is Wolf.canMate: both tame, the partner not sitting, both in
// love.
// vanilla: Wolf.canMate
func (m *Mob) wolfCanMate(partner *Mob) bool {
	return m.Tamable.Tame && partner.Tamable.Tame && !partner.Tamable.SittingPose &&
		m.IsInLove() && partner.IsInLove()
}

// breedWolf is Wolf.getBreedOffspring: a tame mother's pup is tame, owned by
// her owner and wears the parents' collars mixed; either parent's variant.
// vanilla: Wolf.getBreedOffspring
func (m *Mob) breedWolf(baby, partner *Mob) {
	if m.Tamable.Tame {
		baby.SetMetadataTamableTame(true)
		baby.SetMetadataTamableOwner(m.Tamable.Owner)
		baby.MaxHealth = tamedWolfHealth
		baby.SetMetadataHealth(tamedWolfHealth)
		baby.SetMetadataCollar(rules.MixedWoolColour(m.Collar, partner.Collar, m.Rand))
	}
	_, sounds, _ := VariantRegistries(TypeWolf)
	baby.SoundVariant = rules.RandomRegistryEntry(sounds, GoDice{m.Rand})
}

// wolfShakeTicks is a shake's length: Wolf.shakeAnim climbs 0.05 a tick as a
// float32, reaches 2.0 on the 41st, and the shake ends on the 42nd when
// shakeAnimO catches up.
const wolfShakeTicks = 42

// wolfShake is a wolf's wetness and shake clock.
type wolfShake struct {
	wet     bool
	shaking bool
	ticks   int
}

// wolfWetStep wets the wolf in water or rain and shakes it dry once it stands
// on the ground, off its path and out of the wet.
// vanilla: Wolf.aiStep, Wolf.tick
func (m *Mob) wolfWetStep(w World, events []MobEvent) []MobEvent {
	if m.Dead {
		return events
	}
	s := &m.wolf
	if s.wet && !s.shaking && len(m.nav.path) == 0 && m.OnGround {
		s.shaking, s.ticks = true, 0
		events = append(events, MobEvent{Mob: m, Kind: MobWolfShook})
	}
	if m.InWater() || rules.RainsOnBody(w, m.X, m.Y, m.Z, m.Y+m.height()) {
		s.wet = true
		if s.shaking {
			s.shaking, s.ticks = false, 0
			events = append(events, MobEvent{Mob: m, Kind: MobWolfShakeCancelled})
		}
		return events
	}
	if s.shaking {
		if s.ticks == 0 {
			pitch := float32((m.Rand.Float64()-m.Rand.Float64())*0.2 + 1)
			events = append(events, MobEvent{Mob: m, Kind: MobWolfShakeSound, Pitch: pitch}, MobEvent{Mob: m, Kind: MobEntityAction})
		}
		s.ticks++
		if s.ticks >= wolfShakeTicks {
			*s = wolfShake{}
		}
	}
	return events
}

// vanilla: Wolf.PREY_SELECTOR
var wolfPreyKinds = []MobType{TypeSheep, TypeRabbit, TypeFox}

var skeletonKinds = mobKindsMatching(isSkeletonKind)

// isSkeletonKind is AbstractSkeleton.
func isSkeletonKind(kind MobType) bool {
	switch kind {
	case TypeSkeleton, TypeStray, TypeBogged, TypeParched, TypeWitherSkeleton:
		return true
	}
	return false
}

// The wolf's goal priorities.
// vanilla: Wolf.registerGoals
const (
	wolfPriorityFloat  = 1
	wolfPanicPace      = 1.5
	wolfPriorityAvoid  = 3
	wolfPriorityLeap   = 4
	wolfPriorityMelee  = 5
	wolfPriorityBreed  = 7
	wolfPriorityStroll = 8
	wolfPriorityLook   = 10
	wolfPriorityHurtBy = 3
)

// wolfGoals wires float, the environmental-damage panic (fire, lava, cactus,
// lightning), the owner's quarrels, sitting, leap and bite at an attacker
// (the pack sharing the grudge), following the owner, breeding, stroll and
// two glances, begging, the prey hunts and llama avoidance.
// vanilla: Wolf.registerGoals
func wolfGoals(m *Mob) []goalEntry {
	return []goalEntry{
		newFloatGoal(m),
		{&panicGoal{m: m, tame: true, pace: wolfPanicPace, causes: panicEnvironmentalCauses}, priorityPanic, GoalMove, goalBrainTicks},
		{&ownerTargetGoal{m: m, byAttacker: true}, wolfPriorityOwnerHurtBy, GoalTarget, goalAlternateTicks},
		{&ownerTargetGoal{m: m}, wolfPriorityOwnerHurt, GoalTarget, goalAlternateTicks},
		{&sitGoal{m: m}, wolfPrioritySit, GoalMove | GoalJump, goalAlternateTicks},
		{&hurtByGoal{m: m, alertOthers: true}, wolfPriorityHurtBy, GoalTarget, goalAlternateTicks},
		{newWolfAvoidGoal(m), wolfPriorityAvoid, GoalMove, goalAlternateTicks},
		{&leapAtTargetGoal{m: m}, wolfPriorityLeap, GoalJump | GoalMove, goalAlternateTicks},
		{&nearestTargetGoal{m: m, accept: func(t *tickView, p *Player) bool { return m.angryAt(t.w, p) }}, 4, GoalTarget, goalAlternateTicks},
		{&meleeAttackGoal{m: m, followUnseen: true}, wolfPriorityMelee, GoalMove | GoalLook, goalEveryTick},
		{&mobTargetGoal{m: m, wildOnly: true, unsighted: true, kinds: wolfPreyKinds}, 5, GoalTarget, goalAlternateTicks},
		{&followOwnerGoal{m: m}, wolfPriorityFollowOwner, GoalMove | GoalLook, goalAlternateTicks},
		{&mobTargetGoal{m: m, wildOnly: true, unsighted: true, kinds: babyTurtleKinds, matches: isBabyTurtleAshore}, 6, GoalTarget, goalAlternateTicks},
		{&breedGoal{m: m}, wolfPriorityBreed, GoalMove | GoalLook, goalAlternateTicks},
		{&mobTargetGoal{m: m, unsighted: true, kinds: skeletonKinds}, 7, GoalTarget, goalAlternateTicks},
		{&randomStroll{m: m}, wolfPriorityStroll, GoalMove, goalAlternateTicks},
		{&resetAngerGoal{m: m, alertSame: true}, 8, 0, goalAlternateTicks},
		{&begGoal{m: m}, 9, GoalLook, goalAlternateTicks},
		{&lookAtPlayer{m: m}, wolfPriorityLook, GoalLook, goalBrainTicks},
		{&randomLookAround{m: m}, wolfPriorityLook, GoalMove | GoalLook, goalEveryTick},
	}
}

// wolfAvoidGoal adds the strength roll and target clearing to llama avoidance.
// vanilla: Wolf.WolfAvoidEntityGoal
type wolfAvoidGoal struct{ avoidGoal }

// newWolfAvoidGoal uses Wolf.registerGoals' distance and paces.
func newWolfAvoidGoal(m *Mob) *wolfAvoidGoal {
	g := &wolfAvoidGoal{avoidGoal{m: m,
		active: func() bool { return true }, maxDist: 24, walk: 1.5, sprint: 1.5,
		mobs: []MobType{TypeLlama, TypeTraderLlama}}}
	g.canFlee = g.avoidLlama
	return g
}

// avoidLlama rolls only after the nearest llama has a reachable escape path.
// vanilla: Wolf.WolfAvoidEntityGoal.canUse, avoidLlama
func (g *wolfAvoidGoal) avoidLlama(llama *Mob) bool {
	return !g.m.Tamable.Tame && llama.Horse.Strength >= int32(g.m.Rand.Intn(5))
}

func (g *wolfAvoidGoal) Start(t *tickView) {
	g.m.SetMetadataTargetID(0)
	g.avoidGoal.Start(t)
}

func (g *wolfAvoidGoal) Tick(t *tickView) {
	g.m.SetMetadataTargetID(0)
	g.avoidGoal.Tick(t)
}
