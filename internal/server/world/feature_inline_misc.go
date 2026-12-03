package world

import (
	"github.com/golem-mc/golem/registry"
)

// replaceSingleBlock reads ReplaceBlockFeature: the first target that matches
// the block at the origin replaces it.
// vanilla: ReplaceBlockFeature.place
func replaceSingleBlock(cfg jobj) featureFn {
	jonly(cfg, "targets")
	type replacement struct {
		target oreTarget
		state  uint16
	}
	var list []replacement
	for _, t := range cfg.arr("targets") {
		t := jobjOf(t)
		jonly(t, "target", "state")
		list = append(list, replacement{compileOreRule(t.obj("target")), compileBlockState(t["state"])})
	}
	return func(r *decorRegion, p [3]int32) bool {
		tags := registry.CurrentBlockTags()
		for _, t := range list {
			if t.target.matches(tags, r.get(p[0], p[1], p[2]), p[1]) {
				r.set(p[0], p[1], p[2], t.state)
				break
			}
		}
		return true
	}
}

// yRangeSize is DimensionType.Y_SIZE, the bound of a fill_layer height.
const yRangeSize = 4064

// fillLayerFeature reads FillLayerFeature: the air of one layer of the 16 x 16
// columns from the origin becomes the state.
// vanilla: FillLayerFeature.place
func fillLayerFeature(cfg jobj) featureFn {
	jonly(cfg, "height", "state")
	height := cfg.integer("height")
	if height < 0 || height > yRangeSize {
		modelFail("fill_layer: height out of range")
	}
	state := compileBlockState(cfg["state"])
	return func(r *decorRegion, p [3]int32) bool {
		y := r.minY + height
		for dx := range int32(16) {
			for dz := range int32(16) {
				if r.isAir(p[0]+dx, y, p[2]+dz) {
					r.set(p[0]+dx, y, p[2]+dz, state)
				}
			}
		}
		return true
	}
}

// steppedColumnCluster reads SteppedColumnClusterFeature: random columns
// around the origin, each shorter by its Manhattan distance from it.
// vanilla: SteppedColumnClusterFeature.place
func steppedColumnCluster(cfg jobj) featureFn {
	jonly(cfg, "block", "continue_through", "can_replace", "cannot_place_on", "cluster_reach", "column_count", "column_reach", "height")
	block := compileState(cfg["block"])
	through, canReplace := compilePred(cfg["continue_through"]), compilePred(cfg["can_replace"])
	cannotPlaceOn := blockSetOf(cfg["cannot_place_on"])
	clusterReach, columnCount := compileInt(cfg["cluster_reach"]), compileInt(cfg["column_count"])
	columnReach, height := compileInt(cfg["column_reach"]), compileInt(cfg["height"])

	canPlaceAt := func(r *decorRegion, p [3]int32) bool {
		if !canReplace(r, p) {
			return false
		}
		below := r.get(p[0], p[1]-1, p[2])
		return !r.src.isAir(below) && !cannotPlaceOn(registry.BlockOf(below))
	}
	findSurface := func(r *decorRegion, cursor [3]int32, limit int32) ([3]int32, bool) {
		for cursor[1] > r.minY+1 && limit > 0 {
			limit--
			if canPlaceAt(r, cursor) {
				return cursor, true
			}
			cursor[1]--
		}
		return cursor, false
	}
	findAir := func(r *decorRegion, cursor [3]int32, limit int32) ([3]int32, bool) {
		for cursor[1] <= r.minY+r.height-1 && limit > 0 {
			limit--
			s := r.get(cursor[0], cursor[1], cursor[2])
			if cannotPlaceOn(registry.BlockOf(s)) {
				return cursor, false
			}
			if r.src.isAir(s) {
				return cursor, true
			}
			cursor[1]++
		}
		return cursor, false
	}
	placeColumn := func(r *decorRegion, origin [3]int32, columnHeight, reach int32) bool {
		placedAny := false
		for z := origin[2] - reach; z <= origin[2]+reach; z++ {
			for x := origin[0] - reach; x <= origin[0]+reach; x++ {
				pos := [3]int32{x, origin[1], z}
				step := manhattan(pos[0], pos[1], pos[2], origin[0], origin[1], origin[2])
				var cursor [3]int32
				var ok bool
				if canReplace(r, pos) {
					cursor, ok = findSurface(r, pos, step)
				} else {
					cursor, ok = findAir(r, pos, step)
				}
				if !ok {
					continue
				}
				for n := columnHeight - step/2; n >= 0; n-- {
					if canReplace(r, cursor) {
						r.set(cursor[0], cursor[1], cursor[2], block(r, cursor))
						cursor[1]++
						placedAny = true
						continue
					}
					if !through(r, cursor) {
						break
					}
					cursor[1]++
				}
			}
		}
		return placedAny
	}
	return func(r *decorRegion, p [3]int32) bool {
		if !canPlaceAt(r, p) {
			return false
		}
		h := height(r.rng)
		reach := min(h, clusterReach(r.rng))
		count := columnCount(r.rng)
		placed := false
		for range count {
			// vanilla: BlockPos.randomBetweenClosed
			span := 2*reach + 1
			x := p[0] - reach + r.rng.NextIntN(span)
			y := p[1] + r.rng.NextIntN(1)
			z := p[2] - reach + r.rng.NextIntN(span)
			pos := [3]int32{x, y, z}
			if n := h - manhattan(pos[0], pos[1], pos[2], p[0], p[1], p[2]); n >= 0 {
				if placeColumn(r, pos, n, columnReach(r.rng)) {
					placed = true
				}
			}
		}
		return placed
	}
}
