package world

import (
	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

var (
	pieceWater                 = registry.BlockWater.DefaultState()
	pieceLava                  = registry.BlockLava.DefaultState()
	pieceLiquids               = blockSet(registry.BlockWater, registry.BlockLava)
	structureColumnReplaceable = blockSet(registry.BlockWater, registry.BlockLava, registry.BlockGlowLichen, registry.BlockSeagrass, registry.BlockTallSeagrass)
)

type piecePlacer struct {
	r         *decorRegion
	frame     levelgen.PieceFrame
	chunk     jbox
	rng       levelgen.RandomSource
	protected *[registry.BlockCount]bool
	fortress  bool
}

func newPiecePlacer(r *decorRegion, chunk jbox, frame levelgen.PieceFrame) piecePlacer {
	return piecePlacer{r: r, frame: frame, chunk: chunk, rng: r.rng}
}

func (p *piecePlacer) mapMask(mask int) int {
	var m int
	for d := range 4 {
		if mask&(1<<d) != 0 {
			m |= 1 << p.frame.MapDir(d)
		}
	}
	return m
}

func (p *piecePlacer) worldPos(x, y, z int32) (int32, int32, int32) {
	wx, wy, wz := p.frame.WorldPos(int(x), int(y), int(z))
	return int32(wx), int32(wy), int32(wz)
}

func (p *piecePlacer) localState(state uint16) uint16 {
	if p.frame.Dir == shS || p.frame.Dir == shW {
		state = MirrorState(state, MirrorLeftRight)
	}
	if p.frame.Dir == shE || p.frame.Dir == shW {
		state = RotateState(state, RotateClockwise90)
	}
	return state
}

func (p *piecePlacer) facing(x, y, z int32, table *[4]uint16, local int) {
	p.put(x, y, z, table[p.frame.MapDir(local)])
}

func (p *piecePlacer) mask(x, y, z int32, table *[16]uint16, mask int) {
	p.put(x, y, z, table[p.mapMask(mask)])
}

func (p *piecePlacer) block(x, y, z int32) uint16 {
	wx, wy, wz := p.worldPos(x, y, z)
	if !p.chunk.inside(wx, wy, wz) {
		return airState
	}
	return p.r.get(wx, wy, wz)
}

func (p *piecePlacer) airAt(x, y, z int32) bool {
	wx, wy, wz := p.worldPos(x, y, z)
	return !p.chunk.inside(wx, wy, wz) || p.r.isAir(wx, wy, wz)
}

func (p *piecePlacer) interior(x, y, z int32) bool {
	wx, wy, wz := p.worldPos(x, y+1, z)
	return p.chunk.inside(wx, wy, wz) && p.r.oceanFloorReaches(wx, wz, wy+1)
}

func (p *piecePlacer) put(x, y, z int32, state uint16) {
	wx, wy, wz := p.worldPos(x, y, z)
	if p.chunk.inside(wx, wy, wz) {
		p.putWorld(wx, wy, wz, state)
	}
}

func (p *piecePlacer) putWorld(x, y, z int32, state uint16) {
	r := p.r
	if p.protected != nil && p.protected[registry.BlockOf(r.get(x, y, z))] {
		return
	}
	r.set(x, y, z, state)
	if state == pieceWater || state == pieceLava {
		if p.fortress {
			proto := r.protoAt(x, z)
			proto.sources = append(proto.sources, posKey{x & 15, y, z & 15})
		} else {
			r.scheduleFluidTick(x, y, z)
		}
	}
	if !p.fortress || registry.BlockOf(state) == registry.BlockNetherBrickFence {
		r.markShape(x, y, z)
	}
}

func visitBox(x0, y0, z0, x1, y1, z1 int32, visit func(x, y, z int32, shell bool)) {
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			for z := z0; z <= z1; z++ {
				visit(x, y, z, y == y0 || y == y1 || x == x0 || x == x1 || z == z0 || z == z1)
			}
		}
	}
}

func (p *piecePlacer) visitClippedBox(x0, y0, z0, x1, y1, z1 int32, visit func(x, y, z int32)) {
	c := p.chunk
	ax, ay, az := p.frame.LocalPos(int(c.minX), int(c.minY), int(c.minZ))
	bx, by, bz := p.frame.LocalPos(int(c.maxX), int(c.maxY), int(c.maxZ))
	visitBox(max(x0, int32(min(ax, bx))), max(y0, int32(ay)), max(z0, int32(min(az, bz))),
		min(x1, int32(max(ax, bx))), min(y1, int32(by)), min(z1, int32(max(az, bz))),
		func(x, y, z int32, _ bool) {
			visit(p.worldPos(x, y, z))
		})
}

func (p *piecePlacer) placeBox(x0, y0, z0, x1, y1, z1 int32, edge, fill uint16, accept func(x, y, z int32) bool) {
	visitBox(x0, y0, z0, x1, y1, z1, func(x, y, z int32, shell bool) {
		if accept != nil && !accept(x, y, z) {
			return
		}
		state := fill
		if shell {
			state = edge
		}
		p.put(x, y, z, state)
	})
}

func (p *piecePlacer) box(x0, y0, z0, x1, y1, z1 int32, edge, fill uint16) {
	p.placeBox(x0, y0, z0, x1, y1, z1, edge, fill, nil)
}

func (p *piecePlacer) solid(x0, y0, z0, x1, y1, z1 int32, state uint16) {
	p.box(x0, y0, z0, x1, y1, z1, state, state)
}

func (p *piecePlacer) maybeBox(prob float32, x0, y0, z0, x1, y1, z1 int32, edge, fill uint16, insideOnly bool) {
	p.placeBox(x0, y0, z0, x1, y1, z1, edge, fill, func(x, y, z int32) bool {
		// Draw before clipping, including for blocks outside the chunk.
		return p.rng.NextFloat() <= prob && (!insideOnly || p.interior(x, y, z))
	})
}

func (p *piecePlacer) maybe(prob float32, x, y, z int32, state uint16) {
	if p.rng.NextFloat() < prob {
		p.put(x, y, z, state)
	}
}

func (p *piecePlacer) fillColumnDown(state uint16, x, startY, z int32) {
	x, y, z := p.worldPos(x, startY, z)
	if !p.chunk.inside(x, y, z) {
		return
	}
	replaceable, isAir, minY := structureColumnReplaceable, p.r.src.isAir, p.r.minY
	if p.fortress {
		replaceable, isAir, minY = pieceLiquids, p.r.g.isAir, 0
	}
	for ; y > minY+1; y-- {
		current := p.r.get(x, y, z)
		if !replaceable[registry.BlockOf(current)] && !isAir(current) {
			return
		}
		p.r.set(x, y, z, state)
	}
}

func (p *piecePlacer) chest(x, y, z int32, loot string) bool {
	x, y, z = p.worldPos(x, y, z)
	if !p.chunk.inside(x, y, z) {
		return false
	}
	if registry.BlockOf(p.r.get(x, y, z)) != registry.BlockChest {
		state, _ := registry.WithProp(registry.BlockChest.DefaultState(), registry.PropFacing, fenceDirNames[p.chestFacing(x, y, z)])
		p.r.set(x, y, z, state)
		if p.fortress {
			proto := p.r.protoAt(x, z)
			proto.entities = append(proto.entities, protoEntity{x: x & 15, y: y, z: z & 15, lootSeed: p.rng.NextLong()})
		} else {
			p.r.placeBlockEntity(x, y, z, state, nbt.Compound{"id": nbt.String("minecraft:chest"), "LootTable": nbt.String(loot)})
		}
	}
	return true
}

func (p *piecePlacer) chestFacing(x, y, z int32) int {
	wall := -1
	for d, face := range shFaceOrdinal {
		o := dirDelta[face]
		state := p.r.get(x+o[0], y, z+o[2])
		if registry.BlockOf(state) == registry.BlockChest {
			return shN
		}
		if !registry.IsSolidRender(state) {
			continue
		}
		if wall >= 0 {
			wall = -1
			break
		}
		wall = d
	}
	if wall >= 0 {
		return (wall + 2) & 3
	}
	for _, d := range [...]int{shN, shS, shW} {
		o := dirDelta[shFaceOrdinal[d]]
		if !registry.IsSolidRender(p.r.get(x+o[0], y, z+o[2])) {
			return d
		}
	}
	return shE
}

func (p *piecePlacer) spawner(x, y, z int32, mob string, markPlaced func()) {
	x, y, z = p.worldPos(x, y, z)
	if !p.chunk.inside(x, y, z) {
		return
	}
	if markPlaced != nil {
		markPlaced()
	}
	state := registry.BlockSpawner.DefaultState()
	p.r.set(x, y, z, state)
	if p.fortress {
		proto := p.r.protoAt(x, z)
		proto.entities = append(proto.entities, protoEntity{spawner: true, x: x & 15, y: y, z: z & 15})
	} else {
		p.r.placeBlockEntity(x, y, z, state, freshSpawnerTag(mob))
	}
}

func toBoundingBox(b jbox) levelgen.BoundingBox {
	return levelgen.BoundingBox{MinX: int(b.minX), MinY: int(b.minY), MinZ: int(b.minZ), MaxX: int(b.maxX), MaxY: int(b.maxY), MaxZ: int(b.maxZ)}
}
