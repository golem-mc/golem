package world

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type StructureLocator interface {
	NearestStructure(ids []string, x, y, z int32, radius int) (bx, bz int32, id string, ok bool)
}

func (w *World) NearestStructure(ids []string, x, y, z int32, radius int) (int32, int32, string, bool) {
	if g, ok := w.gen.(interface {
		locateStructure([]string, int32, int32, int32, int, func(string, int32, int32) bool, startLookup) (int32, int32, string, bool)
	}); ok {
		return g.locateStructure(ids, x, y, z, radius, nil, w.savedStart)
	}
	locator, ok := w.gen.(StructureLocator)
	if !ok {
		return 0, 0, "", false
	}
	return locator.NearestStructure(ids, x, y, z, radius)
}

const (
	strongholdID = "minecraft:stronghold"
	fortressID   = "minecraft:fortress"
	bastionID    = "minecraft:bastion_remnant"

	strongholdDistance = 32
	strongholdSpread   = 3
	strongholdCount    = 128
)

var (
	strongholdPreferredTag = registry.BiomeTagOf("minecraft:stronghold_biased_to")
	strongholdBiomeTag     = registry.BiomeTagOf("minecraft:has_structure/stronghold")
)

func containsID(ids []string, id string) bool {
	return slices.Contains(ids, id)
}

type concentricRings struct {
	mu            sync.Mutex
	once          sync.Once
	seed          int64
	distance      int
	spread        int
	count         int
	preferredTag  registry.BiomeTagID
	preferredList []string
	starts        []levelgen.RingStart
	chunks        [][2]int32
	resolved      []bool
	byX           []int
	batch         int
}

func newConcentricRings(seed int64, distance, spread, count int, preferredTag registry.BiomeTagID, preferredList []string) *concentricRings {
	return &concentricRings{
		seed:          seed,
		distance:      distance,
		spread:        spread,
		count:         count,
		preferredTag:  preferredTag,
		preferredList: preferredList,
		batch:         ringBatch,
	}
}

func (r *concentricRings) prefers(b registry.Biome) bool {
	if r.preferredList != nil {
		return slices.Contains(r.preferredList, b.Name())
	}
	return b.InTag(r.preferredTag)
}

var sharedRings sync.Map

type ringsKey struct {
	seed      int64
	preset    overworldPreset
	flatBiome int32
}

func ringsOf(seed int64, preset overworldPreset) *concentricRings {
	return sharedRingsOf(ringsKey{seed, preset, -1})
}

func (g *OverworldGenerator) ringsFor(seed int64) *concentricRings {
	if g.flat != nil {
		return sharedRingsOf(ringsKey{0, g.preset, g.flat.biome})
	}
	if g.hasCustomBiomes() {
		return newConcentricRings(seed, strongholdDistance, strongholdSpread, strongholdCount, strongholdPreferredTag, nil)
	}
	return ringsOf(seed, g.terrainPreset())
}

func (g *OverworldGenerator) ringsForSet(set *levelgen.StructureSet) *concentricRings {
	p := &set.Placement
	if set.Name == "minecraft:strongholds" && p.RingDistance == strongholdDistance && p.RingSpread == strongholdSpread &&
		p.RingCount == strongholdCount && p.RingPreferred == "minecraft:stronghold_biased_to" && p.RingPreferredList == nil {
		return g.rings
	}
	g.packRingsMu.Lock()
	defer g.packRingsMu.Unlock()
	if r := g.packRings[set.Name]; r != nil {
		return r
	}
	if g.packRings == nil {
		g.packRings = map[string]*concentricRings{}
	}
	seed := g.seed
	if g.flat != nil {
		seed = 0
	}
	var tag registry.BiomeTagID
	if p.RingPreferred != "" {
		tag = registry.BiomeTagOf(p.RingPreferred)
	}
	r := newConcentricRings(seed, p.RingDistance, p.RingSpread, p.RingCount, tag, p.RingPreferredList)
	g.packRings[set.Name] = r
	return r
}

func sharedRingsOf(key ringsKey) *concentricRings {
	if r, ok := sharedRings.Load(key); ok {
		return r.(*concentricRings)
	}
	r, _ := sharedRings.LoadOrStore(key, newConcentricRings(key.seed, strongholdDistance, strongholdSpread, strongholdCount, strongholdPreferredTag, nil))
	return r.(*concentricRings)
}

const ringMoveBlocks = 128

const ringBatch = 4

// resolve: the caller holds r.mu.
func (g *OverworldGenerator) resolve(r *concentricRings, indices []int) {
	if b, ok := g.fixedBiome(); ok {
		preferred := r.prefers(b)
		for _, i := range indices {
			if !r.resolved[i] {
				r.chunks[i], r.resolved[i] = r.starts[i].ResolveFixed(preferred), true
			}
		}
		return
	}
	var wg sync.WaitGroup
	for _, i := range indices {
		if r.resolved[i] {
			continue
		}
		wg.Go(func() {
			probe := g.newBiomeIDProbe()
			r.chunks[i] = r.starts[i].Resolve(func(qx, qz int32) bool {
				return r.prefers(probe(qx, 0, qz))
			})
		})
	}
	wg.Wait()
	for _, i := range indices {
		r.resolved[i] = true
	}
}

// starts and byX are immutable after layOut, so they are read without r.mu.
func (g *OverworldGenerator) layOut(r *concentricRings) {
	r.once.Do(func() {
		r.starts = levelgen.ConcentricRingStarts(r.seed, r.distance, r.spread, r.count)
		r.chunks = make([][2]int32, len(r.starts))
		r.resolved = make([]bool, len(r.starts))
		r.byX = make([]int, len(r.starts))
		for i := range r.byX {
			r.byX[i] = i
		}
		slices.SortStableFunc(r.byX, func(a, b int) int { return cmp.Compare(r.starts[a].X, r.starts[b].X) })
	})
}

func (g *OverworldGenerator) nearestConcentricRing(set *levelgen.StructureSet, ids []string, x, y, z int32, accept func(string, int32, int32) bool, saved startLookup) (int32, int32, string, bool) {
	if g.noStructures {
		return 0, 0, "", false
	}
	r := g.ringsForSet(set)
	g.layOut(r)
	dyy := float64(32-y) * float64(32-y)
	nearest := func(c [2]int32) float64 {
		dx, dz := float64(c[0]*16+8-x), float64(c[1]*16+8-z)
		return dx*dx + dyy + dz*dz
	}
	bound := func(i int) float64 {
		dx := max(math.Abs(float64(r.starts[i].X*16+8-x))-ringMoveBlocks, 0)
		dz := max(math.Abs(float64(r.starts[i].Z*16+8-z))-ringMoveBlocks, 0)
		return dx*dx + dyy + dz*dz
	}
	order := make([]int, len(r.starts))
	for i := range order {
		order[i] = i
	}
	if accept == nil {
		slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(bound(a), bound(b)) })
	}

	p := &set.Placement
	defaultStronghold := set.Name == "minecraft:strongholds" && len(set.Entries) == 1 && set.Entries[0].Structure == strongholdID &&
		p.Frequency >= 1 && p.ExclusionSet == ""
	var probe func(qx, qy, qz int32) registry.Biome
	if defaultStronghold {
		probe = g.newBiomeIDProbe()
	}

	var bestX, bestZ int32
	var bestID string
	best, bestIndex, found := 0.0, 0, false
	for len(order) > 0 {
		n := min(r.batch, len(order))
		if accept == nil && found && bound(order[0]) > best {
			break
		}
		batch := order[:n]
		order = order[n:]
		r.mu.Lock()
		g.resolve(r, batch)
		r.mu.Unlock()
		for _, i := range batch {
			c := r.chunks[i]
			d := nearest(c)
			if found && (d > best || d == best && i > bestIndex) {
				continue
			}
			if defaultStronghold {
				if !probe(c[0]*4, 0, c[1]*4).InTag(strongholdBiomeTag) {
					continue
				}
				if saved != nil && saved(strongholdID, c[0], c[1]) == startAbsent {
					continue
				}
				if accept != nil && !accept(strongholdID, c[0], c[1]) {
					continue
				}
				bestX, bestZ, bestID, best, bestIndex, found = c[0]*16, c[1]*16, strongholdID, d, i, true
				continue
			}
			if !set.PassesPlacementChecks(g.seed, c[0], c[1], g.inRing) {
				continue
			}
			winner, winnerRead := "", false
			for _, e := range set.Entries {
				id := e.Structure
				if !slices.Contains(ids, id) {
					continue
				}
				state := startUnknown
				if saved != nil {
					state = saved(id, c[0], c[1])
				}
				if state == startUnknown {
					if !winnerRead {
						winner, winnerRead = g.firstPresent(set, c[0], c[1]), true
					}
					if winner == id {
						state = startPresent
					}
				}
				if state != startPresent || accept != nil && !accept(id, c[0], c[1]) {
					continue
				}
				bestX, bestZ, bestID, best, bestIndex, found = c[0]*16+p.LocateOffset[0], c[1]*16+p.LocateOffset[2], id, d, i, true
				break
			}
		}
	}
	return bestX, bestZ, bestID, found
}

func (g *NetherGenerator) NearestStructure(ids []string, x, _, z int32, radius int) (int32, int32, string, bool) {
	if g.noStructures {
		return 0, 0, "", false
	}
	type placement struct {
		spacing, separation, salt int32
		hit                       func(cx, cz int32) string
	}
	var placements []placement
	wantFortress, wantBastion := containsID(ids, fortressID), containsID(ids, bastionID)
	if wantFortress || wantBastion {
		placements = append(placements, placement{levelgen.NetherComplexSpacing, levelgen.NetherComplexSeparation, levelgen.NetherComplexSalt,
			func(cx, cz int32) string {
				if g.complexIsFortress(cx, cz) {
					if wantFortress {
						return fortressID
					}
				} else if wantBastion {
					return bastionID
				}
				return ""
			}})
	}
	if containsID(ids, netherFossilID) {
		d := netherFossils()
		placements = append(placements, placement{d.spacing, d.separation, d.salt, func(cx, cz int32) string {
			if s := g.fossil.at(g, floorDiv(cx, d.spacing), floorDiv(cz, d.spacing)); s != nil && g.resolved(s) {
				return netherFossilID
			}
			return ""
		}})
	}
	if containsID(ids, ruinedPortalID) {
		placements = append(placements, placement{ruinedPortalSpacing, ruinedPortalSeparation, ruinedPortalSalt, func(cx, cz int32) string {
			if g.portals.at(g, floorDiv(cx, ruinedPortalSpacing), floorDiv(cz, ruinedPortalSpacing)) != nil {
				return ruinedPortalID
			}
			return ""
		}})
	}
	for r := int32(0); r <= int32(radius); r++ {
		var best int64
		var bestX, bestZ int32
		var bestID string
		for _, p := range placements {
			var id string
			cx, cz, ok := levelgen.RandomSpreadRing(g.seed, p.spacing, p.separation, p.salt, x>>4, z>>4, r, func(sx, sz int32) bool {
				id = p.hit(sx, sz)
				return id != ""
			})
			if !ok {
				continue
			}
			dx, dz := int64(cx*16-x), int64(cz*16-z)
			if d := dx*dx + dz*dz; bestID == "" || d < best {
				best, bestX, bestZ, bestID = d, cx*16, cz*16, id
			}
		}
		if bestID != "" {
			return bestX, bestZ, bestID, true
		}
	}
	return 0, 0, "", false
}

func (g *EndGenerator) NearestStructure(ids []string, x, _, z int32, radius int) (int32, int32, string, bool) {
	if !containsID(ids, endCityID) {
		return 0, 0, "", false
	}
	set := levelgen.StructureSetNamed("minecraft:end_cities")
	p := set.Placement
	for r := int32(0); r <= int32(radius); r++ {
		for dx := -r; dx <= r; dx++ {
			for dz := -r; dz <= r; dz++ {
				if dx != -r && dx != r && dz != -r && dz != r {
					continue
				}
				cx, cz := p.PotentialChunk(g.seed, (x>>4)+p.Spacing*dx, (z>>4)+p.Spacing*dz)
				if g.endCityInCell(floorDiv(cx, p.Spacing), floorDiv(cz, p.Spacing)) != nil {
					return cx * 16, cz * 16, endCityID, true
				}
			}
		}
	}
	return 0, 0, "", false
}

type startState uint8

const (
	startUnknown startState = iota
	startPresent
	startAbsent
)

type startLookup func(id string, cx, cz int32) startState

const savedStartCacheMax = 131072

type savedStartCache struct {
	mu sync.Mutex
	m  map[ChunkPos][]string
}

func (w *World) savedStart(id string, cx, cz int32) startState {
	pos := ChunkPos{cx, cz}
	w.mu.RLock()
	if l, ok := w.loadedAt(pos); ok {
		ids := validStartIDs(l.chunk.savedRoot())
		w.mu.RUnlock()
		return startStateOf(ids, id)
	}
	w.mu.RUnlock()
	c := &w.savedStarts
	c.mu.Lock()
	ids, cached := c.m[pos]
	c.mu.Unlock()
	if !cached {
		found, err := w.withChunkRoot(pos, true, func(root nbt.Compound) error {
			if full, err := chunkIsFull(root); !full {
				if err == nil {
					return errNotFull
				}
				return err
			}
			ids = validStartIDs(root)
			return nil
		})
		if !found || err != nil {
			return startUnknown
		}
		c.mu.Lock()
		if c.m == nil || len(c.m) >= savedStartCacheMax {
			c.m = map[ChunkPos][]string{}
		}
		c.m[pos] = ids
		c.mu.Unlock()
	}
	return startStateOf(ids, id)
}

var errNotFull = errors.New("chunk is not fully generated")

func startStateOf(ids []string, id string) startState {
	if ids == nil {
		return startUnknown
	}
	if slices.Contains(ids, id) {
		return startPresent
	}
	return startAbsent
}

func validStartIDs(root nbt.Compound) []string {
	structures, _ := nbt.Get[nbt.Compound](root, "structures")
	starts, ok := nbt.Get[nbt.Compound](structures, "starts")
	if !ok {
		return nil
	}
	ids := []string{}
	for key, value := range starts {
		start, _ := nbt.CompoundView(value)
		savedID, _ := nbt.Get[nbt.String](start, "id")
		children, _ := nbt.Get[nbt.List](start, "Children")
		if string(savedID) == key && len(children.Items) > 0 {
			ids = append(ids, key)
		}
	}
	return ids
}
