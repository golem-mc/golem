package rules

import (
	"math"

	"github.com/golem-mc/golem/registry"
)

const (
	BoatHalfWidth = 0.6875
	BoatHeight    = 0.5625
)

const BoatSeatY = 0.1875

const RaftSeatY = 0.5

func BoatSeatOffset(raft, chest bool, count, index int, animal bool, yaw float32) (dx, dy, dz float64) {
	along := 0.0
	if chest {
		along = 0.15
	}
	if count > 1 {
		if index == 0 {
			along = 0.2
		} else {
			along = -0.6
		}
		if animal {
			along += 0.2
		}
	}
	seatY := BoatSeatY
	if raft {
		seatY = RaftSeatY
	}
	rad := float64(yaw) * math.Pi / 180
	return -along * math.Sin(rad), seatY, along * math.Cos(rad)
}

type BoatWorld interface {
	ClipAnyFluid(ox, oy, oz, dx, dy, dz, reach float64) (x, y, z int32, liquid, hit bool)
	BlockAt(x, y, z int32) uint16
	BoxCollides(minX, minY, minZ, maxX, maxY, maxZ float64) bool
}

func BoatSpot(w BoatWorld, ex, ey, ez, dx, dy, dz, reach float64) (x, y, z float64, ok bool) {
	cx, cy, cz, liquid, hit := w.ClipAnyFluid(ex, ey, ez, dx, dy, dz, reach)
	if !hit {
		return 0, 0, 0, false
	}

	top := float64(cy) + 1
	if liquid {
		top = float64(cy) + FluidSurfaceHeight(w.BlockAt(cx, cy, cz), w.BlockAt(cx, cy+1, cz))
	}
	x, y, z, crossed := rayIntoBox(ex, ey, ez, dx, dy, dz, float64(cx), float64(cy), float64(cz), top)
	return x, y, z, crossed
}

func BoatFits(w BoatWorld, x, y, z float64) bool {
	return !w.BoxCollides(x-BoatHalfWidth, y, z-BoatHalfWidth,
		x+BoatHalfWidth, y+BoatHeight, z+BoatHalfWidth)
}

func FluidSurfaceHeight(state, above uint16) float64 {
	block := registry.BlockOf(state)
	if registry.BlockOf(above) == block ||
		block == registry.BlockWater && registry.StateBool(above, registry.PropWaterlogged) {
		return 1
	}

	level, _ := registry.StateInt(state, registry.PropLevel)
	if level <= 0 || level >= 8 {
		return 8.0 / 9
	}
	return (8.0 - float64(level)) / 9
}

func BoatDismountSpot(w BoatWorld, x, y, z float64, yaw float32, poses []DismountPose) (px, py, pz float64) {
	maxY := y + BoatHeight

	half := (BoatHalfWidth*2*math.Sqrt2 + poses[0].Dims.Width + 1e-5) / 2
	rad := float64(yaw) * math.Pi / 180
	dx, dz := -math.Sin(rad), math.Cos(rad)
	if scale := math.Max(math.Abs(dx), math.Abs(dz)); scale != 0 {
		dx, dz = dx/scale, dz/scale
	}
	tx, tz := x+dx*half, z+dz*half
	ax, az := int32(math.Floor(tx)), int32(math.Floor(tz))
	ay := int32(math.Floor(maxY))

	if IsWater(w.BlockAt(ax, ay-1, az)) {
		return x, maxY, z
	}
	var cands [2][3]float64
	n := 0
	if h := DismountHeightAt(w, ax, ay, az); CanDismountInBlock(h) {
		cands[n] = [3]float64{tx, float64(ay) + h, tz}
		n++
	}
	if h := DismountHeightAt(w, ax, ay-1, az); CanDismountInBlock(h) {
		cands[n] = [3]float64{tx, float64(ay-1) + h, tz}
		n++
	}
	for _, p := range poses {
		halfW := p.Dims.Width / 2
		for j := 0; j < n; j++ {
			c := cands[j]
			if !w.BoxCollides(c[0]-halfW, c[1], c[2]-halfW, c[0]+halfW, c[1]+p.Dims.Height, c[2]+halfW) {
				return c[0], c[1], c[2]
			}
		}
	}
	return x, maxY, z
}

func DismountHeightAt(w BoatWorld, x, y, z int32) float64 {
	if h := registry.CollisionHeight(w.BlockAt(x, y, z)); h > 0 {
		return h
	}
	if bh := registry.CollisionHeight(w.BlockAt(x, y-1, z)); bh >= 1 {
		return bh - 1
	}
	return math.Inf(-1)
}

func CanDismountInBlock(height float64) bool {
	return !math.IsInf(height, 0) && height < 1
}

func rayIntoBox(ox, oy, oz, dx, dy, dz, loX, loY, loZ, hiY float64) (px, py, pz float64, ok bool) {
	var t float64
	cross := func(o, d, lo, hi float64) {
		if d == 0 {
			return
		}
		b := lo
		if d < 0 {
			b = hi
		}
		if ti := (b - o) / d; ti > t {
			t = ti
		}
	}
	cross(ox, dx, loX, loX+1)
	cross(oy, dy, loY, hiY)
	cross(oz, dz, loZ, loZ+1)
	if t < 0 {
		t = 0
	}
	px, py, pz = ox+dx*t, oy+dy*t, oz+dz*t

	const eps = 1e-9
	ok = px >= loX-eps && px <= loX+1+eps &&
		py >= loY-eps && py <= hiY+eps &&
		pz >= loZ-eps && pz <= loZ+1+eps
	return px, py, pz, ok
}
