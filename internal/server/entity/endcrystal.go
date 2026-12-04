package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
)

const (
	EndCrystalSize          = 2.0
	EndCrystalTrackingRange = 16
	EndCrystalBlastPower    = 6.0
)

type EndCrystal struct {
	ID int32
	Place
	VX, VY, VZ   float64
	FallDistance float64
	ShowBottom   bool
	Invulnerable bool
	NoGravity    bool
	Beam         *[3]int32
	Dead         bool
	Silent       bool
}

func NewEndCrystal(id int32, x, y, z float64) *EndCrystal {
	return &EndCrystal{ID: id, X: x, Y: y, Z: z, ShowBottom: true}
}

func (c *EndCrystal) CapFall() { CapFallAccumulation(c.VY, &c.FallDistance) }

func (c *EndCrystal) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	half := EndCrystalSize / 2
	return c.X - half, c.Y, c.Z - half, c.X + half, c.Y + EndCrystalSize, c.Z + half
}

func EndCrystalPlacementBox(x, y, z int32) AABB {
	return AABB{float64(x), float64(y), float64(z), float64(x) + 1, float64(y) + 2, float64(z) + 1}
}

func (c *EndCrystal) HasBeam() bool { return c.Beam != nil }

func (c *EndCrystal) HidesBottom() bool { return !c.ShowBottom }

func (c *EndCrystal) FireCell() (x, y, z int32) {
	return int32(math.Floor(c.X)), int32(math.Floor(c.Y)), int32(math.Floor(c.Z))
}

func (c *EndCrystal) Overlaps(box AABB) bool {
	return box.Crosses(NewAABB(c.BlastBox()))
}

func (c *EndCrystal) ReachedByBlast(x, y, z, radius float64, harmless bool) bool {
	return !harmless && !c.Invulnerable && !c.Dead && rules.ExplosionInBlastRange(math.Sqrt(Dist2(x, y, z, c.X, c.Y, c.Z)), radius)
}

func EndCrystalCanStandOn(base, above uint16) bool {
	return rules.EndCrystalBase(base) && world.IsKnownAirState(above)
}
