package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/world"
)

const (
	piglinCelebrateTicks = 300
	piglinDanceChance    = 0.1
	piglinDanceSpeed     = 0.6
	priorityCelebrate    = hostileStroll - 1
)

type celebrateState struct {
	celebrate, dance int
	x, y, z          int32
}

func (m *Mob) Dancing() bool { return m.isPiglin() && m.barter.dance > 0 }

func (m *Mob) endCelebration() {
	m.barter.celebrate = 0
	m.SetMetadataBarterDance(0)
}

func (m *Mob) celebrateStep(t *tickView) {
	c := &m.barter.celebrateState
	if c.celebrate > 0 {
		c.celebrate--
	}
	if c.dance > 0 {
		m.SetMetadataBarterDance(c.dance - 1)
	}
	if c.celebrate == 0 {
		m.SetMetadataBarterDance(0)
	}
	if m.Type != TypePiglin || m.TargetID == 0 || c.celebrate > 0 {
		return
	}
	if p := t.playerByID(m.TargetID); p != nil {
		if p.Dead {
			m.celebrateAt(p.X, p.Y, p.Z, false)
			if t.w.BoolRule(world.RuleForgiveDeadPlayers) {
				m.SetMetadataTargetID(0)
			}
		}
		return
	}
	if o := t.mobByID(m.TargetID); o != nil && !o.Alive() {
		m.celebrateAt(o.X, o.Y, o.Z, o.Type == TypeHoglin)
		m.SetMetadataTargetID(0)
	}
}

func (m *Mob) celebrateAt(x, y, z float64, hoglin bool) {
	c := &m.barter.celebrateState
	if hoglin && newLegacyRandom(m.GameTime).nextFloat() < piglinDanceChance {
		m.SetMetadataBarterDance(piglinCelebrateTicks)
	}
	c.celebrate = piglinCelebrateTicks
	c.x, c.y, c.z = int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))
}

func (m *Mob) celebrating() bool {
	b := &m.barter
	return b.celebrate > 0 && b.admiring == 0 && b.retreat == 0 && m.TargetID == 0
}

type celebrateGoal struct{ m *Mob }

func (g *celebrateGoal) Priority() int                 { return priorityCelebrate }
func (g *celebrateGoal) Flags() GoalFlags              { return GoalMove }
func (g *celebrateGoal) CanStart(*tickView) bool       { return g.m.celebrating() }
func (g *celebrateGoal) ShouldContinue(*tickView) bool { return g.m.celebrating() }
func (g *celebrateGoal) Start(*tickView)               {}
func (g *celebrateGoal) Stop(*tickView)                { g.m.stopSeeking() }
func (g *celebrateGoal) RequiresEveryTick() bool       { return true }

func (g *celebrateGoal) Tick(t *tickView) {
	m := g.m
	c := &m.barter.celebrateState
	reach, speed := 2.0, 1.0
	if m.barter.dance > 0 {
		reach, speed = 4, piglinDanceSpeed
	}
	x, y, z := float64(c.x)+0.5, float64(c.y), float64(c.z)+0.5
	if sqDist3(m.X, m.Y, m.Z, x, y, z) > reach*reach {
		m.seekTo(t.w, x, y, z, speed, 0)
	}
}
