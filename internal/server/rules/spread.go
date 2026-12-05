package rules

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/registry"
)

const spreadMaxIterations = 10000

type SpreadPoint struct{ X, Z float64 }

type SpreadArea struct {
	MinX, MinZ, MaxX, MaxZ float64
	MaxHeight, MinY        int32
}

func (p SpreadPoint) dist(o SpreadPoint) float64 {
	dx, dz := p.X-o.X, p.Z-o.Z
	return math.Sqrt(dx*dx + dz*dz)
}

func (p *SpreadPoint) randomize(r *rand.Rand, a SpreadArea) {
	p.X = spreadNextDouble(r, a.MinX, a.MaxX)
	p.Z = spreadNextDouble(r, a.MinZ, a.MaxZ)
}

func spreadNextDouble(r *rand.Rand, lo, hi float64) float64 {
	if lo >= hi {
		return lo
	}
	return r.Float64()*(hi-lo) + lo
}

func (p *SpreadPoint) clamp(a SpreadArea) bool {
	changed := false
	if p.X < a.MinX {
		p.X, changed = a.MinX, true
	} else if p.X > a.MaxX {
		p.X, changed = a.MaxX, true
	}
	if p.Z < a.MinZ {
		p.Z, changed = a.MinZ, true
	} else if p.Z > a.MaxZ {
		p.Z, changed = a.MaxZ, true
	}
	return changed
}

func SpreadY(w BlockReader, p SpreadPoint, a SpreadArea) int32 {
	x, z := BlockOf(p.X), BlockOf(p.Z)
	y := a.MaxHeight + 1
	air2Above := isAirState(w.BlockAt(x, y, z))
	y--
	air1Above := isAirState(w.BlockAt(x, y, z))
	for y > a.MinY {
		y--
		currentIsAir := isAirState(w.BlockAt(x, y, z))
		if !currentIsAir && air1Above && air2Above {
			return y + 1
		}
		air2Above, air1Above = air1Above, currentIsAir
	}
	return a.MaxHeight + 1
}

func spreadSafe(w BlockReader, p SpreadPoint, a SpreadArea) bool {
	y := SpreadY(w, p, a) - 1
	state := w.BlockAt(BlockOf(p.X), y, BlockOf(p.Z))
	return y < a.MaxHeight && !spreadIsLiquid(state) && CanTeleportTo(state)
}

func spreadIsLiquid(state uint16) bool {
	b := registry.BlockOf(state)
	return b == registry.BlockBubbleColumn || b.Type() == registry.BlockTypeLiquid
}

func SpreadPositions(r *rand.Rand, w BlockReader, count int, spread float64, a SpreadArea) (points []SpreadPoint, minDistance float64, ok bool) {
	points = make([]SpreadPoint, count)
	for i := range points {
		points[i].randomize(r, a)
	}

	hasCollisions := true
	minDistance = math.MaxFloat32
	iteration := 0
	for ; iteration < spreadMaxIterations && hasCollisions; iteration++ {
		hasCollisions = false
		minDistance = math.MaxFloat32
		for i := range points {
			p := &points[i]
			neighbours := 0
			var avg SpreadPoint
			for j := range points {
				if i == j {
					continue
				}
				n := points[j]
				d := p.dist(n)
				minDistance = math.Min(d, minDistance)
				if !(d < spread) {
					continue
				}
				neighbours++
				avg.X += n.X - p.X
				avg.Z += n.Z - p.Z
			}
			if neighbours > 0 {
				avg.X /= float64(neighbours)
				avg.Z /= float64(neighbours)
				length := math.Sqrt(avg.X*avg.X + avg.Z*avg.Z)
				if length > 0 {
					p.X -= avg.X / length
					p.Z -= avg.Z / length
				} else {
					p.randomize(r, a)
				}
				hasCollisions = true
			}
			if p.clamp(a) {
				hasCollisions = true
			}
		}
		if hasCollisions {
			continue
		}
		for i := range points {
			if spreadSafe(w, points[i], a) {
				continue
			}
			points[i].randomize(r, a)
			hasCollisions = true
		}
	}
	if minDistance == math.MaxFloat32 {
		minDistance = 0
	}
	return points, minDistance, iteration < spreadMaxIterations
}

func SpreadDistance(a, b SpreadPoint) float64 { return a.dist(b) }
