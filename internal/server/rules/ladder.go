package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

func ladderFrontClicked(w BlockReader, ctx PlacementContext, x, y, z int32) bool {
	if ctx.ReplacingClickedOn {
		return false
	}
	off := protocol.FaceOffset[ctx.Face]
	state := w.BlockAt(x-off[0], y-off[1], z-off[2])
	return registry.BlockOf(state) == registry.BlockLadder && registry.StateValue(state, registry.PropFacing) == blocklogic.FaceName(int(ctx.Face))
}

func waterAt(w BlockReader, x, y, z int32) bool {
	f := blocklogic.FluidOf(w.BlockAt(x, y, z))
	return f.Kind == blocklogic.FluidWater && f.IsSource()
}

func waterFullAt(w BlockReader, x, y, z int32) bool {
	return blocklogic.FluidOf(w.BlockAt(x, y, z)).IsFullWater()
}
