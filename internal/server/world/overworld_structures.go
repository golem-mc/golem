package world

import (
	"github.com/golem-mc/golem/internal/server/world/terrain"
	"slices"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const StructureFinalizeKey = "golem:finalize_structure"

type StructureMobFinalizer func(tag nbt.Compound, biome registry.Biome, blackCat bool, rng levelgen.RandomSource) nbt.Compound

func (g *OverworldGenerator) SetStructureMobFinalizer(f StructureMobFinalizer) { g.mobFinalizer = f }

func (r *decorRegion) finalizeStructureMob(tag nbt.Compound, x, y, z int32, blackCat bool) nbt.Compound {
	g, ok := r.src.(*OverworldGenerator)
	if !ok || g.mobFinalizer == nil {
		tag[StructureFinalizeKey] = nbt.Byte(1)
		if id, _ := nbt.Get[nbt.String](tag, "id"); id == "minecraft:villager" {
			tag["AssignProfessionWhenSpawned"] = nbt.Byte(1)
		}
		return tag
	}
	return g.mobFinalizer(tag, registry.Biome(g.biomeIDs[g.biomeIndex(r, x, y, z)]), blackCat, r.regionRandom())
}

func (r *decorRegion) spawnStructureMob(id, uuidKey string, x, y, z int32, blackCat bool) {
	tag := nbt.Compound{"id": nbt.String(id), "PersistenceRequired": nbt.Byte(1),
		"UUID": nbt.UUIDToIntArray(uuid.NewSHA1(uuid.NameSpaceOID, []byte(uuidKey))),
		"Pos":  nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{nbt.Double(float64(x) + 0.5), nbt.Double(y), nbt.Double(float64(z) + 0.5)}}}
	tag = r.finalizeStructureMob(tag, x, y, z, blackCat)
	proto := r.protoAt(x, z)
	proto.entities = append(proto.entities, protoEntity{x: x & 15, y: y - r.minY, z: z & 15, tag: tag})
}

const structureReach = 8

var overworldStructureTypes = map[string]structureType{}

type structureType interface {
	generationPoint(ctx *structureContext) (pos [3]int32, pieces func() []structurePiece, ok bool)
}

type structureAfterPlacer interface {
	afterPlace(r *decorRegion, chunk jbox, s *structureStart)
}

type structureContext struct {
	g              *OverworldGenerator
	chunkX, chunkZ int32
	rng            *levelgen.LegacyRandomSource
}

type structurePiece interface {
	bounds() jbox
	nbt() nbt.Compound
	place(r *decorRegion, chunk jbox, ref [3]int32)
}

type structureBeardPiece interface {
	beard() levelgen.BeardPiece
}

type structureStart struct {
	def            *levelgen.StructureDef
	typ            structureType
	chunkX, chunkZ int32
	pieces         []structurePiece
	box            jbox
}

const noStartsCacheMax = 1 << 16

type overworldStructures struct {
	types     map[string]structureType
	readStart func(string, int32, int32) nbt.Compound
	saved     map[[2]int32]nbt.Compound
	current   atomic.Pointer[structureSetList]
	mu        sync.Mutex
	starts    map[[2]int32][]*structureStart
	noStarts  map[[2]int32]struct{}
	presence  map[presenceKey]bool
}

type presenceKey struct {
	id     string
	cx, cz int32
}

func (s *overworldStructures) typeOf(id string) structureType {
	if t := s.types[id]; t != nil {
		return t
	}
	if p := packJigsaw.Load(); p != nil {
		return p.types[id]
	}
	return nil
}

type structureSetList struct {
	gen  uint64
	sets []*levelgen.StructureSet
}

func newOverworldStructures() *overworldStructures {
	return &overworldStructures{types: overworldStructureTypes, starts: map[[2]int32][]*structureStart{}, noStarts: map[[2]int32]struct{}{}, presence: map[presenceKey]bool{}}
}

func (g *OverworldGenerator) structureSets() []*levelgen.StructureSet {
	s := g.structures
	gen := packGeneration.Load()
	if cur := s.current.Load(); cur != nil && cur.gen == gen {
		return cur.sets
	}
	biomes := g.possibleBiomes()
	all := levelgen.AllStructureSets()
	var sets []*levelgen.StructureSet
	for i := range all {
		set := &all[i]
		if g.flat != nil && !g.flat.allStructureSets && !slices.Contains(g.flat.structureSets, set.Name) {
			continue
		}
		if slices.ContainsFunc(set.Entries, func(e levelgen.StructureSetEntry) bool {
			if s.typeOf(e.Structure) == nil {
				return false
			}
			def := levelgen.StructureNamed(e.Structure)
			return slices.ContainsFunc(biomes, func(b registry.Biome) bool { return structureAllowsBiome(def, b) })
		}) {
			sets = append(sets, set)
		}
	}
	s.mu.Lock()
	clear(s.starts)
	clear(s.noStarts)
	clear(s.presence)
	s.mu.Unlock()
	g.packRingsMu.Lock()
	clear(g.packRings)
	g.packRingsMu.Unlock()
	s.current.Store(&structureSetList{gen, sets})
	return sets
}

func (g *OverworldGenerator) inStrongholdRing(x, z int32) bool {
	return g.inRings(g.rings, x, z)
}

func (g *OverworldGenerator) inRing(set *levelgen.StructureSet, x, z int32) bool {
	return g.inRings(g.ringsForSet(set), x, z)
}

func (g *OverworldGenerator) inRings(r *concentricRings, x, z int32) bool {
	g.layOut(r)
	const reach = ringMoveBlocks / 16
	var near []int
	for k := sort.Search(len(r.byX), func(k int) bool { return r.starts[r.byX[k]].X >= x-reach }); k < len(r.byX); k++ {
		s := r.starts[r.byX[k]]
		if s.X > x+reach {
			break
		}
		if abs32(s.Z-z) <= reach {
			near = append(near, r.byX[k])
		}
	}
	if len(near) == 0 {
		return false
	}
	slices.Sort(near)
	r.mu.Lock()
	defer r.mu.Unlock()
	g.resolve(r, near)
	return slices.ContainsFunc(near, func(i int) bool { return r.chunks[i] == [2]int32{x, z} })
}

func (g *OverworldGenerator) structureStartsIn(cx, cz int32) []*structureStart {
	if g.noStructures {
		return nil
	}
	sets := g.structureSets()
	if len(sets) == 0 {
		return nil
	}
	s := g.structures
	key := [2]int32{cx, cz}
	s.mu.Lock()
	starts, ok := s.starts[key]
	_, none := s.noStarts[key]
	s.mu.Unlock()
	if ok || none {
		return starts
	}
	for _, set := range sets {
		if !set.IsStructureChunk(g.seed, cx, cz, g.inRing) {
			continue
		}
		set.TryEntries(g.seed, cx, cz, func(e levelgen.StructureSetEntry) bool {
			start := g.growStructure(e.Structure, cx, cz)
			if start != nil {
				starts = append(starts, start)
			}
			return start != nil
		})
	}
	// Starts grow outside the lock, so two workers may grow one chunk; the first stored wins.
	s.mu.Lock()
	defer s.mu.Unlock()
	if prev, ok := s.starts[key]; ok {
		return prev
	}
	if len(starts) > 0 {
		s.starts[key] = starts
		return starts
	}
	if len(s.noStarts) >= noStartsCacheMax {
		clear(s.noStarts)
	}
	s.noStarts[key] = struct{}{}
	return starts
}

func (g *OverworldGenerator) growStructure(id string, cx, cz int32) *structureStart {
	typ := g.structures.typeOf(id)
	if typ == nil {
		return nil
	}
	if loader, ok := typ.(structureStartLoader); ok {
		s := g.structures
		s.mu.Lock()
		tag, _ := nbt.Get[nbt.Compound](s.saved[[2]int32{cx, cz}], id)
		s.mu.Unlock()
		if tag == nil && s.readStart != nil {
			tag = s.readStart(id, cx, cz)
		}
		if tag != nil {
			if start := g.loadStructureStart(loader, tag); start != nil {
				return start
			}
		}
	}
	return g.buildStart(id, typ, cx, cz, true)
}

func (g *OverworldGenerator) structurePresent(id string, cx, cz int32) bool {
	s := g.structures
	key := presenceKey{id, cx, cz}
	c := [2]int32{cx, cz}
	s.mu.Lock()
	if v, ok := s.presence[key]; ok {
		s.mu.Unlock()
		return v
	}
	grown, hasGrown := s.starts[c]
	_, none := s.noStarts[c]
	s.mu.Unlock()
	if none {
		return false
	}
	present := false
	if hasGrown {
		present = slices.ContainsFunc(grown, func(st *structureStart) bool { return st.def.Name == id })
	} else if typ := s.typeOf(id); typ != nil {
		present = g.savedStartPresent(id, typ, cx, cz)
		if !present {
			present = g.generationPointValid(id, typ, cx, cz)
		}
	}
	s.mu.Lock()
	if len(s.presence) >= noStartsCacheMax {
		clear(s.presence)
	}
	s.presence[key] = present
	s.mu.Unlock()
	return present
}

func (g *OverworldGenerator) savedStartPresent(id string, typ structureType, cx, cz int32) bool {
	if _, ok := typ.(structureStartLoader); !ok {
		return false
	}
	s := g.structures
	s.mu.Lock()
	tag, _ := nbt.Get[nbt.Compound](s.saved[[2]int32{cx, cz}], id)
	s.mu.Unlock()
	if tag == nil && s.readStart != nil {
		tag = s.readStart(id, cx, cz)
	}
	return tag != nil
}

func (g *OverworldGenerator) generationPointValid(id string, typ structureType, cx, cz int32) bool {
	ctx := &structureContext{g: g, chunkX: cx, chunkZ: cz, rng: levelgen.NewLegacyRandom(0)}
	ctx.rng.SetLargeFeatureSeed(g.seed, cx, cz)
	pos, _, ok := typ.generationPoint(ctx)
	if !ok {
		return false
	}
	biome := g.biomeSource.At(pos[0]>>2, pos[1]>>2, pos[2]>>2)
	return structureAllowsBiome(levelgen.StructureNamed(id), registry.Biome(g.biomeIDs[biome]))
}

func (g *OverworldGenerator) buildStart(id string, typ structureType, cx, cz int32, checkBiome bool) *structureStart {
	ctx := &structureContext{g: g, chunkX: cx, chunkZ: cz, rng: levelgen.NewLegacyRandom(0)}
	ctx.rng.SetLargeFeatureSeed(g.seed, cx, cz)
	pos, build, ok := typ.generationPoint(ctx)
	if !ok {
		return nil
	}
	def := levelgen.StructureNamed(id)
	if biome := g.biomeSource.At(pos[0]>>2, pos[1]>>2, pos[2]>>2); checkBiome && !structureAllowsBiome(def, registry.Biome(g.biomeIDs[biome])) {
		return nil
	}
	pieces := build()
	if len(pieces) == 0 {
		return nil
	}
	box := pieces[0].bounds()
	for _, p := range pieces[1:] {
		box = box.union(p.bounds())
	}
	if def.Adaptation != levelgen.AdjustNone {
		box = jbox{box.minX - 12, box.minY - 12, box.minZ - 12, box.maxX + 12, box.maxY + 12, box.maxZ + 12}
	}
	return &structureStart{def: def, typ: typ, chunkX: cx, chunkZ: cz, pieces: pieces, box: box}
}

func (g *OverworldGenerator) eachStructureReaching(cx, cz int32, fn func(*structureStart)) {
	if g.noStructures || len(g.structureSets()) == 0 {
		return
	}
	minX, minZ := cx*16, cz*16
	for sx := cx - structureReach; sx <= cx+structureReach; sx++ {
		for sz := cz - structureReach; sz <= cz+structureReach; sz++ {
			for _, s := range g.structureStartsIn(sx, sz) {
				b := s.box
				if b.maxX >= minX && b.minX <= minX+15 && b.maxZ >= minZ && b.minZ <= minZ+15 {
					fn(s)
				}
			}
		}
	}
}

func (g *OverworldGenerator) saveStructures(c *Chunk) {
	for _, s := range g.structureStartsIn(c.x, c.z) {
		if _, ok := s.typ.(structureStartLoader); ok {
			c.setLiveStructureStart(s.def.Name, s.nbt)
		} else {
			c.setStructureStart(s.def.Name, s.nbt())
		}
	}
	refs := map[string][]int64{}
	g.eachStructureReaching(c.x, c.z, func(s *structureStart) {
		refs[s.def.Name] = append(refs[s.def.Name], packChunk(s.chunkX, s.chunkZ))
	})
	for id, r := range refs {
		c.setStructureReferences(id, r)
	}
}

func (r *decorRegion) placeStructures(reaching []*structureStart, decorationSeed int64, step int32, nx, nz int32) {
	if len(reaching) == 0 {
		return
	}
	chunk := jbox{nx * 16, r.minY + 1, nz * 16, nx*16 + 15, r.minY + r.height - 1, nz*16 + 15}
	all := levelgen.AllStructures()
	for i := range all {
		def := &all[i]
		if def.Step != step {
			continue
		}
		r.rng.SetFeatureSeed(decorationSeed, def.Index, step)
		var starts []*structureStart
		for _, s := range reaching {
			if s.def == def {
				starts = append(starts, s)
			}
		}
		for _, s := range referenceOrder(starts) {
			first := s.pieces[0].bounds()
			ref := [3]int32{first.minX + (first.maxX-first.minX+1)/2, first.minY, first.minZ + (first.maxZ-first.minZ+1)/2}
			for _, p := range s.pieces {
				if p.bounds().intersects(chunk) {
					p.place(r, chunk, ref)
				}
			}
			if a, ok := s.typ.(structureAfterPlacer); ok {
				a.afterPlace(r, chunk, s)
			}
		}
	}
}

func referenceOrder(starts []*structureStart) []*structureStart {
	if len(starts) < 2 {
		return starts
	}
	n, size := 32, 0
	table := make([]*structureStart, n)
	var zero *structureStart
	put := func(t []*structureStart, s *structureStart) {
		mask := len(t) - 1
		pos := int(fastutilMix(packChunk(s.chunkX, s.chunkZ))) & mask
		for t[pos] != nil {
			pos = (pos + 1) & mask
		}
		t[pos] = s
	}
	for _, s := range starts {
		if packChunk(s.chunkX, s.chunkZ) == 0 {
			zero = s
		} else {
			put(table, s)
		}
		if size++; size > min(n*3/4, n-1) {
			n *= 2
			grown := make([]*structureStart, n)
			for _, t := range slices.Backward(table) {
				if t != nil {
					put(grown, t)
				}
			}
			table = grown
		}
	}
	out := make([]*structureStart, 0, len(starts))
	if zero != nil {
		out = append(out, zero)
	}
	for _, t := range slices.Backward(table) {
		if t != nil {
			out = append(out, t)
		}
	}
	return out
}

func fastutilMix(x int64) int64 {
	h := uint64(x) * 0x9E3779B97F4A7C15
	h ^= h >> 32
	return int64(h ^ h>>16)
}

func (g *OverworldGenerator) beardifierAt(cx, cz int32) *terrain.Beardifier {
	var pieces []levelgen.BeardPiece
	near := levelgen.BeardNear(cx, cz)
	g.eachStructureReaching(cx, cz, func(s *structureStart) {
		if s.def.Adaptation == levelgen.AdjustNone {
			return
		}
		for _, p := range s.pieces {
			box := p.bounds()
			pb := levelgen.BoundingBox{MinX: int(box.minX), MinY: int(box.minY), MinZ: int(box.minZ), MaxX: int(box.maxX), MaxY: int(box.maxY), MaxZ: int(box.maxZ)}
			if !pb.Intersects(near) {
				continue
			}
			bp := levelgen.BeardPiece{Rigid: true}
			if b, ok := p.(structureBeardPiece); ok {
				bp = b.beard()
			}
			bp.Box = pb
			bp.Adjustment = s.def.Adaptation
			pieces = append(pieces, bp)
		}
	})
	return terrain.NewBeardifier(levelgen.SelectBeards(near, pieces))
}

func packChunk(x, z int32) int64 { return int64(uint32(x)) | int64(z)<<32 }

func structureStartNBT(id string, chunkX, chunkZ int32, children []nbt.Tag) nbt.Compound {
	return nbt.Compound{
		"id":         nbt.String(id),
		"ChunkX":     nbt.Int(chunkX),
		"ChunkZ":     nbt.Int(chunkZ),
		"references": nbt.Int(0),
		"Children":   nbt.List{Elem: nbt.TypeCompound, Items: children},
	}
}
