package entity

import (
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type cellVisitor func(x, y, z int32, step int) bool

func forEachCellBetween(fx, fy, fz, tx, ty, tz float64, box AABB, visit cellVisitor) bool {
	dx, dy, dz := tx-fx, ty-fy, tz-fz
	if dx*dx+dy*dy+dz*dz < float64(float32(1e-5)*float32(1e-5)) {
		x0, y0, z0 := floorI(box.minX), floorI(box.minY), floorI(box.minZ)
		x1, y1, z1 := floorI(box.maxX), floorI(box.maxY), floorI(box.maxZ)
		for z := z0; z <= z1; z++ {
			for y := y0; y <= y1; y++ {
				for x := x0; x <= x1; x++ {
					if !visit(x, y, z, 0) {
						return false
					}
				}
			}
		}
		return true
	}
	var buf [32][3]int32
	seen := buf[:0]
	add := func(x, y, z int32) bool {
		if slices.Contains(seen, [3]int32{x, y, z}) {
			return false
		}
		seen = append(seen, [3]int32{x, y, z})
		return true
	}
	start := box.moved(-dx, -dy, -dz)
	ok := cellsInDirection(floorI(start.minX), floorI(start.minY), floorI(start.minZ),
		floorI(start.maxX), floorI(start.maxY), floorI(start.maxZ), dx, dy, dz,
		func(x, y, z int32) bool {
			add(x, y, z)
			return visit(x, y, z, 0)
		})
	if !ok {
		return false
	}
	steps, ok := cellsAlongTravel(add, dx, dy, dz, box, visit)
	if !ok {
		return false
	}
	return cellsInDirection(floorI(box.minX), floorI(box.minY), floorI(box.minZ),
		floorI(box.maxX), floorI(box.maxY), floorI(box.maxZ), dx, dy, dz,
		func(x, y, z int32) bool {
			return !add(x, y, z) || visit(x, y, z, steps+1)
		})
}

func cellsAlongTravel(add func(x, y, z int32) bool, dx, dy, dz float64, box AABB, visit cellVisitor) (int, bool) {
	sizeX, sizeY, sizeZ := box.maxX-box.minX, box.maxY-box.minY, box.maxZ-box.minZ
	cx, cy, cz := furthestCorner(dx, dy, dz)
	toX := (box.minX+box.maxX)/2 + sizeX*0.5*float64(cx)
	toY := (box.minY+box.maxY)/2 + sizeY*0.5*float64(cy)
	toZ := (box.minZ+box.maxZ)/2 + sizeZ*0.5*float64(cz)
	fromX, fromY, fromZ := toX-dx, toY-dy, toZ-dz
	bx, by, bz := floorI(fromX), floorI(fromY), floorI(fromZ)
	sx, sy, sz := signInt(dx), signInt(dy), signInt(dz)
	tDelta := func(s int32, d float64) float64 {
		if s == 0 {
			return math.MaxFloat64
		}
		return float64(s) / d
	}
	tFirst := func(s int32, delta, from float64) float64 {
		frac := from - math.Floor(from)
		if s > 0 {
			return delta * (1 - frac)
		}
		return delta * frac
	}
	tdx, tdy, tdz := tDelta(sx, dx), tDelta(sy, dy), tDelta(sz, dz)
	tX, tY, tZ := tFirst(sx, tdx, fromX), tFirst(sy, tdy, fromY), tFirst(sz, tdz, fromZ)
	const edge = float64(float32(1e-5))
	steps := 0
	for tX <= 1 || tY <= 1 || tZ <= 1 {
		switch {
		case tX < tY && tX < tZ:
			bx += sx
			tX += tdx
		case tX < tY || tY >= tZ:
			bz += sz
			tZ += tdz
		default:
			by += sy
			tY += tdy
		}
		cell := AABB{float64(bx), float64(by), float64(bz), float64(bx + 1), float64(by + 1), float64(bz + 1)}
		s, hit := cell.clip(fromX, fromY, fromZ, dx, dy, dz)
		if !hit {
			continue
		}
		hx := min(max(fromX+s*dx, float64(bx)+edge), float64(bx)+1-edge)
		hy := min(max(fromY+s*dy, float64(by)+edge), float64(by)+1-edge)
		hz := min(max(fromZ+s*dz, float64(bz)+edge), float64(bz)+1-edge)
		ox := floorI(hx - sizeX*float64(cx))
		oy := floorI(hy - sizeY*float64(cy))
		oz := floorI(hz - sizeZ*float64(cz))
		steps++
		step := steps
		ok := cellsInDirection(bx, by, bz, ox, oy, oz, dx, dy, dz, func(x, y, z int32) bool {
			return !add(x, y, z) || visit(x, y, z, step)
		})
		if !ok {
			return steps, false
		}
	}
	return steps, true
}

func furthestCorner(dx, dy, dz float64) (int32, int32, int32) {
	sign := func(d float64) int32 {
		if d >= 0 {
			return 1
		}
		return -1
	}
	xs, ys, zs := sign(dx), sign(dy), sign(dz)
	ax, ay, az := math.Abs(dx), math.Abs(dy), math.Abs(dz)
	if ax <= ay && ax <= az {
		return -xs, -zs, ys
	}
	if ay <= az {
		return zs, -ys, -xs
	}
	return -ys, xs, -zs
}

func cellsInDirection(x0, y0, z0, x1, y1, z1 int32, dx, dy, dz float64, yield func(x, y, z int32) bool) bool {
	start := func(a, b int32, d float64) (int32, int32, int32) {
		lo, hi := min(a, b), max(a, b)
		if d >= 0 {
			return lo, 1, hi - lo
		}
		return hi, -1, hi - lo
	}
	sx, stepX, nx := start(x0, x1, dx)
	sy, stepY, ny := start(y0, y1, dy)
	sz, stepZ, nz := start(z0, z1, dz)
	for i := int32(0); i <= ny; i++ {
		y := sy + stepY*i
		if math.Abs(dx) < math.Abs(dz) {
			for j := int32(0); j <= nz; j++ {
				for k := int32(0); k <= nx; k++ {
					if !yield(sx+stepX*k, y, sz+stepZ*j) {
						return false
					}
				}
			}
			continue
		}
		for j := int32(0); j <= nx; j++ {
			for k := int32(0); k <= nz; k++ {
				if !yield(sx+stepX*j, y, sz+stepZ*k) {
					return false
				}
			}
		}
	}
	return true
}

func signInt(d float64) int32 {
	switch {
	case d > 0:
		return 1
	case d < 0:
		return -1
	}
	return 0
}

type bodyMove struct {
	fx, fy, fz, tx, ty, tz float64
	ax, az                 float64
	axisSplit              bool
}

type insideVisitor func(x, y, z int32, state uint16, step int, from AABB, dx, dy, dz float64) bool

const insideStepBudget = 16

func walkInside(w World, moves []bodyMove, rel AABB, visit insideVisitor) {
	if len(moves) == 1 {
		m := moves[0]
		if m.fx == m.tx && m.fy == m.ty && m.fz == m.tz {
			box := rel.moved(m.tx, m.ty, m.tz)
			box.deflate(insideShave)
			from := rel.moved(m.fx, m.fy, m.fz)
			x0, y0, z0 := floorI(box.minX), floorI(box.minY), floorI(box.minZ)
			x1, y1, z1 := floorI(box.maxX), floorI(box.maxY), floorI(box.maxZ)
			for z := z0; z <= z1; z++ {
				for y := y0; y <= y1; y++ {
					for x := x0; x <= x1; x++ {
						state := w.BlockAt(x, y, z)
						if !world.IsAirState(state) && !visit(x, y, z, state, 0, from, 0, 0, 0) {
							return
						}
					}
				}
			}
			return
		}
	}

	var buf [32][3]int32
	visited := buf[:0]
	stopped := false
	leg := func(fx, fy, fz, tx, ty, tz float64, budget int) int {
		if stopped {
			return 0
		}
		box := rel.moved(tx, ty, tz)
		box.deflate(insideShave)
		from := rel.moved(fx, fy, fz)
		dx, dy, dz := tx-fx, ty-fy, tz-fz
		last := 0
		forEachCellBetween(fx, fy, fz, tx, ty, tz, box, func(x, y, z int32, step int) bool {
			if step >= budget {
				return false
			}
			last = step
			state := w.BlockAt(x, y, z)
			if world.IsAirState(state) || slices.Contains(visited, [3]int32{x, y, z}) {
				return true
			}
			visited = append(visited, [3]int32{x, y, z})
			if !visit(x, y, z, state, step, from, dx, dy, dz) {
				stopped = true
				return false
			}
			return true
		})
		return last + 1
	}
	for _, m := range moves {
		budget := insideStepBudget
		dx, dy, dz := m.tx-m.fx, m.ty-m.fy, m.tz-m.fz
		if m.axisSplit && dx*dx+dy*dy+dz*dz > 0 {
			px, py, pz := m.fx, m.fy, m.fz
			axes := [3]int{1, 0, 2}
			if math.Abs(m.ax) < math.Abs(m.az) {
				axes = [3]int{1, 2, 0}
			}
			for _, axis := range axes {
				nx, ny, nz := px, py, pz
				switch {
				case axis == 0 && dx != 0:
					nx += dx
				case axis == 1 && dy != 0:
					ny += dy
				case axis == 2 && dz != 0:
					nz += dz
				default:
					continue
				}
				budget -= leg(px, py, pz, nx, ny, nz, budget)
				px, py, pz = nx, ny, nz
			}
		} else {
			budget -= leg(m.fx, m.fy, m.fz, m.tx, m.ty, m.tz, budget)
		}
		if budget <= 0 {
			leg(m.tx, m.ty, m.tz, m.tx, m.ty, m.tz, 1)
		}
		if stopped {
			return
		}
	}
}

func sweptFluid(w World, x, y, z int32, state uint16, from AABB, dx, dy, dz float64) fluidKind {
	cell := fluidCellOf(state)
	if cell.kind == fluidNone {
		return fluidNone
	}
	h := float32(fluidHeightAt(w, x, y, z, cell))
	surface := AABB{float64(x), float64(y), float64(z), float64(x + 1), float64(float32(y) + h), float64(z + 1)}
	if !from.collidedAlongVector(dx, dy, dz, surface) {
		return fluidNone
	}
	return cell.kind
}

func sweptLavaCauldron(x, y, z int32, state uint16, from AABB, dx, dy, dz float64) bool {
	if registry.BlockOf(state) != registry.BlockLavaCauldron {
		return false
	}
	fx, fy, fz := float64(x), float64(y), float64(z)
	lava := AABB{fx + 2.0/16, fy + 4.0/16, fz + 2.0/16, fx + 14.0/16, fy + 15.0/16, fz + 14.0/16}
	if from.collidedAlongVector(dx, dy, dz, lava) {
		return true
	}
	for _, b := range blockBoxes(state) {
		part := AABB{fx + b.MinX, fy + b.MinY, fz + b.MinZ, fx + b.MaxX, fy + b.MaxY, fz + b.MaxZ}
		if from.collidedAlongVector(dx, dy, dz, part) {
			return true
		}
	}
	return false
}

func (b AABB) collidedAlongVector(dx, dy, dz float64, part AABB) bool {
	const eps = 1e-7
	cx, cy, cz := (b.minX+b.maxX)/2, (b.minY+b.maxY)/2, (b.minZ+b.maxZ)/2
	grown := part.inflate((b.maxX-b.minX)*0.5-eps, (b.maxY-b.minY)*0.5-eps, (b.maxZ-b.minZ)*0.5-eps)
	if grown.contains(cx+dx, cy+dy, cz+dz) || grown.contains(cx, cy, cz) {
		return true
	}
	_, hit := grown.clip(cx, cy, cz, dx, dy, dz)
	return hit
}
