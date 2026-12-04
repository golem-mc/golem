package entity

import (
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func (m *Mob) walksOnPowderSnowByKind() bool {
	return m.inTag(registry.EntityTypeTagIDPowderSnowWalkableMobs)
}

type climbPowderSnowGoal struct{ m *Mob }

func (g *climbPowderSnowGoal) Priority() int {
	if g.m.Type == TypeEndermite {
		return priorityFloat
	}
	return priorityPanic
}

func (g *climbPowderSnowGoal) Flags() GoalFlags {
	return GoalJump
}

func (g *climbPowderSnowGoal) CanStart(t *tickView) bool {
	m := g.m
	if !m.wasInPowderSnow || !m.walksOnPowderSnowByKind() {
		return false
	}
	cell := m.cell()
	above := t.w.BlockAt(cell.X, cell.Y+1, cell.Z)
	return rules.IsPowderSnow(above) || len(world.CollisionBoxes(above)) == 0
}

func (g *climbPowderSnowGoal) Start(*tickView) {}

func (g *climbPowderSnowGoal) ShouldContinue(t *tickView) bool { return g.CanStart(t) }

func (g *climbPowderSnowGoal) Tick(*tickView) { g.m.jump = true }
func (g *climbPowderSnowGoal) Stop(*tickView) {}

func (g *climbPowderSnowGoal) RequiresEveryTick() bool { return true }
