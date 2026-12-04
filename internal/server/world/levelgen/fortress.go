package levelgen

import (
	"iter"
	"sync/atomic"
)

// The nether fortress: the piece tree vanilla grows from the start piece, and
// the blocks each piece writes into one chunk. vanilla: NetherFortressStructure,
// NetherFortressPieces

// BoundingBox is an inclusive block box. vanilla: BoundingBox
type BoundingBox struct{ MinX, MinY, MinZ, MaxX, MaxY, MaxZ int }

func (b BoundingBox) intersects(o BoundingBox) bool {
	return b.MaxX >= o.MinX && b.MinX <= o.MaxX && b.MaxZ >= o.MinZ && b.MinZ <= o.MaxZ &&
		b.MaxY >= o.MinY && b.MinY <= o.MaxY
}

func (b BoundingBox) inside(x, y, z int) bool {
	return x >= b.MinX && x <= b.MaxX && z >= b.MinZ && z <= b.MaxZ && y >= b.MinY && y <= b.MaxY
}

func (b BoundingBox) union(o BoundingBox) BoundingBox {
	return BoundingBox{min(b.MinX, o.MinX), min(b.MinY, o.MinY), min(b.MinZ, o.MinZ),
		max(b.MaxX, o.MaxX), max(b.MaxY, o.MaxY), max(b.MaxZ, o.MaxZ)}
}

// orientBox is vanilla: BoundingBox.orientBox.
func orientBox(footX, footY, footZ, offX, offY, offZ, width, height, depth int, d fdir) BoundingBox {
	switch d {
	case dN:
		return BoundingBox{footX + offX, footY + offY, footZ - depth + 1 + offZ,
			footX + width - 1 + offX, footY + height - 1 + offY, footZ + offZ}
	case dW:
		return BoundingBox{footX - depth + 1 + offZ, footY + offY, footZ + offX,
			footX + offZ, footY + height - 1 + offY, footZ + width - 1 + offX}
	case dE:
		return BoundingBox{footX + offZ, footY + offY, footZ + offX,
			footX + depth - 1 + offZ, footY + height - 1 + offY, footZ + width - 1 + offX}
	}
	return BoundingBox{footX + offX, footY + offY, footZ + offZ,
		footX + width - 1 + offX, footY + height - 1 + offY, footZ + depth - 1 + offZ}
}

// SetLargeFeatureWithSalt seeds the stream for a structure placement grid
// cell. vanilla: WorldgenRandom.setLargeFeatureWithSalt
func (r *LegacyRandomSource) SetLargeFeatureWithSalt(seed int64, x, z, salt int32) {
	r.SetSeed(int64(x)*341873128712 + int64(z)*132897987541 + seed + int64(salt))
}

// RandomSpreadChunk is the chunk a random_spread placement puts a structure
// in within the grid cell around (chunkX, chunkZ), spread linearly.
// vanilla: RandomSpreadStructurePlacement.getPotentialStructureChunk
func RandomSpreadChunk(seed int64, chunkX, chunkZ, spacing, separation, salt int32) (int32, int32) {
	p := StructurePlacement{Spacing: spacing, Separation: separation, Salt: salt}
	return p.PotentialChunk(seed, chunkX, chunkZ)
}

// The nether_complexes structure set's placement.
const (
	NetherComplexSpacing    = 27
	NetherComplexSeparation = 4
	NetherComplexSalt       = 30084232
	// NetherComplexStep and NetherFortressIndex place the fortress among the
	// structures of the underground_decoration step, whose index seeds the
	// placement random. vanilla: ChunkGenerator.applyBiomeDecoration
	NetherComplexStep   = 7
	NetherFortressIndex = 1
	fortressStructure   = "minecraft:fortress"
)

// bastionStarts are the sizes (x, y, z) of the templates in the
// bastion/starts pool, which the bastion's start piece is drawn from with
// equal weights. vanilla: data/minecraft/worldgen/template_pool/bastion/starts.json
var bastionStarts = [4][3]int32{{46, 24, 46}, {30, 24, 48}, {38, 48, 38}, {16, 32, 32}}

// BastionStartCentre returns the block column the bastion remnant's biome is
// read at: the centre of its start piece, whose rotation and template are the
// first two draws of the start's random. The y read is 33 (start_height).
// vanilla: JigsawPlacement.addPieces
func BastionStartCentre(seed int64, chunkX, chunkZ int32) (x, z int32) {
	r := NewLegacyRandom(0)
	r.SetLargeFeatureSeed(seed, chunkX, chunkZ)
	rotation := r.NextIntN(4)
	size := bastionStarts[r.NextIntN(4)]
	// The template box spans (0,0,0) to size-1 before the rotation about the
	// origin. vanilla: StructureTemplate.getBoundingBox
	dx, dz := size[0]-1, size[2]-1
	var minX, maxX, minZ, maxZ int32
	switch rotation {
	case 0:
		minX, maxX, minZ, maxZ = 0, dx, 0, dz
	case 1:
		minX, maxX, minZ, maxZ = -dz, 0, 0, dx
	case 2:
		minX, maxX, minZ, maxZ = -dx, 0, -dz, 0
	default:
		minX, maxX, minZ, maxZ = 0, dz, -dx, 0
	}
	// Java integer division truncates toward zero, as Go's does.
	return chunkX*16 + (minX+maxX)/2, chunkZ*16 + (minZ+maxZ)/2
}

// NetherComplexIsFortress reports whether the nether_complexes start in its
// placement chunk (chunkX, chunkZ) is a fortress: the weighted pick takes it,
// or takes the bastion remnant and finds its biome invalid. bastionBiomeOK is
// whether the bastion's start point (BastionStartCentre) is in an allowed
// biome; a fortress may generate in every nether biome.
// vanilla: ChunkGenerator.createStructures
func NetherComplexIsFortress(seed int64, chunkX, chunkZ int32, bastionBiomeOK bool) bool {
	fortress := false
	StructureSetNamed("minecraft:nether_complexes").TryEntries(seed, chunkX, chunkZ, func(e StructureSetEntry) bool {
		fortress = e.Structure == fortressStructure
		return fortress || bastionBiomeOK
	})
	return fortress
}

type fdir uint8

const (
	dN fdir = iota
	dE
	dS
	dW
)

func (d fdir) opposite() fdir         { return (d + 2) & 3 }
func (d fdir) clockwise() fdir        { return (d + 1) & 3 }
func (d fdir) counterClockwise() fdir { return (d + 3) & 3 }

type fortressKind uint8

const (
	FortressBridgeStraight fortressKind = iota
	FortressBridgeCrossing
	FortressRoomCrossing
	FortressStairsRoom
	FortressMonsterThrone
	FortressCastleEntrance
	FortressSmallCorridor
	FortressSmallCorridorCrossing
	FortressRightTurn
	FortressLeftTurn
	FortressCorridorStairs
	FortressTBalcony
	FortressStalkRoom
	FortressEndFiller
)

type FortressPiece struct {
	Kind       fortressKind
	bb         BoundingBox
	dir        fdir
	depth      int
	NeedsChest bool
	Seed       int32
	// placed is set once the chunk holding the throne's spawner or the turn's
	// chest was written, which vanilla saves as the spawner placed or the
	// chest no longer needed.
	placed atomic.Bool
}

func (p *FortressPiece) Frame() PieceFrame { return PieceFrame{BB: p.bb, Dir: int(p.dir)} }

func (p *FortressPiece) MarkPlaced() { p.placed.Store(true) }

type pieceWeight struct {
	kind       fortressKind
	weight     int
	placeCount int
	maxCount   int
	allowInRow bool
}

func (w *pieceWeight) valid() bool { return w.maxCount == 0 || w.placeCount < w.maxCount }

type fortressGen struct {
	rng      RandomSource
	pieces   []*FortressPiece
	start    *FortressPiece
	previous *pieceWeight
	bridge   []*pieceWeight
	castle   []*pieceWeight
	pending  []*FortressPiece
}

const (
	fortressMaxDepth     = 30
	fortressRange        = 112
	fortressLowestY      = 10
	fortressStartY       = 64
	fortressMinStartY    = 48
	fortressMaxStartY    = 70
	fortressBridgeBudget = 5
)

func (g *fortressGen) collides(box BoundingBox) bool {
	_, hit := findCollision(g.pieces, box, func(p *FortressPiece) BoundingBox { return p.bb })
	return hit
}

// findCollision is the first piece whose box meets box.
// vanilla: StructurePiece.findCollisionPiece
func findCollision[P any](pieces []P, box BoundingBox, bb func(P) BoundingBox) (P, bool) {
	for _, p := range pieces {
		if bb(p).intersects(box) {
			return p, true
		}
	}
	var none P
	return none, false
}

// unionOf is the box holding every piece's box; pieces is not empty.
func unionOf[P any](pieces []P, bb func(P) BoundingBox) BoundingBox {
	u := bb(pieces[0])
	for _, p := range pieces[1:] {
		u = u.union(bb(p))
	}
	return u
}

type pieceShape struct{ offX, offY, offZ, width, height, depth int }

var pieceShapes = [...]pieceShape{
	FortressBridgeStraight:        {-1, -3, 0, 5, 10, 19},
	FortressBridgeCrossing:        {-8, -3, 0, 19, 10, 19},
	FortressRoomCrossing:          {-2, 0, 0, 7, 9, 7},
	FortressStairsRoom:            {-2, 0, 0, 7, 11, 7},
	FortressMonsterThrone:         {-2, 0, 0, 7, 8, 9},
	FortressCastleEntrance:        {-5, -3, 0, 13, 14, 13},
	FortressSmallCorridor:         {-1, 0, 0, 5, 7, 5},
	FortressSmallCorridorCrossing: {-1, 0, 0, 5, 7, 5},
	FortressRightTurn:             {-1, 0, 0, 5, 7, 5},
	FortressLeftTurn:              {-1, 0, 0, 5, 7, 5},
	FortressCorridorStairs:        {-1, -7, 0, 5, 14, 10},
	FortressTBalcony:              {-3, 0, 0, 9, 7, 9},
	FortressStalkRoom:             {-5, -3, 0, 13, 14, 13},
	FortressEndFiller:             {-1, -3, 0, 5, 10, 8},
}

// create is each piece's createPiece: nil when the box leaves the lowest
// allowed height or hits a piece, else the piece, drawing from the random
// where its constructor does.
func (g *fortressGen) create(kind fortressKind, footX, footY, footZ int, d fdir, depth int) *FortressPiece {
	s := pieceShapes[kind]
	box := orientBox(footX, footY, footZ, s.offX, s.offY, s.offZ, s.width, s.height, s.depth, d)
	if box.MinY <= fortressLowestY || g.collides(box) {
		return nil
	}
	p := &FortressPiece{Kind: kind, bb: box, dir: d, depth: depth}
	switch kind {
	case FortressRightTurn, FortressLeftTurn:
		p.NeedsChest = g.rng.NextIntN(3) == 0
	case FortressEndFiller:
		p.Seed = g.rng.NextInt()
	}
	return p
}

var bridgeWeights = [...]pieceWeight{
	{FortressBridgeStraight, 30, 0, 0, true}, {FortressBridgeCrossing, 10, 0, 4, false}, {FortressRoomCrossing, 10, 0, 4, false},
	{FortressStairsRoom, 10, 0, 3, false}, {FortressMonsterThrone, 5, 0, 2, false}, {FortressCastleEntrance, 5, 0, 1, false},
}

var castleWeights = [...]pieceWeight{
	{FortressSmallCorridor, 25, 0, 0, true}, {FortressSmallCorridorCrossing, 15, 0, 5, false}, {FortressRightTurn, 5, 0, 10, false},
	{FortressLeftTurn, 5, 0, 10, false}, {FortressCorridorStairs, 10, 0, 3, true}, {FortressTBalcony, 7, 0, 2, false},
	{FortressStalkRoom, 5, 0, 2, false},
}

// updatePieceWeight returns the total weight of the pieces still available,
// or -1 when none has a limit left. vanilla: NetherBridgePiece.updatePieceWeight
func updatePieceWeight(list []*pieceWeight) int {
	any := false
	total := 0
	for _, w := range list {
		if w.maxCount > 0 && w.placeCount < w.maxCount {
			any = true
		}
		total += w.weight
	}
	if any {
		return total
	}
	return -1
}

// generatePiece draws a weighted piece for a foot position, falling back to a
// bridge end filler. A piece that cannot be made leaves the attempt's draw
// to the next piece in the list. vanilla: NetherBridgePiece.generatePiece
func (g *fortressGen) generatePiece(list *[]*pieceWeight, footX, footY, footZ int, d fdir, depth int) *FortressPiece {
	total := updatePieceWeight(*list)
	if total > 0 && depth <= fortressMaxDepth {
	attempt:
		for range fortressBridgeBudget {
			sel := int(g.rng.NextIntN(int32(total)))
			for i, w := range *list {
				sel -= w.weight
				if sel >= 0 {
					continue
				}
				if !w.valid() || w == g.previous && !w.allowInRow {
					continue attempt
				}
				p := g.create(w.kind, footX, footY, footZ, d, depth)
				if p == nil {
					continue
				}
				w.placeCount++
				g.previous = w
				if !w.valid() {
					*list = append((*list)[:i:i], (*list)[i+1:]...)
				}
				return p
			}
		}
	}
	return g.create(FortressEndFiller, footX, footY, footZ, d, depth)
}

// generateAndAddPiece adds a piece at a foot position; a foot beyond the
// fortress's range yields an end filler that is not kept.
// vanilla: NetherBridgePiece.generateAndAddPiece
func (g *fortressGen) generateAndAddPiece(footX, footY, footZ int, d fdir, depth int, castle bool) {
	if abs(footX-g.start.bb.MinX) > fortressRange || abs(footZ-g.start.bb.MinZ) > fortressRange {
		g.create(FortressEndFiller, footX, footY, footZ, d, depth)
		return
	}
	list := &g.bridge
	if castle {
		list = &g.castle
	}
	if p := g.generatePiece(list, footX, footY, footZ, d, depth+1); p != nil {
		g.pieces = append(g.pieces, p)
		g.pending = append(g.pending, p)
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// childSide is which way a piece's child leaves it.
type childSide uint8

const (
	sideForward childSide = iota
	sideLeft
	sideRight
)

// childFoot is the foot and direction of the child that leaves box b, which
// faces d, on a side. off is the offset along the piece's width for a forward
// child and along its length for a left or right one.
// vanilla: StructurePiece.generateChildForward, generateChildLeft, generateChildRight
func childFoot(b BoundingBox, d fdir, side childSide, yOff, off int) (x, y, z int, dir fdir) {
	y = b.MinY + yOff
	alongZ := d == dN || d == dS
	switch side {
	case sideForward:
		switch d {
		case dN:
			return b.MinX + off, y, b.MinZ - 1, d
		case dS:
			return b.MinX + off, y, b.MaxZ + 1, d
		case dW:
			return b.MinX - 1, y, b.MinZ + off, d
		}
		return b.MaxX + 1, y, b.MinZ + off, d
	case sideLeft:
		if alongZ {
			return b.MinX - 1, y, b.MinZ + off, dW
		}
		return b.MinX + off, y, b.MinZ - 1, dN
	}
	if alongZ {
		return b.MaxX + 1, y, b.MinZ + off, dE
	}
	return b.MinX + off, y, b.MaxZ + 1, dS
}

func (g *fortressGen) childForward(p *FortressPiece, xOff, yOff int, castle bool) {
	x, y, z, d := childFoot(p.bb, p.dir, sideForward, yOff, xOff)
	g.generateAndAddPiece(x, y, z, d, p.depth, castle)
}

func (g *fortressGen) childLeft(p *FortressPiece, yOff, zOff int, castle bool) {
	x, y, z, d := childFoot(p.bb, p.dir, sideLeft, yOff, zOff)
	g.generateAndAddPiece(x, y, z, d, p.depth, castle)
}

func (g *fortressGen) childRight(p *FortressPiece, yOff, zOff int, castle bool) {
	x, y, z, d := childFoot(p.bb, p.dir, sideRight, yOff, zOff)
	g.generateAndAddPiece(x, y, z, d, p.depth, castle)
}

// addChildren grows a piece's neighbours. vanilla: StructurePiece.addChildren
func (g *fortressGen) addChildren(p *FortressPiece) {
	switch p.Kind {
	case FortressBridgeStraight:
		g.childForward(p, 1, 3, false)
	case FortressBridgeCrossing:
		g.childForward(p, 8, 3, false)
		g.childLeft(p, 3, 8, false)
		g.childRight(p, 3, 8, false)
	case FortressRoomCrossing:
		g.childForward(p, 2, 0, false)
		g.childLeft(p, 0, 2, false)
		g.childRight(p, 0, 2, false)
	case FortressStairsRoom:
		g.childRight(p, 6, 2, false)
	case FortressCastleEntrance:
		g.childForward(p, 5, 3, true)
	case FortressSmallCorridor, FortressCorridorStairs:
		g.childForward(p, 1, 0, true)
	case FortressRightTurn:
		g.childRight(p, 0, 1, true)
	case FortressLeftTurn:
		g.childLeft(p, 0, 1, true)
	case FortressTBalcony:
		zOff := 1
		if p.dir == dW || p.dir == dN {
			zOff = 5
		}
		left := g.rng.NextIntN(8) > 0
		g.childLeft(p, 0, zOff, left)
		right := g.rng.NextIntN(8) > 0
		g.childRight(p, 0, zOff, right)
	case FortressSmallCorridorCrossing:
		g.childForward(p, 1, 0, true)
		g.childLeft(p, 0, 1, true)
		g.childRight(p, 0, 1, true)
	case FortressStalkRoom:
		g.childForward(p, 5, 3, true)
		g.childForward(p, 5, 11, true)
	}
}

// FortressStart is a fortress's pieces, placed as they were first grown.
type FortressStart struct {
	ChunkX, ChunkZ int32
	Bounds         BoundingBox
	pieces         []*FortressPiece
}

// NewFortressStart grows the fortress that starts in a chunk. vanilla: NetherFortressStructure.generatePieces
func NewFortressStart(seed int64, chunkX, chunkZ int32) *FortressStart {
	rng := NewLegacyRandom(0)
	rng.SetLargeFeatureSeed(seed, chunkX, chunkZ)
	g := &fortressGen{rng: rng}
	for i := range bridgeWeights {
		w := bridgeWeights[i]
		g.bridge = append(g.bridge, &w)
	}
	for i := range castleWeights {
		w := castleWeights[i]
		g.castle = append(g.castle, &w)
	}
	west, north := int(chunkX)*16+2, int(chunkZ)*16+2
	start := &FortressPiece{Kind: FortressBridgeCrossing, dir: fdir(rng.NextIntN(4))}
	// vanilla: StructurePiece.makeBoundingBox; the start's 19x19 footprint
	// reads the same for every orientation.
	start.bb = BoundingBox{west, fortressStartY, north, west + 18, fortressStartY + 9, north + 18}
	g.start = start
	g.pieces = append(g.pieces, start)
	g.addChildren(start)
	for len(g.pending) > 0 {
		i := int(rng.NextIntN(int32(len(g.pending))))
		p := g.pending[i]
		g.pending = append(g.pending[:i], g.pending[i+1:]...)
		g.addChildren(p)
	}
	// vanilla: StructurePiecesBuilder.moveInsideHeights
	bounds := unionOf(g.pieces, func(p *FortressPiece) BoundingBox { return p.bb })
	span := fortressMaxStartY - fortressMinStartY + 1 - (bounds.MaxY - bounds.MinY + 1)
	y0 := fortressMinStartY
	if span > 1 {
		y0 += int(rng.NextIntN(int32(span)))
	}
	dy := y0 - bounds.MinY
	for _, p := range g.pieces {
		p.bb.MinY += dy
		p.bb.MaxY += dy
	}
	bounds.MinY += dy
	bounds.MaxY += dy
	return &FortressStart{ChunkX: chunkX, ChunkZ: chunkZ, Bounds: bounds, pieces: g.pieces}
}

// Intersects reports whether any block of the chunk (cx, cz) lies in the
// fortress's bounding box.
func (s *FortressStart) Intersects(cx, cz int32) bool {
	x, z := int(cx)*16, int(cz)*16
	b := s.Bounds
	return b.MaxX >= x && b.MinX <= x+15 && b.MaxZ >= z && b.MinZ <= z+15
}

// Contains reports whether the block lies in the fortress's bounding box and
// whether it lies in one of its pieces' boxes.
// vanilla: StructureManager.getStructureAt, StructureManager.structureHasPieceAt
func (s *FortressStart) Contains(x, y, z int) (inBounds, inPiece bool) {
	if !s.Bounds.inside(x, y, z) {
		return false, false
	}
	for _, p := range s.pieces {
		if p.bb.inside(x, y, z) {
			return true, true
		}
	}
	return true, false
}

func (s *FortressStart) PiecesInChunk(chunk BoundingBox) iter.Seq[*FortressPiece] {
	return func(yield func(*FortressPiece) bool) {
		for _, p := range s.pieces {
			if p.bb.intersects(chunk) && !yield(p) {
				return
			}
		}
	}
}
