package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const WolfDefaultCollar = "red"

const wolfFoodHeal = 2.0

var wolfGround = registry.BlockTagOf("minecraft:wolves_spawnable_on")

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

func IsWolfFood(item int32) bool { return registry.Item(item).InTag(registry.ItemTagIDWolfFood) }

func (m *Mob) FeedWolf(stack protocol.ItemStack) bool {
	if !m.Tamable.Tame || m.Health >= m.HealthCap() || !IsWolfFood(stack.ItemID) {
		return false
	}
	m.feedHeal(stack, 2, wolfFoodHeal)
	return true
}

func (m *Mob) DyeCollar(colour string) bool {
	if colour == "" || colour == m.Collar {
		return false
	}
	m.SetMetadataCollar(colour)
	return true
}

func (m *Mob) wolfCanMate(partner *Mob) bool {
	return m.Tamable.Tame && partner.Tamable.Tame && !partner.Tamable.SittingPose &&
		m.IsInLove() && partner.IsInLove()
}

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

const wolfShakeTicks = 42

type wolfShake struct {
	wet     bool
	shaking bool
	ticks   int
}

func (m *Mob) wolfWetStep(w World, events []MobEvent) []MobEvent {
	if m.Dead {
		return events
	}
	s := &m.wolf
	if s.wet && !s.shaking && len(m.nav.path) == 0 && m.OnGround {
		s.shaking, s.ticks = true, 0
		events = append(events, MobEvent{Mob: m, Kind: MobWolfShook})
	}
	if m.InWater() || rules.RainsOnBody(w, m.X, m.Y, m.Z, m.Y+m.BbHeight()) {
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

var wolfPreyKinds = []MobType{TypeSheep, TypeRabbit, TypeFox}

var skeletonKinds = mobKindsMatching(isSkeletonKind)

func isSkeletonKind(kind MobType) bool {
	switch kind {
	case TypeSkeleton, TypeStray, TypeBogged, TypeParched, TypeWitherSkeleton:
		return true
	}
	return false
}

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

type wolfAvoidGoal struct{ avoidGoal }

func newWolfAvoidGoal(m *Mob) *wolfAvoidGoal {
	g := &wolfAvoidGoal{avoidGoal{m: m,
		active: func() bool { return true }, maxDist: 24, walk: 1.5, sprint: 1.5,
		mobs: []MobType{TypeLlama, TypeTraderLlama}}}
	g.canFlee = g.avoidLlama
	return g
}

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
