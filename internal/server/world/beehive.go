package world

import (
	"cmp"
	"slices"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type BeehiveAt struct {
	X, Y, Z int32
	Tag     nbt.Compound // Read-only view of chunk storage. Write through ReplaceCarried or SetCarriedField.
	Pending int32
}

func (w *World) BeesStayInHive(x, y, z int32) bool {
	l := w.tickEnvLayers(envBeesStayInHive)
	biome := ""
	if l.hasBiome {
		biome = w.NoiseBiome(x, y, z).Name()
	}
	return w.envValue(l, biome) != 0
}

func (w *World) GlobalBeesStayInHive() (stays, global bool) {
	l := w.tickEnvLayers(envBeesStayInHive)
	if l.hasBiome {
		return false, false
	}
	return w.envValue(l, "") != 0, true
}

var hiveBlocks = blockSet(registry.BlockBeehive, registry.BlockBeeNest)

func (w *World) BeehiveOccupants(x, y, z int32) (int, bool) {
	pos := ChunkPos{X: ChunkOf(float64(x)), Z: ChunkOf(float64(z))}
	w.mu.RLock()
	_, loaded := w.chunks[pos]
	w.mu.RUnlock()
	if !loaded || !hiveBlocks[registry.BlockOf(w.BlockAt(x, y, z))] {
		return 0, false
	}
	tag, _ := w.BlockEntityTag(x, y, z)
	list, _ := nbt.Get[nbt.List](tag, "bees")
	return len(list.Items), true
}

func (w *World) AdvanceHiveClocks(hives []BeehiveAt) {
	if len(hives) == 0 {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, h := range hives {
		loaded, ok := w.chunks[ChunkPos{X: ChunkOf(float64(h.X)), Z: ChunkOf(float64(h.Z))}]
		if !ok {
			continue
		}
		c := loaded.chunk
		if c.hiveTicks == nil {
			c.hiveTicks = make(map[[3]int32]int32)
		}
		c.hiveTicks[[3]int32{h.X, h.Y, h.Z}]++
		c.entityGen++
	}
}

func (w *World) AppendBeehives(dst []BeehiveAt, chunks []ChunkPos) []BeehiveAt {
	w.mu.RLock()
	defer w.mu.RUnlock()
	for _, pos := range chunks {
		loaded, ok := w.chunks[pos]
		if !ok {
			continue
		}
		c := loaded.chunk
		for _, e := range c.ticking {
			if e.kind != tickingBeehive {
				continue
			}
			compound, _ := nbt.CompoundView(c.carriedBlockEntities.Items[e.i])
			if list, _ := nbt.Get[nbt.List](compound, "bees"); len(list.Items) == 0 {
				continue
			}
			dst = append(dst, BeehiveAt{X: e.x, Y: e.y, Z: e.z, Tag: compound, Pending: c.hiveTicks[[3]int32{e.x, e.y, e.z}]})
		}
	}
	return dst
}

func (w *World) BeehiveCells(x, y, z, r int32) [][3]int32 {
	x0, x1 := x-r, x+r
	y0, y1 := max(y-r, worldMinY), min(y+r, worldMinY+worldHeight-1)
	z0, z1 := z-r, z+r
	if x0 > x1 || y0 > y1 || z0 > z1 {
		return nil
	}
	minSec, maxSec := (y0-worldMinY)>>4, (y1-worldMinY)>>4
	radiusSquared := r * r
	var out [][3]int32
	w.mu.RLock()
	for cx := x0 >> 4; cx <= x1>>4; cx++ {
		baseX := cx << 4
		loX, hiX := max(x0, baseX)-baseX, min(x1, baseX+15)-baseX
		for cz := z0 >> 4; cz <= z1>>4; cz++ {
			loaded, ok := w.loadedAt(ChunkPos{X: cx, Z: cz})
			if !ok {
				continue
			}
			baseZ := cz << 4
			loZ, hiZ := max(z0, baseZ)-baseZ, min(z1, baseZ+15)-baseZ
			for sec := minSec; sec <= maxSec; sec++ {
				s := &loaded.chunk.sections[sec]
				remaining := s.pois
				if remaining == 0 {
					continue
				}
				baseY := worldMinY + sec*sectionSize
				loY, hiY := max(y0, baseY)-baseY, min(y1, baseY+15)-baseY
			scan:
				for ly := loY; ly <= hiY; ly++ {
					for lz := loZ; lz <= hiZ; lz++ {
						for lx := loX; lx <= hiX; lx++ {
							state := s.at(blockIndex(lx, ly, lz))
							if !registry.IsPOI(state) {
								continue
							}
							if registry.POITypeInTag(state, registry.PointOfInterestTagIDBeeHome) {
								px, py, pz := baseX+lx, baseY+ly, baseZ+lz
								dx, dy, dz := px-x, py-y, pz-z
								if dx*dx+dy*dy+dz*dz <= radiusSquared {
									out = append(out, [3]int32{px, py, pz})
								}
							}
							remaining--
							if remaining == 0 {
								break scan
							}
						}
					}
				}
			}
		}
	}
	w.mu.RUnlock()
	slices.SortFunc(out, func(a, b [3]int32) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]), cmp.Compare(a[2], b[2]))
	})
	return out
}
