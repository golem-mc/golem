package rules

import (
	"sync"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type POIKind uint8

const (
	POINone POIKind = iota
	POIHome
	POIMeeting
	POIArmorer
	POIButcher
	POICartographer
	POICleric
	POIFarmer
	POIFisherman
	POIFletcher
	POILeatherworker
	POILibrarian
	POIMason
	POIShepherd
	POIToolsmith
	POIWeaponsmith
)

var poiJobSites = [...]struct {
	kind       POIKind
	profession string
}{
	{POIArmorer, "minecraft:armorer"},
	{POIButcher, "minecraft:butcher"},
	{POICartographer, "minecraft:cartographer"},
	{POICleric, "minecraft:cleric"},
	{POIFarmer, "minecraft:farmer"},
	{POIFisherman, "minecraft:fisherman"},
	{POIFletcher, "minecraft:fletcher"},
	{POILeatherworker, "minecraft:leatherworker"},
	{POILibrarian, "minecraft:librarian"},
	{POIMason, "minecraft:mason"},
	{POIShepherd, "minecraft:shepherd"},
	{POIToolsmith, "minecraft:toolsmith"},
	{POIWeaponsmith, "minecraft:weaponsmith"},
}

func JobSiteProfession(k POIKind) string {
	for _, j := range poiJobSites {
		if j.kind == k {
			return j.profession
		}
	}
	return ""
}

func ProfessionJobSite(profession string) POIKind {
	for _, j := range poiJobSites {
		if j.profession == profession {
			return j.kind
		}
	}
	return POINone
}

func POITypeOf(state uint16) string { return registry.POITypeOf(state) }

var poiKinds = func() [registry.StateCount]POIKind {
	var kinds [registry.StateCount]POIKind
	byType := map[string]POIKind{"minecraft:home": POIHome, "minecraft:meeting": POIMeeting}
	for _, j := range poiJobSites {
		byType[j.profession] = j.kind
	}
	for state := range uint16(registry.StateCount) {
		kinds[state] = byType[registry.POITypeOf(state)]
	}
	return kinds
}()

func POIKindOf(state uint16) POIKind {
	if int(state) >= len(poiKinds) {
		return POINone
	}
	return poiKinds[state]
}

func POIKindName(k POIKind) string {
	switch k {
	case POIHome:
		return "minecraft:home"
	case POIMeeting:
		return "minecraft:meeting"
	default:
		return JobSiteProfession(k)
	}
}

func POIKindInTag(k POIKind, tag registry.PointOfInterestTagID) bool {
	name := POIKindName(k)
	return name != "" && registry.PointOfInterestTypeInTag(name, tag)
}

func IsVillagePOI(state uint16) bool {
	return registry.POITypeInTag(state, registry.PointOfInterestTagIDVillage)
}

const VillageScanTicks = 400

type POI struct {
	X, Y, Z int
	Kind    POIKind
}

type POIChunks interface {
	ChunkLoaded(pos world.ChunkPos) bool
	SurfaceHeight(x, z int32) int32
	MinY() int32
	MaxY() int32
	BlockAt(x, y, z int32) uint16
}

func scanStagger(pos world.ChunkPos, maxAge int64) int64 {
	half := maxAge / 2
	if half <= 0 {
		return 0
	}
	h := uint32(pos.X)*73856093 ^ uint32(pos.Z)*19349663
	return int64(h>>8) % half
}

type villageChunk struct {
	at   int64
	pois []POI
}

type VillageIndex struct {
	mu       sync.Mutex
	chunks   POIChunks
	cached   map[world.ChunkPos]villageChunk
	occupied map[[3]int]struct{}
	claimed  map[[3]int]struct{}
}

func NewVillageIndex(chunks POIChunks) *VillageIndex {
	return &VillageIndex{chunks: chunks, cached: map[world.ChunkPos]villageChunk{}}
}

func (v *VillageIndex) InChunk(pos world.ChunkPos, tick int64) []POI {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.inChunk(pos, tick, VillageScanTicks)
}

func (v *VillageIndex) inChunk(pos world.ChunkPos, tick, maxAge int64) []POI {
	if c, ok := v.cached[pos]; ok && tick-c.at < maxAge-scanStagger(pos, maxAge) {
		return c.pois
	}
	w := v.chunks
	if !w.ChunkLoaded(pos) {
		return nil
	}
	var sections world.SectionMask
	indexed, hasIndex := w.(interface {
		POISections(world.ChunkPos) world.SectionMask
	})
	if hasIndex {
		sections = indexed.POISections(pos)
		if sections == 0 {
			v.cached[pos] = villageChunk{at: tick}
			return nil
		}
	}
	var pois []POI
	for x := pos.X * 16; x < pos.X*16+16; x++ {
		for z := pos.Z * 16; z < pos.Z*16+16; z++ {
			top := min(w.SurfaceHeight(x, z), w.MaxY()-1)
			for y := w.MinY(); y <= top; y++ {
				if hasIndex && !sections.Has(y) {
					y = min(y|15, top)
					continue
				}
				if k := POIKindOf(w.BlockAt(x, y, z)); k != POINone {
					pois = append(pois, POI{int(x), int(y), int(z), k})
				}
			}
		}
	}
	v.cached[pos] = villageChunk{at: tick, pois: pois}
	return pois
}

func (v *VillageIndex) Changed(x, y, z int, old, new uint16) {
	if POIKindOf(old) == POIKindOf(new) {
		return
	}
	v.mu.Lock()
	delete(v.cached, world.ChunkPos{X: int32(x >> 4), Z: int32(z >> 4)})
	v.mu.Unlock()
}

func (v *VillageIndex) SetOccupied(claims []POI) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.occupied == nil {
		v.occupied = make(map[[3]int]struct{})
	}
	clear(v.occupied)
	if v.claimed == nil {
		v.claimed = make(map[[3]int]struct{})
	}
	clear(v.claimed)
	for _, p := range claims {
		if v.chunks.ChunkLoaded(world.ChunkPos{X: int32(p.X >> 4), Z: int32(p.Z >> 4)}) &&
			IsVillagePOI(v.chunks.BlockAt(int32(p.X), int32(p.Y), int32(p.Z))) {
			v.occupied[[3]int{p.X >> 4, p.Y >> 4, p.Z >> 4}] = struct{}{}
			v.claimed[[3]int{p.X, p.Y, p.Z}] = struct{}{}
		}
	}
}

func (v *VillageIndex) SectionsToVillage(x, y, z, limit int) int {
	v.mu.Lock()
	defer v.mu.Unlock()
	cx, cy, cz := x>>4, y>>4, z>>4
	best := limit + 1

	if side := 2*limit + 1; len(v.occupied) < side*side*side {
		for k := range v.occupied {
			best = min(best, max(abs(k[0]-cx), abs(k[1]-cy), abs(k[2]-cz)))
		}
		return best
	}

	for dx := -limit; dx <= limit; dx++ {
		for dy := -limit; dy <= limit; dy++ {
			for dz := -limit; dz <= limit; dz++ {
				d := max(abs(dx), abs(dy), abs(dz))
				if d >= best {
					continue
				}
				if _, ok := v.occupied[[3]int{cx + dx, cy + dy, cz + dz}]; ok {
					best = d
					if best == 0 {
						return best
					}
				}
			}
		}
	}
	return best
}

func (v *VillageIndex) Claimed(x, y, z int) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	_, ok := v.claimed[[3]int{x, y, z}]
	return ok
}

func (v *VillageIndex) OccupiedAround(x, y, z, radius int) []POI {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []POI
	for k := range v.claimed {
		dx, dy, dz := k[0]-x, k[1]-y, k[2]-z
		if dx*dx+dy*dy+dz*dz <= radius*radius {
			out = append(out, POI{X: k[0], Y: k[1], Z: k[2]})
		}
	}
	return out
}

func (v *VillageIndex) Around(match func(POIKind) bool, x, y, z, radius int, tick, maxAge int64) []POI {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []POI
	for cx := (x - radius) >> 4; cx <= (x+radius)>>4; cx++ {
		for cz := (z - radius) >> 4; cz <= (z+radius)>>4; cz++ {
			for _, p := range v.inChunk(world.ChunkPos{X: int32(cx), Z: int32(cz)}, tick, maxAge) {
				dx, dy, dz := p.X-x, p.Y-y, p.Z-z
				if dx*dx+dy*dy+dz*dz <= radius*radius && (match == nil || match(p.Kind)) {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
