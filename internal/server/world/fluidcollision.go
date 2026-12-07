package world

import (
	"math"
	"strconv"
	"sync/atomic"

	"github.com/golem-mc/golem/registry"
)

type box struct{ x0, y0, z0, x1, y1, z1 float64 }

func unitBox() box { return box{0, 0, 0, 1, 1, 1} }

func boxF(minX, minY, minZ, maxX, maxY, maxZ float64) box {
	return box{minX / 16, minY / 16, minZ / 16, maxX / 16, maxY / 16, maxZ / 16}
}

func slabBox(from, to float64) box { return boxF(0, from, 0, 16, to, 16) }

type fluidCollision struct {
	boxes    []box
	fullCube bool
	faces    atomic.Uint32
}

// Lock-free cache because worlds tick on separate goroutines.
var fluidCollisions [registry.StateCount]atomic.Pointer[fluidCollision]

// Lock-free cache of immutable state-pair results across worlds.
var fluidFaceOcclusions [256]atomic.Uint64

const (
	fluidFaceResult = uint64(1) << 36
	fluidFaceValid  = uint64(1) << 63
)

var emptyFluidCollision fluidCollision

func collisionOf(state uint16) *fluidCollision {
	if int(state) >= len(fluidCollisions) {
		return &emptyFluidCollision
	}
	if c := fluidCollisions[state].Load(); c != nil {
		return c
	}
	c := fluidCollision{}
	if _, props, ok := registry.BlockStateName(state); ok {
		c.boxes = collisionGeometry(state, registry.BlockOf(state), props)
		c.fullCube = len(c.boxes) == 1 && c.boxes[0] == unitBox()
	}
	if fluidCollisions[state].CompareAndSwap(nil, &c) {
		return &c
	}
	return fluidCollisions[state].Load()
}

func collisionSolid(state uint16) bool {
	return registry.IsSolid(state)
}

func collisionGeometry(state uint16, block registry.Block, props string) []box {
	boxes, modelled := modelledGeometry(state, block, registry.ParseStateProps(props))
	if !modelled {
		if block.NoCollision() || thinPlate(state) {
			return nil
		}
		if waterloggable[block] || openBush[block] {
			collision := CollisionBoxes(state)
			boxes = make([]box, len(collision))
			for i, b := range collision {
				boxes[i] = box{b.MinX, b.MinY, b.MinZ, b.MaxX, b.MaxY, b.MaxZ}
			}
			return boxes
		}
		return []box{unitBox()}
	}
	return boxes
}

func thinPlate(state uint16) bool {
	return registry.CollisionFlat(state) && registry.CollisionTop(state) <= 1.0/16
}

func modelledGeometry(state uint16, block registry.Block, p map[string]string) ([]box, bool) {
	if boxes, ok := attachedShape(state, block, p); ok {
		return boxes, true
	}
	switch {
	case block == registry.BlockWater || block == registry.BlockLava:
		return nil, true
	case block == registry.BlockMangroveRoots:
		return []box{unitBox()}, true
	case block == registry.BlockFire || block == registry.BlockSoulFire || block == registry.BlockLight ||
		block == registry.BlockPowderSnow || block == registry.BlockRedstoneWire || block == registry.BlockTripwire ||
		block == registry.BlockChorusPlant ||
		block == registry.BlockPumpkinStem || block == registry.BlockAttachedPumpkinStem ||
		block == registry.BlockMelonStem || block == registry.BlockAttachedMelonStem ||
		block == registry.BlockCarrots || block == registry.BlockPotatoes || block == registry.BlockBeetroots ||
		block == registry.BlockTorchflowerCrop || block == registry.BlockPitcherCrop ||
		block == registry.BlockSweetBerryBush || block == registry.BlockCaveVines ||
		block == registry.BlockCaveVinesPlant || block == registry.BlockTwistingVinesPlant ||
		block == registry.BlockWeepingVinesPlant:
		return nil, true
	case block.InGroup(registry.GroupWallTorch) || block.InGroup(registry.GroupWallBanner) ||
		block.InGroup(registry.GroupFlowerPot) || block == registry.BlockFlowerPot:
		return nil, true
	case block.InGroup(registry.GroupSlab):
		switch p["type"] {
		case "top":
			return []box{slabBox(8, 16)}, true
		case "double":
			return []box{unitBox()}, true
		default:
			return []box{slabBox(0, 8)}, true
		}
	case block.InGroup(registry.GroupStairs):
		shapes, ok := stairBottomShapes[p["shape"]]
		if p["half"] == "top" {
			shapes, ok = stairTopShapes[p["shape"]]
		}
		if !ok {
			shapes = stairBottomShapes["straight"]
		}
		f := dirIndex(p["facing"])
		boxes := make([]box, len(shapes))
		for i, b := range shapes {
			boxes[i] = rotateNorth(b, f)
		}
		return boxes, true
	case block.InGroup(registry.GroupTrapdoor):
		if p["open"] == "true" {
			switch p["facing"] {
			case "south":
				return []box{boxF(0, 0, 0, 16, 16, 3)}, true
			case "west":
				return []box{boxF(13, 0, 0, 16, 16, 16)}, true
			case "east":
				return []box{boxF(0, 0, 0, 3, 16, 16)}, true
			default:
				return []box{boxF(0, 0, 13, 16, 16, 16)}, true
			}
		}
		if p["half"] == "top" {
			return []box{boxF(0, 13, 0, 16, 16, 16)}, true
		}
		return []box{boxF(0, 0, 0, 16, 3, 16)}, true
	case block == registry.BlockLadder:
		switch p["facing"] {
		case "south":
			return []box{boxF(0, 0, 0, 16, 16, 3)}, true
		case "west":
			return []box{boxF(13, 0, 0, 16, 16, 16)}, true
		case "east":
			return []box{boxF(0, 0, 0, 3, 16, 16)}, true
		default:
			return []box{boxF(0, 0, 13, 16, 16, 16)}, true
		}
	case block == registry.BlockSnow:
		layers := snowLayers(p["layers"])
		if layers == 1 {
			return nil, true
		}
		return []box{boxF(0, 0, 0, 16, float64(layers-1)*2, 16)}, true
	case block == registry.BlockChest || block.InGroup(registry.GroupChest):
		x0, z0, x1, z1 := 1.0, 1.0, 15.0, 15.0
		switch p["facing"] + " " + p["type"] {
		case "north left", "south right":
			x1 = 16
		case "north right", "south left":
			x0 = 0
		case "east left", "west right":
			z1 = 16
		case "east right", "west left":
			z0 = 0
		}
		return []box{boxF(x0, 0, z0, x1, 14, z1)}, true
	case block == registry.BlockCampfire || block == registry.BlockSoulCampfire:
		return []box{boxF(0, 0, 0, 16, 7, 16)}, true
	case block == registry.BlockEndPortalFrame:
		if p["eye"] == "true" {
			return []box{boxF(0, 0, 0, 16, 13, 16), boxF(4, 13, 4, 12, 16, 12)}, true
		}
		return []box{boxF(0, 0, 0, 16, 13, 16)}, true
	case block == registry.BlockSculkSensor || block == registry.BlockCalibratedSculkSensor ||
		block == registry.BlockSculkShrieker:
		return []box{boxF(0, 0, 0, 16, 8, 16)}, true
	case block == registry.BlockScaffolding:
		boxes := []box{
			boxF(0, 14, 0, 16, 16, 16),
			boxF(0, 0, 0, 2, 16, 2),
			boxF(14, 0, 0, 16, 16, 2),
			boxF(0, 0, 14, 2, 16, 16),
			boxF(14, 0, 14, 16, 16, 16),
		}
		if p["bottom"] == "true" {
			boxes = append(boxes, boxF(0, 0, 0, 16, 2, 16))
		}
		return boxes, true
	case block.InGroup(registry.GroupShelf):
		switch p["facing"] {
		case "south":
			return []box{boxF(0, 0, 0, 16, 16, 3), boxF(0, 12, 3, 16, 16, 5), boxF(0, 0, 3, 16, 4, 5)}, true
		case "west":
			return []box{boxF(13, 0, 0, 16, 16, 16), boxF(11, 12, 0, 13, 16, 16), boxF(11, 0, 0, 13, 4, 16)}, true
		case "east":
			return []box{boxF(0, 0, 0, 3, 16, 16), boxF(3, 12, 0, 5, 16, 16), boxF(3, 0, 0, 5, 4, 16)}, true
		default:
			return []box{boxF(0, 0, 13, 16, 16, 16), boxF(0, 12, 11, 16, 16, 13), boxF(0, 0, 11, 16, 4, 13)}, true
		}
	case block == registry.BlockFrogspawn:
		return []box{boxF(0, 0, 0, 16, 1.5, 16)}, true
	case block == registry.BlockLilyPad:
		return []box{boxF(1, 0, 1, 15, 1.5, 15)}, true
	case block == registry.BlockPiston || block == registry.BlockStickyPiston:
		if p["extended"] != "true" {
			return []box{unitBox()}, true
		}
		return []box{pistonShaftBox(p["facing"])}, true
	case block == registry.BlockPistonHead:
		return pistonHeadBoxes(p["facing"], p["short"] == "true"), true
	}
	return nil, false
}

func snowLayers(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 1
	}
	if n > 8 {
		return 8
	}
	return n
}

func pistonShaftBox(facing string) box {
	return facingBox(dirIndex(facing), 16, 0, 12)
}

func pistonHeadBoxes(facing string, short bool) []box {
	d := dirIndex(facing)
	from := -4.0
	if short {
		from = 0
	}
	return []box{facingBox(d, 16, 12, 16), facingBox(d, 4, from, 12)}
}

var openBush = blockSet(registry.BlockAzalea, registry.BlockFloweringAzalea)

var waterloggable = func() *[registry.BlockCount]bool {
	t := new([registry.BlockCount]bool)
	for b := range registry.Block(registry.BlockCount) {
		if _, ok := registry.StateProps(b.DefaultState())["waterlogged"]; ok {
			t[b] = true
		}
	}
	return t
}()

func templateTakesWater(state uint16) bool {
	b := registry.BlockOf(state)
	return waterloggable[b] && (!b.InGroup(registry.GroupSlab) || registry.StateValue(state, registry.PropType) != "double")
}

type faceRect struct{ a0, b0, a1, b1 float64 }

func (c *fluidCollision) faceOccludes(axis int, positive bool) bool {
	face := axis * 2
	if positive {
		face++
	}
	known := uint32(1) << face
	closed := known << 6
	if faces := c.faces.Load(); faces&known != 0 {
		return faces&closed != 0
	}
	occludes := mergedFaceOccludes(c.boxes, nil, axis, positive)
	if occludes {
		known |= closed
	}
	c.faces.Or(known)
	return occludes
}

func cachedFaceOccludes(srcState, dstState uint16, axis int, positive bool) bool {
	direction := uint64(axis * 2)
	if positive {
		direction++
	}
	key := uint64(srcState) | uint64(dstState)<<16 | direction<<32
	entry := &fluidFaceOcclusions[key*0x9e3779b97f4a7c15>>56]
	key |= fluidFaceValid
	if cached := entry.Load(); cached&^fluidFaceResult == key {
		return cached&fluidFaceResult != 0
	}
	occludes := mergedFaceOccludes(collisionOf(srcState).boxes, collisionOf(dstState).boxes, axis, positive)
	if occludes {
		key |= fluidFaceResult
	}
	entry.Store(key)
	return occludes
}

func mergedFaceOccludes(src, dst []box, axis int, positive bool) bool {
	first, second := src, dst
	if !positive {
		first, second = dst, src
	}
	eps := 1e-7
	var faceBuf [8]faceRect
	face := faceBuf[:0]
	for _, b := range first {
		if boxMax(b, axis) >= 1-eps {
			face = append(face, projectFace(b, axis))
		}
	}
	for _, b := range second {
		if boxMin(b, axis) <= eps {
			face = append(face, projectFace(b, axis))
		}
	}
	return faceCoversUnit(face)
}

func faceCoversUnit(rects []faceRect) bool {
	if len(rects) == 0 {
		return false
	}
	eps := 1e-7
	for _, r := range rects {
		if r.a0 < -eps || r.a1 > 1+eps || r.b0 < -eps || r.b1 > 1+eps {
			return false
		}
	}
	var uBuf, vBuf [18]float64
	us := faceEdges(uBuf[:0], rects, 0)
	vs := faceEdges(vBuf[:0], rects, 1)
	for i := 0; i+1 < len(us); i++ {
		for j := 0; j+1 < len(vs); j++ {
			loU, hiU := us[i], us[i+1]
			loV, hiV := vs[j], vs[j+1]
			covered := false
			for _, r := range rects {
				if r.a0 <= loU+eps && r.a1 >= hiU-eps && r.b0 <= loV+eps && r.b1 >= hiV-eps {
					covered = true
					break
				}
			}
			if !covered {
				return false
			}
		}
	}
	return true
}

func faceEdges(vals []float64, rects []faceRect, which int) []float64 {
	vals = append(vals, 0, 1)
	for _, r := range rects {
		lo, hi := r.a0, r.a1
		if which == 1 {
			lo, hi = r.b0, r.b1
		}
		for _, v := range []float64{lo, hi} {
			if v > 0 && v < 1 {
				vals = append(vals, v)
			}
		}
	}
	const eps = 1e-7
	for i := 0; i < len(vals); i++ {
		for j := i + 1; j < len(vals); j++ {
			if math.Abs(vals[j]-vals[i]) < eps {
				vals = append(vals[:j], vals[j+1:]...)
				j--
			}
		}
	}
	for i := 1; i < len(vals); i++ {
		for j := i; j > 0 && vals[j] < vals[j-1]; j-- {
			vals[j], vals[j-1] = vals[j-1], vals[j]
		}
	}
	return vals
}

func projectFace(b box, axis int) faceRect {
	switch axis {
	case 0:
		return faceRect{b.y0, b.z0, b.y1, b.z1}
	case 1:
		return faceRect{b.x0, b.z0, b.x1, b.z1}
	default:
		return faceRect{b.x0, b.y0, b.x1, b.y1}
	}
}

func boxMin(b box, axis int) float64 {
	switch axis {
	case 0:
		return b.x0
	case 1:
		return b.y0
	default:
		return b.z0
	}
}

func boxMax(b box, axis int) float64 {
	switch axis {
	case 0:
		return b.x1
	case 1:
		return b.y1
	default:
		return b.z1
	}
}
