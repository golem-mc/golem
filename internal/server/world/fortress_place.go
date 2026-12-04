package world

import (
	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/registry"
)

const (
	fN = 1 << shN
	fE = 1 << shE
	fS = 1 << shS
	fW = 1 << shW
)

type fortressPlacer struct {
	piecePlacer
	piece *levelgen.FortressPiece
}

var fortressFences = func() (states [16]uint16) {
	for mask := range states {
		state := registry.BlockNetherBrickFence.DefaultState()
		for d, prop := range fenceSideProps {
			state, _ = registry.WithBool(state, prop, mask&(1<<d) != 0)
		}
		states[mask] = state
	}
	return
}()

func (r *decorRegion) placeFortressStart(s *levelgen.FortressStart, cx, cz int32) {
	x, z := cx*16, cz*16
	chunk := jbox{x, 1, z, x + 15, 255, z + 15}
	for piece := range s.PiecesInChunk(toBoundingBox(chunk)) {
		p := fortressPlacer{piecePlacer: newPiecePlacer(r, chunk, piece.Frame()), piece: piece}
		p.fortress = true
		p.place()
	}
}

func (p *fortressPlacer) fence(mask int) uint16 {
	return fortressFences[p.mapMask(mask)]
}

func (p *fortressPlacer) stairs(dir int) uint16 {
	state, _ := registry.WithProp(registry.BlockNetherBrickStairs.DefaultState(), registry.PropFacing, fenceDirNames[p.frame.MapDir(dir)])
	return state
}

func (p *fortressPlacer) place() {
	switch p.piece.Kind {
	case levelgen.FortressBridgeStraight:
		p.bridgeStraight()
	case levelgen.FortressBridgeCrossing:
		p.bridgeCrossing()
	case levelgen.FortressRoomCrossing:
		p.roomCrossing()
	case levelgen.FortressStairsRoom:
		p.stairsRoom()
	case levelgen.FortressMonsterThrone:
		p.monsterThrone()
	case levelgen.FortressCastleEntrance:
		p.castleEntrance()
	case levelgen.FortressSmallCorridor:
		p.castleSmallCorridor()
	case levelgen.FortressSmallCorridorCrossing:
		p.castleSmallCorridorCrossing()
	case levelgen.FortressRightTurn:
		p.castleSmallCorridorTurn(false)
	case levelgen.FortressLeftTurn:
		p.castleSmallCorridorTurn(true)
	case levelgen.FortressCorridorStairs:
		p.castleCorridorStairs()
	case levelgen.FortressTBalcony:
		p.castleCorridorTBalcony()
	case levelgen.FortressStalkRoom:
		p.castleStalkRoom()
	case levelgen.FortressEndFiller:
		p.bridgeEndFiller()
	}
}

func (p *fortressPlacer) bridgeStraight() {
	bricks := registry.BlockNetherBricks.DefaultState()
	p.solid(0, 3, 0, 4, 4, 18, bricks)
	p.solid(1, 5, 0, 3, 7, 18, airState)
	p.solid(0, 5, 0, 0, 5, 18, bricks)
	p.solid(4, 5, 0, 4, 5, 18, bricks)
	p.solid(0, 2, 0, 4, 2, 5, bricks)
	p.solid(0, 2, 13, 4, 2, 18, bricks)
	p.solid(0, 0, 0, 4, 1, 3, bricks)
	p.solid(0, 0, 15, 4, 1, 18, bricks)
	for x := int32(0); x <= 4; x++ {
		for z := int32(0); z <= 2; z++ {
			p.fillColumnDown(bricks, x, -1, z)
			p.fillColumnDown(bricks, x, -1, 18-z)
		}
	}
	nseFence := p.fence(fN | fS | fE)
	nswFence := p.fence(fN | fS | fW)
	p.solid(0, 1, 1, 0, 4, 1, nseFence)
	p.solid(0, 3, 4, 0, 4, 4, nseFence)
	p.solid(0, 3, 14, 0, 4, 14, nseFence)
	p.solid(0, 1, 17, 0, 4, 17, nseFence)
	p.solid(4, 1, 1, 4, 4, 1, nswFence)
	p.solid(4, 3, 4, 4, 4, 4, nswFence)
	p.solid(4, 3, 14, 4, 4, 14, nswFence)
	p.solid(4, 1, 17, 4, 4, 17, nswFence)
}

func (p *fortressPlacer) bridgeCrossing() {
	bricks := registry.BlockNetherBricks.DefaultState()
	p.solid(7, 3, 0, 11, 4, 18, bricks)
	p.solid(0, 3, 7, 18, 4, 11, bricks)
	p.solid(8, 5, 0, 10, 7, 18, airState)
	p.solid(0, 5, 8, 18, 7, 10, airState)
	p.solid(7, 5, 0, 7, 5, 7, bricks)
	p.solid(7, 5, 11, 7, 5, 18, bricks)
	p.solid(11, 5, 0, 11, 5, 7, bricks)
	p.solid(11, 5, 11, 11, 5, 18, bricks)
	p.solid(0, 5, 7, 7, 5, 7, bricks)
	p.solid(11, 5, 7, 18, 5, 7, bricks)
	p.solid(0, 5, 11, 7, 5, 11, bricks)
	p.solid(11, 5, 11, 18, 5, 11, bricks)
	p.solid(7, 2, 0, 11, 2, 5, bricks)
	p.solid(7, 2, 13, 11, 2, 18, bricks)
	p.solid(7, 0, 0, 11, 1, 3, bricks)
	p.solid(7, 0, 15, 11, 1, 18, bricks)
	for x := int32(7); x <= 11; x++ {
		for z := int32(0); z <= 2; z++ {
			p.fillColumnDown(bricks, x, -1, z)
			p.fillColumnDown(bricks, x, -1, 18-z)
		}
	}
	p.solid(0, 2, 7, 5, 2, 11, bricks)
	p.solid(13, 2, 7, 18, 2, 11, bricks)
	p.solid(0, 0, 7, 3, 1, 11, bricks)
	p.solid(15, 0, 7, 18, 1, 11, bricks)
	for x := int32(0); x <= 2; x++ {
		for z := int32(7); z <= 11; z++ {
			p.fillColumnDown(bricks, x, -1, z)
			p.fillColumnDown(bricks, 18-x, -1, z)
		}
	}
}

func (p *fortressPlacer) roomCrossing() {
	bricks := registry.BlockNetherBricks.DefaultState()
	p.solid(0, 0, 0, 6, 1, 6, bricks)
	p.solid(0, 2, 0, 6, 7, 6, airState)
	p.solid(0, 2, 0, 1, 6, 0, bricks)
	p.solid(0, 2, 6, 1, 6, 6, bricks)
	p.solid(5, 2, 0, 6, 6, 0, bricks)
	p.solid(5, 2, 6, 6, 6, 6, bricks)
	p.solid(0, 2, 0, 0, 6, 1, bricks)
	p.solid(0, 2, 5, 0, 6, 6, bricks)
	p.solid(6, 2, 0, 6, 6, 1, bricks)
	p.solid(6, 2, 5, 6, 6, 6, bricks)
	weFence := p.fence(fW | fE)
	nsFence := p.fence(fN | fS)
	p.solid(2, 6, 0, 4, 6, 0, bricks)
	p.solid(2, 5, 0, 4, 5, 0, weFence)
	p.solid(2, 6, 6, 4, 6, 6, bricks)
	p.solid(2, 5, 6, 4, 5, 6, weFence)
	p.solid(0, 6, 2, 0, 6, 4, bricks)
	p.solid(0, 5, 2, 0, 5, 4, nsFence)
	p.solid(6, 6, 2, 6, 6, 4, bricks)
	p.solid(6, 5, 2, 6, 5, 4, nsFence)
	p.foundation(6)
}

func (p *fortressPlacer) stairsRoom() {
	bricks := registry.BlockNetherBricks.DefaultState()
	p.solid(0, 0, 0, 6, 1, 6, bricks)
	p.solid(0, 2, 0, 6, 10, 6, airState)
	p.solid(0, 2, 0, 1, 8, 0, bricks)
	p.solid(5, 2, 0, 6, 8, 0, bricks)
	p.solid(0, 2, 1, 0, 8, 6, bricks)
	p.solid(6, 2, 1, 6, 8, 6, bricks)
	p.solid(1, 2, 6, 5, 8, 6, bricks)
	weFence := p.fence(fW | fE)
	nsFence := p.fence(fN | fS)
	p.solid(0, 3, 2, 0, 5, 4, nsFence)
	p.solid(6, 3, 2, 6, 5, 2, nsFence)
	p.solid(6, 3, 4, 6, 5, 4, nsFence)
	p.put(5, 2, 5, bricks)
	p.solid(4, 2, 5, 4, 3, 5, bricks)
	p.solid(3, 2, 5, 3, 4, 5, bricks)
	p.solid(2, 2, 5, 2, 5, 5, bricks)
	p.solid(1, 2, 5, 1, 6, 5, bricks)
	p.solid(1, 7, 1, 5, 7, 4, bricks)
	p.solid(6, 8, 2, 6, 8, 4, airState)
	p.solid(2, 6, 0, 4, 8, 0, bricks)
	p.solid(2, 5, 0, 4, 5, 0, weFence)
	p.foundation(6)
}

func (p *fortressPlacer) monsterThrone() {
	bricks := registry.BlockNetherBricks.DefaultState()
	p.solid(0, 2, 0, 6, 7, 7, airState)
	p.solid(1, 0, 0, 5, 1, 7, bricks)
	p.solid(1, 2, 1, 5, 2, 7, bricks)
	p.solid(1, 3, 2, 5, 3, 7, bricks)
	p.solid(1, 4, 3, 5, 4, 7, bricks)
	p.solid(1, 2, 0, 1, 4, 2, bricks)
	p.solid(5, 2, 0, 5, 4, 2, bricks)
	p.solid(1, 5, 2, 1, 5, 3, bricks)
	p.solid(5, 5, 2, 5, 5, 3, bricks)
	p.solid(0, 5, 3, 0, 5, 8, bricks)
	p.solid(6, 5, 3, 6, 5, 8, bricks)
	p.solid(1, 5, 8, 5, 5, 8, bricks)
	weFence := p.fence(fW | fE)
	nsFence := p.fence(fN | fS)
	p.put(1, 6, 3, p.fence(fW))
	p.put(5, 6, 3, p.fence(fE))
	p.put(0, 6, 3, p.fence(fE|fN))
	p.put(6, 6, 3, p.fence(fW|fN))
	p.solid(0, 6, 4, 0, 6, 7, nsFence)
	p.solid(6, 6, 4, 6, 6, 7, nsFence)
	p.put(0, 6, 8, p.fence(fE|fS))
	p.put(6, 6, 8, p.fence(fW|fS))
	p.solid(1, 6, 8, 5, 6, 8, weFence)
	p.put(1, 7, 8, p.fence(fE))
	p.solid(2, 7, 8, 4, 7, 8, weFence)
	p.put(5, 7, 8, p.fence(fW))
	p.put(2, 8, 8, p.fence(fE))
	p.put(3, 8, 8, weFence)
	p.put(4, 8, 8, p.fence(fW))
	if p.spawner(3, 5, 5, "minecraft:blaze") {
		p.piece.MarkPlaced()
	}
	p.foundation(6)
}

func (p *fortressPlacer) castleEntrance() {
	bricks := registry.BlockNetherBricks.DefaultState()
	p.castleShell(true)
	p.castleFoundation()
	p.solid(5, 5, 5, 7, 5, 7, bricks)
	p.solid(6, 1, 6, 6, 4, 6, airState)
	p.put(6, 0, 6, bricks)
	p.put(6, 5, 6, pieceLava)
}

func (p *fortressPlacer) castleSmallCorridor() {
	bricks := registry.BlockNetherBricks.DefaultState()
	p.solid(0, 0, 0, 4, 1, 4, bricks)
	p.solid(0, 2, 0, 4, 5, 4, airState)
	nsFence := p.fence(fN | fS)
	p.solid(0, 2, 0, 0, 5, 4, bricks)
	p.solid(4, 2, 0, 4, 5, 4, bricks)
	p.solid(0, 3, 1, 0, 4, 1, nsFence)
	p.solid(0, 3, 3, 0, 4, 3, nsFence)
	p.solid(4, 3, 1, 4, 4, 1, nsFence)
	p.solid(4, 3, 3, 4, 4, 3, nsFence)
	p.solid(0, 6, 0, 4, 6, 4, bricks)
	p.foundation(4)
}

func (p *fortressPlacer) castleSmallCorridorTurn(left bool) {
	bricks := registry.BlockNetherBricks.DefaultState()
	wall, front, backMin, backMax, chest := int32(0), int32(4), int32(1), int32(4), int32(1)
	if left {
		wall, front, backMin, backMax, chest = 4, 0, 0, 3, 3
	}
	p.solid(0, 0, 0, 4, 1, 4, bricks)
	p.solid(0, 2, 0, 4, 5, 4, airState)
	weFence := p.fence(fW | fE)
	nsFence := p.fence(fN | fS)
	p.solid(wall, 2, 0, wall, 5, 4, bricks)
	p.solid(wall, 3, 1, wall, 4, 1, nsFence)
	p.solid(wall, 3, 3, wall, 4, 3, nsFence)
	p.solid(front, 2, 0, front, 5, 0, bricks)
	p.solid(backMin, 2, 4, backMax, 5, 4, bricks)
	p.solid(1, 3, 4, 1, 4, 4, weFence)
	p.solid(3, 3, 4, 3, 4, 4, weFence)
	if p.piece.NeedsChest && p.chest(chest, 2, 3, fortressLootTable) {
		p.piece.MarkPlaced()
	}
	p.solid(0, 6, 0, 4, 6, 4, bricks)
	p.foundation(4)
}

func (p *fortressPlacer) castleCorridorStairs() {
	bricks := registry.BlockNetherBricks.DefaultState()
	stairs := p.stairs(shS)
	nsFence := p.fence(fN | fS)
	for step := int32(0); step <= 9; step++ {
		floor := max(1, 7-step)
		roof := min(max(floor+5, 14-step), 13)
		z := step
		p.solid(0, 0, z, 4, floor, z, bricks)
		p.solid(1, floor+1, z, 3, roof-1, z, airState)
		if step <= 6 {
			p.put(1, floor+1, z, stairs)
			p.put(2, floor+1, z, stairs)
			p.put(3, floor+1, z, stairs)
		}
		p.solid(0, roof, z, 4, roof, z, bricks)
		p.solid(0, floor+1, z, 0, roof-1, z, bricks)
		p.solid(4, floor+1, z, 4, roof-1, z, bricks)
		if (step & 1) == 0 {
			p.solid(0, floor+2, z, 0, floor+3, z, nsFence)
			p.solid(4, floor+2, z, 4, floor+3, z, nsFence)
		}
		for x := int32(0); x <= 4; x++ {
			p.fillColumnDown(bricks, x, -1, z)
		}
	}
}

func (p *fortressPlacer) castleCorridorTBalcony() {
	bricks := registry.BlockNetherBricks.DefaultState()
	nsFence := p.fence(fN | fS)
	weFence := p.fence(fW | fE)
	p.solid(0, 0, 0, 8, 1, 8, bricks)
	p.solid(0, 2, 0, 8, 5, 8, airState)
	p.solid(0, 6, 0, 8, 6, 5, bricks)
	p.solid(0, 2, 0, 2, 5, 0, bricks)
	p.solid(6, 2, 0, 8, 5, 0, bricks)
	p.solid(1, 3, 0, 1, 4, 0, weFence)
	p.solid(7, 3, 0, 7, 4, 0, weFence)
	p.solid(0, 2, 4, 8, 2, 8, bricks)
	p.solid(1, 1, 4, 2, 2, 4, airState)
	p.solid(6, 1, 4, 7, 2, 4, airState)
	p.solid(1, 3, 8, 7, 3, 8, weFence)
	p.put(0, 3, 8, p.fence(fE|fS))
	p.put(8, 3, 8, p.fence(fW|fS))
	p.solid(0, 3, 6, 0, 3, 7, nsFence)
	p.solid(8, 3, 6, 8, 3, 7, nsFence)
	p.solid(0, 3, 4, 0, 5, 5, bricks)
	p.solid(8, 3, 4, 8, 5, 5, bricks)
	p.solid(1, 3, 5, 2, 5, 5, bricks)
	p.solid(6, 3, 5, 7, 5, 5, bricks)
	p.solid(1, 4, 5, 1, 5, 5, weFence)
	p.solid(7, 4, 5, 7, 5, 5, weFence)
	for z := int32(0); z <= 5; z++ {
		for x := int32(0); x <= 8; x++ {
			p.fillColumnDown(bricks, x, -1, z)
		}
	}
}

func (p *fortressPlacer) castleSmallCorridorCrossing() {
	bricks := registry.BlockNetherBricks.DefaultState()
	p.solid(0, 0, 0, 4, 1, 4, bricks)
	p.solid(0, 2, 0, 4, 5, 4, airState)
	p.solid(0, 2, 0, 0, 5, 0, bricks)
	p.solid(4, 2, 0, 4, 5, 0, bricks)
	p.solid(0, 2, 4, 0, 5, 4, bricks)
	p.solid(4, 2, 4, 4, 5, 4, bricks)
	p.solid(0, 6, 0, 4, 6, 4, bricks)
	p.foundation(4)
}

func (p *fortressPlacer) castleStalkRoom() {
	bricks := registry.BlockNetherBricks.DefaultState()
	p.castleShell(false)
	nswFence := p.fence(fN | fS | fW)
	nseFence := p.fence(fN | fS | fE)
	stairs := p.stairs(shN)
	for i := int32(0); i <= 6; i++ {
		z3 := i + 4
		for x := int32(5); x <= 7; x++ {
			p.put(x, 5+i, z3, stairs)
		}
		if z3 >= 5 && z3 <= 8 {
			p.solid(5, 5, z3, 7, i+4, z3, bricks)
		} else if z3 >= 9 && z3 <= 10 {
			p.solid(5, 8, z3, 7, i+4, z3, bricks)
		}
		if i < 1 {
			continue
		}
		p.solid(5, 6+i, z3, 7, 9+i, z3, airState)
	}
	for x2 := int32(5); x2 <= 7; x2++ {
		p.put(x2, 12, 11, stairs)
	}
	p.solid(5, 6, 7, 5, 7, 7, nseFence)
	p.solid(7, 6, 7, 7, 7, 7, nswFence)
	p.solid(5, 13, 12, 7, 13, 12, airState)
	p.solid(2, 5, 2, 3, 5, 3, bricks)
	p.solid(2, 5, 9, 3, 5, 10, bricks)
	p.solid(2, 5, 4, 2, 5, 8, bricks)
	p.solid(9, 5, 2, 10, 5, 3, bricks)
	p.solid(9, 5, 9, 10, 5, 10, bricks)
	p.solid(10, 5, 4, 10, 5, 8, bricks)
	eastStairs := p.stairs(shE)
	westStairs := p.stairs(shW)
	p.put(4, 5, 2, westStairs)
	p.put(4, 5, 3, westStairs)
	p.put(4, 5, 9, westStairs)
	p.put(4, 5, 10, westStairs)
	p.put(8, 5, 2, eastStairs)
	p.put(8, 5, 3, eastStairs)
	p.put(8, 5, 9, eastStairs)
	p.put(8, 5, 10, eastStairs)
	p.solid(3, 4, 4, 4, 4, 8, registry.BlockSoulSand.DefaultState())
	p.solid(8, 4, 4, 9, 4, 8, registry.BlockSoulSand.DefaultState())
	p.solid(3, 5, 4, 4, 5, 8, registry.BlockNetherWart.DefaultState())
	p.solid(8, 5, 4, 9, 5, 8, registry.BlockNetherWart.DefaultState())
	p.castleFoundation()
}

func (p *fortressPlacer) bridgeEndFiller() {
	bricks := registry.BlockNetherBricks.DefaultState()
	self := levelgen.NewLegacyRandom(int64(p.piece.Seed))
	for x := int32(0); x <= 4; x++ {
		for y := int32(3); y <= 4; y++ {
			z := self.NextIntN(8)
			p.solid(x, y, 0, x, y, z, bricks)
		}
	}
	z2 := self.NextIntN(8)
	p.solid(0, 5, 0, 0, 5, z2, bricks)
	z2 = self.NextIntN(8)
	p.solid(4, 5, 0, 4, 5, z2, bricks)
	for x := int32(0); x <= 4; x++ {
		z3 := self.NextIntN(5)
		p.solid(x, 2, 0, x, 2, z3, bricks)
	}
	for x := int32(0); x <= 4; x++ {
		for y := int32(0); y <= 1; y++ {
			z := self.NextIntN(3)
			p.solid(x, y, 0, x, y, z, bricks)
		}
	}
}

func (p *fortressPlacer) foundation(size int32) {
	bricks := registry.BlockNetherBricks.DefaultState()
	for x := int32(0); x <= size; x++ {
		for z := int32(0); z <= size; z++ {
			p.fillColumnDown(bricks, x, -1, z)
		}
	}
}

func (p *fortressPlacer) castleShell(entrance bool) {
	bricks := registry.BlockNetherBricks.DefaultState()
	p.solid(0, 3, 0, 12, 4, 12, bricks)
	p.solid(0, 5, 0, 12, 13, 12, airState)
	p.solid(0, 5, 0, 1, 12, 12, bricks)
	p.solid(11, 5, 0, 12, 12, 12, bricks)
	p.solid(2, 5, 11, 4, 12, 12, bricks)
	p.solid(8, 5, 11, 10, 12, 12, bricks)
	p.solid(5, 9, 11, 7, 12, 12, bricks)
	p.solid(2, 5, 0, 4, 12, 1, bricks)
	p.solid(8, 5, 0, 10, 12, 1, bricks)
	p.solid(5, 9, 0, 7, 12, 1, bricks)
	p.solid(2, 11, 2, 10, 12, 10, bricks)
	if entrance {
		p.solid(5, 8, 0, 7, 8, 0, p.fence(0))
	}
	weFence := p.fence(fW | fE)
	nsFence := p.fence(fN | fS)
	for i := int32(1); i <= 11; i += 2 {
		p.solid(i, 10, 0, i, 11, 0, weFence)
		p.solid(i, 10, 12, i, 11, 12, weFence)
		p.solid(0, 10, i, 0, 11, i, nsFence)
		p.solid(12, 10, i, 12, 11, i, nsFence)
		p.put(i, 13, 0, bricks)
		p.put(i, 13, 12, bricks)
		p.put(0, 13, i, bricks)
		p.put(12, 13, i, bricks)
		if i == 11 {
			continue
		}
		p.put(i+1, 13, 0, weFence)
		p.put(i+1, 13, 12, weFence)
		p.put(0, 13, i+1, nsFence)
		p.put(12, 13, i+1, nsFence)
	}
	p.put(0, 13, 0, p.fence(fN|fE))
	p.put(0, 13, 12, p.fence(fS|fE))
	p.put(12, 13, 12, p.fence(fS|fW))
	p.put(12, 13, 0, p.fence(fN|fW))
	for z2 := int32(3); z2 <= 9; z2 += 2 {
		p.solid(1, 7, z2, 1, 8, z2, p.fence(fN|fS|fW))
		p.solid(11, 7, z2, 11, 8, z2, p.fence(fN|fS|fE))
	}
}

func (p *fortressPlacer) castleFoundation() {
	bricks := registry.BlockNetherBricks.DefaultState()
	p.solid(4, 2, 0, 8, 2, 12, bricks)
	p.solid(0, 2, 4, 12, 2, 8, bricks)
	p.solid(4, 0, 0, 8, 1, 3, bricks)
	p.solid(4, 0, 9, 8, 1, 12, bricks)
	p.solid(0, 0, 4, 3, 1, 8, bricks)
	p.solid(9, 0, 4, 12, 1, 8, bricks)
	for x := int32(4); x <= 8; x++ {
		for z := int32(0); z <= 2; z++ {
			p.fillColumnDown(bricks, x, -1, z)
			p.fillColumnDown(bricks, x, -1, 12-z)
		}
	}
	for x := int32(0); x <= 2; x++ {
		for z := int32(4); z <= 8; z++ {
			p.fillColumnDown(bricks, x, -1, z)
			p.fillColumnDown(bricks, 12-x, -1, z)
		}
	}
}
