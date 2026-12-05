package rules

import (
	"cmp"
	"math"
	"math/bits"
	"math/rand"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type BlastBlocks [][3]int32

type blastScratch struct {
	seen        []uint64
	resistances []float64
}

var blastScratchPools [64]sync.Pool

func BlastResistance(state uint16) (float64, bool) {
	if int(state) >= registry.StateCount {
		return 0, false
	}
	block := registry.BlockOf(state)
	fluid := blocklogic.FluidOf(state).Kind != blocklogic.FluidNone
	if !fluid && (block == registry.BlockAir || block == registry.BlockCaveAir || block == registry.BlockVoidAir) {
		return 0, false
	}
	resistance := block.ExplosionResistance()
	if fluid {

		resistance = max(resistance, 100)
	}
	return resistance, true
}

var explosionSteps = func() [16*16*16 - 14*14*14][3]float64 {
	var steps [16*16*16 - 14*14*14][3]float64
	i := 0
	for gx := range 16 {
		for gy := range 16 {
			for gz := range 16 {
				if gx != 0 && gx != 15 && gy != 0 && gy != 15 && gz != 0 && gz != 15 {
					continue
				}
				dx := float64(float32(gx)/15*2 - 1)
				dy := float64(float32(gy)/15*2 - 1)
				dz := float64(float32(gz)/15*2 - 1)
				length := math.Sqrt(dx*dx + dy*dy + dz*dz)
				steps[i] = [3]float64{dx / length * 0.30000001192092896, dy / length * 0.30000001192092896, dz / length * 0.30000001192092896}
				i++
			}
		}
	}
	return steps
}()

func ExplosionBlocks(w BlockReader, rng *rand.Rand, x, y, z, radius float64, override func(bx, by, bz int32) (float64, bool)) BlastBlocks {
	if override == nil && radius > 0 && radius <= 4 {
		return explosionBlocksSmall(w, rng, x, y, z, radius)
	}
	return explosionBlocksGeneral(w, rng, x, y, z, radius, override)
}

func explosionBlocksGeneral(w BlockReader, rng *rand.Rand, x, y, z, radius float64, override func(bx, by, bz int32) (float64, bool)) BlastBlocks {

	reach := int32(radius*1.3/0.22500001*0.30000001) + 3
	side := 2*reach + 1
	cx, cy, cz := int32(math.Floor(x))-reach, int32(math.Floor(y))-reach, int32(math.Floor(z))-reach
	cells := int(side) * int(side) * int(side)
	var scratch *blastScratch
	if side < int32(len(blastScratchPools)) {
		scratch, _ = blastScratchPools[side].Get().(*blastScratch)
	}
	if scratch == nil {
		scratch = &blastScratch{make([]uint64, (cells+63)/64), make([]float64, cells)}
	}
	if side < int32(len(blastScratchPools)) {
		defer blastScratchPools[side].Put(scratch)
	}
	seen, resistances := scratch.seen, scratch.resistances
	clear(seen)

	noResistance := math.Inf(-1)
	for i := range resistances {
		resistances[i] = math.NaN()
	}
	var outside [][3]int32
	for gx := range 16 {
		for gy := range 16 {
			for gz := range 16 {

				if gx != 0 && gx != 15 && gy != 0 && gy != 15 && gz != 0 && gz != 15 {
					continue
				}

				dx := float64(float32(gx)/15*2 - 1)
				dy := float64(float32(gy)/15*2 - 1)
				dz := float64(float32(gz)/15*2 - 1)
				length := math.Sqrt(dx*dx + dy*dy + dz*dz)
				dx, dy, dz = dx/length, dy/length, dz/length

				intensity := float32(radius) * (0.7 + float32(rng.Float32()*0.6))
				px, py, pz := x, y, z
				for intensity > 0 {
					bx, by, bz := int32(math.Floor(px)), int32(math.Floor(py)), int32(math.Floor(pz))
					ox, oy, oz := bx-cx, by-cy, bz-cz
					i := -1
					resistance := math.NaN()
					if ox >= 0 && oy >= 0 && oz >= 0 && ox < side && oy < side && oz < side {
						i = (int(ox)*int(side)+int(oy))*int(side) + int(oz)
						resistance = resistances[i]
					}
					if math.IsNaN(resistance) {
						state := w.BlockAt(bx, by, bz)
						hasResistance := false
						if override != nil {
							resistance, hasResistance = override(bx, by, bz)
						}
						if !hasResistance {
							resistance, hasResistance = BlastResistance(state)
						}
						if !hasResistance {
							resistance = noResistance
						}
						if i >= 0 {
							resistances[i] = resistance
						}
					}
					if resistance != noResistance {
						intensity -= float32((float32(resistance) + 0.3) * 0.3)
					}
					if intensity > 0 {
						if i < 0 {
							outside = append(outside, [3]int32{bx, by, bz})
						} else {
							seen[i>>6] |= 1 << (i & 63)
						}
					}

					px += dx * 0.30000001192092896
					py += dy * 0.30000001192092896
					pz += dz * 0.30000001192092896
					intensity -= 0.22500001
				}
			}
		}
	}

	var destroyed BlastBlocks
	for wi, word := range seen {
		for ; word != 0; word &= word - 1 {
			i := wi<<6 | bits.TrailingZeros64(word)
			oz := int32(i % int(side))
			oy := int32(i / int(side) % int(side))
			ox := int32(i / int(side) / int(side))
			destroyed = append(destroyed, [3]int32{cx + ox, cy + oy, cz + oz})
		}
	}
	if len(outside) > 0 {
		destroyed = append(destroyed, outside...)
		slices.SortFunc(destroyed, func(a, b [3]int32) int {
			return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]), cmp.Compare(a[2], b[2]))
		})
		destroyed = slices.Compact(destroyed)
	}
	return destroyed
}

type smallBlastScratch struct {
	losses    [32 * 32 * 32]float32
	destroyed [32 * 32 * 32 / 64]uint64
	touched   []uint16
}

const unreadLoss = float32(-1)

var smallBlastPool = sync.Pool{New: func() any {
	s := new(smallBlastScratch)
	for i := range s.losses {
		s.losses[i] = unreadLoss
	}
	return s
}}

func (s *smallBlastScratch) release() {
	for _, i := range s.touched {
		s.losses[i] = unreadLoss
	}
	s.touched = s.touched[:0]
	clear(s.destroyed[:])
	smallBlastPool.Put(s)
}

func (s *smallBlastScratch) loss(w BlockReader, i int, x, y, z int32) float32 {
	resistance, present := BlastResistance(w.BlockAt(x, y, z))
	loss := float32(0)
	if present {
		loss = float32((float32(resistance) + 0.3) * 0.3)
	}
	s.losses[i] = loss
	s.touched = append(s.touched, uint16(i))
	return loss
}

func explosionBlocksSmall(w BlockReader, rng *rand.Rand, x, y, z, radius float64) BlastBlocks {
	s := smallBlastPool.Get().(*smallBlastScratch)
	defer s.release()
	bx, by, bz := int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))
	cx, cy, cz := bx-16, by-16, bz-16
	const origin = ((16<<5)|16)<<5 | 16
	originLoss := unreadLoss

	const stepSize = 0.30000001192092896
	extraOrigin := math.Floor(x-stepSize) == float64(bx) && math.Floor(x+stepSize) == float64(bx) &&
		math.Floor(y-stepSize) == float64(by) && math.Floor(y+stepSize) == float64(by) &&
		math.Floor(z-stepSize) == float64(bz) && math.Floor(z+stepSize) == float64(bz)
	for _, step := range explosionSteps {
		intensity := float32(radius) * (0.7 + float32(rng.Float32()*0.6))
		if intensity <= 0 {
			continue
		}

		if originLoss < 0 {
			originLoss = s.loss(w, origin, bx, by, bz)
		}
		intensity -= originLoss
		if intensity <= 0 {
			continue
		}
		s.destroyed[origin>>6] |= 1 << (origin & 63)
		intensity -= 0.22500001
		if extraOrigin {
			if intensity <= 0 {
				continue
			}
			intensity -= originLoss
			if intensity <= 0 {
				continue
			}
			s.destroyed[origin>>6] |= 1 << (origin & 63)
			intensity -= 0.22500001
		}
		px, py, pz := x+step[0], y+step[1], z+step[2]
		if extraOrigin {

			px += step[0]
			py += step[1]
			pz += step[2]
		}
		for intensity > 0 {
			bx, by, bz := int32(math.Floor(px)), int32(math.Floor(py)), int32(math.Floor(pz))
			i := int((((bx-cx)<<5)|(by-cy))<<5 | (bz - cz))
			loss := s.losses[i]
			if loss < 0 {
				loss = s.loss(w, i, bx, by, bz)
			}
			intensity -= loss
			if intensity > 0 {
				s.destroyed[i>>6] |= 1 << (i & 63)
			}
			px += step[0]
			py += step[1]
			pz += step[2]
			intensity -= 0.22500001
		}
	}
	count := 0
	for _, word := range s.destroyed {
		count += bits.OnesCount64(word)
	}
	destroyed := make(BlastBlocks, 0, count)
	for wi, word := range s.destroyed {
		for ; word != 0; word &= word - 1 {
			i := wi<<6 | bits.TrailingZeros64(word)
			destroyed = append(destroyed, [3]int32{cx + int32(i>>10), cy + int32(i>>5&31), cz + int32(i&31)})
		}
	}
	return destroyed
}

func ExplosionExposure(w BlockReader, minX, minY, minZ, maxX, maxY, maxZ, cx, cy, cz float64) float64 {
	dx := 1 / ((maxX-minX)*2 + 1)
	dy := 1 / ((maxY-minY)*2 + 1)
	dz := 1 / ((maxZ-minZ)*2 + 1)
	if dx < 0 || dy < 0 || dz < 0 {
		return 0
	}
	if p, ok := w.(*PrefilledBlocks); ok {
		if p.colliderCount == 0 {
			return 1
		}
		endX, endY, endZ := int32(math.Floor(cx)), int32(math.Floor(cy)), int32(math.Floor(cz))
		if p.fullColliderAt(endX, endY, endZ) && sightEndInterior(cx, cy, cz, endX, endY, endZ) &&
			max(math.Abs(minX-cx), math.Abs(maxX-cx), math.Abs(minY-cy), math.Abs(maxY-cy),
				math.Abs(minZ-cz), math.Abs(maxZ-cz)) < sightFastSpan-1 {
			return 0
		}
		lastY := lerp(1, minY, maxY)
		loY, hiY := min(minY, maxY, lastY, cy), max(minY, maxY, lastY, cy)
		if hiY-loY <= sightFastSpan {
			lo, hi := int32(math.Floor(loY)), int32(math.Floor(hiY))

			fracY := cy - float64(endY)
			if fracY <= sightEndMargin {
				lo = min(lo, endY-1)
			}
			if fracY >= 1-sightEndMargin {
				hi = max(hi, endY+1)
			}
			if !p.hasColliderInY(lo, hi) {
				return 1
			}
		}
	}

	offX := (1 - math.Floor(1/dx)*dx) / 2
	offZ := (1 - math.Floor(1/dz)*dz) / 2
	seen, total := 0, 0
	for f := 0.0; f <= 1; f += dx {
		for g := 0.0; g <= 1; g += dy {
			for h := 0.0; h <= 1; h += dz {
				sx := lerp(f, minX, maxX) + offX
				sy := lerp(g, minY, maxY)
				sz := lerp(h, minZ, maxZ) + offZ
				if !sightBlocked(w, sx, sy, sz, cx, cy, cz) {
					seen++
				}
				total++
			}
		}
	}
	return float64(float32(seen) / float32(total))
}

func lerp(f, low, high float64) float64 {
	return low + f*(high-low)
}

const (
	sightFastSpan  = 4096
	sightEndMargin = 1e-7
)

func sightEndInterior(x, y, z float64, cx, cy, cz int32) bool {
	fx, fy, fz := x-float64(cx), y-float64(cy), z-float64(cz)
	return min(fx, fy, fz) > sightEndMargin && max(fx, fy, fz) < 1-sightEndMargin
}

func sightBlocked(w BlockReader, x0, y0, z0, x1, y1, z1 float64) bool {
	p, _ := w.(*PrefilledBlocks)
	floorX, floorY, floorZ := math.Floor(x0), math.Floor(y0), math.Floor(z0)
	cx, cy, cz := int32(floorX), int32(floorY), int32(floorZ)
	endX, endY, endZ := int32(math.Floor(x1)), int32(math.Floor(y1)), int32(math.Floor(z1))
	dx, dy, dz := x1-x0, y1-y0, z1-z0
	stepX, stepY, stepZ := sign(dx), sign(dy), sign(dz)
	tMaxX, tDeltaX := raySpan(x0, floorX, dx)
	tMaxY, tDeltaY := raySpan(y0, floorY, dy)
	tMaxZ, tDeltaZ := raySpan(z0, floorZ, dz)
	if p != nil && p.containsCell(cx, cy, cz) && p.containsCell(endX, endY, endZ) &&
		max(p.sx, p.sy, p.sz) <= sightFastSpan && sightEndInterior(x1, y1, z1, endX, endY, endZ) {
		strideX, strideZ := int(stepX), int(stepZ)*int(p.sx)
		strideY := int(stepY) * int(p.sx) * int(p.sz)
		switch firstSightCollider(p.colliders, p.cellIndex(cx, cy, cz), p.cellIndex(endX, endY, endZ),
			strideX, strideY, strideZ, tMaxX, tMaxY, tMaxZ, tDeltaX, tDeltaY, tDeltaZ) {
		case sightEmpty:
			return false
		case sightFull:
			return true
		}

	}
	ray := sightRay{x0, y0, z0, dx, dy, dz}
	for {
		state := w.BlockAt(cx, cy, cz)
		switch sightColliderOf(state) {
		case sightFull:

			return sightPassedEntry(cx, x1, dx) &&
				sightPassedEntry(cy, y1, dy) &&
				sightPassedEntry(cz, z1, dz)
		case sightPartial:
			if ray.hitsShape(state, cx, cy, cz) {
				return true
			}
		}
		if cx == endX && cy == endY && cz == endZ {
			return false
		}
		switch {
		case tMaxX <= tMaxY && tMaxX <= tMaxZ:
			if tMaxX > 1 {
				return false
			}
			cx += stepX
			tMaxX += tDeltaX
		case tMaxY <= tMaxZ:
			if tMaxY > 1 {
				return false
			}
			cy += stepY
			tMaxY += tDeltaY
		default:
			if tMaxZ > 1 {
				return false
			}
			cz += stepZ
			tMaxZ += tDeltaZ
		}
	}
}

func sightPassedEntry(cell int32, end, delta float64) bool {
	if delta < 0 {
		return end < float64(cell)+1
	}
	return delta == 0 || float64(cell) < end
}

func firstSightCollider(colliders []sightCollider, idx, end, stepX, stepY, stepZ int, tx, ty, tz, dx, dy, dz float64) sightCollider {
	for idx != end {
		if collider := colliders[idx]; collider != sightEmpty {
			return collider
		}
		switch {
		case tx <= ty && tx <= tz:
			idx += stepX
			tx += dx
		case ty <= tz:
			idx += stepY
			ty += dy
		default:
			idx += stepZ
			tz += dz
		}
	}
	return colliders[end]
}

type sightRay struct {
	x, y, z    float64
	dx, dy, dz float64
}

func (r *sightRay) hitsShape(state uint16, x, y, z int32) bool {
	ox, oz := world.CollisionOffset(state, x, z)
	bx, by, bz := float64(x)+ox, float64(y), float64(z)+oz
	for _, box := range world.CollisionBoxes(state) {
		if t, _, hit := world.SegmentAABB(r.x, r.y, r.z, r.dx, r.dy, r.dz,
			bx+box.MinX, by+box.MinY, bz+box.MinZ, bx+box.MaxX, by+box.MaxY, bz+box.MaxZ); hit && t < 1 {
			return true
		}
	}
	return false
}

func sign(v float64) int32 {
	if v < 0 {
		return -1
	}
	return 1
}

func raySpan(from, cell, delta float64) (tMax, tDelta float64) {
	if delta == 0 {
		return math.Inf(1), math.Inf(1)
	}
	if delta > 0 {
		first := (cell + 1 - from) / delta
		return first, 1 / delta
	}
	first := (from - cell) / -delta
	return first, 1 / -delta
}

func ExplosionDamage(dist, exposure, radius float64) float64 {
	falloff := 1 - dist/(radius*2)
	seen := falloff * exposure
	return ((seen*seen+seen)/2)*7*(radius*2) + 1
}

func ExplosionInBlastRange(dist, radius float64) bool {
	return dist <= radius*2
}

func ExplosionKnockback(ex, ey, ez, cx, cy, cz, dist, exposure, radius float64) (vx, vy, vz float64) {
	dx, dy, dz := ex-cx, ey-cy, ez-cz
	length := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if length == 0 {
		return 0, 0, 0
	}
	strength := (1 - dist/(radius*2)) * exposure
	return dx / length * strength, dy / length * strength, dz / length * strength
}

func ExplosionAfterDifficulty(damage float64, difficulty uint8) float64 {
	switch difficulty {
	case DifficultyPeaceful:
		return 0
	case DifficultyEasy:
		return math.Min(damage/2+1, damage)
	case DifficultyHard:
		return damage * 3 / 2
	}
	return damage
}

func ExplosionSmall(radius float64) bool {
	return radius < 2
}

func TNTShortFuse(rng *rand.Rand, fuse int) int {
	return rng.Intn(max(1, fuse/4)) + fuse/8
}

func ExplosionFireCells(w FireWorld, rng *rand.Rand, cells [][3]int32) [][3]int32 {
	var lit [][3]int32
	for _, c := range cells {
		if rng.Intn(3) != 0 || w.BlockAt(c[0], c[1], c[2]) != 0 ||
			!registry.IsSolidRender(w.BlockAt(c[0], c[1]-1, c[2])) {
			continue
		}
		lit = append(lit, c)
	}
	return lit
}

type ExplosionInteraction uint8

const (
	ExplosionKeep ExplosionInteraction = iota
	ExplosionDestroy
	ExplosionDecay
	ExplosionTrigger
)

func MobExplosionInteraction(rulesOf *world.World) ExplosionInteraction {
	if !rulesOf.BoolRule(world.RuleMobGriefing) {
		return ExplosionKeep
	}
	return decayIf(rulesOf.BoolRule(world.RuleMobExplosionDropDecay))
}

func TNTExplosionInteraction(rulesOf *world.World) ExplosionInteraction {
	return decayIf(rulesOf.BoolRule(world.RuleTNTExplosionDropDecay))
}

func BlockExplosionInteraction(rulesOf *world.World) ExplosionInteraction {
	return decayIf(rulesOf.BoolRule(world.RuleBlockExplosionDropDecay))
}

func decayIf(decay bool) ExplosionInteraction {
	if decay {
		return ExplosionDecay
	}
	return ExplosionDestroy
}

func (i ExplosionInteraction) RemovesBlocks() bool {
	return i == ExplosionDestroy || i == ExplosionDecay
}

func (i ExplosionInteraction) SparesHanging(carrierInWater bool) bool {
	return !i.RemovesBlocks() || carrierInWater
}

func (i ExplosionInteraction) LootRadius(radius float64) float64 {
	if i == ExplosionDecay {
		return radius
	}
	return 0
}

type ExplodedBlock uint8

const (
	ExplodedDrops ExplodedBlock = iota

	ExplodedInfested

	ExplodedPrimed

	ExplodedNothing
)

func ExplodedBlockOf(b registry.Block, w *world.World) ExplodedBlock {
	switch {
	case b == registry.BlockTnt && w.TNTExplodes():
		return ExplodedPrimed
	case b == registry.BlockTnt:
		return ExplodedNothing
	case IsInfestedBlock(b):
		return ExplodedInfested
	}
	return ExplodedDrops
}

func ExplosionPushesPlayer(gameMode int32, flying bool) bool {
	return gameMode != protocol.GameModeSpectator &&
		(gameMode != protocol.GameModeCreative || !flying)
}

type Blast struct {
	X, Y, Z, Radius float64

	KnockbackScale float64
}

type BlastHit struct {
	Damage     float64
	KX, KY, KZ float64
}

func (b Blast) Reach(x, y, z float64) (dist float64, ok bool) {
	dx, dy, dz := x-b.X, y-b.Y, z-b.Z
	dist = math.Sqrt(dx*dx + dy*dy + dz*dz)
	return dist, ExplosionInBlastRange(dist, b.Radius)
}

func (b Blast) Hit(w BlockReader, dist float64, box func() (minX, minY, minZ, maxX, maxY, maxZ float64), aim func() (x, y, z float64)) BlastHit {
	minX, minY, minZ, maxX, maxY, maxZ := box()
	exposure := ExplosionExposure(w, minX, minY, minZ, maxX, maxY, maxZ, b.X, b.Y, b.Z)
	ax, ay, az := aim()
	kx, ky, kz := ExplosionKnockback(ax, ay, az, b.X, b.Y, b.Z, dist, exposure, b.Radius)
	if b.KnockbackScale != 0 {
		kx, ky, kz = kx*b.KnockbackScale, ky*b.KnockbackScale, kz*b.KnockbackScale
	}
	return BlastHit{Damage: ExplosionDamage(dist, exposure, b.Radius), KX: kx, KY: ky, KZ: kz}
}

func (h BlastHit) Resisted(resist float64) BlastHit {
	h.KX, h.KY, h.KZ = h.KX*(1-resist), h.KY*(1-resist), h.KZ*(1-resist)
	return h
}
