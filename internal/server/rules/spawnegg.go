package rules

import "github.com/golem-mc/golem/internal/protocol"

type SpawnEggWorld interface {
	CollisionEmpty(x, y, z int32) bool
	SpawnYOffset(x, y, z int32, movedUp bool, halfWidth float64) float64
}

func SpawnEggPosition(w SpawnEggWorld, x, y, z, face int32, halfWidth float64) (px, py, pz float64, sx, sy, sz int32) {
	sx, sy, sz = x, y, z
	if !w.CollisionEmpty(x, y, z) {
		off := protocol.FaceOffset[face]
		sx, sy, sz = x+off[0], y+off[1], z+off[2]
	}
	movedUp := sy != y && face == protocol.FaceTop
	return float64(sx) + 0.5, float64(sy) + w.SpawnYOffset(sx, sy, sz, movedUp, halfWidth), float64(sz) + 0.5, sx, sy, sz
}

func DispenserEggPosition(w SpawnEggWorld, x, y, z, face int32, halfWidth float64) (px, py, pz float64) {
	off := protocol.FaceOffset[face]
	sx, sy, sz := x+off[0], y+off[1], z+off[2]
	dy := 0.0
	if face != protocol.FaceTop {
		dy = w.SpawnYOffset(sx, sy, sz, false, halfWidth)
	}
	return float64(sx) + 0.5, float64(sy) + dy, float64(sz) + 0.5
}
