package entity

import (
	"github.com/golem-mc/golem/registry"

	"math"
)

const TypeBlaze = registry.EntityTypeBlaze

func init() {
	kinds[TypeBlaze] = &kind{
		name: "Blaze", width: 0.6, height: 1.8,
		maxHealth: 20, speed: float64(float32(0.23)), hostile: true,
		followRange: 48, attackDamage: 6, fireImmune: true, waterSensitive: true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityBlazeAmbient,
			Hurt:    registry.SoundEntityBlazeHurt,
			Death:   registry.SoundEntityBlazeDeath,
		},
	}
	mobTracking[TypeBlaze] = tracking{rangeChunks: 8, updateInterval: 3}
}

const (
	blazeDefaultOffset  = 0.5
	blazeOffsetMode     = 0.5
	blazeOffsetSpread   = 6.891
	blazeOffsetEvery    = 100
	blazeRise           = 0.3
	blazeRiseEase       = 0.3
	blazeFallDamping    = 0.6
	blazeMeleeDistSq    = 4.0
	blazeMeleeCooldown  = 20
	blazeChargeTicks    = 60
	blazeBurstGap       = 6
	blazeBurstPause     = 100
	blazeBurstSteps     = 4
	blazeSpread         = 2.297
	blazeUnseenChase    = 5
	blazeWaterDamage    = 1.0
	blazeStrollPriority = 7
	blazeHomePriority   = 5
	blazeAttackPriority = 4
)

type blazeState struct {
	offset     float64
	nextOffset int
	charged    bool
}

func (m *Mob) IsBlaze() bool { return m.Type == TypeBlaze }

func (m *Mob) BlazeCharged() bool { return m.blaze.charged }

func blazeGoals(m *Mob) []Goal {
	m.blaze.offset = blazeDefaultOffset
	return []Goal{
		&hurtByGoal{m: m, priority: 1, alertOthers: true},
		&nearestTargetGoal{m: m, priority: 2},
		&blazeAttackGoal{m: m},
		&homeGoal{m: m, priority: blazeHomePriority, pace: 1},
		&randomStroll{m: m, priority: blazeStrollPriority},
		&lookAtPlayer{m: m, priority: hostileLookAt},
		&randomLookAround{m: m, priority: hostileLookAt},
	}
}

func (m *Mob) blazeStep(t *tickView) {
	if m.Dead {
		return
	}
	if !m.OnGround && m.VY < 0 {
		m.VY *= blazeFallDamping
	}
	if m.NoAI {
		return
	}
	b := &m.blaze
	b.nextOffset--
	if b.nextOffset <= 0 {
		b.nextOffset = blazeOffsetEvery
		b.offset = float64(float32(blazeOffsetMode + blazeOffsetSpread*(m.Rand.Float64()-m.Rand.Float64())))
	}
	if p := m.targetIn(t); p != nil && p.Y+p.eyeHeight() > m.Y+m.eyeHeight()+b.offset {
		m.VY += (float64(float32(blazeRise)) - m.VY) * blazeRiseEase
	}
}

type blazeAttackGoal struct {
	m          *Mob
	attackStep int
	attackTime int
	lastSeen   int
}

func (g *blazeAttackGoal) Priority() int    { return blazeAttackPriority }
func (g *blazeAttackGoal) Flags() GoalFlags { return GoalMove | GoalLook }

func (g *blazeAttackGoal) CanStart(t *tickView) bool { return g.m.targetIn(t) != nil }

func (g *blazeAttackGoal) ShouldContinue(t *tickView) bool { return g.CanStart(t) }

func (g *blazeAttackGoal) Start(*tickView) { g.attackStep = 0 }

func (g *blazeAttackGoal) Stop(*tickView) {
	g.m.SetMetadataBlazeCharged(false)
	g.lastSeen = 0
}

func (g *blazeAttackGoal) RequiresEveryTick() bool { return true }

func (g *blazeAttackGoal) Tick(t *tickView) {
	m := g.m
	g.attackTime--
	p := m.targetIn(t)
	if p == nil {
		return
	}
	seen := m.seesTarget(t.w, p)
	if seen {
		g.lastSeen = 0
	} else {
		g.lastSeen++
	}
	distSq := Dist2(m.X, m.Y, m.Z, p.X, p.Y, p.Z)
	follow := m.followRange()
	switch {
	case distSq < blazeMeleeDistSq:
		if !seen {
			return
		}
		if g.attackTime <= 0 {
			g.attackTime = blazeMeleeCooldown
			t.events = append(t.events, MobEvent{Mob: m, Kind: MobAttackedPlayer, Damage: m.attackDamage(), Player: *p})
		}
		m.seekTo(t.w, p.X, p.Y, p.Z, 1.0, navReach)
	case distSq < follow*follow && seen:
		g.burst(t, p, distSq)
		m.lookAtTarget(p)
	case g.lastSeen < blazeUnseenChase:
		m.seekTo(t.w, p.X, p.Y, p.Z, 1.0, navReach)
	}
}

func (g *blazeAttackGoal) burst(t *tickView, p *Player, distSq float64) {
	m := g.m
	if g.attackTime > 0 {
		return
	}
	g.attackStep++
	switch {
	case g.attackStep == 1:
		g.attackTime = blazeChargeTicks
		m.SetMetadataBlazeCharged(true)
	case g.attackStep <= blazeBurstSteps:
		g.attackTime = blazeBurstGap
	default:
		g.attackTime = blazeBurstPause
		g.attackStep = 0
		m.SetMetadataBlazeCharged(false)
	}
	if g.attackStep <= 1 {
		return
	}
	half := m.height() * 0.5
	sqd := math.Sqrt(math.Sqrt(distSq)) * 0.5
	dev := blazeSpread * sqd
	dx := p.X - m.X + dev*(m.Rand.Float64()-m.Rand.Float64())
	dy := p.Y + p.height()*0.5 - (m.Y + half)
	dz := p.Z - m.Z + dev*(m.Rand.Float64()-m.Rand.Float64())
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobShotFireball,
		X: m.X, Y: m.Y + half + 0.5, Z: m.Z, VX: dx, VY: dy, VZ: dz})
}
