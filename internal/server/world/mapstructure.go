package world

import (
	"maps"
	"slices"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/nbt"
)

func (w *World) FindMapStructure(ids []string, x, y, z int32, radius int, skipKnown bool) (int32, int32, string, bool) {
	locator, ok := w.gen.(interface {
		locateStructure([]string, int32, int32, int32, int, func(string, int32, int32) bool, startLookup) (int32, int32, string, bool)
	})
	if !ok {
		return 0, 0, "", false
	}
	var accept func(string, int32, int32) bool
	if skipKnown {
		if id, start, ok := w.structureStartAt(x, y, z, ids); ok {
			w.referenceMapStructure(id, start.X, start.Z)
		}
		accept = w.referenceMapStructure
	}
	return locator.locateStructure(ids, x, y, z, radius, accept, w.savedStart)
}

func (w *World) referenceMapStructure(id string, cx, cz int32) bool {
	pos := ChunkPos{cx, cz}
	c, _ := w.Acquire(pos)
	defer w.Release(pos)
	w.mu.Lock()
	defer w.mu.Unlock()
	structures, _ := nbt.Get[nbt.Compound](c.savedRoot(), "structures")
	starts, _ := nbt.Get[nbt.Compound](structures, "starts")
	start, ok := nbt.Get[nbt.Compound](starts, id)
	if !ok {
		return false
	}
	savedID, _ := nbt.Get[nbt.String](start, "id")
	children, _ := nbt.Get[nbt.List](start, "Children")
	if string(savedID) != id || len(children.Items) == 0 {
		return false
	}
	refs, _ := nbt.IntField(start, "references")
	if refs >= 1 {
		return false
	}
	start = maps.Clone(start)
	start["references"] = nbt.Int(refs + 1)
	if live := c.liveStarts[id]; live != nil {
		c.setLiveStructureStart(id, func() nbt.Compound {
			current := maps.Clone(live())
			current["references"] = nbt.Int(refs + 1)
			return current
		})
	} else {
		c.setStructureStart(id, start)
	}
	w.chunks[pos].markDirty()
	return true
}

func (g *OverworldGenerator) NearestStructure(ids []string, x, y, z int32, radius int) (int32, int32, string, bool) {
	return g.locateStructure(ids, x, y, z, radius, nil, nil)
}

func (g *OverworldGenerator) locateStructure(ids []string, x, y, z int32, radius int, accept func(string, int32, int32) bool, saved startLookup) (int32, int32, string, bool) {
	if g.noStructures {
		return 0, 0, "", false
	}
	var ringSets, spreadSets []*levelgen.StructureSet
	for _, set := range g.structureSets() {
		if !slices.ContainsFunc(set.Entries, func(e levelgen.StructureSetEntry) bool { return slices.Contains(ids, e.Structure) }) {
			continue
		}
		if set.Placement.RingCount > 0 {
			ringSets = append(ringSets, set)
		} else if set.Placement.Spacing > 0 {
			spreadSets = append(spreadSets, set)
		}
	}
	if len(ringSets) == 1 && len(spreadSets) == 0 {
		return g.nearestConcentricRing(ringSets[0], ids, x, y, z, accept, saved)
	}
	var bx, bz int32
	var bestID string
	var best int64
	offer := func(px, pz int32, id string) {
		dx, dz := int64(px)-int64(x), int64(pz)-int64(z)
		if d := dx*dx + dz*dz; bestID == "" || d < best {
			bx, bz, bestID, best = px, pz, id, d
		}
	}
	for _, set := range ringSets {
		if px, pz, id, ok := g.nearestConcentricRing(set, ids, x, y, z, accept, saved); ok {
			offer(px, pz, id)
		}
	}
	for r := int32(0); r <= int32(radius) && len(spreadSets) > 0; r++ {
		found := false
		for _, set := range spreadSets {
			px, pz, id, ok := g.randomSpreadStructure(set, ids, x>>4, z>>4, r, accept, saved)
			if ok {
				found = true
				offer(px, pz, id)
			}
		}
		if found {
			break
		}
	}
	return bx, bz, bestID, bestID != ""
}

func (g *OverworldGenerator) randomSpreadStructure(set *levelgen.StructureSet, ids []string, ox, oz, r int32, accept func(string, int32, int32) bool, saved startLookup) (int32, int32, string, bool) {
	p := &set.Placement
	for x := -r; x <= r; x++ {
		for z := -r; z <= r; z++ {
			if x != -r && x != r && z != -r && z != r {
				continue
			}
			cx, cz := p.PotentialChunk(g.seed, ox+p.Spacing*x, oz+p.Spacing*z)
			if !set.IsStructureChunk(g.seed, cx, cz, g.inRing) {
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
					state = saved(id, cx, cz)
				}
				if state == startUnknown {
					if !winnerRead {
						winner, winnerRead = g.firstPresent(set, cx, cz), true
					}
					if winner == id {
						state = startPresent
					}
				}
				if state != startPresent || accept != nil && !accept(id, cx, cz) {
					continue
				}
				return cx*16 + p.LocateOffset[0], cz*16 + p.LocateOffset[2], id, true
			}
		}
	}
	return 0, 0, "", false
}

func (g *OverworldGenerator) firstPresent(set *levelgen.StructureSet, cx, cz int32) string {
	if g.noStructures {
		return ""
	}
	first := ""
	set.TryEntries(g.seed, cx, cz, func(e levelgen.StructureSetEntry) bool {
		if g.structurePresent(e.Structure, cx, cz) {
			first = e.Structure
		}
		return first != ""
	})
	return first
}
