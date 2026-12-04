package entity

import "math"

type homeState struct {
	center Waypoint
	radius int32
	set    bool
}

func (m *Mob) RestrictTo(x, y, z, radius int32) {
	m.home = homeState{center: Waypoint{x, y, z}, radius: radius, set: true}
}

func (m *Mob) HomeRestriction() (x, y, z, radius int32, ok bool) {
	h := &m.home
	return h.center.X, h.center.Y, h.center.Z, h.radius, h.set
}

func (m *Mob) withinHome(c Waypoint) bool {
	h := &m.home
	if !h.set {
		return true
	}
	dx, dy, dz := float64(c.X-h.center.X), float64(c.Y-h.center.Y), float64(c.Z-h.center.Z)
	return dx*dx+dy*dy+dz*dz < float64(h.radius)*float64(h.radius)
}

func (m *Mob) withinHomeAt(x, y, z float64) bool {
	h := &m.home
	if !h.set {
		return true
	}
	dx := float64(h.center.X) + 0.5 - x
	dy := float64(h.center.Y) + 0.5 - y
	dz := float64(h.center.Z) + 0.5 - z
	r := float64(h.radius)
	return dx*dx+dy*dy+dz*dz < r*r
}

func (m *Mob) homeRestricted(horizontalDist int) bool {
	h := &m.home
	if !h.set {
		return false
	}
	reach := float64(h.radius) + float64(horizontalDist) + 1
	dx, dy, dz := float64(h.center.X)+0.5-m.X, float64(h.center.Y)+0.5-m.Y, float64(h.center.Z)+0.5-m.Z
	return dx*dx+dy*dy+dz*dz < reach*reach
}

func (m *Mob) offsetTowardHome(dx, dy, dz, horizontalDist int) Waypoint {
	xt, zt := float64(dx), float64(dz)
	if h := &m.home; h.set && horizontalDist > 1 {
		half := float64(horizontalDist) / 2
		if m.X > float64(h.center.X) {
			xt -= m.Rand.Float64() * half
		} else {
			xt += m.Rand.Float64() * half
		}
		if m.Z > float64(h.center.Z) {
			zt -= m.Rand.Float64() * half
		} else {
			zt += m.Rand.Float64() * half
		}
	}
	return Waypoint{
		int32(math.Floor(xt + m.X)), int32(math.Floor(float64(dy) + m.Y)), int32(math.Floor(zt + m.Z)),
	}
}

type homeGoal struct {
	m        *Mob
	priority int
	pace     float64
	target   Waypoint
}

const (
	homeGoalSpread  = 16
	homeGoalSpreadY = 7
)

func (g *homeGoal) Priority() int    { return g.priority }
func (g *homeGoal) Flags() GoalFlags { return GoalMove }

func (g *homeGoal) CanStart(t *tickView) bool {
	m := g.m
	if m.withinHome(m.cell()) {
		return false
	}
	home := [2]float64{float64(m.home.center.X) + 0.5, float64(m.home.center.Z) + 0.5}
	var ok bool
	g.target, ok = posTowardsWalkable(t.w, m, homeGoalSpread, homeGoalSpreadY, home, math.Pi/2)
	return ok
}

func (g *homeGoal) Start(t *tickView) {
	g.m.seekTo(t.w, float64(g.target.X)+0.5, float64(g.target.Y), float64(g.target.Z)+0.5, g.pace, navReach)
}

func (g *homeGoal) ShouldContinue(*tickView) bool { return len(g.m.navOf().nav.path) > 0 }
func (g *homeGoal) Tick(*tickView)                {}
func (g *homeGoal) Stop(*tickView)                { g.m.stopSeeking() }
func (g *homeGoal) RequiresEveryTick() bool       { return false }
