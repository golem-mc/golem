package world

import (
	"fmt"
	"math"
	"strings"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

var bastionDef = levelgen.StructureNamed(bastionID)

const (
	bastionStep        = 4
	netherBastionReach = 8
)

func (r *decorRegion) placeBastions(decorationSeed int64, nx, nz int32) {
	r.rng.SetFeatureSeed(decorationSeed, bastionDef.Index, bastionDef.Step)
	chunk := jbox{nx * 16, 1, nz * 16, nx*16 + 15, netherGenHeight - 1, nz*16 + 15}
	for e := range r.g.bastion.near(r.g, nx, nz, netherBastionReach) {
		if e.s.box.intersects(chunk) {
			r.placeJigsawStart(e.s, chunk)
		}
	}
}

func (r *decorRegion) placeJigsawStart(s *jigsawStart, chunk jbox) {
	centre := s.pieces[0].box
	ref := [3]int32{0, centre.minY, 0}
	for _, p := range s.pieces {
		if p.box.intersects(chunk) {
			p.place(r, chunk, ref)
		}
	}
}

func processTemplateBlock(blk TemplateBlock, x, y, z int32) (state uint16, tag nbt.Compound, ok bool) {
	switch registry.BlockOf(blk.State) {
	case registry.BlockStructureBlock:
		return 0, nil, false
	case registry.BlockJigsaw:
		if blk.NBT == nil {
			return blk.State, nil, true
		}
		final, _ := nbt.Get[nbt.String](blk.NBT, "final_state")
		if final == "" {
			final = "minecraft:air"
		}
		name, props, _ := strings.Cut(strings.TrimSuffix(string(final), "]"), "[")
		if b, ok := registry.BlockByName(registry.Qualify(name)); ok && b == registry.BlockStructureVoid {
			return 0, nil, false
		}
		state, found := registry.FindState(registry.Qualify(name), registry.ParseStateProps(props))
		if !found {
			return 0, nil, false
		}
		return state, nil, true
	}
	return blk.State, blk.NBT, true
}

var randomizableContainers = blockSet(registry.BlockBarrel,
	registry.BlockDispenser, registry.BlockDropper, registry.BlockHopper, registry.BlockCrafter, registry.BlockDecoratedPot)

func (r *decorRegion) placeBlockEntity(x, y, z int32, state uint16, tag nbt.Compound) {
	b := registry.BlockOf(state)
	switch {
	case randomizableContainers[b] || IsChestBlock(b) || b.IsShulkerBox():
		tag = nbt.Copy(tag).(nbt.Compound)
		tag["LootTableSeed"] = nbt.Long(r.rng.NextLong())
	case b == registry.BlockSpawner || b == registry.BlockTrialSpawner || b == registry.BlockVault:
		tag = nbt.Copy(tag).(nbt.Compound)
	case b == registry.BlockSuspiciousSand || b == registry.BlockSuspiciousGravel:
		tag = nbt.Copy(tag).(nbt.Compound)
		tag["id"] = nbt.String(KindBrushable.Name())
	default:
		kind := dummyEntityKinds[b]
		if kind == KindNone {
			return
		}
		tag = nbt.Copy(tag).(nbt.Compound)
		tag["id"] = nbt.String(kind.Name())
		if !containerKind(kind) {
			if l, ok := nbt.Get[nbt.List](tag, "patterns"); ok && len(l.Items) == 0 {
				delete(tag, "patterns")
			}
		}
	}
	p := r.protoAt(x, z)
	p.entities = append(p.entities, protoEntity{x: x & 15, y: y - r.minY, z: z & 15, tag: tag})
}

func (g *NetherGenerator) saveStructures(c *Chunk) {
	column := jbox{c.x * 16, math.MinInt32, c.z * 16, c.x*16 + 15, math.MaxInt32, c.z*16 + 15}
	chunk := jbox{c.x * 16, 0, c.z * 16, c.x*16 + 15, netherGenHeight - 1, c.z*16 + 15}
	g.fortress.save(g, c, fortressID, netherBastionReach, fortressStartNBT, nil, func(f *levelgen.FortressStart) bool { return f.Intersects(c.x, c.z) })
	g.bastion.save(g, c, bastionID, netherBastionReach, func(s *jigsawStart) nbt.Compound { return s.nbt(bastionID) },
		nil, func(s *jigsawStart) bool { return s.box.intersects(column) })
	g.fossil.save(g, c, netherFossilID, netherFossilReach, (*fossilStart).nbt, g.resolved, func(s *fossilStart) bool { return s.reaches(c.x, c.z) })
	meets := func(p *ruinedPortal) bool { return p.box.intersects(chunk) }
	g.portals.save(g, c, ruinedPortalID, ruinedPortalReach, (*ruinedPortal).startNBT, meets, meets)
}

func (g *NetherGenerator) SetStructureMobFinalizer(f StructureMobFinalizer) { g.mobFinalizer = f }

func (g *NetherGenerator) GeneratedEntities(pos ChunkPos) []nbt.Compound {
	if g.noStructures {
		return nil
	}
	const reach = netherBastionReach
	chunk := jbox{pos.X * 16, 1, pos.Z * 16, pos.X*16 + 15, netherGenHeight - 1, pos.Z*16 + 15}
	var out []nbt.Compound
	var rng levelgen.RandomSource
	for e := range g.bastion.near(g, pos.X, pos.Z, reach) {
		s := e.s
		if !s.box.intersects(chunk) {
			continue
		}
		for i, p := range s.pieces {
			if !p.box.intersects(chunk) {
				continue
			}
			for j, e := range p.element.template.Entities {
				x, y, z := TransformTemplatePos(e.BlockPos[0], e.BlockPos[1], e.BlockPos[2], MirrorNone, p.rotation)
				if !chunk.inside(x+p.pos[0], y+p.pos[1], z+p.pos[2]) {
					continue
				}
				placed, ok := e.place(TemplatePlacement{Origin: p.pos, Rotation: p.rotation})
				if !ok {
					continue
				}
				id := uuid.NewSHA1(uuid.NameSpaceOID, fmt.Appendf(nil, "bastion/%d/%d/%d/%d/%d", g.seed, s.chunkX, s.chunkZ, i, j))
				placed.Tag["UUID"] = nbt.UUIDToIntArray(id)
				tag := placed.Tag
				if g.mobFinalizer == nil {
					tag[StructureFinalizeKey] = nbt.Byte(1)
				} else {
					if rng == nil {
						rng = g.state.RandomFactory("minecraft:worldgen_region_random").At(pos.X*16, 0, pos.Z*16)
					}
					tag = g.mobFinalizer(placed.Tag, g.biomeAt(placed.Pos), false, rng)
				}
				out = append(out, tag)
			}
		}
	}
	return out
}
