package world

import (
	"sync"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/nbt"
)

const (
	fortressLootTable = "minecraft:chests/nether_bridge"
	// netherFortressReach is how far, in chunks, a fortress's pieces reach from
	// its start chunk: 112 blocks plus a piece's length.
	netherFortressReach = 14
	// fortressWritingStep is the decoration step the fortress places in.
	// vanilla: Structure.step, GenerationStep.Decoration.UNDERGROUND_DECORATION
	fortressWritingStep = levelgen.NetherComplexStep
)

var fenceDirNames = [4]string{"north", "east", "south", "west"}

// initStartCells wires the placement cells of the nether's four structures.
// The bastion and the fortress share the nether_complexes placement, and the
// weighted pick gives each cell to one of them.
// vanilla: ChunkGenerator.createStructures
func (g *NetherGenerator) initStartCells() {
	const spacing, separation, salt = levelgen.NetherComplexSpacing, levelgen.NetherComplexSeparation, levelgen.NetherComplexSalt
	g.fortress = newStartCells(spacing, separation, salt, func(cx, cz int32) *levelgen.FortressStart {
		if !g.complexIsFortress(cx, cz) {
			return nil
		}
		return levelgen.NewFortressStart(g.seed, cx, cz)
	})
	g.fortress.live = true
	// Read on the first bastion lookup: most servers never generate a nether chunk.
	bastion := sync.OnceValue(func() *jigsawStructure { return jigsawStructureNamed(bastionID) })
	g.bastion = newStartCells(spacing, separation, salt, func(cx, cz int32) *jigsawStart {
		if g.complexIsFortress(cx, cz) {
			return nil
		}
		return buildJigsawStart(bastion(), g.seed, cx, cz, 0, netherGenHeight-1, nil)
	})
	d := netherFossils()
	g.fossil = newStartCells(d.spacing, d.separation, d.salt, func(cx, cz int32) *fossilStart { return drawFossil(g.seed, cx, cz) })
	g.portals = newStartCells(ruinedPortalSpacing, ruinedPortalSeparation, ruinedPortalSalt, g.newRuinedPortal)
}

// DisableStructures stops the nether from generating fortresses, as
// generate-structures=false does. vanilla: ChunkGenerator.applyBiomeDecoration
func (g *NetherGenerator) DisableStructures() { g.noStructures = true }

// complexIsFortress reports whether the nether_complexes start in placement
// chunk (sx, sz) is a fortress. The bastion remnant needs a
// #minecraft:has_structure/bastion_remnant biome (all but basalt deltas) at y
// 33 of its start piece's centre.
func (g *NetherGenerator) complexIsFortress(sx, sz int32) bool {
	bx, bz := levelgen.BastionStartCentre(g.seed, sx, sz)
	bastionOK := terrain.NetherBiomeAt(g.state.Router, bx>>2, 33>>2, bz>>2) != levelgen.BasaltDeltas
	return levelgen.NetherComplexIsFortress(g.seed, sx, sz, bastionOK)
}

// FortressAt reports whether the block is in a fortress's bounds and in one of
// its pieces; only fortresses in cells whose reach covers the chunk are
// candidates.
// vanilla: StructureManager.getStructureAt, StructureManager.structureHasPieceAt
func (g *NetherGenerator) FortressAt(x, y, z int32) (inBounds, inPiece bool) {
	g.fortress.each(g, x>>4, z>>4, netherFortressReach, func(s *levelgen.FortressStart) {
		in, piece := s.Contains(int(x), int(y), int(z))
		inBounds = inBounds || in
		inPiece = inPiece || piece
	})
	return inBounds, inPiece
}

// placeFortress writes the parts of fortresses in chunk (nx, nz), before the
// underground_decoration features. Overlapping starts go in cell order; vanilla
// iterates a set, so its order is unspecified.
// vanilla: ChunkGenerator.applyBiomeDecoration
func (r *decorRegion) placeFortress(decorationSeed int64, nx, nz int32) {
	r.rng.SetFeatureSeed(decorationSeed, levelgen.NetherFortressIndex, levelgen.NetherComplexStep)
	r.g.fortress.each(r.g, nx, nz, netherFortressReach, func(s *levelgen.FortressStart) {
		if s.Intersects(nx, nz) {
			r.placeFortressStart(s, nx, nz)
		}
	})
}

// fortressStartNBT is the start as a chunk saves it under structures.starts.
// vanilla: StructureStart.createTag, StructurePiece.createTag
func fortressStartNBT(s *levelgen.FortressStart) nbt.Compound {
	saved := s.SavedPieces()
	children := make([]nbt.Tag, len(saved))
	for i, p := range saved {
		piece := nbt.Compound{
			"id": nbt.String(p.ID),
			"BB": nbt.IntArray{int32(p.BB.MinX), int32(p.BB.MinY), int32(p.BB.MinZ), int32(p.BB.MaxX), int32(p.BB.MaxY), int32(p.BB.MaxZ)},
			"O":  nbt.Int(p.Orientation),
			"GD": nbt.Int(p.GenDepth),
		}
		if p.Flag != "" {
			flag := nbt.Byte(0)
			if p.FlagValue {
				flag = 1
			}
			piece[p.Flag] = flag
		}
		if p.HasSeed {
			piece["Seed"] = nbt.Int(p.Seed)
		}
		children[i] = piece
	}
	return structureStartNBT(fortressID, s.ChunkX, s.ChunkZ, children)
}
