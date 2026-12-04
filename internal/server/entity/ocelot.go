package entity

import (
	"github.com/golem-mc/golem/registry"
)

var ocelotKind = &kind{
	name:         "Ocelot",
	fireAverse:   true,
	width:        0.6,
	height:       0.7,
	maxHealth:    10,
	speed:        float64(float32(0.3)),
	attackDamage: 3,
	babyWidth:    0.3,
	babyHeight:   0.35,
	babyEye:      0.34375,
	temptTag:     &registry.ItemTagIDOcelotFood,
	sounds: MobSounds{
		Ambient: registry.SoundEntityOcelotAmbient,
		Hurt:    registry.SoundEntityOcelotHurt,
		Death:   registry.SoundEntityOcelotDeath,
	},

	temptPace:       0.6,
	strollPace:      0.8,
	ambientInterval: 900,
}

const (
	ocelotPriorityTempt  = 3
	ocelotPriorityAvoid  = 4
	ocelotPriorityLeap   = 7
	ocelotPriorityAttack = 8
	ocelotPriorityHunt   = 1
	ocelotPriorityBreed  = 9
	ocelotPriorityStroll = 10
	ocelotPriorityLookAt = 11
)

func ocelotGoals(m *Mob) []Goal {
	return []Goal{
		newFloatGoal(m),
		&mobTargetGoal{m: m, priority: ocelotPriorityHunt, victim: TypeChicken, unsighted: true},
		&mobTargetGoal{m: m, priority: ocelotPriorityHunt, unsighted: true, kinds: babyTurtleKinds, matches: isBabyTurtleAshore},
		&temptGoal{m: m, priority: ocelotPriorityTempt, canScare: true, scareOff: func() bool { return m.Trusting }},
		newFelineAvoidGoal(m, ocelotPriorityAvoid, func() bool { return !m.Trusting }),
		&leapAtTargetGoal{m: m, priority: ocelotPriorityLeap, yd: catLeapUp},
		&felineAttackGoal{m: m, priority: ocelotPriorityAttack},
		&breedGoal{m: m, priority: ocelotPriorityBreed},
		&randomStroll{m: m, priority: ocelotPriorityStroll},
		&lookAtPlayer{m: m, priority: ocelotPriorityLookAt, reach: 10},
	}
}

func (m *Mob) TryToTrust() bool {
	if m.Rand.Intn(tameOdds) != 0 {
		return false
	}
	m.SetMetadataTrusting(true)
	return true
}

func (m *Mob) TemptRunning() bool {
	for _, g := range m.ai.running {
		if _, ok := g.(*temptGoal); ok {
			return true
		}
	}
	return false
}

func ocelotSpawnOk(w SpawnWorld, rng Dice, x, y, z int32) bool {
	return rng.NextIntN(3) != 0 && ocelotSpawnGroundOk(w, x, y, z)
}

func ocelotSpawnGroundOk(w SpawnWorld, x, y, z int32) bool {
	if y < w.SeaLevel() {
		return false
	}
	below := registry.BlockOf(w.BlockAt(x, y-1, z))
	return below == registry.BlockGrassBlock || below.InTag(leavesBlocks)
}
