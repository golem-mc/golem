package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

var catKind = &kind{
	name:         "Cat",
	fireAverse:   true,
	width:        0.6,
	height:       0.7,
	eyeHeight:    0.35,
	maxHealth:    10,
	speed:        float64(float32(0.3)),
	attackDamage: 3,
	babyWidth:    0.3,
	babyHeight:   0.35,
	babyEye:      0.34375,
	temptTag:     &registry.ItemTagIDCatFood,
	sounds: MobSounds{
		Ambient: registry.SoundEntityCatStrayAmbient,
		Hurt:    registry.SoundEntityCatHurt,
		Death:   registry.SoundEntityCatDeath,
		Eat:     registry.SoundEntityCatEat,
	},

	panicPace:       1.5,
	temptPace:       0.6,
	strollPace:      0.8,
	ambientInterval: 120,
}

const (
	catPriorityTempt  = 4
	catPriorityBreed  = 10
	catPriorityStroll = 11
	catPriorityLookAt = 12
	catPriorityHunt   = 1
)

func catGoals(m *Mob) []goalEntry {
	m.catTempt = &temptGoal{m: m, untamed: true, canScare: true}
	return []goalEntry{
		newFloatGoal(m),
		{&panicGoal{m: m, tame: true}, priorityPanic, GoalMove, goalBrainTicks},
		{&mobTargetGoal{m: m, victim: TypeRabbit, wildOnly: true, unsighted: true}, catPriorityHunt, GoalTarget, goalAlternateTicks},
		{&mobTargetGoal{m: m, wildOnly: true, unsighted: true, kinds: babyTurtleKinds, matches: isBabyTurtleAshore}, catPriorityHunt, GoalTarget, goalAlternateTicks},
		{&sitGoal{m: m}, wolfPrioritySit, GoalMove | GoalJump, goalAlternateTicks},
		{&catRelaxOnOwnerGoal{m: m}, catPriorityRelax, GoalMove | GoalJump, goalAlternateTicks},
		{m.catTempt, catPriorityTempt, dynamicGoalFlags, goalAlternateTicks},
		{newFelineAvoidGoal(m, func() bool { return !m.Tamable.Tame }), catPriorityTempt, GoalMove, goalAlternateTicks},
		{newCatLieOnBedGoal(m), catPriorityLieOnBed, GoalMove | GoalJump, goalEveryTick},
		{&followOwnerGoal{m: m, stop: 5}, wolfPriorityFollowOwner, GoalMove | GoalLook, goalAlternateTicks},
		{newCatSitOnBlockGoal(m), catPrioritySitOn, GoalMove | GoalJump, goalEveryTick},
		{&leapAtTargetGoal{m: m, yd: catLeapUp}, catPriorityLeap, GoalJump | GoalMove, goalAlternateTicks},
		{&felineAttackGoal{m: m}, catPriorityAttack, GoalMove | GoalLook, goalEveryTick},
		{&breedGoal{m: m}, catPriorityBreed, GoalMove | GoalLook, goalAlternateTicks},
		{&randomStroll{m: m}, catPriorityStroll, GoalMove, goalAlternateTicks},
		{&lookAtPlayer{m: m, reach: 10}, catPriorityLookAt, GoalLook, goalBrainTicks},
	}
}

var babyTurtleKinds = []MobType{TypeTurtle}

func isBabyTurtleAshore(o *Mob) bool { return o.Type == TypeTurtle && o.IsBaby() && !o.InWater() }

func (m *Mob) finalizeCat(dice Dice, ctx rules.SpawnContext) {
	if v, ok := rules.SelectVariantToSpawn("minecraft:cat_variant", ctx, dice); ok {
		m.Variant = v
	}
	m.SoundVariant = rules.RandomRegistryEntry("minecraft:cat_sound_variant", dice)
}

func (m *Mob) BreedCat(baby, partner *Mob) {
	if m.Rand.Intn(2) == 0 {
		baby.Variant = partner.Variant
	} else {
		baby.Variant = m.Variant
	}
	if m.Tamable.Tame {
		baby.SetMetadataTamableTame(true)
		baby.SetMetadataTamableOwner(m.Tamable.Owner)
		baby.SetMetadataCollar(rules.MixedWoolColour(m.Collar, partner.Collar, m.Rand))
	}
}

func (m *Mob) catSounds() MobSounds {
	p := m.variantSounds()
	s := MobSounds{Hurt: p.Hurt, Death: p.Death, Eat: p.Eat, Ambient: p.Ambient}
	if !m.Tamable.Tame {
		s.Ambient = p.StrayAmbient
	}
	return s
}

func (m *Mob) catAmbient() registry.Sound {
	p := m.variantSounds()
	switch {
	case !m.Tamable.Tame:
		return p.StrayAmbient
	case m.IsInLove():
		return p.Purr
	case m.Rand.Intn(4) == 0:
		return p.Purreow
	}
	return p.Ambient
}

func (m *Mob) catTick(t *tickView) {
	if m.catTempt != nil && m.ai.isRunning(m.catTempt) && !m.Tamable.Tame && m.Age%100 == 0 {
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: m.variantSounds().BegForFood, Volume: 1, Pitch: 1})
	}
	if (m.Lying || m.RelaxStateOne) && m.Age%5 == 0 {
		volume := 0.6 + 0.4*(m.Rand.Float32()-m.Rand.Float32())
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: m.variantSounds().Purr, Volume: volume, Pitch: 1})
	}
}

func (m *Mob) FeedTamed(stack protocol.ItemStack) bool {
	if m.Health >= m.healthCap() {
		return false
	}
	m.feedHeal(stack, 1, 1)
	return true
}

func (m *Mob) felineDespawns() bool {
	switch m.Type {
	case TypeCat:
		return !m.Tamable.Tame && m.Age > 2400
	case TypeOcelot:
		return !m.Trusting && m.Age > 2400
	}
	return false
}

const felineTemptPace = 0.6

func (m *Mob) felineStance() {
	if m.Type != TypeCat && m.Type != TypeOcelot {
		return
	}
	n := &m.navOf().nav
	walking := len(n.path) > 0
	m.SetMetadataCrouching(walking && n.speedFactor == felineTemptPace)
	m.SetMetadataSprinting(walking && n.speedFactor == felineSprintPace)
}
