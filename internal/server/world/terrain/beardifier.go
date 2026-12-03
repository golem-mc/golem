package terrain

import (
	"math"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
)

const (
	beardKernelRadius = 12
	beardKernelSize   = 2 * beardKernelRadius
)

// beardKernel is the Gaussian falloff by offset, z outer, then x, then y,
// sampled half a block above the offset's y. vanilla: Beardifier.BEARD_KERNEL
var beardKernel = func() []float32 {
	k := make([]float32, beardKernelSize*beardKernelSize*beardKernelSize)
	for zi := range beardKernelSize {
		for xi := range beardKernelSize {
			for yi := range beardKernelSize {
				dx := float64(xi - beardKernelRadius)
				dy := float64(yi-beardKernelRadius) + 0.5
				dz := float64(zi - beardKernelRadius)
				d := float64(dx*dx) + float64(dy*dy) + float64(dz*dz)
				k[(zi*beardKernelSize+xi)*beardKernelSize+yi] = float32(math.Pow(math.E, -d/16.0))
			}
		}
	}
	return k
}()

// beardSameY is beardContribution(dx, dy, dz, dy) by offset, indexed like
// beardKernel. Thin beards and junctions pass one Y offset as both arguments.
var beardSameY = func() []float32 {
	t := make([]float32, len(beardKernel))
	for zi := range beardKernelSize {
		for xi := range beardKernelSize {
			for yi := range beardKernelSize {
				t[(zi*beardKernelSize+xi)*beardKernelSize+yi] = beardContribution(
					xi-beardKernelRadius, yi-beardKernelRadius, zi-beardKernelRadius, yi-beardKernelRadius)
			}
		}
	}
	return t
}()

// beardContributionSameY is beardContribution(dx, dy, dz, dy), zero out of range.
func beardContributionSameY(dx, dy, dz int) float32 {
	xi, yi, zi := dx+beardKernelRadius, dy+beardKernelRadius, dz+beardKernelRadius
	if uint(xi) >= beardKernelSize || uint(yi) >= beardKernelSize || uint(zi) >= beardKernelSize {
		return 0
	}
	return beardSameY[(zi*beardKernelSize+xi)*beardKernelSize+yi]
}

// Beardifier is the density the structures near a chunk add to its terrain.
// A nil Beardifier adds nothing. vanilla: Beardifier
type Beardifier struct {
	rigids    []levelgen.BeardRigid
	junctions []levelgen.BeardJunction
	affected  levelgen.BoundingBox
}

// NewBeardifier returns the beardifier over rigids and junctions, which
// changes the box around them grown by 24 blocks, or nil when there are none.
// vanilla: Beardifier.<init>
func NewBeardifier(rigids []levelgen.BeardRigid, junctions []levelgen.BeardJunction) *Beardifier {
	if len(rigids) == 0 && len(junctions) == 0 {
		return nil
	}
	b := &Beardifier{rigids: rigids, junctions: junctions}
	have := false
	include := func(box levelgen.BoundingBox) {
		if !have {
			b.affected, have = box, true
			return
		}
		a := &b.affected
		a.MinX, a.MinY, a.MinZ = min(a.MinX, box.MinX), min(a.MinY, box.MinY), min(a.MinZ, box.MinZ)
		a.MaxX, a.MaxY, a.MaxZ = max(a.MaxX, box.MaxX), max(a.MaxY, box.MaxY), max(a.MaxZ, box.MaxZ)
	}
	for _, r := range rigids {
		include(r.Box)
	}
	for _, j := range junctions {
		include(levelgen.BoundingBox{MinX: j.X, MinY: j.GroundY, MinZ: j.Z, MaxX: j.X, MaxY: j.GroundY, MaxZ: j.Z})
	}
	const grow = 2 * beardKernelRadius
	a := &b.affected
	a.MinX, a.MinY, a.MinZ, a.MaxX, a.MaxY, a.MaxZ = a.MinX-grow, a.MinY-grow, a.MinZ-grow, a.MaxX+grow, a.MaxY+grow, a.MaxZ+grow
	return b
}

func (b *Beardifier) inside(x, y, z int) bool {
	a := b.affected
	return x >= a.MinX && x <= a.MaxX && y >= a.MinY && y <= a.MaxY && z >= a.MinZ && z <= a.MaxZ
}

// beardifierSampler reads the chunk's beardifier from the context.
// vanilla: SimpleDensityFunction.BEARDIFIER
type beardifierSampler struct{}

// BeardifierSampler is vanilla: DensityFunctions.beardifier.
func BeardifierSampler() Sampler { return beardifierSampler{} }

func (beardifierSampler) Sample(c *Context, x, y, z int32) float32 {
	b := c.Beardifier
	if b == nil || !b.inside(int(x), int(y), int(z)) {
		return 0
	}
	return b.sampleUnchecked(int(x), int(y), int(z))
}

func (beardifierSampler) SampleVolume(c *Context, out []float32, v Volume) {
	clear(out)
	b := c.Beardifier
	if b == nil {
		return
	}
	limits := intersectBeardBoxes(b.affected, levelgen.BoundingBox{
		MinX: int(v.MinX), MinY: int(v.MinY), MinZ: int(v.MinZ),
		MaxX: int(v.BlockX(v.SizeX - 1)), MaxY: int(v.BlockY(v.SizeY - 1)), MaxZ: int(v.BlockZ(v.SizeZ - 1)),
	})
	if limits.MinX > limits.MaxX || limits.MinY > limits.MaxY || limits.MinZ > limits.MaxZ {
		return
	}
	// Each cell keeps the float32 addition order of Beardifier.sampleValueUnchecked.
	for _, r := range b.rigids {
		addBeardRigid(out, v, limits, r)
	}
	for _, j := range b.junctions {
		addBeardJunction(out, v, limits, j)
	}
}

func intersectBeardBoxes(a, b levelgen.BoundingBox) levelgen.BoundingBox {
	return levelgen.BoundingBox{
		MinX: max(a.MinX, b.MinX), MinY: max(a.MinY, b.MinY), MinZ: max(a.MinZ, b.MinZ),
		MaxX: min(a.MaxX, b.MaxX), MaxY: min(a.MaxY, b.MaxY), MaxZ: min(a.MaxZ, b.MaxZ),
	}
}

// beardGridBounds clips to the volume's effective block bounds, then rounds
// inwards so a strided grid only visits points inside the kernel.
func beardGridBounds(v Volume, limits, box levelgen.BoundingBox) (levelgen.BoundingBox, bool) {
	a := intersectBeardBoxes(limits, box)
	if a.MinX > a.MaxX || a.MinY > a.MaxY || a.MinZ > a.MaxZ {
		return levelgen.BoundingBox{}, false
	}
	sx, sy, sz := int(v.StepX), int(v.StepY), int(v.StepZ)
	x, y, z := int(v.MinX), int(v.MinY), int(v.MinZ)
	grid := levelgen.BoundingBox{
		MinX: (a.MinX - x + sx - 1) / sx, MinY: (a.MinY - y + sy - 1) / sy, MinZ: (a.MinZ - z + sz - 1) / sz,
		MaxX: (a.MaxX - x) / sx, MaxY: (a.MaxY - y) / sy, MaxZ: (a.MaxZ - z) / sz,
	}
	return grid, grid.MinX <= grid.MaxX && grid.MinY <= grid.MaxY && grid.MinZ <= grid.MaxZ
}

func addBeardRigid(out []float32, v Volume, limits levelgen.BoundingBox, r levelgen.BeardRigid) {
	box := r.Box
	groundY := box.MinY + r.GroundLevelDelta
	// Rigid X/Z distances are nonnegative. The kernel ends at +11 and
	// buryContribution is already zero at a distance of 6.
	const reach = beardKernelRadius - 1
	radius := reach
	var lowY, highY int
	switch r.Adjustment {
	case levelgen.AdjustBury:
		radius = 5
		lowY, highY = groundY-11, groundY+11
	case levelgen.AdjustBeardThin:
		lowY, highY = groundY-beardKernelRadius, groundY+reach
	case levelgen.AdjustBeardBox:
		lowY, highY = groundY-reach, box.MaxY+reach
	case levelgen.AdjustEncapsulate:
		lowY, highY = box.MinY-reach, box.MaxY+reach
	default:
		return
	}
	g, ok := beardGridBounds(v, limits, levelgen.BoundingBox{
		MinX: box.MinX - radius, MinY: lowY, MinZ: box.MinZ - radius,
		MaxX: box.MaxX + radius, MaxY: highY, MaxZ: box.MaxZ + radius,
	})
	if !ok {
		return
	}
	firstY, stepY := int(v.BlockY(int32(g.MinY))), int(v.StepY)
	for z := int32(g.MinZ); z <= int32(g.MaxZ); z++ {
		bz := int(v.BlockZ(z))
		dz := max(0, box.MinZ-bz, bz-box.MaxZ)
		for x := int32(g.MinX); x <= int32(g.MaxX); x++ {
			bx := int(v.BlockX(x))
			dx := max(0, box.MinX-bx, bx-box.MaxX)
			start := v.Index(x, int32(g.MinY), z)
			column := out[start : start+int32(g.MaxY-g.MinY+1)]
			by := firstY
			switch r.Adjustment {
			case levelgen.AdjustBury:
				for i := range column {
					column[i] += buryContribution(float32(dx), float32(by-groundY)/2, float32(dz))
					by += stepY
				}
			case levelgen.AdjustBeardThin:
				for i := range column {
					column[i] += float32(beardContributionSameY(dx, by-groundY, dz) * 0.8)
					by += stepY
				}
			case levelgen.AdjustBeardBox:
				for i := range column {
					dy := max(0, groundY-by, by-box.MaxY)
					column[i] += float32(beardContribution(dx, dy, dz, by-groundY) * 0.8)
					by += stepY
				}
			case levelgen.AdjustEncapsulate:
				for i := range column {
					dy := max(0, box.MinY-by, by-box.MaxY)
					column[i] += float32(buryContribution(float32(dx)/2, float32(dy)/2, float32(dz)/2) * 0.8)
					by += stepY
				}
			}
		}
	}
}

func addBeardJunction(out []float32, v Volume, limits levelgen.BoundingBox, j levelgen.BeardJunction) {
	const low, high = beardKernelRadius, beardKernelRadius - 1
	g, ok := beardGridBounds(v, limits, levelgen.BoundingBox{
		MinX: j.X - low, MinY: j.GroundY - low, MinZ: j.Z - low,
		MaxX: j.X + high, MaxY: j.GroundY + high, MaxZ: j.Z + high,
	})
	if !ok {
		return
	}
	firstDY, stepY := int(v.BlockY(int32(g.MinY)))-j.GroundY, int(v.StepY)
	for z := int32(g.MinZ); z <= int32(g.MaxZ); z++ {
		dz := int(v.BlockZ(z)) - j.Z
		for x := int32(g.MinX); x <= int32(g.MaxX); x++ {
			dx := int(v.BlockX(x)) - j.X
			start := v.Index(x, int32(g.MinY), z)
			column := out[start : start+int32(g.MaxY-g.MinY+1)]
			dy := firstDY
			for i := range column {
				column[i] += float32(beardContributionSameY(dx, dy, dz) * 0.4)
				dy += stepY
			}
		}
	}
}

func (b *Beardifier) sampleUnchecked(x, y, z int) float32 {
	var value float32
	for _, r := range b.rigids {
		box := r.Box
		dx := max(0, box.MinX-x, x-box.MaxX)
		dz := max(0, box.MinZ-z, z-box.MaxZ)
		groundY := box.MinY + r.GroundLevelDelta
		dyToGround := y - groundY
		switch r.Adjustment {
		case levelgen.AdjustBury:
			value += buryContribution(float32(dx), float32(dyToGround)/2.0, float32(dz))
		case levelgen.AdjustBeardThin:
			value += float32(beardContributionSameY(dx, dyToGround, dz) * 0.8)
		case levelgen.AdjustBeardBox:
			dy := max(0, groundY-y, y-box.MaxY)
			value += float32(beardContribution(dx, dy, dz, dyToGround) * 0.8)
		case levelgen.AdjustEncapsulate:
			dy := max(0, box.MinY-y, y-box.MaxY)
			value += float32(buryContribution(float32(dx)/2.0, float32(dy)/2.0, float32(dz)/2.0) * 0.8)
		}
	}
	for _, j := range b.junctions {
		dy := y - j.GroundY
		value += float32(beardContributionSameY(x-j.X, dy, z-j.Z) * 0.4)
	}
	return value
}

func lengthSquared3(x, y, z float32) float32 {
	return float32(x*x) + float32(y*y) + float32(z*z)
}

// buryContribution falls from 1 at the piece to 0 six blocks away.
// vanilla: Beardifier.getBuryContribution
func buryContribution(dx, dy, dz float32) float32 {
	d := lengthSquared3(dx, dy, dz)
	if d >= 36.0 {
		return 0
	}
	return 1.0 - float32(math.Sqrt(float64(d)))/6.0
}

// beardContribution is the kernel's weight at the offset, signed to fill
// below the ground and carve above it. vanilla: Beardifier.getBeardContribution
func beardContribution(dx, dy, dz, yToGround int) float32 {
	xi, yi, zi := dx+beardKernelRadius, dy+beardKernelRadius, dz+beardKernelRadius
	if xi < 0 || xi >= beardKernelSize || yi < 0 || yi >= beardKernelSize || zi < 0 || zi >= beardKernelSize {
		return 0
	}
	dyOffset := float32(yToGround) + 0.5
	d := lengthSquared3(float32(dx), dyOffset, float32(dz))
	value := float32(-dyOffset*float32(fastInvSqrt(float64(d/2.0)))) / 2.0
	return value * beardKernel[(zi*beardKernelSize+xi)*beardKernelSize+yi]
}

// fastInvSqrt is the bit-trick inverse square root with one Newton step.
// vanilla: Mth.fastInvSqrt
func fastInvSqrt(x float64) float64 {
	half := 0.5 * x
	i := 6910469410427058090 - int64(math.Float64bits(x))>>1
	x = math.Float64frombits(uint64(i))
	return x * (1.5 - float64(half*x*x))
}
