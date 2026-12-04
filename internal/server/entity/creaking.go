package entity

import (
	"github.com/golem-mc/golem/registry"

	"math"

	"github.com/golem-mc/golem/internal/server/rules"
)

const TypeCreaking = registry.EntityTypeCreaking

func init() {
	kinds[TypeCreaking] = &kind{
		name: "Creaking", width: 0.9, height: 2.7, eyeHeight: 2.3,
		maxHealth: 1, speed: float64(float32(0.4)), hostile: true,
		followRange: creakingFollowRange, attackDamage: 3, stepHeight: 1.0625,
		sounds: MobSounds{
			Ambient: registry.SoundEntityCreakingAmbient,
			Death:   registry.SoundEntityCreakingDeath,
			Step:    registry.SoundEntityCreakingStep,
		},
	}
	mobTracking[TypeCreaking] = tracking{rangeChunks: 8, updateInterval: 3}
}

const (
	creakingFollowRange   = 32
	creakingActivateDist2 = 144.0
	creakingCone          = 0.5
	creakingSwayTicks     = 8
	creakingAttackEvery   = 40
	creakingIdlePace      = 0.3
	creakingStrollPrio    = 6
	creakingMeleePrio     = 4
	creakingStuckLimit    = 4

	creakingSwayStatus   = 66
	creakingAttackStatus = 4
)

const CreakingTearDownTicks = 45

type creakingState struct {
	bound       bool
	home        Waypoint
	orphaned    bool
	frozen      bool
	active      bool
	tearingDown bool
	// sway counts the ticks the body is untouchable after a blow.
	sway             int
	swayDue, hurtDue bool
	stuckNow         bool
	stuck            int
}

type CreakingView struct {
	Frozen, Active, TearingDown bool
	Bound                       bool
	Home                        [3]int32
}

func (m *Mob) IsCreaking() bool { return m.Type == TypeCreaking }

func (m *Mob) CreakingView() CreakingView {
	c := &m.creaking
	return CreakingView{Frozen: c.frozen, Active: c.active, TearingDown: c.tearingDown,
		Bound: c.bound, Home: [3]int32{c.home.X, c.home.Y, c.home.Z}}
}

func (m *Mob) CreakingHome() (x, y, z int32, ok bool) {
	c := &m.creaking
	return c.home.X, c.home.Y, c.home.Z, c.bound
}

func (m *Mob) CanUsePortal() bool {
	return m.Type != TypeWither && (m.Type != TypeCreaking || !m.creaking.bound)
}

func (m *Mob) CreakingBind(x, y, z int32) {
	m.SetMetadataCreakingBound(true)
	m.creaking.home = Waypoint{x, y, z}
	m.InvalidateMetadataCreakingHome()
}

func (m *Mob) CreakingOrphaned(lost bool) { m.creaking.orphaned = lost }

func (m *Mob) CreakingTearingDown() bool { return m.creaking.tearingDown }

func (m *Mob) CreakingTearDown() { m.Discard() }

func (m *Mob) CreakingKillByHeart() {
	m.SetMetadataCreakingTearingDown(true)
	m.Kill()
}

func (m *Mob) CreakingStuckCheck() bool {
	c := &m.creaking
	if !c.stuckNow {
		c.stuck = 0
		return false
	}
	c.stuck++
	return c.stuck > creakingStuckLimit
}

func (m *Mob) creakingSounds(s MobSounds) MobSounds {
	if m.creaking.active {
		s.Ambient = registry.SoundNone
	}
	s.Hurt = registry.SoundEntityGenericHurt
	if m.creaking.bound {
		s.Hurt = registry.SoundEntityCreakingSway
	}
	return s
}

func (m *Mob) creakingShields(damageType registry.DamageType, entityBehind, byPlayer bool) bool {
	c := &m.creaking
	if !c.bound || m.Dead || rules.InvulnerabilityBypassed(damageType) {
		return false
	}
	if (byPlayer || entityBehind) && c.sway == 0 {
		c.sway = creakingSwayTicks
		c.swayDue, c.hurtDue = true, byPlayer
	}
	return true
}

func creakingGoals(m *Mob) []Goal {
	look := &lookAtPlayer{m: m, priority: hostileLookAt}
	return []Goal{
		newFloatGoal(m),
		&creakingFreezeGoal{m: m},
		&meleeAttackGoal{m: m, priority: creakingMeleePrio, interval: creakingAttackEvery, brain: true,
			swingStatus: creakingAttackStatus, swingSound: registry.SoundEntityCreakingAttack, swingPitch: m.VoicePitch},
		&gatedGoal{Goal: newBrainIdle(m, creakingStrollPrio, creakingIdlePace, look.player),
			enabled: func() bool { return m.TargetID == 0 }},
		look,
		&randomLookAround{m: m, priority: hostileLookAt},
	}
}

type creakingFreezeGoal struct{ m *Mob }

func (g *creakingFreezeGoal) Priority() int    { return 0 }
func (g *creakingFreezeGoal) Flags() GoalFlags { return GoalMove | GoalJump | GoalLook }

func (g *creakingFreezeGoal) CanStart(*tickView) bool       { return g.m.creaking.frozen }
func (g *creakingFreezeGoal) ShouldContinue(*tickView) bool { return g.m.creaking.frozen }
func (g *creakingFreezeGoal) Start(*tickView)               { g.m.stopSeeking() }
func (g *creakingFreezeGoal) Stop(*tickView)                {}
func (g *creakingFreezeGoal) RequiresEveryTick() bool       { return true }

func (g *creakingFreezeGoal) Tick(*tickView) {
	g.m.stopSeeking()
	g.m.VX, g.m.VZ = 0, 0
}

func (m *Mob) creakingStep(t *tickView) {
	c := &m.creaking
	if !m.Dead && c.bound && c.orphaned {
		m.Kill()
	}
	if c.sway > 0 {
		c.sway--
	}
	if m.Dead {
		return
	}
	if c.swayDue {
		c.swayDue = false
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobStatus, Status: creakingSwayStatus},
			MobEvent{Mob: m, Kind: MobActed, X: m.X, Y: m.Y, Z: m.Z},
			MobEvent{Mob: m, Kind: MobSounded, SoundID: registry.SoundEntityCreakingSway, Volume: m.SoundVolume(), Pitch: m.VoicePitch()})
	}
	if c.hurtDue {
		c.hurtDue = false
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobCreakingHurt})
	}
	if m.NoAI {
		return
	}
	near := m.creakingPlayers(t)
	c.stuckNow = false
	for _, p := range near {
		if m.containsPoint(p.X, playerEye(p), p.Z) {
			c.stuckNow = true
		}
	}
	frozen := m.creakingCanMove(t, near)
	if frozen != c.frozen {
		m.SetMetadataCreakingFrozen(frozen)
		sound := registry.SoundEntityCreakingUnfreeze
		if frozen {
			m.stopSeeking()
			m.VX, m.VZ = 0, 0
			sound = registry.SoundEntityCreakingFreeze
		}
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobActed, X: m.X, Y: m.Y, Z: m.Z},
			MobEvent{Mob: m, Kind: MobSounded, SoundID: sound, Volume: m.SoundVolume(), Pitch: m.VoicePitch()})
	}
	if c.active {
		m.creakingTarget(t, near)
	}
}

func (m *Mob) creakingPlayers(t *tickView) []*Player {
	var out []*Player
	for i := range t.players {
		p := &t.players[i]
		if p.Spectator || p.Dead {
			continue
		}
		if Dist2(m.X, m.Y, m.Z, p.X, p.Y, p.Z) < creakingFollowRange*creakingFollowRange {
			out = append(out, p)
		}
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && Dist2(m.X, m.Y, m.Z, out[j].X, out[j].Y, out[j].Z) <
			Dist2(m.X, m.Y, m.Z, out[j-1].X, out[j-1].Y, out[j-1].Z); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func (m *Mob) containsPoint(x, y, z float64) bool {
	half := m.width() / 2
	return x >= m.X-half && x < m.X+half && z >= m.Z-half && z < m.Z+half &&
		y >= m.Y && y < m.Y+m.height()
}

func (m *Mob) creakingCanMove(t *tickView, near []*Player) (frozen bool) {
	c := &m.creaking
	if len(near) == 0 {
		if c.active {
			m.creakingDeactivate(t)
		}
		return false
	}
	potential := false
	for _, p := range near {
		if !p.Huntable {
			continue
		}
		potential = true
		if (c.active && m.gazeDisguised(p)) || !m.lookedAt(t.w, p) {
			continue
		}
		if c.active {
			return true
		}
		if Dist2(m.X, m.Y, m.Z, p.X, p.Y, p.Z) < creakingActivateDist2 {
			m.SetMetadataCreakingActive(true)
			m.SetMetadataTargetID(p.EntityID)
			t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: registry.SoundEntityCreakingActivate, Volume: m.SoundVolume(), Pitch: m.VoicePitch()},
				MobEvent{Mob: m, Kind: MobEntityAction})
			return true
		}
	}
	if !potential && c.active {
		m.creakingDeactivate(t)
	}
	return false
}

func (m *Mob) creakingDeactivate(t *tickView) {
	m.SetMetadataCreakingActive(false)
	m.SetMetadataTargetID(0)
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: registry.SoundEntityCreakingDeactivate, Volume: m.SoundVolume(), Pitch: m.VoicePitch()},
		MobEvent{Mob: m, Kind: MobEntityAction})
}

func (m *Mob) creakingTarget(t *tickView, near []*Player) {
	var first *Player
	for _, p := range near {
		if p.Huntable && m.seesTarget(t.w, p) {
			if first == nil {
				first = p
			}
			if p.EntityID == m.TargetID {
				return
			}
		}
	}
	m.SetMetadataTargetID(0)
	if first != nil {
		m.SetMetadataTargetID(first.EntityID)
	}
}

func (m *Mob) lookedAt(w World, p *Player) bool {
	eyeY := m.Y + m.eyeHeight()
	yaw, pitch := p.Yaw*math.Pi/180, p.Pitch*math.Pi/180
	lx := -math.Sin(yaw) * math.Cos(pitch)
	ly := -math.Sin(pitch)
	lz := math.Cos(yaw) * math.Cos(pitch)
	for _, gaze := range [3]float64{eyeY, m.Y + 0.5, (eyeY + m.Y) / 2} {
		dx, dy, dz := m.X-p.X, gaze-playerEye(p), m.Z-p.Z
		dist := math.Sqrt(dx*dx + dy*dy + dz*dz)
		if dist == 0 {
			continue
		}
		if (lx*dx+ly*dy+lz*dz)/dist > 1-creakingCone && rayClearVisual(w, p.X, playerEye(p), p.Z, m.X, gaze, m.Z) {
			return true
		}
	}
	return false
}
