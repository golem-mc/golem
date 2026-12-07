package world

import (
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

const buddingGrowDie = 5

// Order matches Direction.values() because nextInt picks the face.
var buddingDirections = [6]string{"down", "up", "north", "south", "west", "east"}

var buddingOffsets = [6][3]int32{{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}}

var buddingNextStage = func() *[registry.BlockCount]registry.Block {
	t := new([registry.BlockCount]registry.Block)
	t[registry.BlockSmallAmethystBud] = registry.BlockMediumAmethystBud
	t[registry.BlockMediumAmethystBud] = registry.BlockLargeAmethystBud
	t[registry.BlockLargeAmethystBud] = registry.BlockAmethystCluster
	return t
}()

func (p *Physics) buddingAmethystTick(x, y, z int32, changes *[]BlockChange) {
	if p.rng.Intn(buddingGrowDie) != 0 {
		return
	}
	dir := p.rng.Intn(len(buddingDirections))
	facing := buddingDirections[dir]
	off := buddingOffsets[dir]
	gx, gy, gz := x+off[0], y+off[1], z+off[2]
	if gy < worldMinY || gy >= worldMinY+worldHeight {
		return
	}
	cur := p.w.BlockAt(gx, gy, gz)
	next := registry.BlockAir
	if fs := blocklogic.FluidOf(cur); p.airAt(gx, gy, gz) || (fs.Pure && fs.IsFullWater()) {
		next = registry.BlockSmallAmethystBud
	} else if n := buddingNextStage[registry.BlockOf(cur)]; n != registry.BlockAir && registry.StateValue(cur, registry.PropFacing) == facing {
		next = n
	}
	if next == registry.BlockAir {
		return
	}
	state, ok := registry.WithProp(next.DefaultState(), registry.PropFacing, facing)
	if !ok {
		return
	}
	state, _ = registry.WithBool(state, registry.PropWaterlogged, fluidHolding(cur).kind == fluidWater)
	p.setShaped(gx, gy, gz, state, changes)
}
