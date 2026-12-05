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

type strongholdRings struct {
	mu       sync.Mutex
	once     sync.Once
	seed     int64
	starts   []levelgen.RingStart
	chunks   [][2]int32
	resolved []bool
	byX      [strongholdCount]uint8
	batch    int
}

var sharedRings sync.Map

type ringsKey struct {
	seed      int64
	preset    overworldPreset
	flatBiome int32
}

func ringsOf(seed int64, preset overworldPreset) *strongholdRings {
	return sharedRingsOf(ringsKey{seed, preset, -1})
}

func (g *OverworldGenerator) ringsFor(seed int64) *strongholdRings {
	if g.flat != nil {
		return sharedRingsOf(ringsKey{0, g.preset, g.flat.biome})
	}
	return ringsOf(seed, g.terrainPreset())
}

func sharedRingsOf(key ringsKey) *strongholdRings {
	if r, ok := sharedRings.Load(key); ok {
		return r.(*strongholdRings)
	}
	r, _ := sharedRings.LoadOrStore(key, &strongholdRings{seed: key.seed, batch: ringBatch})
	return r.(*strongholdRings)
}

const ringMoveBlocks = 128

const ringBatch = 4

// resolve: the caller holds r.mu.
func (g *OverworldGenerator) resolve(r *strongholdRings, indices []int) {
	if b, ok := g.fixedBiome(); ok {
		preferred := b.InTag(strongholdPreferredTag)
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
				return probe(qx, 0, qz).InTag(strongholdPreferredTag)
			})
		})
	}
	wg.Wait()
	for _, i := range indices {
		r.resolved[i] = true
	}
}

// starts and byX are immutable after layOut, so they are read without r.mu.
func (g *OverworldGenerator) layOut(r *strongholdRings) {
	r.once.Do(func() {
		r.starts = levelgen.ConcentricRingStarts(r.seed, strongholdDistance, strongholdSpread, strongholdCount)
		r.chunks = make([][2]int32, len(r.starts))
		r.resolved = make([]bool, len(r.starts))
		for i := range r.byX {
			r.byX[i] = uint8(i)
		}
		slices.SortStableFunc(r.byX[:], func(a, b uint8) int { return cmp.Compare(r.starts[a].X, r.starts[b].X) })
	})
}

func (g *OverworldGenerator) nearestStronghold(ids []string, x, y, z int32, accept func(string, int32, int32) bool, saved startLookup) (int32, int32, string, bool) {
	if g.noStructures || !containsID(ids, strongholdID) {
		return 0, 0, "", false
	}
	r := g.rings
	r.mu.Lock()
	defer r.mu.Unlock()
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

	probe := g.newBiomeIDProbe()
	var bestX, bestZ int32
	best, bestIndex, found := 0.0, 0, false
	for len(order) > 0 {
		n := min(r.batch, len(order))
		if accept == nil && found && bound(order[0]) > best {
			break
		}
		batch := order[:n]
		order = order[n:]
		g.resolve(r, batch)
		for _, i := range batch {
			c := r.chunks[i]
			d := nearest(c)
			if found && (d > best || d == best && i > bestIndex) {
				continue
			}
			if !probe(c[0]*4, 0, c[1]*4).InTag(strongholdBiomeTag) {
				continue
			}
			if saved != nil && saved(strongholdID, c[0], c[1]) == startAbsent {
				continue
			}
			if accept != nil {
				accepted := func() bool {
					r.mu.Unlock()
					defer r.mu.Lock()
					return accept(strongholdID, c[0], c[1])
				}()
				if !accepted {
					continue
				}
			}
			bestX, bestZ, best, bestIndex, found = c[0]*16, c[1]*16, d, i, true
		}
	}
	return bestX, bestZ, strongholdID, found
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
