package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const TypeBee = registry.EntityTypeBee

func init() {
	kinds[TypeBee] = &kind{
		name: "Bee", width: 0.55, height: 0.5, eyeHeight: 0.3,
		maxHealth: 10, speed: float64(float32(0.3)), attackDamage: 2, volume: 0.4, flying: true, flyPath: &beeFlight,
		babyWidth: 0.275, babyHeight: 0.25, babyEye: 0.15,
		temptTag:   &registry.ItemTagIDBeeFood,
		followPace: 1.25, temptPace: 1.25,
		sounds: MobSounds{
			Hurt:  registry.SoundEntityBeeHurt,
			Death: registry.SoundEntityBeeDeath,
		},
		ambientInterval: 120,
	}
	mobTracking[TypeBee] = tracking{rangeChunks: 8, updateInterval: 3}
}

const (
	beePriorityBreed        = 2
	beePriorityTempt        = 3
	beePriorityFollowParent = 5
)

const (
	beeFlyingSpeed     = float64(float32(0.6))
	beeAirAcceleration = float64(float32(0.02))
	beePitchTurn       = 20
	beeAttackPace      = 1.4
	beeStingDeath      = 1200
	// beeDrownAfter is the ticks in water before the bee starts to drown.
	beeDrownAfter  = 20
	beeWanderRange = 8
	beeWanderRise  = 7
	beeWanderTries = 10
)

const (
	BeeFlagRoll   = 2
	BeeFlagStung  = 4
	BeeFlagNectar = 8
)

type beeState struct {
	stung, nectar, rolling bool
	angerStartedNow        bool
	sinceSting             int
	underWater             int
	mem                    beeMemory
}

func (m *Mob) HasStung() bool { return m.bee.stung }

func (m *Mob) HasNectar() bool { return m.bee.nectar }

func (m *Mob) SetBeeState(stung, nectar bool) {
	m.SetMetadataBeeStung(stung)
	m.SetMetadataBeeNectar(nectar)
}

func (m *Mob) BeeFlags() uint8 {
	var f uint8
	if m.bee.rolling {
		f |= BeeFlagRoll
	}
	if m.bee.stung {
		f |= BeeFlagStung
	}
	if m.bee.nectar {
		f |= BeeFlagNectar
	}
	return f
}

func (m *Mob) Sting() {
	m.SetMetadataBeeStung(true)
	m.stopBeingAngry()
}

func beeGoals(m *Mob) []Goal {
	return []Goal{
		newFloatGoal(m),
		&beeAttackGoal{m: m},
		&beeEnterHiveGoal{m: m},
		&beeHurtByGoal{hurtByGoal{m: m, priority: priorityHurtBy, alertOthers: true, sight: true}},
		&breedGoal{m: m, priority: beePriorityBreed},
		&beeAngryTargetGoal{nearestTargetGoal{m: m, priority: priorityNearest, accept: func(t *tickView, p *Player) bool {
			return m.angryAt(t.w, p)
		}}},
		&temptGoal{m: m, priority: beePriorityTempt},
		&resetAngerGoal{m: m, alertSame: true},
		&beePollinateGoal{m: m},
		&followParentGoal{m: m, priority: beePriorityFollowParent},
		&beeLocateHiveGoal{m: m},
		&beeGoToHiveGoal{m: m},
		&beeGoToKnownFlowerGoal{m: m},
		&beeGrowCropGoal{m: m},
		&beeWanderGoal{m: m},
	}
}

type beeHurtByGoal struct{ hurtByGoal }

func (g *beeHurtByGoal) ShouldContinue(t *tickView) bool {
	return g.m.Angry() && g.hurtByGoal.ShouldContinue(t)
}

type beeAngryTargetGoal struct{ nearestTargetGoal }

func (g *beeAngryTargetGoal) beeCanTarget() bool { return g.m.Angry() && !g.m.bee.stung }

func (g *beeAngryTargetGoal) CanStart(t *tickView) bool {
	return g.beeCanTarget() && g.nearestTargetGoal.CanStart(t)
}

func (g *beeAngryTargetGoal) ShouldContinue(t *tickView) bool {
	return g.beeCanTarget() && g.m.TargetID != 0 && g.nearestTargetGoal.ShouldContinue(t)
}

type beeAttackGoal struct {
	m                *Mob
	ticksUntilAttack int
	window           canUseWindow
}

func (g *beeAttackGoal) Priority() int    { return 0 }
func (g *beeAttackGoal) Flags() GoalFlags { return GoalMove | GoalLook }

func (g *beeAttackGoal) CanStart(t *tickView) bool {
	return g.window.open(g.m.Age) && g.angryForCanUse() && g.holds(t)
}

func (g *beeAttackGoal) holds(t *tickView) bool {
	return g.m.targetIn(t) != nil && g.m.Angry() && !g.m.bee.stung
}

func (g *beeAttackGoal) angryForCanUse() bool {
	return !g.m.bee.angerStartedNow
}

func (g *beeAttackGoal) ShouldContinue(t *tickView) bool { return g.holds(t) }

func (g *beeAttackGoal) Start(*tickView) {
	g.m.stopSeeking()
	g.m.SetMetadataAggressive(true)
	g.ticksUntilAttack = 0
}

func (g *beeAttackGoal) Tick(t *tickView) {
	p := g.m.targetIn(t)
	if p == nil {
		return
	}
	g.m.seekToFly(p.X, p.Y, p.Z, beeAttackPace)
	if g.ticksUntilAttack > 0 {
		g.ticksUntilAttack--
	}
	if g.ticksUntilAttack == 0 && g.m.inMeleeReach(p) && g.m.seesTarget(t.w, p) {
		g.ticksUntilAttack = attackInterval
		t.events = append(t.events, MobEvent{Mob: g.m, Kind: MobAttackedPlayer, Damage: g.m.attackDamage(), Player: *p})
	}
}

func (g *beeAttackGoal) Stop(*tickView) {
	g.m.SetMetadataAggressive(false)
	g.m.stopSeeking()
}

func (g *beeAttackGoal) RequiresEveryTick() bool { return true }

type beeWanderGoal struct{ m *Mob }

func (g *beeWanderGoal) Priority() int    { return 8 }
func (g *beeWanderGoal) Flags() GoalFlags { return GoalMove }

func (g *beeWanderGoal) CanStart(*tickView) bool {
	return !g.m.flightOn() && g.m.Rand.Intn(10) == 0
}

func (g *beeWanderGoal) Start(t *tickView) {
	sin, cos := math.Sincos(float64(g.m.Yaw) * math.Pi / 180)
	base := math.Atan2(cos, -sin)
	for range beeWanderTries {
		angle := base + (g.m.Rand.Float64()*2-1)*math.Pi/2
		dist := math.Sqrt(g.m.Rand.Float64()) * beeWanderRange
		x := g.m.X + math.Cos(angle)*dist
		z := g.m.Z + math.Sin(angle)*dist
		y := g.m.Y + float64(g.m.Rand.Intn(2*beeWanderRise+1)-beeWanderRise)
		cell := cellAt(x, y, z)
		if flyCellPassable(t.w, cell.X, cell.Y, cell.Z, false, false, true) {
			g.m.seekTo(t.w, float64(cell.X)+0.5, float64(cell.Y)+0.5, float64(cell.Z)+0.5, 1.0, navReach)
			return
		}
	}
}

func (g *beeWanderGoal) ShouldContinue(*tickView) bool { return g.m.flightOn() }
func (g *beeWanderGoal) Tick(*tickView)                {}
func (g *beeWanderGoal) Stop(*tickView)                {}
func (g *beeWanderGoal) RequiresEveryTick() bool       { return false }

func (m *Mob) beeStep(t *tickView) {
	b := &m.bee
	m.beeMemoryStep(t)
	if p := m.targetIn(t); p != nil {
		m.SetMetadataBeeRolling(m.Angry() && !b.stung && Dist2(m.X, m.Y, m.Z, p.X, p.Y, p.Z) < 4)
	} else {
		m.SetMetadataBeeRolling(false)
	}
	if m.InWater() {
		b.underWater++
	} else {
		b.underWater = 0
	}
	if b.underWater > beeDrownAfter {
		if hurt := m.plainHurt(1, rules.DamageTypeDrown, false); hurt.BodyHurt {
			m.noteLastDamage(rules.DamageTypeDrown)
			t.events = append(t.events, MobEvent{Mob: m, Kind: MobBurned,
				DamageType: rules.DamageTypeDrown, Softened: hurt.Softened, NoBubble: true})
		}
	}
	if !b.stung {
		return
	}
	b.sinceSting++
	if b.sinceSting%5 == 0 && m.Rand.Intn(max(1, min(beeStingDeath-b.sinceSting, beeStingDeath))) == 0 {
		if hurt := m.plainHurt(m.Health, rules.DamageTypeGeneric, false); hurt.BodyHurt {
			m.noteLastDamage(rules.DamageTypeGeneric)
			t.events = append(t.events, MobEvent{Mob: m, Kind: MobBurned,
				DamageType: rules.DamageTypeGeneric, Softened: hurt.Softened})
		}
	}
}
