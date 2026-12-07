package entity

import (
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
)

func PlayerPortalInside(w World, prev, pos player.Position, dims rules.PlayerDimensions, gatewayOnly bool) (entry world.SpawnPos, state uint16) {
	hw := dims.Width / 2
	box := AABB{-hw, 0, -hw, hw, dims.Height, hw}
	if gatewayOnly {
		if x, y, z, ok := EndGatewayInside(w, box.moved(prev.X, prev.Y, prev.Z), box.moved(pos.X, pos.Y, pos.Z)); ok {
			return world.SpawnPos{X: x, Y: y, Z: z}, rules.EndGatewayState
		}
		return world.SpawnPos{}, 0
	}
	move := bodyMove{
		fx: prev.X, fy: prev.Y, fz: prev.Z,
		tx: pos.X, ty: pos.Y, tz: pos.Z,
		ax: pos.X - prev.X, az: pos.Z - prev.Z,
		axisSplit: true,
	}
	walkInside(w, []bodyMove{move}, box, func(x, y, z int32, cell uint16, _ int, from AABB, dx, dy, dz float64) bool {
		switch cell {
		case rules.EndPortalState:
			if !from.collidedAlongVector(dx, dy, dz, endPortalBox(x, y, z)) {
				return true
			}
		case rules.NetherPortalX, rules.NetherPortalZ, rules.EndGatewayState:
		default:
			return true
		}
		entry, state = world.SpawnPos{X: x, Y: y, Z: z}, cell
		return false
	})
	return
}

func endPortalBox(x, y, z int32) AABB {
	return AABB{float64(x), float64(y) + 6.0/16, float64(z), float64(x + 1), float64(y) + 12.0/16, float64(z + 1)}
}

func PortalArrivalPosition(from rules.BlockReader, to World, entry, exit world.SpawnPos, pos [3]float64, width, height float64, centered bool) [3]float64 {
	at := rules.NetherPortalPosition(from, to, entry, exit, pos, width, height, centered)
	if width > 4 || height > 4 {
		return at
	}
	halfHeight := height / 2
	center := [3]float64{at[0], at[1] + halfHeight, at[2]}
	allowed := AABB{at[0] - width/2, center[1], at[2] - width/2, at[0] + width/2, center[1] + 1, at[2] + width/2}.Inflate(1e-6)
	if free, ok := findFreePosition(to, allowed, center, width, height, width); ok {
		return [3]float64{free[0], free[1] - halfHeight, free[2]}
	}
	return at
}
