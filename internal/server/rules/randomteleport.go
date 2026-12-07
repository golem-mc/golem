package rules

import (
	"iter"
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type RandomTeleportWorld interface {
	BlockReader
	BoxCollides(minX, minY, minZ, maxX, maxY, maxZ float64) bool
	ChunkLoadedAt(x, z int32) bool
	ClampToBorder(x, z float64) (float64, float64)
	MinY() int32
	LogicalHeight() int32
}

const randomTeleportAttempts = 16

func RandomTeleport(w RandomTeleportWorld, x, y, z float64, diameter float32, dice *rand.Rand) (nx, ny, nz float64, ok bool) {
	for target := range RandomTeleportTargets(w, x, y, z, diameter, dice) {
		if nx, ny, nz, ok := landRandomTeleport(w, target.X, target.Y, target.Z); ok {
			return nx, ny, nz, true
		}
	}
	return 0, 0, 0, false
}

func RandomTeleportTargets(w RandomTeleportWorld, x, y, z float64, diameter float32, dice *rand.Rand) iter.Seq[player.Position] {
	return func(yield func(player.Position) bool) {
		d := float64(diameter)
		minY := float64(w.MinY())
		maxY := minY + float64(w.LogicalHeight()) - 1
		for range randomTeleportAttempts {
			tx := x + (dice.Float64()-0.5)*d
			ty := math.Min(math.Max(y+(dice.Float64()-0.5)*d, minY), maxY)
			tz := z + (dice.Float64()-0.5)*d
			tx, tz = w.ClampToBorder(tx, tz)
			if w.ChunkLoadedAt(BlockOf(tx), BlockOf(tz)) && !yield(player.Position{X: tx, Y: ty, Z: tz}) {
				return
			}
		}
	}
}

func landRandomTeleport(w RandomTeleportWorld, x, y, z float64) (nx, ny, nz float64, ok bool) {
	bx, bz := int32(math.Floor(x)), int32(math.Floor(z))
	by := int32(math.Floor(y))
	landed := false
	for !landed && by > w.MinY() {
		if CanTeleportTo(w.BlockAt(bx, by-1, bz)) {
			landed = true
			continue
		}
		y--
		by--
	}
	if !landed {
		return 0, 0, 0, false
	}
	avoid := func(state uint16) bool {
		return registry.BlockOf(state).InTag(registry.TagIDConsumableDoesNotTeleportTo)
	}
	if avoid(w.BlockAt(bx, by-1, bz)) {
		return 0, 0, 0, false
	}
	const half, height = 0.3, 1.8
	minX, minZ, maxX, maxY, maxZ := x-half, z-half, x+half, y+height, z+half
	if w.BoxCollides(minX, y, minZ, maxX, maxY, maxZ) ||
		AnyBlockIn(w, minX, y, minZ, maxX, maxY, maxZ, func(s uint16) bool { return world.HoldsFluid(s) || avoid(s) }) {
		return 0, 0, 0, false
	}
	return x, y, z, true
}

func AnyBlockIn(w BlockReader, minX, minY, minZ, maxX, maxY, maxZ float64, match func(uint16) bool) bool {
	for cy := int32(math.Floor(minY)); cy <= int32(math.Floor(maxY)); cy++ {
		for cz := int32(math.Floor(minZ)); cz <= int32(math.Floor(maxZ)); cz++ {
			for cx := int32(math.Floor(minX)); cx <= int32(math.Floor(maxX)); cx++ {
				if match(w.BlockAt(cx, cy, cz)) {
					return true
				}
			}
		}
	}
	return false
}

func CanTeleportTo(state uint16) bool {
	return registry.BlockOf(state).InTag(registry.TagIDEntitiesCanTeleportTo)
}
