package world

import (
	"sync"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/registry"
)

// Piece-local directions, in the order of fenceDirNames.
const (
	shN = iota
	shE
	shS
	shW
)

// shDirOfOrientation maps a saved orientation (Direction.get2DDataValue) to a
// piece-local direction.
var shDirOfOrientation = [4]int{shS, shW, shN, shE}

const (
	shCorridorLoot = "minecraft:chests/stronghold_corridor"
	shCrossingLoot = "minecraft:chests/stronghold_crossing"
	shLibraryLoot  = "minecraft:chests/stronghold_library"
)

// shStates holds the block states the stronghold places; the directional ones
// are indexed by the world direction they face.
type shStates struct {
	bricks, cracked, mossy, infested, caveAir, water, lava, cobble, planks, bookshelf, cobweb uint16
	torch, smoothSlab, smoothDouble, brickSlab, portal                                        uint16
	wallTorch, cobbleStairs, brickStairs, button, ladder, frame, frameEye                     [4]uint16
	bars, fence                                                                               [16]uint16
	// door is indexed by iron, facing, hinge (right), upper half.
	door [2][4][2][2]uint16
}

var shStatesOnce = sync.OnceValue(func() *shStates {
	s := &shStates{}
	find := func(name string, props ...string) uint16 {
		o := map[string]string{}
		for i := 0; i < len(props); i += 2 {
			o[props[i]] = props[i+1]
		}
		st, ok := registry.FindState(name, o)
		if !ok {
			panic("the block registry has no " + name)
		}
		return st
	}
	s.bricks = find("minecraft:stone_bricks")
	s.cracked = find("minecraft:cracked_stone_bricks")
	s.mossy = find("minecraft:mossy_stone_bricks")
	s.infested = find("minecraft:infested_stone_bricks")
	s.caveAir = find("minecraft:cave_air")
	s.water = find("minecraft:water")
	s.lava = find("minecraft:lava")
	s.cobble = find("minecraft:cobblestone")
	s.planks = find("minecraft:oak_planks")
	s.bookshelf = find("minecraft:bookshelf")
	s.cobweb = find("minecraft:cobweb")
	s.torch = find("minecraft:torch")
	s.smoothSlab = find("minecraft:smooth_stone_slab")
	s.smoothDouble = find("minecraft:smooth_stone_slab", "type", "double")
	s.brickSlab = find("minecraft:stone_brick_slab")
	s.portal = find("minecraft:end_portal")
	for d, name := range fenceDirNames {
		s.wallTorch[d] = find("minecraft:wall_torch", "facing", name)
		s.cobbleStairs[d] = find("minecraft:cobblestone_stairs", "facing", name)
		s.brickStairs[d] = find("minecraft:stone_brick_stairs", "facing", name)
		s.button[d] = find("minecraft:stone_button", "facing", name)
		s.ladder[d] = find("minecraft:ladder", "facing", name)
		s.frame[d] = find("minecraft:end_portal_frame", "facing", name)
		s.frameEye[d] = find("minecraft:end_portal_frame", "facing", name, "eye", "true")
		for iron, door := range [2]string{"minecraft:oak_door", "minecraft:iron_door"} {
			for hinge, h := range [2]string{"left", "right"} {
				for upper, half := range [2]string{"lower", "upper"} {
					s.door[iron][d][hinge][upper] = find(door, "facing", name, "hinge", h, "half", half)
				}
			}
		}
	}
	for mask := range s.bars {
		bars := []string{"minecraft:iron_bars"}
		fence := []string{"minecraft:oak_fence"}
		var props []string
		for d, name := range fenceDirNames {
			v := "false"
			if mask&(1<<d) != 0 {
				v = "true"
			}
			props = append(props, name, v)
		}
		s.bars[mask] = find(bars[0], props...)
		s.fence[mask] = find(fence[0], props...)
	}
	return s
})

type strongholdPlacement struct {
	piecePlacer
	st *shStates
}

func (p *strongholdPlacement) door(x, y, z int32, iron int, local int) {
	hinge := 0
	if p.frame.Dir == shS || p.frame.Dir == shW {
		hinge = 1
	}
	d := p.frame.MapDir(local)
	p.put(x, y, z, p.st.door[iron][d][hinge][0])
	p.put(x, y+1, z, p.st.door[iron][d][hinge][1])
}

func (p *strongholdPlacement) stoneBox(x0, y0, z0, x1, y1, z1 int32, skipAir bool) {
	visitBox(x0, y0, z0, x1, y1, z1, func(x, y, z int32, shell bool) {
		if skipAir && p.airAt(x, y, z) {
			return
		}
		state := p.st.caveAir
		if shell {
			f := p.rng.NextFloat()
			switch {
			case f < 0.2:
				state = p.st.cracked
			case f < 0.5:
				state = p.st.mossy
			case f < 0.55:
				state = p.st.infested
			default:
				state = p.st.bricks
			}
		}
		p.put(x, y, z, state)
	})
}

func (p *strongholdPlacement) air(x0, y0, z0, x1, y1, z1 int32) {
	p.solid(x0, y0, z0, x1, y1, z1, p.st.caveAir)
}

func (p *strongholdPlacement) smallDoor(kind string, x, y, z int32) {
	s := p.st
	frame := func() {
		for _, o := range [][2]int32{{0, 0}, {0, 1}, {0, 2}, {1, 2}, {2, 2}, {2, 1}, {2, 0}} {
			p.put(x+o[0], y+o[1], z, s.bricks)
		}
	}
	switch kind {
	case "WOOD_DOOR":
		frame()
		p.door(x+1, y, z, 0, shN)
	case "GRATES":
		p.put(x+1, y, z, s.caveAir)
		p.put(x+1, y+1, z, s.caveAir)
		p.mask(x, y, z, &s.bars, 1<<shW)
		p.mask(x, y+1, z, &s.bars, 1<<shW)
		p.mask(x, y+2, z, &s.bars, 1<<shE|1<<shW)
		p.mask(x+1, y+2, z, &s.bars, 1<<shE|1<<shW)
		p.mask(x+2, y+2, z, &s.bars, 1<<shE|1<<shW)
		p.mask(x+2, y+1, z, &s.bars, 1<<shE)
		p.mask(x+2, y, z, &s.bars, 1<<shE)
	case "IRON_DOOR":
		frame()
		p.door(x+1, y, z, 1, shN)
		p.facing(x+2, y+1, z+1, &s.button, shN)
		p.facing(x+2, y+1, z-1, &s.button, shS)
	default:
		p.air(x, y, z, x+2, y+2, z)
	}
}

// place writes the piece's blocks inside chunk. vanilla: StrongholdPieces.*.postProcess
func (p *strongholdPiece) place(r *decorRegion, chunk jbox, _ [3]int32) {
	dir := shDirOfOrientation[p.saved.Orientation&3]
	pl := strongholdPlacement{newPiecePlacer(r, chunk, levelgen.PieceFrame{BB: toBoundingBox(p.bounds()), Dir: dir}), shStatesOnce()}
	door := p.saved.EntryDoor
	switch p.saved.ID {
	case "minecraft:shs":
		pl.straight(door, p.tag("Left"), p.tag("Right"))
	case "minecraft:shph":
		pl.prisonHall(door)
	case "minecraft:shlt":
		pl.turn(door, dir == shN || dir == shE)
	case "minecraft:shrt":
		pl.turn(door, dir != shN && dir != shE)
	case "minecraft:shrc":
		pl.roomCrossing(door, p.tag("Type"))
	case "minecraft:shssd":
		pl.straightStairsDown(door)
	case "minecraft:shsd", "minecraft:shstart":
		pl.stairsDown(door)
	case "minecraft:sh5c":
		pl.fiveCrossing(door, p.tag("leftLow") != 0, p.tag("leftHigh") != 0, p.tag("rightLow") != 0, p.tag("rightHigh") != 0)
	case "minecraft:shcc":
		pl.chestCorridor(door)
	case "minecraft:shli":
		pl.library(door, p.tag("Tall") != 0)
	case "minecraft:shpr":
		pl.portalRoom()
	case "minecraft:shfc":
		pl.filler(p.tag("Steps"))
	}
}

// tag is a saved field of the piece, 0 when it has none.
func (p *strongholdPiece) tag(name string) int {
	for _, t := range p.saved.Tags {
		if t.Name == name {
			return t.Value
		}
	}
	return 0
}
