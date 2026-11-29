package world

import (
	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// fossilStartPiece, portalStartPiece and fortressStartPiece let a nether start
// run through placeStart as pieces.
type fossilStartPiece struct{ s *fossilStart }

func (p fossilStartPiece) bounds() jbox      { return p.s.box }
func (p fossilStartPiece) nbt() nbt.Compound { return p.s.nbt() }
func (p fossilStartPiece) place(r *decorRegion, _ jbox, _ [3]int32) {
	r.placeFossil(p.s)
}

type portalStartPiece struct{ p *ruinedPortal }

func (p portalStartPiece) bounds() jbox      { return p.p.box }
func (p portalStartPiece) nbt() nbt.Compound { return p.p.pieceNBT() }

// place writes the whole portal from the chunk holding its box's centre.
// vanilla: RuinedPortalPiece.postProcess
func (p portalStartPiece) place(r *decorRegion, chunk jbox, _ [3]int32) {
	b := p.p.box
	if chunk.inside(b.minX+(b.maxX-b.minX+1)/2, b.minY+(b.maxY-b.minY+1)/2, b.minZ+(b.maxZ-b.minZ+1)/2) {
		r.placeRuinedPortal(p.p)
	}
}

type fortressStartPiece struct{ s *levelgen.FortressStart }

func (p fortressStartPiece) bounds() jbox {
	b := p.s.Bounds
	return jbox{int32(b.MinX), int32(b.MinY), int32(b.MinZ), int32(b.MaxX), int32(b.MaxY), int32(b.MaxZ)}
}
func (p fortressStartPiece) nbt() nbt.Compound { return fortressStartNBT(p.s) }
func (p fortressStartPiece) place(r *decorRegion, _ jbox, _ [3]int32) {
	if p.s.Intersects(r.nx, r.nz) {
		p.s.PlaceInChunk(&fortressLevel{r: r}, &r.g.fortress.states, r.rng, r.nx, r.nz)
	}
}

// isNetherStructure reports whether the nether's generator owns the structure.
func isNetherStructure(id string) bool {
	switch id {
	case bastionID, fortressID, netherFossilID, ruinedPortalID:
		return true
	}
	return false
}

// netherGen is the nether generator the structure starts come from: the
// world's own in the Nether, a fresh one for the world's seed elsewhere.
func (w *World) netherGen() *NetherGenerator {
	if g, ok := w.gen.(*NetherGenerator); ok {
		return g
	}
	return NewNetherGenerator(w.SeedValue())
}

// netherStart builds the start of a nether structure in chunk (cx, cz) against
// the loaded world's blocks, nil where the structure finds no point.
// vanilla: Structure.findGenerationPoint
func (w *World) netherStart(g *NetherGenerator, id string, cx, cz int32) *structureStart {
	minY, maxY := w.MinY(), w.MinY()+w.Height()-1
	start := &structureStart{chunkX: cx, chunkZ: cz}
	switch id {
	case bastionID:
		s := buildJigsawStart(jigsawStructureNamed(bastionID), g.seed, cx, cz, minY, maxY, nil)
		if s == nil {
			return nil
		}
		for _, p := range s.pieces {
			start.pieces = append(start.pieces, p)
		}
		start.box = s.box
	case fortressID:
		p := fortressStartPiece{levelgen.NewFortressStart(g.seed, cx, cz)}
		start.pieces, start.box = []structurePiece{p}, p.bounds()
	case netherFossilID:
		s := drawFossil(g.seed, cx, cz)
		if !w.findFossilPoint(s) {
			return nil
		}
		start.pieces, start.box = []structurePiece{fossilStartPiece{s}}, s.box
	case ruinedPortalID:
		p := newRuinedPortalAt(g.seed, cx, cz, func(rng *levelgen.LegacyRandomSource, airPocket bool, box jbox) int32 {
			corners := [4][2]int32{{box.minX, box.minZ}, {box.maxX, box.minZ}, {box.minX, box.maxZ}, {box.maxX, box.maxZ}}
			return lowerPortalY(portalStartY(rng, airPocket), minY, corners, func(i int, y int32) bool {
				return w.BlockAt(corners[i][0], y, corners[i][1]) != airState
			})
		})
		start.pieces, start.box = []structurePiece{portalStartPiece{p}}, p.box
	default:
		return nil
	}
	return start
}

// findFossilPoint searches the fossil's column of the loaded world for an air
// block over soul sand or a sturdy top, below the generator's sea level.
// vanilla: NetherFossilStructure.findGenerationPoint
func (w *World) findFossilPoint(s *fossilStart) bool {
	sea := w.gen.SeaLevel()
	y := s.y0
	for y > sea {
		current := w.BlockAt(s.x, y, s.z)
		y--
		below := w.BlockAt(s.x, y, s.z)
		if overworldAirBlocks[registry.BlockOf(current)] && (registry.BlockOf(below) == registry.BlockSoulSand || registry.FaceSturdy(below, dirUp, registry.SupportFull)) {
			break
		}
	}
	if y <= sea {
		return false
	}
	s.pos = [3]int32{s.x, y, s.z}
	s.box = fossilBox(netherFossils().templates[s.template], s.pos, s.rotation)
	return true
}
