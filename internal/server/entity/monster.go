package entity

import (
	"cmp"
	"math"
)

func (m *Mob) lightDependentMagicValue(w World) float64 {
	return cellLightDependentMagicValue(w, m.cell().X, int32(math.Floor(m.Y+m.eyeHeight())), m.cell().Z)
}

func cellLightDependentMagicValue(w World, x, y, z int32) float64 {
	return float64(lightMagicValue(w.MaxLocalRawLightAt(x, y, z)))
}

func lightMagicValue(raw uint8) float32 {
	f := float32(raw) / 15
	return f / (4 - 3*f)
}

const spiderLightHalf = 0.5

type spiderTargetGoal struct {
	nearestTargetGoal
}

func (g *spiderTargetGoal) CanStart(t *tickView) bool {
	if g.m.lightDependentMagicValue(t.w) >= spiderLightHalf {
		return false
	}
	return g.nearestTargetGoal.CanStart(t)
}

type spiderGolemTargetGoal struct{ mobTargetGoal }

func (g *spiderGolemTargetGoal) CanStart(t *tickView) bool {
	if g.m.lightDependentMagicValue(t.w) >= spiderLightHalf {
		return false
	}
	return g.mobTargetGoal.CanStart(t)
}

type spiderAttackGoal struct {
	meleeAttackGoal
}

func (g *spiderAttackGoal) CanStart(t *tickView) bool {
	if len(g.m.Passengers) > 0 {
		return false
	}
	return g.meleeAttackGoal.CanStart(t)
}

func (g *spiderAttackGoal) ShouldContinue(t *tickView) bool {
	if len(g.m.Passengers) > 0 {
		return false
	}
	if g.m.lightDependentMagicValue(t.w) >= spiderLightHalf && g.m.Rand.Intn(100) == 0 {
		g.m.SetMetadataTargetID(0)
		return false
	}
	return g.meleeAttackGoal.ShouldContinue(t)
}

const (
	creeperMaxSwell        = 30
	creeperExplosionRadius = 3
	creeperSwellStartSq    = 9.0
	creeperSwellStopSq     = 49.0
)

type swellGoal struct {
	m        *Mob
	targetID int32
}

func (g *swellGoal) Priority() int    { return 2 }
func (g *swellGoal) Flags() GoalFlags { return GoalMove }

func (g *swellGoal) CanStart(t *tickView) bool {
	if g.m.SwellDir > 0 {
		return true
	}
	p := g.m.targetIn(t)
	return p != nil && Dist2(g.m.X, g.m.Y, g.m.Z, p.X, p.Y, p.Z) < creeperSwellStartSq
}

func (g *swellGoal) Start(t *tickView) {
	g.m.stopSeeking()
	g.targetID = g.m.TargetID
}

func (g *swellGoal) ShouldContinue(t *tickView) bool {
	return g.CanStart(t)
}

func (g *swellGoal) Stop(*tickView) { g.targetID = 0 }

func (g *swellGoal) RequiresEveryTick() bool { return true }

func (g *swellGoal) Tick(t *tickView) {
	if g.m.Ignited {
		g.m.SetMetadataSwellDir(1)
		return
	}
	p := g.m.targetByID(t, g.targetID)
	if p == nil {
		g.m.SetMetadataSwellDir(-1)
		return
	}
	if Dist2(g.m.X, g.m.Y, g.m.Z, p.X, p.Y, p.Z) > creeperSwellStopSq {
		g.m.SetMetadataSwellDir(-1)
		return
	}
	if !g.m.seesTarget(t.w, p) {
		g.m.SetMetadataSwellDir(-1)
		return
	}
	g.m.SetMetadataSwellDir(1)
}

func (m *Mob) targetByID(t *tickView, id int32) *Player {
	if id == 0 {
		return nil
	}
	for i := range t.players {
		if p := &t.players[i]; p.EntityID == id {
			return p
		}
	}
	if o := t.mobByID(id); o != nil && o.Alive() {
		p := o.asTarget()
		return &p
	}
	return nil
}

func (m *Mob) Ignite() {
	m.SetMetadataIgnited(true)
	m.SetMetadataSwellDir(1)
}

func (m *Mob) fuseStep(w World, events []MobEvent) ([]MobEvent, bool) {
	if m.Type == TypeSulfurCube {
		return m.sulfurFuseStep(w, events)
	}
	return m.swellStep(events)
}

func (m *Mob) swellStep(events []MobEvent) ([]MobEvent, bool) {
	if m.SwellDir > 0 && m.swell == 0 {
		events = append(events, MobEvent{Mob: m, Kind: MobPrimed})
	}
	m.swell += m.SwellDir
	if m.swell < 0 {
		m.swell = 0
	}
	if m.swell < m.MaxSwell {
		return events, false
	}
	m.swell = m.MaxSwell
	radius := float64(m.ExplosionRadius)
	if m.Powered {
		radius *= 2
	}
	events = append(events, MobEvent{
		Mob: m, Kind: MobExploded,
		X: m.X, Y: m.Y, Z: m.Z, Radius: radius,
	})
	m.gone = true
	return events, true
}

const (
	leapMinDistSq = 4.0
	leapMaxDistSq = 16.0
	leapUpward    = 0.4
	leapForward   = 0.4
)

type leapAtTargetGoal struct {
	m        *Mob
	priority int
	yd       float64
	tx, tz   float64
}

func (g *leapAtTargetGoal) Priority() int    { return g.priority }
func (g *leapAtTargetGoal) Flags() GoalFlags { return GoalJump | GoalMove }

func (g *leapAtTargetGoal) CanStart(t *tickView) bool {
	p := g.m.targetIn(t)
	if p == nil {
		return false
	}
	d := Dist2(g.m.X, g.m.Y, g.m.Z, p.X, p.Y, p.Z)
	if d < leapMinDistSq || d > leapMaxDistSq || !g.m.OnGround {
		return false
	}
	if g.m.Rand.Intn(reducedTickDelay(5)) != 0 {
		return false
	}
	g.tx, g.tz = p.X, p.Z
	return true
}

func (g *leapAtTargetGoal) ShouldContinue(*tickView) bool { return !g.m.OnGround }

func (g *leapAtTargetGoal) Start(*tickView) {
	dx, dz := g.tx-g.m.X, g.tz-g.m.Z
	if l2 := dx*dx + dz*dz; l2 > 1e-7 {
		l := math.Sqrt(l2)
		g.m.VX = dx/l*leapForward + g.m.VX*0.2
		g.m.VZ = dz/l*leapForward + g.m.VZ*0.2
	}
	g.m.VY = cmp.Or(g.yd, leapUpward)
	g.m.OnGround = false
}

func (g *leapAtTargetGoal) Tick(*tickView)          {}
func (g *leapAtTargetGoal) Stop(*tickView)          {}
func (g *leapAtTargetGoal) RequiresEveryTick() bool { return false }
