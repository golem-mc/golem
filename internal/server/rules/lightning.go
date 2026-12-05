package rules

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	LightningChunkOdds = 100000

	LightningDamage = 5.0

	LightningIgniteTicks = 160

	DamageTypeLightningBolt = registry.DamageTypeLightningBolt
)

func LightningStrikes(rng *rand.Rand, odds int) bool {
	if odds <= 0 {
		odds = LightningChunkOdds
	}
	return rng.Intn(odds) == 0
}

type LightningBox struct {
	MinX, MinY, MinZ, MaxX, MaxY, MaxZ float64
}

func (b LightningBox) Hits(o LightningBox) bool {
	return b.MinX < o.MaxX && b.MaxX > o.MinX &&
		b.MinY < o.MaxY && b.MaxY > o.MinY &&
		b.MinZ < o.MaxZ && b.MaxZ > o.MinZ
}

func LightningSearchBox(x, y, z int32) LightningBox {
	return LightningBox{
		MinX: float64(x - 3), MinY: float64(y - 3), MinZ: float64(z - 3),
		MaxX: float64(x + 4), MaxY: math.MaxFloat64, MaxZ: float64(z + 4),
	}
}

func LightningHurtBox(x, y, z float64) LightningBox {
	return LightningBox{
		MinX: x - 3, MinY: y - 3, MinZ: z - 3,
		MaxX: x + 3, MaxY: y + 6 + 3, MaxZ: z + 3,
	}
}

func LightningPickTarget(rng *rand.Rand, cells [][3]int32) (x, y, z int32, ok bool) {
	if len(cells) == 0 {
		return 0, 0, 0, false
	}
	c := cells[rng.Intn(len(cells))]
	return c[0], c[1], c[2], true
}

func LightningThunderHitFire(fireTicks int) (next int, ignite bool) {
	fireTicks++
	return fireTicks, fireTicks == 0
}

func LightningLightsFire(w FireWorld, x, y, z int32) bool {
	state := w.BlockAt(x, y, z)
	return world.IsKnownAirState(state) && FireSurvivesAt(w, x, y, z)
}

func LightningFireOffset(rng *rand.Rand) (dx, dy, dz int32) {
	return int32(rng.Intn(3) - 1), int32(rng.Intn(3) - 1), int32(rng.Intn(3) - 1)
}

func LightningFiresAtStrike(difficulty uint8) bool {
	return difficulty == 2 || difficulty == 3
}
