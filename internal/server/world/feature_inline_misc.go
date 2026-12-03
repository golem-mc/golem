package world

import (
	"strconv"

	"github.com/golem-mc/golem/registry"
)

// replaceSingleBlock reads ReplaceBlockFeature: the first target that matches
// the block at the origin replaces it.
// vanilla: ReplaceBlockFeature.place
func replaceSingleBlock(cfg jobj) featureFn {
	jonly(cfg, "targets")
	type replacement struct {
		target ruleFn
		state  uint16
	}
	var list []replacement
	for _, t := range cfg.arr("targets") {
		t := jobjOf(t)
		jonly(t, "target", "state")
		list = append(list, replacement{compileRule(t.obj("target")), compileBlockState(t["state"])})
	}
	return func(r *decorRegion, p [3]int32) bool {
		tags := registry.CurrentBlockTags()
		for _, t := range list {
			if t.target(r, tags, r.get(p[0], p[1], p[2]), p[1]) {
				r.set(p[0], p[1], p[2], t.state)
				break
			}
		}
		return true
	}
}

// ruleFn is a RuleTest, which may roll the region's random.
type ruleFn func(r *decorRegion, tags *registry.BlockTagLookup, state uint16, y int32) bool

// compileRule reads a RuleTest; the tag and height tests are the ore rules'.
// vanilla: RuleTest.CODEC
func compileRule(o jobj) ruleFn {
	chance := func() float32 {
		p := o.num("probability")
		if p < 0 || p > 1 {
			modelFail("probability must be in [0, 1]")
		}
		return float32(p)
	}
	block := func() registry.Block {
		b, ok := registry.BlockByName(registry.Qualify(o.str("block")))
		if !ok {
			modelFail("unknown block %q", o.str("block"))
		}
		return b
	}
	switch pred := registry.Qualify(o.str("predicate_type")); pred {
	case "minecraft:always_true":
		jonly(o, "predicate_type")
		return func(*decorRegion, *registry.BlockTagLookup, uint16, int32) bool { return true }
	case "minecraft:block_match":
		jonly(o, "predicate_type", "block")
		b := block()
		return func(_ *decorRegion, _ *registry.BlockTagLookup, s uint16, _ int32) bool {
			return registry.BlockOf(s) == b
		}
	case "minecraft:random_block_match":
		jonly(o, "predicate_type", "block", "probability")
		b, p := block(), chance()
		return func(r *decorRegion, _ *registry.BlockTagLookup, s uint16, _ int32) bool {
			return registry.BlockOf(s) == b && r.rng.NextFloat() < p
		}
	case "minecraft:blockstate_match":
		jonly(o, "predicate_type", "block_state")
		want := compileBlockState(o["block_state"])
		return func(_ *decorRegion, _ *registry.BlockTagLookup, s uint16, _ int32) bool { return s == want }
	case "minecraft:random_blockstate_match":
		jonly(o, "predicate_type", "block_state", "probability")
		want, p := compileBlockState(o["block_state"]), chance()
		return func(r *decorRegion, _ *registry.BlockTagLookup, s uint16, _ int32) bool {
			return s == want && r.rng.NextFloat() < p
		}
	case "minecraft:not":
		jonly(o, "predicate_type", "rule")
		rule := compileRule(o.obj("rule"))
		return func(r *decorRegion, t *registry.BlockTagLookup, s uint16, y int32) bool { return !rule(r, t, s, y) }
	case "minecraft:all_of", "minecraft:any_of":
		jonly(o, "predicate_type", "rules")
		all := pred == "minecraft:all_of"
		var rules []ruleFn
		for _, raw := range o.arr("rules") {
			rules = append(rules, compileRule(jobjOf(raw)))
		}
		return func(r *decorRegion, t *registry.BlockTagLookup, s uint16, y int32) bool {
			for _, rule := range rules {
				if rule(r, t, s, y) != all {
					return !all
				}
			}
			return all
		}
	}
	target := compileOreRule(o)
	return func(_ *decorRegion, t *registry.BlockTagLookup, s uint16, y int32) bool {
		return target.matches(t, s, y)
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
	clusterReach, columnCount := compileIntIn(cfg["cluster_reach"], 0, 13), compileIntIn(cfg["column_count"], 1, 150)
	columnReach, height := compileIntIn(cfg["column_reach"], 0, 3), compileIntIn(cfg["height"], 1, 10)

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

// springFeature reads SpringFeature: a fluid source in a cavity with exact
// counts of valid rock neighbours and air holes.
// vanilla: SpringFeature.CODEC, SpringFeature.place
func springFeature(cfg jobj) featureFn {
	jonly(cfg, "state", "requires_block_below", "rock_count", "hole_count", "valid_blocks")
	fluid := compileFluidState(cfg["state"])
	requiresBelow := true
	if cfg.has("requires_block_below") {
		requiresBelow = cfg.flag("requires_block_below")
	}
	rocks := int(cfg.integerOr("rock_count", 4))
	holes := int(cfg.integerOr("hole_count", 1))
	if !cfg.has("valid_blocks") {
		modelFail("spring_feature: missing valid_blocks")
	}
	validBlocks := blockSetOf(cfg["valid_blocks"])
	valid := func(s uint16) bool { return validBlocks(registry.BlockOf(s)) }
	return func(r *decorRegion, p [3]int32) bool {
		return r.placeSpring(fluid, p, valid, requiresBelow, rocks, holes)
	}
}

// compileFluidState decodes a FluidState into its legacy block state.
// vanilla: FluidState.CODEC, FlowingFluid.getLegacyLevel
func compileFluidState(v any) uint16 {
	o := jobjOf(v)
	name, _ := o["Name"].(string)
	if o.has("id") {
		name = o.str("id")
	}
	if name == "" {
		modelFail("fluid state: missing id")
	}
	var props jobj
	if raw, ok := o["properties"]; ok {
		props, _ = asJobj(raw)
	} else if raw, ok := o["Properties"]; ok {
		props, _ = asJobj(raw)
	}
	flowing := func(base uint16) uint16 {
		level := 8
		falling := false
		if props != nil {
			if raw, ok := props["level"].(string); ok {
				n, err := strconv.Atoi(raw)
				if err != nil || n < 1 || n > 8 {
					modelFail("fluid state: invalid level %q", raw)
				}
				level = n
			}
			if raw, ok := props["falling"].(string); ok {
				switch raw {
				case "true":
					falling = true
				case "false":
				default:
					modelFail("fluid state: invalid falling %q", raw)
				}
			}
		}
		legacy := 8 - level
		if falling {
			legacy += 8
		}
		s, _ := registry.WithInt(base, registry.PropLevel, legacy)
		return s
	}
	switch registry.Qualify(name) {
	case "minecraft:empty":
		return airState
	case "minecraft:water":
		return registry.BlockWater.DefaultState()
	case "minecraft:lava":
		return registry.BlockLava.DefaultState()
	case "minecraft:flowing_water":
		return flowing(registry.BlockWater.DefaultState())
	case "minecraft:flowing_lava":
		return flowing(registry.BlockLava.DefaultState())
	default:
		modelFail("unknown fluid %q", name)
		return 0
	}
}
