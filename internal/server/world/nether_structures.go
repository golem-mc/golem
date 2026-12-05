package world

import (
	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/nbt"
)

const (
	fortressLootTable   = "minecraft:chests/nether_bridge"
	netherFortressReach = 14
	fortressWritingStep = levelgen.NetherComplexStep
)

var fenceDirNames = [4]string{"north", "east", "south", "west"}

func (g *NetherGenerator) initStartCells() {
	const spacing, separation, salt = levelgen.NetherComplexSpacing, levelgen.NetherComplexSeparation, levelgen.NetherComplexSalt
	g.fortress = newStartCells(spacing, separation, salt, func(cx, cz int32) *levelgen.FortressStart {
		if !g.complexIsFortress(cx, cz) {
			return nil
		}
		return levelgen.NewFortressStart(g.seed, cx, cz)
	})
	g.fortress.live = true
	g.bastion = newStartCells(spacing, separation, salt, func(cx, cz int32) *jigsawStart {
		if g.complexIsFortress(cx, cz) {
			return nil
		}
		return buildJigsawStart(jigsawStructureNamed(bastionID), g.seed, cx, cz, 0, netherGenHeight-1, nil)
	})
	d := netherFossils()
	g.fossil = newStartCells(d.spacing, d.separation, d.salt, func(cx, cz int32) *fossilStart { return drawFossil(g.seed, cx, cz) })
	g.portals = newStartCells(ruinedPortalSpacing, ruinedPortalSeparation, ruinedPortalSalt, g.newRuinedPortal)
}

func (g *NetherGenerator) DisableStructures() { g.noStructures = true }

func (g *NetherGenerator) complexIsFortress(sx, sz int32) bool {
	bx, bz := levelgen.BastionStartCentre(g.seed, sx, sz)
	bastionOK := terrain.NetherBiomeAt(g.state.Router, bx>>2, 33>>2, bz>>2) != levelgen.BasaltDeltas
	return levelgen.NetherComplexIsFortress(g.seed, sx, sz, bastionOK)
}

func (g *NetherGenerator) FortressAt(x, y, z int32) (inBounds, inPiece bool) {
	for e := range g.fortress.near(g, x>>4, z>>4, netherFortressReach) {
		in, piece := e.s.Contains(int(x), int(y), int(z))
		if piece {
			return true, true
		}
		inBounds = inBounds || in
	}
	return inBounds, false
}

func (r *decorRegion) placeFortress(decorationSeed int64, nx, nz int32) {
	r.rng.SetFeatureSeed(decorationSeed, levelgen.NetherFortressIndex, levelgen.NetherComplexStep)
	for e := range r.g.fortress.near(r.g, nx, nz, netherFortressReach) {
		if e.s.Intersects(nx, nz) {
			r.placeFortressStart(e.s, nx, nz)
		}
	}
}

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
