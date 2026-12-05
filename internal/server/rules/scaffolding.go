package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

const scaffoldingWalkSteps = 7

func ScaffoldingExtendTo(w BlockReader, x, y, z int32, ctx PlacementContext, minY, maxY int32) (tx, ty, tz int32, ok, tooHigh bool) {
	var direction int
	if ctx.Sneaking {
		direction = int(ctx.Face)
		if ctx.Inside {
			direction = blocklogic.Opposite(direction)
		}
	} else if ctx.Face == protocol.FaceTop {
		direction = registry.FacingIndex(PlayerDirection(ctx.Yaw))
	} else {
		direction = dirUp
	}
	delta := dirDeltas[direction]
	horizontal := direction >= dirNorth
	tx, ty, tz = x+delta[0], y+delta[1], z+delta[2]

	for steps := 0; !horizontal || steps < scaffoldingWalkSteps; {
		if ty < minY || ty > maxY {
			tooHigh = ty > maxY
			return
		}
		state := w.BlockAt(tx, ty, tz)
		if registry.BlockOf(state) != registry.BlockScaffolding {
			ok = CanBeReplaced(state, registry.BlockScaffolding, ctx)
			return
		}
		tx, ty, tz = tx+delta[0], ty+delta[1], tz+delta[2]
		if horizontal {
			steps++
		}
	}
	return
}
