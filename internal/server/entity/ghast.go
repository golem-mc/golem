package entity

import (
	"github.com/golem-mc/golem/registry"

	"math"

	"github.com/golem-mc/golem/internal/server/rules"
)

const TypeGhast = registry.EntityTypeGhast

func init() {
	kinds[TypeGhast] = &kind{
		name: "Ghast", width: 4, height: 4, eyeHeight: 2.6,
		maxHealth: 10, speed: 0.06, hostile: true, followRange: 100,
		fireImmune: true, flying: true, volume: 5.0,
		sounds: MobSounds{
			Ambient: registry.SoundEntityGhastAmbient,
			Hurt:    registry.SoundEntityGhastHurt,
			Death:   registry.SoundEntityGhastDeath,
		},
	}
	mobTracking[TypeGhast] = tracking{rangeChunks: 10, updateInterval: 3}
}

const (
	ghastDefaultPower   = 1
	ghastWarnTick       = 10
	ghastShootTick      = 20
	ghastCooldown       = -40
	ghastSightSq        = 4096.0
	ghastMuzzle         = 4.0
	ghastTargetBand     = 4.0
	ghastTargetPriority = 1
	ghastFloatPrio      = 5
	ghastLookPrio       = 7
)

func (m *Mob) ReflectedFireballKills() bool { return m.Type == TypeGhast }

const ReflectedFireballDamage = 1000.0

func (m *Mob) HurtByReflectedFireball(flightVX, flightVZ float64, shooter HurtSource) HurtResult {
	m.reflected = true
	defer func() { m.reflected = false }()
	return m.HurtByProjectile(ReflectedFireballDamage, rules.DamageTypeFireball, flightVX, flightVZ, shooter, nil)
}

type ghastState struct {
	power    int
	charging bool
}

func (m *Mob) IsGhast() bool { return m.Type == TypeGhast }

func (m *Mob) GhastCharging() bool { return m.ghast.charging }

func (m *Mob) GhastExplosionPower() int { return m.ghast.power }

func (m *Mob) SetGhastExplosionPower(power int) { m.ghast.power = power }

func ghastGoals(m *Mob) []Goal {
	m.ghast.power = ghastDefaultPower
	return []Goal{
		&nearestTargetGoal{m: m, priority: ghastTargetPriority, accept: func(_ *tickView, p *Player) bool {
			return math.Abs(p.Y-m.Y) <= ghastTargetBand
		}},
		&flyingWander{m: m, priority: ghastFloatPrio, anywhere: true},
		&ghastLookGoal{m: m},
		&ghastShootGoal{m: m},
	}
}

const ghastHeadTurnSpeed = 10

type ghastLookGoal struct{ m *Mob }

func (g *ghastLookGoal) Priority() int                 { return ghastLookPrio }
func (g *ghastLookGoal) Flags() GoalFlags              { return GoalLook }
func (g *ghastLookGoal) CanStart(*tickView) bool       { return true }
func (g *ghastLookGoal) ShouldContinue(*tickView) bool { return true }
func (g *ghastLookGoal) Start(*tickView)               {}
func (g *ghastLookGoal) Stop(*tickView)                {}
func (g *ghastLookGoal) RequiresEveryTick() bool       { return true }

func (g *ghastLookGoal) Tick(t *tickView) {
	m := g.m
	dx, dz := m.VX, m.VZ
	if p := m.targetIn(t); p != nil {
		if Dist2(p.X, p.Y, p.Z, m.X, m.Y, m.Z) >= ghastSightSq {
			return
		}
		dx, dz = p.X-m.X, p.Z-m.Z
	}
	m.Yaw = float32(yawToward(dx, dz))
	m.HeadYaw = turnToward(m.HeadYaw, m.Yaw, ghastHeadTurnSpeed)
}

type ghastShootGoal struct {
	m          *Mob
	chargeTime int
}

func (g *ghastShootGoal) Priority() int                   { return ghastLookPrio }
func (g *ghastShootGoal) Flags() GoalFlags                { return 0 }
func (g *ghastShootGoal) CanStart(t *tickView) bool       { return g.m.targetIn(t) != nil }
func (g *ghastShootGoal) ShouldContinue(t *tickView) bool { return g.CanStart(t) }
func (g *ghastShootGoal) Start(*tickView)                 { g.chargeTime = 0 }
func (g *ghastShootGoal) Stop(*tickView)                  { g.m.SetMetadataGhastCharging(false) }
func (g *ghastShootGoal) RequiresEveryTick() bool         { return true }

func (g *ghastShootGoal) Tick(t *tickView) {
	m := g.m
	p := m.targetIn(t)
	if p == nil {
		return
	}
	if Dist2(p.X, p.Y, p.Z, m.X, m.Y, m.Z) < ghastSightSq && m.seesTarget(t.w, p) {
		g.chargeTime++
		if g.chargeTime == ghastWarnTick {
			t.events = append(t.events, MobEvent{Mob: m, Kind: MobGhastWarned})
		}
		if g.chargeTime == ghastShootTick {
			g.shoot(t, p)
			g.chargeTime = ghastCooldown
		}
	} else if g.chargeTime > 0 {
		g.chargeTime--
	}
	m.SetMetadataGhastCharging(g.chargeTime > ghastWarnTick)
}

func (g *ghastShootGoal) shoot(t *tickView, p *Player) {
	m := g.m
	vx, _, vz := lookVector(m.Yaw, m.Pitch)
	x, z := m.X+vx*ghastMuzzle, m.Z+vz*ghastMuzzle
	half := m.Y + m.height()*0.5
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobShotLargeFireball,
		X: x, Y: half + 0.5, Z: z,
		VX: p.X - x, VY: p.Y + p.height()*0.5 - (half + 0.5), VZ: p.Z - z,
		Radius: float64(m.ghast.power)})
}
