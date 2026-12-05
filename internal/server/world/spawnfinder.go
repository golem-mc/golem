package world

import (
	"math"

	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

func (w *World) RespawnColumn(x, z int32) (SpawnPos, bool) {
	pos := ChunkPos{X: ChunkOf(float64(x)), Z: ChunkOf(float64(z))}
	chunk, _ := w.Acquire(pos)
	defer w.Release(pos)

	return respawnColumn(chunk, x, z, w.dim.minY, w.dim.height)
}

func respawnColumn(chunk *Chunk, x, z, minY, height int32) (SpawnPos, bool) {
	top := minY + height - 1
	empty := minY - 1
	var motion, solid, surface = empty, empty, empty
	for y := top; y >= minY; y-- {
		state := chunk.BlockAt(x&15, y, z&15)
		if state == airState {
			continue
		}
		if blocklogic.FluidOf(state).Pure {
			if motion == empty {
				motion = y
			}
			if surface == empty {
				surface = y
			}
			continue
		}
		blocksMotion := heightmapSolid(state)
		if motion == empty && blocksMotion {
			motion = y
		}
		if surface == empty {
			surface = y
		}
		if solid == empty && blocksMotion {
			solid = y
		}
	}

	if motion < minY {
		return SpawnPos{}, false
	}
	if surface <= motion && surface > solid {
		return SpawnPos{}, false
	}
	for y := motion + 1; y >= minY; y-- {
		state := chunk.BlockAt(x&15, y, z&15)
		if blocklogic.FluidOf(state).Pure {
			break
		}
		if !faceFullUp(state) {
			continue
		}
		return SpawnPos{X: x, Y: y + 1, Z: z}, true
	}
	return SpawnPos{}, false
}

func faceFullUp(state uint16) bool {
	return !blocklogic.FluidOf(state).Pure && registry.CollisionTopFull(state)
}

func (w *World) SpawnBoxClear(sp SpawnPos, width, height float64) bool {
	cx, cz := float64(sp.X)+0.5, float64(sp.Z)+0.5
	minX := int32(math.Floor(cx - width/2))
	maxX := int32(math.Floor(cx + width/2))
	minY := sp.Y
	maxY := int32(float64(sp.Y) + height)
	minZ := int32(math.Floor(cz - width/2))
	maxZ := int32(math.Floor(cz + width/2))
	for x := minX; x <= maxX; x++ {
		for y := minY; y <= maxY; y++ {
			for z := minZ; z <= maxZ; z++ {
				state := w.BlockAt(x, y, z)
				if blocklogic.FluidOf(state).Pure {
					return false
				}
				if !registry.BlockOf(state).NoCollision() {
					return false
				}
			}
		}
	}
	return true
}

func (w *World) FixupSpawnHeight(spawn SpawnPos, bodiesClear func(SpawnPos) bool) SpawnPos {
	pos := ChunkPos{X: ChunkOf(float64(spawn.X)), Z: ChunkOf(float64(spawn.Z))}
	chunk, _ := w.Acquire(pos)
	defer w.Release(pos)

	// the world's per-block lock is never taken. The box reaches the floor
	top := w.dim.minY + w.dim.height - 1
	clear := func(y int32) bool {
		if bodiesClear != nil && !bodiesClear(SpawnPos{X: spawn.X, Y: y, Z: spawn.Z}) {
			return false
		}
		for y2 := y; y2 <= y+1; y2++ {
			if y2 > top {
				continue
			}
			state := chunk.BlockAt(spawn.X&15, y2, spawn.Z&15)
			if blocklogic.FluidOf(state).Pure {
				return false
			}
			if !registry.BlockOf(state).NoCollision() {
				return false
			}
		}
		return true
	}

	y := spawn.Y
	for !clear(y) && y < top {
		y++
	}
	y--
	for clear(y) && y > w.dim.minY {
		y--
	}
	y++
	return SpawnPos{X: spawn.X, Y: y, Z: spawn.Z}
}

func (w *World) AdjustedSpawn(suggestion SpawnPos, boxClear, bodiesClear func(SpawnPos) bool) SpawnPos {
	radius := max(int64(w.IntRule(RuleRespawnRadius)), 0)
	if w.limit != nil {
		dist := int64(math.Floor(w.limit.DistanceTo(float64(suggestion.X), float64(suggestion.Z))))
		radius = min(radius, dist)
		if dist <= 1 {
			radius = 1
		}
	}
	side := 2*radius + 1
	count := min(side*side, 1024)
	coprime := int(count) - 1
	if count > 16 {
		coprime = 17
	}
	offset := w.rollN(int(count))
	for i := 0; i < int(count); i++ {
		value := (offset + coprime*i) % int(count)
		deltaX := value % int(side)
		deltaZ := value / int(side)
		candidate := SpawnPos{
			X: int32(int64(suggestion.X) + int64(deltaX) - radius),
			Z: int32(int64(suggestion.Z) + int64(deltaZ) - radius),
		}
		if place, ok := w.RespawnColumn(candidate.X, candidate.Z); ok && boxClear(place) {
			return place
		}
	}
	return w.FixupSpawnHeight(suggestion, bodiesClear)
}

func (w *World) FindSurfaceSpawn() SpawnPos {
	return findSpawnNear(0, 0, func(cx, cz int32) (SpawnPos, bool) {
		pos := ChunkPos{X: cx, Z: cz}
		c, _ := w.Acquire(pos)
		defer w.Release(pos)
		top := w.dim.minY + w.dim.height - 3
		for lx := range int32(16) {
			for lz := range int32(16) {
				for y := w.dim.minY; y < top; y++ {
					if faceFullUp(c.BlockAt(lx, y, lz)) && c.BlockAt(lx, y+1, lz) == airState && c.BlockAt(lx, y+2, lz) == airState {
						return SpawnPos{X: cx*16 + lx, Y: y + 1, Z: cz*16 + lz}, true
					}
				}
			}
		}
		return SpawnPos{}, false
	})
}
