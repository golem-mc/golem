package entity

import (
	"math"

	"github.com/golem-mc/golem/registry"
)

type restrictSunGoal struct{ m *Mob }

func (g *restrictSunGoal) Priority() int    { return priorityRestrictSun }
func (g *restrictSunGoal) Flags() GoalFlags { return 0 }

func (g *restrictSunGoal) CanStart(t *tickView) bool {
	return t.w.BrightOutside() && g.m.Worn[wornHead].Empty()
}

func (g *restrictSunGoal) Start(*tickView) { g.m.navOf().nav.avoidSun = true }

func (g *restrictSunGoal) ShouldContinue(t *tickView) bool {
	return g.CanStart(t)
}

func (g *restrictSunGoal) Tick(*tickView) {}

func (g *restrictSunGoal) Stop(*tickView) { g.m.navOf().nav.avoidSun = false }

func (g *restrictSunGoal) RequiresEveryTick() bool { return false }

type fleeSunGoal struct {
	m                         *Mob
	wantedX, wantedY, wantedZ float64
}

const fleeSunPace = 1.0

func (g *fleeSunGoal) Priority() int    { return priorityFleeSun }
func (g *fleeSunGoal) Flags() GoalFlags { return GoalMove }

func (g *fleeSunGoal) CanStart(t *tickView) bool {
	if g.m.TargetID != 0 {
		return false
	}
	if !t.w.BrightOutside() {
		return false
	}
	if g.m.FireTicks <= 0 {
		return false
	}
	if !g.m.seesSkyAbove(t.w) {
		return false
	}
	if !g.m.Worn[wornHead].Empty() {
		return false
	}
	return g.findHidePos(t.w)
}

func (g *fleeSunGoal) Start(t *tickView) {
	g.m.seekTo(t.w, g.wantedX, g.wantedY, g.wantedZ, fleeSunPace, navReach)
}

func (g *fleeSunGoal) ShouldContinue(*tickView) bool {
	return len(g.m.navOf().nav.path) > 0
}

func (g *fleeSunGoal) Tick(*tickView) {}

func (g *fleeSunGoal) Stop(*tickView) {}

func (g *fleeSunGoal) RequiresEveryTick() bool { return false }

func (g *fleeSunGoal) findHidePos(w World) bool {
	feet := g.m.cell()
	for range 10 {
		cand := Waypoint{
			X: feet.X + int32(g.m.Rand.Intn(20)) - 10,
			Y: feet.Y + int32(g.m.Rand.Intn(6)) - 3,
			Z: feet.Z + int32(g.m.Rand.Intn(20)) - 10,
		}
		if canSeeSkyAt(w, cand.X, cand.Y, cand.Z) {
			continue
		}
		if monsterWalkTargetValue(w, cand.X, cand.Y, cand.Z) >= 0 {
			continue
		}
		g.wantedX = float64(cand.X) + 0.5
		g.wantedY = float64(cand.Y)
		g.wantedZ = float64(cand.Z) + 0.5
		return true
	}
	return false
}

func canSeeSkyAt(w World, x, y, z int32) bool {
	return w.SkyLightAt(x, y, z) == 15
}

func (m *Mob) seesSkyAbove(w World) bool {
	c := m.cell()
	return canSeeSkyAt(w, c.X, c.Y, c.Z)
}

func monsterWalkTargetValue(w World, x, y, z int32) float64 {
	return 0.5 - cellLightDependentMagicValue(w, x, y, z)
}

func raiseCauldronNodes(w World, path []Waypoint) []Waypoint {
	for i, node := range path {
		if !registry.BlockOf(w.BlockAt(node.X, node.Y, node.Z)).InTag(registry.TagIDCauldrons) {
			continue
		}
		path[i].Y = node.Y + 1
		if i+1 < len(path) && node.Y >= path[i+1].Y {
			path[i+1].Y = node.Y + 1
		}
	}
	return path
}

func (m *Mob) trimForSun(w World, path []Waypoint) []Waypoint {
	o := m.navOf()
	if !o.nav.avoidSun {
		return path
	}
	if canSeeSkyAt(w, int32(math.Floor(o.X)), int32(math.Floor(o.Y+0.5)), int32(math.Floor(o.Z))) {
		return path
	}
	for i, node := range path {
		if canSeeSkyAt(w, node.X, node.Y, node.Z) {
			return path[:i]
		}
	}
	return path
}
