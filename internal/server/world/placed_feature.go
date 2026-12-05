package world

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/registry"
)

type jobj map[string]any

func parseJSON(s string) jobj {
	var o jobj
	if err := json.Unmarshal([]byte(s), &o); err != nil {
		panic("placed feature: " + err.Error())
	}
	return o
}

func (o jobj) has(k string) bool { _, ok := o[k]; return ok }

func (o jobj) num(k string) float64 {
	v, ok := o[k].(float64)
	if !ok {
		panic(fmt.Sprintf("placed feature: %q is not a number in %v", k, o))
	}
	return v
}

func (o jobj) integer(k string) int32 { return int32(o.num(k)) }

func (o jobj) integerOr(k string, def int32) int32 {
	if !o.has(k) {
		return def
	}
	return o.integer(k)
}

func (o jobj) intIn(k string, lo, hi int32) int32 {
	n := o.integer(k)
	if n < lo || n > hi {
		modelFail("%s must be within [%d-%d], got %d", k, lo, hi, n)
	}
	return n
}

func (o jobj) intInOr(k string, lo, hi, def int32) int32 {
	if !o.has(k) {
		return def
	}
	return o.intIn(k, lo, hi)
}

func (o jobj) floatIn(k string, lo, hi float32) float32 {
	n := float32(o.num(k))
	if !(n >= lo && n <= hi) {
		modelFail("%s must be within [%g-%g], got %g", k, lo, hi, n)
	}
	return n
}

func (o jobj) str(k string) string {
	v, ok := o[k].(string)
	if !ok {
		panic(fmt.Sprintf("placed feature: %q is not a string in %v", k, o))
	}
	return v
}

func (o jobj) flag(k string) bool {
	v, ok := jbool(o[k])
	if !ok {
		panic(fmt.Sprintf("placed feature: %q is not a boolean in %v", k, o))
	}
	return v
}

func jbool(v any) (bool, bool) {
	if n, ok := v.(float64); ok {
		return n != 0, true
	}
	b, ok := v.(bool)
	return b, ok
}

func (o jobj) flagOr(k string, def bool) bool {
	if !o.has(k) {
		return def
	}
	return o.flag(k)
}

func (o jobj) obj(k string) jobj {
	v, ok := asJobj(o[k])
	if !ok {
		panic(fmt.Sprintf("placed feature: %q is not an object in %v", k, o))
	}
	return v
}

func (o jobj) arr(k string) []any {
	v, ok := o[k].([]any)
	if !ok {
		panic(fmt.Sprintf("placed feature: %q is not an array in %v", k, o))
	}
	return v
}

type unported string

func modelFail(format string, args ...any) {
	panic(unported("placed feature: " + fmt.Sprintf(format, args...)))
}

func jtype(o jobj) string {
	s, _ := o["type"].(string)
	return strings.TrimPrefix(s, "minecraft:")
}

func asJobj(v any) (jobj, bool) {
	switch t := v.(type) {
	case jobj:
		return t, true
	case map[string]any:
		return t, true
	}
	return nil, false
}

func jobjOf(v any) jobj {
	o, ok := asJobj(v)
	if !ok {
		modelFail("expected an object, got %v", v)
	}
	return o
}

func jint(v any) int32 {
	f, ok := v.(float64)
	if !ok {
		modelFail("expected a number, got %v", v)
	}
	return int32(f)
}

func jfloat(v any) float64 {
	f, ok := v.(float64)
	if !ok {
		modelFail("expected a number, got %v", v)
	}
	return float64(float32(f))
}

func jstrings(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		out := make([]string, len(t))
		for i, x := range t {
			out[i], _ = x.(string)
		}
		return out
	}
	modelFail("expected names, got %v", v)
	return nil
}

func jonly(o jobj, keys ...string) {
	for k := range o {
		if k != "type" && !slices.Contains(keys, k) {
			modelFail("%s: unhandled key %q", jtype(o), k)
		}
	}
}

func jvec(o jobj) [3]int32 {
	if !o.has("offset") {
		return [3]int32{}
	}
	return predicateOffset(o, "offset")
}

func jvecAt(o jobj, key string) (v [3]int32) {
	if l, ok := o[key].([]any); ok {
		for i := range v {
			v[i] = jint(l[i])
		}
	}
	return v
}

func predicateOffset(o jobj, key string) [3]int32 {
	list := o.arr(key)
	var v [3]int32
	if len(list) != len(v) {
		modelFail("%s must have three coordinates", key)
	}
	for i, value := range list {
		n, ok := value.(float64)
		n = math.Trunc(n)
		if !ok || !(n >= -16 && n <= 16) {
			modelFail("%s coordinates must be within 16 blocks", key)
		}
		v[i] = int32(n)
	}
	return v
}

type intProvider func(rng *levelgen.WorldgenRandom) int32

func inclusiveIntBounds(o jobj) (int32, int32) {
	lo, hi := jint(o["min_inclusive"]), jint(o["max_inclusive"])
	if hi < lo {
		modelFail("max_inclusive must be at least min_inclusive")
	}
	return lo, hi
}

func compileInt(v any) intProvider {
	if _, ok := v.(float64); ok {
		c := jint(v)
		return func(*levelgen.WorldgenRandom) int32 { return c }
	}
	o := jobjOf(v)
	switch jtype(o) {
	case "constant":
		jonly(o, "value")
		c := jint(o["value"])
		return func(*levelgen.WorldgenRandom) int32 { return c }
	case "uniform":
		jonly(o, "min_inclusive", "max_inclusive")
		lo, hi := inclusiveIntBounds(o)
		return func(rng *levelgen.WorldgenRandom) int32 { return rng.NextIntN(hi-lo+1) + lo }
	case "clamped_normal":
		jonly(o, "mean", "deviation", "min_inclusive", "max_inclusive")
		mean, deviation := float32(o.num("mean")), float32(o.num("deviation"))
		minInclusive, maxInclusive := inclusiveIntBounds(o)
		lo, hi := float32(minInclusive), float32(maxInclusive)
		return func(rng *levelgen.WorldgenRandom) int32 { return int32(clampedNormal(rng, mean, deviation, lo, hi)) }
	case "biased_to_bottom":
		jonly(o, "min_inclusive", "max_inclusive")
		lo, hi := inclusiveIntBounds(o)
		return func(rng *levelgen.WorldgenRandom) int32 { return lo + rng.NextIntN(rng.NextIntN(hi-lo+1)+1) }
	case "very_biased_to_bottom":
		jonly(o, "min_inclusive", "max_inclusive")
		lo, hi := inclusiveIntBounds(o)
		return func(rng *levelgen.WorldgenRandom) int32 {
			outer := rng.NextIntN(hi - lo + 1)
			middle := rng.NextIntN(outer + 1)
			return lo + rng.NextIntN(middle+1)
		}
	case "clamped":
		jonly(o, "min_inclusive", "max_inclusive", "source")
		src := compileInt(o["source"])
		lo, hi := inclusiveIntBounds(o)
		return func(rng *levelgen.WorldgenRandom) int32 { return min(max(src(rng), lo), hi) }
	case "trapezoid":
		jonly(o, "min", "max", "plateau")
		lo, hi, plateau := jint(o["min"]), jint(o["max"]), jint(o["plateau"])
		if hi < lo {
			modelFail("max must be at least min")
		}
		if plateau > hi-lo {
			modelFail("plateau must not exceed the span")
		}
		return trapezoid(lo, hi, plateau)
	case "weighted_list":
		jonly(o, "distribution")
		var provs []intProvider
		var weights []int32
		for _, e := range o["distribution"].([]any) {
			e := jobjOf(e)
			provs = append(provs, compileInt(e["data"]))
			weights = append(weights, jint(e["weight"]))
		}
		checkProviderWeights(weights, "int provider")
		return func(rng *levelgen.WorldgenRandom) int32 { return provs[pickWeighted(rng, weights)](rng) }
	}
	modelFail("unhandled int provider %q", jtype(o))
	return nil
}

func intProviderRange(v any) (lo, hi int32) {
	if _, ok := v.(float64); ok {
		return jint(v), jint(v)
	}
	o := jobjOf(v)
	switch jtype(o) {
	case "constant":
		return jint(o["value"]), jint(o["value"])
	case "uniform", "clamped_normal", "biased_to_bottom", "very_biased_to_bottom":
		return jint(o["min_inclusive"]), jint(o["max_inclusive"])
	case "clamped":
		lo, hi = intProviderRange(o["source"])
		return max(lo, jint(o["min_inclusive"])), min(hi, jint(o["max_inclusive"]))
	case "trapezoid":
		return jint(o["min"]), jint(o["max"])
	case "weighted_list":
		lo, hi = math.MaxInt32, math.MinInt32
		for _, e := range o["distribution"].([]any) {
			l, h := intProviderRange(jobjOf(e)["data"])
			lo, hi = min(lo, l), max(hi, h)
		}
	}
	return lo, hi
}

func compileIntIn(v any, lo, hi int32) intProvider {
	p := compileInt(v)
	if l, h := intProviderRange(v); l < lo || h > hi {
		modelFail("value provider range [%d-%d] is outside [%d-%d]", l, h, lo, hi)
	}
	return p
}

type floatProvider func(rng *levelgen.WorldgenRandom) float32

func compileFloatIn(v any, minValue, maxValue float32) floatProvider {
	p, lo, hi := compileFloat(v)
	if !(lo >= minValue && hi <= maxValue) {
		modelFail("value provider range [%g-%g] is outside [%g-%g]", lo, hi, minValue, maxValue)
	}
	return p
}

func compileFloat(v any) (floatProvider, float32, float32) {
	constant := func(f float32) (floatProvider, float32, float32) {
		return func(*levelgen.WorldgenRandom) float32 { return f }, f, f
	}
	if f, ok := v.(float64); ok {
		return constant(float32(f))
	}
	o := jobjOf(v)
	switch jtype(o) {
	case "constant":
		jonly(o, "value")
		return constant(float32(o.num("value")))
	case "uniform":
		jonly(o, "min_inclusive", "max_exclusive")
		lo, hi := float32(o.num("min_inclusive")), float32(o.num("max_exclusive"))
		if !(hi > lo) {
			modelFail("max_exclusive must be greater than min_inclusive")
		}
		return func(rng *levelgen.WorldgenRandom) float32 { return float32(rng.NextFloat()*(hi-lo)) + lo }, lo, hi
	case "clamped_normal":
		jonly(o, "mean", "deviation", "min", "max")
		mean, deviation := float32(o.num("mean")), float32(o.num("deviation"))
		lo, hi := float32(o.num("min")), float32(o.num("max"))
		if !(hi >= lo) {
			modelFail("max must be at least min")
		}
		return func(rng *levelgen.WorldgenRandom) float32 { return clampedNormal(rng, mean, deviation, lo, hi) }, lo, hi
	case "trapezoid":
		jonly(o, "min", "max", "plateau")
		lo, hi, plateau := float32(o.num("min")), float32(o.num("max")), float32(o.num("plateau"))
		span := hi - lo
		if !(span >= 0 && plateau <= span) {
			modelFail("trapezoid requires max at least min and plateau at most the span")
		}
		start := (span - plateau) / 2
		end := span - start
		return func(rng *levelgen.WorldgenRandom) float32 {
			return lo + float32(rng.NextFloat()*end) + float32(rng.NextFloat()*start)
		}, lo, hi
	}
	modelFail("unhandled float provider %q", jtype(o))
	return nil, 0, 0
}

func clampedNormal(rng *levelgen.WorldgenRandom, mean, deviation, lo, hi float32) float32 {
	return min(max(mean+float32(float32(rng.NextGaussian())*deviation), lo), hi)
}

func trapezoid(lo, hi, plateau int32) intProvider {
	between := func(rng *levelgen.WorldgenRandom, a, b int32) int32 { return rng.NextIntN(b-a+1) + a }
	return func(rng *levelgen.WorldgenRandom) int32 {
		if plateau == 0 && hi == -lo {
			return diff(rng, hi+1)
		}
		span := hi - lo
		if plateau == span {
			return between(rng, lo, hi)
		}
		start := (span - plateau) / 2
		end := span - start
		return lo + between(rng, 0, end) + between(rng, 0, start)
	}
}

func checkProviderWeights(weights []int32, provider string) {
	var total int64
	for _, weight := range weights {
		if weight < 0 {
			modelFail("weight must be non-negative")
		}
		total += int64(weight)
	}
	if total == 0 || total > math.MaxInt32 {
		modelFail("invalid total %s weight %d", provider, total)
	}
}

func pickWeighted(rng *levelgen.WorldgenRandom, weights []int32) int {
	var total int32
	for _, w := range weights {
		total += w
	}
	sel := rng.NextIntN(total)
	for i, w := range weights {
		sel -= w
		if sel < 0 {
			return i
		}
	}
	return len(weights) - 1
}

func compileBlockState(v any) uint16 {
	if name, ok := v.(string); ok {
		b, found := registry.BlockByName(registry.Qualify(name))
		if !found {
			modelFail("unknown block %q", name)
		}
		return b.DefaultState()
	}
	o := jobjOf(v)
	name, _ := o["Name"].(string)
	if o.has("id") {
		name = o.str("id")
	}
	var props map[string]string
	properties := o["Properties"]
	if o.has("properties") {
		properties = o["properties"]
	}
	if p, ok := asJobj(properties); ok {
		props = make(map[string]string, len(p))
		for k, x := range p {
			props[k], _ = x.(string)
		}
	}
	s, ok := registry.FindState(registry.Qualify(name), props)
	if !ok {
		modelFail("unknown block %q", name)
	}
	return s
}

type stateProvider func(r *decorRegion, p [3]int32) uint16

func compileStates(v any) []uint16 {
	l := v.([]any)
	if len(l) == 0 {
		modelFail("state list must not be empty")
	}
	out := make([]uint16, len(l))
	for i, x := range l {
		out[i] = compileBlockState(x)
	}
	return out
}

func compileNoise(o jobj, key string) *terrain.NoiseStack {
	n := jobjOf(o[key])
	seed, ok := o["seed"].(int64)
	if !ok {
		seed = int64(o.num("seed"))
	}
	rng := levelgen.NewLegacyRandom(seed)
	if n.has("base_octave") {
		return compileNativeNoise(n).Create(rng)
	}
	var amps []float64
	for _, a := range n["amplitudes"].([]any) {
		amps = append(amps, a.(float64))
	}
	return terrain.NewParityNormalNoise(int(jint(n["firstOctave"])), amps...).Create(rng)
}

func pickByNoise(states []uint16, noise float32) uint16 {
	v := min(max((1+noise)/2, 0), 0.9999)
	return states[int(v*float32(len(states)))]
}

func compileState(v any) stateProvider { return providerCompiler{}.state(v) }

func (c providerCompiler) state(v any) stateProvider {
	v = c.resolve(v)
	o := jobjOf(v)
	if jtype(o) == "" {
		s := compileBlockState(v)
		return func(*decorRegion, [3]int32) uint16 { return s }
	}
	switch jtype(o) {
	case "simple":
		jonly(o, "state")
		s := compileBlockState(o["state"])
		return func(*decorRegion, [3]int32) uint16 { return s }
	case "rotated":
		return c.rotated(o)
	case "copy_properties":
		jonly(o, "source")
		source := c.state(o["source"])
		return func(r *decorRegion, p [3]int32) uint16 {
			state, ok := registry.WithStatePropertiesOf(source(r, p), r.get(p[0], p[1], p[2]))
			if !ok {
				modelFail("incompatible copied properties")
			}
			return state
		}
	case "random_block":
		opt := c.randomBlock(o)
		return stateOrExisting(opt)
	case "weighted":
		jonly(o, "entries")
		var states []uint16
		var weights []int32
		for _, e := range o["entries"].([]any) {
			e := jobjOf(e)
			states = append(states, compileBlockState(e["data"]))
			weights = append(weights, jint(e["weight"]))
		}
		checkProviderWeights(weights, "state provider")
		return func(r *decorRegion, _ [3]int32) uint16 { return states[pickWeighted(r.rng, weights)] }
	case "noise":
		jonly(o, "seed", "noise", "scale", "states")
		noise, scale, states := compileNoise(o, "noise"), jfloat(o["scale"]), compileStates(o["states"])
		return func(_ *decorRegion, p [3]int32) uint16 {
			return pickByNoise(states, noise.Get3D(float64(p[0])*scale, float64(p[1])*scale, float64(p[2])*scale))
		}
	case "noise_threshold":
		jonly(o, "seed", "noise", "scale", "threshold", "high_chance", "default_state", "low_states", "high_states")
		noise, scale, threshold := compileNoise(o, "noise"), jfloat(o["scale"]), jfloat(o["threshold"])
		chance, deflt := float32(jfloat(o["high_chance"])), compileBlockState(o["default_state"])
		low, high := compileStates(o["low_states"]), compileStates(o["high_states"])
		return func(r *decorRegion, p [3]int32) uint16 {
			if float64(noise.Get3D(float64(p[0])*scale, float64(p[1])*scale, float64(p[2])*scale)) < threshold {
				return low[r.rng.NextIntN(int32(len(low)))]
			}
			if r.rng.NextFloat() < chance {
				return high[r.rng.NextIntN(int32(len(high)))]
			}
			return deflt
		}
	case "dual_noise":
		jonly(o, "seed", "noise", "scale", "states", "slow_noise", "slow_scale", "variety")
		noise, scale, states := compileNoise(o, "noise"), jfloat(o["scale"]), compileStates(o["states"])
		slow, slowScale := compileNoise(o, "slow_noise"), float32(jfloat(o["slow_scale"]))
		vl := o["variety"].([]any)
		if len(vl) != 2 {
			modelFail("dual noise variety must have two bounds")
		}
		vlo, vhi := jint(vl[0]), jint(vl[1])
		if vlo < 1 || vhi > 64 || vlo > vhi {
			modelFail("dual noise variety must be within 1 to 64")
		}
		slowAt := func(x, y, z int32) float32 {
			return slow.Get3D(float64(float32(x)*slowScale), float64(float32(y)*slowScale), float64(float32(z)*slowScale))
		}
		return func(_ *decorRegion, p [3]int32) uint16 {
			t := min(max((float64(slowAt(p[0], p[1], p[2]))+1)/2, 0), 1)
			lo, hi := float64(vlo), float64(vhi+1)
			n := int(lo + t*(hi-lo))
			picks := make([]uint16, n)
			for i := range picks {
				picks[i] = pickByNoise(states, slowAt(p[0]+int32(i)*54545, p[1], p[2]+int32(i)*34234))
			}
			return pickByNoise(picks, noise.Get3D(float64(p[0])*scale, float64(p[1])*scale, float64(p[2])*scale))
		}
	case "randomized_int":
		jonly(o, "source", "property", "values")
		src, values := c.state(o["source"]), compileInt(o["values"])
		prop, ok := registry.PropNamed(o["property"].(string))
		if !ok {
			return src
		}
		return func(r *decorRegion, p [3]int32) uint16 {
			s := src(r, p)
			if _, err := strconv.Atoi(registry.StateValue(s, prop)); err != nil {
				return s
			}
			next, ok := registry.WithInt(s, prop, int(values(r.rng)))
			if !ok {
				modelFail("invalid randomized property value")
			}
			return next
		}
	case "rule_based":
		return stateOrExisting(c.rules(o))
	}
	modelFail("unhandled state provider %q", jtype(o))
	return nil
}

type optState func(r *decorRegion, p [3]int32) (uint16, bool)

func compileOptState(v any) optState { return providerCompiler{}.optional(v) }

func (c providerCompiler) optional(v any) optState {
	v = c.resolve(v)
	o := jobjOf(v)
	switch jtype(o) {
	case "rule_based":
		return c.rules(o)
	case "random_block":
		return c.randomBlock(o)
	}
	sp := c.state(v)
	return func(r *decorRegion, p [3]int32) (uint16, bool) { return sp(r, p), true }
}

func (c providerCompiler) rules(o jobj) optState {
	jonly(o, "rules", "fallback")
	type rule struct {
		ifTrue blockPred
		then   optState
	}
	var rules []rule
	for _, e := range o.arr("rules") {
		e := jobjOf(e)
		rules = append(rules, rule{compilePred(e["if_true"]), c.optional(e["then"])})
	}
	var fallback optState
	if o.has("fallback") {
		fallback = c.optional(o["fallback"])
	}
	return func(r *decorRegion, p [3]int32) (uint16, bool) {
		for _, ru := range rules {
			if ru.ifTrue(r, p) {
				if state, ok := ru.then(r, p); ok {
					return state, true
				}
			}
		}
		if fallback != nil {
			return fallback(r, p)
		}
		return 0, false
	}
}

type blockPred func(r *decorRegion, p [3]int32) bool

func compilePred(v any) blockPred {
	o := jobjOf(v)
	at := func(test func(uint16) bool) blockPred {
		off := jvec(o)
		return func(r *decorRegion, p [3]int32) bool {
			return test(r.get(p[0]+off[0], p[1]+off[1], p[2]+off[2]))
		}
	}
	switch jtype(o) {
	case "true":
		jonly(o)
		return func(*decorRegion, [3]int32) bool { return true }
	case "inside_world_bounds":
		jonly(o, "offset")
		off := jvec(o)
		return func(r *decorRegion, p [3]int32) bool { return r.inBuildHeight(p[1] + off[1]) }
	case "matching_block_tag":
		jonly(o, "tag", "offset")
		tag := registry.BlockTagOf(registry.Qualify(o["tag"].(string)))
		return at(func(s uint16) bool { return registry.BlockOf(s).InTag(tag) })
	case "matching_blocks":
		jonly(o, "blocks", "offset")
		names := jstrings(o["blocks"])
		for i, name := range names {
			names[i] = registry.Qualify(name)
		}
		set := blocksNamed(names...)
		return at(func(s uint16) bool { return set[registry.BlockOf(s)] })
	case "matching_fluids":
		jonly(o, "fluids", "offset")
		var names []string
		for _, name := range jstrings(o["fluids"]) {
			names = append(names, fluidEntry(registry.Qualify(strings.TrimPrefix(name, "#")), strings.HasPrefix(name, "#"))...)
		}
		return at(func(s uint16) bool { return slices.Contains(names, fluidName(s)) })
	case "matching_biomes":
		jonly(o, "biomes")
		var names []string
		for _, name := range jstrings(o["biomes"]) {
			if tag, ok := strings.CutPrefix(name, "#"); ok {
				members, _ := registry.BiomeTagMembers(registry.Qualify(tag))
				names = append(names, members...)
			} else {
				names = append(names, registry.Qualify(name))
			}
		}
		return func(r *decorRegion, p [3]int32) bool {
			return slices.Contains(names, r.biomeOf(p[0], p[1], p[2]).Name())
		}
	case "height_range":
		jonly(o, "min_inclusive", "max_inclusive")
		low, high := compileAnchor(o["min_inclusive"]), compileAnchor(o["max_inclusive"])
		return func(r *decorRegion, p [3]int32) bool {
			return p[1] >= low(r.minY, r.height) && p[1] <= high(r.minY, r.height)
		}
	case "unobstructed":
		jonly(o, "offset")
		return func(r *decorRegion, p [3]int32) bool {
			return r.obstructed == nil || !r.obstructed(p[0], p[1], p[2])
		}
	case "solid":
		jonly(o, "offset")
		return at(registry.IsSolid)
	case "replaceable":
		jonly(o, "offset")
		return at(func(s uint16) bool { return registry.BlockOf(s).IsReplaceable() })
	case "has_sturdy_face":
		jonly(o, "offset", "direction")
		d, off := dirIndex(o["direction"].(string)), jvec(o)
		return func(r *decorRegion, p [3]int32) bool {
			return registry.FaceSturdy(r.get(p[0]+off[0], p[1]+off[1], p[2]+off[2]), d, registry.SupportFull)
		}
	case "would_survive":
		jonly(o, "offset", "state")
		st, off := compileBlockState(o["state"]), jvec(o)
		return func(r *decorRegion, p [3]int32) bool {
			return placementSurvives(r, st, p[0]+off[0], p[1]+off[1], p[2]+off[2])
		}
	case "volume_match":
		jonly(o, "min", "max", "match")
		lo, hi := predicateOffset(o, "min"), predicateOffset(o, "max")
		for i := range lo {
			if lo[i] > hi[i] {
				modelFail("min bound cannot be larger than max bound")
			}
		}
		match := compilePred(o["match"])
		return func(r *decorRegion, p [3]int32) bool {
			for x := lo[0]; x <= hi[0]; x++ {
				for z := lo[2]; z <= hi[2]; z++ {
					for y := lo[1]; y <= hi[1]; y++ {
						if !match(r, [3]int32{p[0] + x, p[1] + y, p[2] + z}) {
							return false
						}
					}
				}
			}
			return true
		}
	case "not":
		jonly(o, "predicate")
		inner := compilePred(o["predicate"])
		return func(r *decorRegion, p [3]int32) bool { return !inner(r, p) }
	case "all_of", "any_of":
		jonly(o, "predicates")
		var list []blockPred
		for _, x := range o["predicates"].([]any) {
			list = append(list, compilePred(x))
		}
		all := jtype(o) == "all_of"
		return func(r *decorRegion, p [3]int32) bool {
			for _, f := range list {
				if f(r, p) != all {
					return !all
				}
			}
			return all
		}
	}
	modelFail("unhandled block predicate %q", jtype(o))
	return nil
}

func fluidEntry(name string, tag bool) []string {
	if !tag {
		return []string{name}
	}
	switch name {
	case registry.BlockWater.Name():
		return []string{"minecraft:water", "minecraft:flowing_water"}
	case registry.BlockLava.Name():
		return []string{"minecraft:lava", "minecraft:flowing_lava"}
	}
	return nil
}

func fluidName(s uint16) string {
	fs := fluidHolding(s)
	switch {
	case fs.kind == fluidNone:
		return "minecraft:empty"
	case fs.kind == fluidWater && fs.isSource():
		return "minecraft:water"
	case fs.kind == fluidWater:
		return "minecraft:flowing_water"
	case fs.isSource():
		return "minecraft:lava"
	}
	return "minecraft:flowing_lava"
}

type heightmapKind uint8

const (
	hmWorldSurfaceWG heightmapKind = iota
	hmOceanFloorWG
	hmWorldSurface
	hmOceanFloor
	hmMotionBlocking
	hmMotionBlockingNoLeaves
)

var heightmapKinds = map[string]heightmapKind{
	"WORLD_SURFACE_WG": hmWorldSurfaceWG, "OCEAN_FLOOR_WG": hmOceanFloorWG,
	"WORLD_SURFACE": hmWorldSurface, "OCEAN_FLOOR": hmOceanFloor,
	"MOTION_BLOCKING": hmMotionBlocking, "MOTION_BLOCKING_NO_LEAVES": hmMotionBlockingNoLeaves,
}

var oceanFloorByState = func() (m [65536]bool) {
	for s := range m {
		m[s] = heightmapSolid(uint16(s))
	}
	return m
}()

func (r *decorRegion) heightOf(kind heightmapKind, x, z int32) int32 {
	switch kind {
	case hmWorldSurfaceWG, hmOceanFloorWG:
		return r.wgHeight(kind, x, z)
	case hmWorldSurface:
		return r.scanDown(x, z, func(s uint16) bool { return !r.src.isAir(s) })
	case hmOceanFloor:
		return r.scanDown(x, z, func(s uint16) bool { return oceanFloorByState[s] })
	case hmMotionBlocking:
		return r.scanDown(x, z, func(s uint16) bool { return motionBlockingByState[s] })
	default:
		return r.scanDown(x, z, func(s uint16) bool { return noLeavesBlockingByState[s] })
	}
}

func compileMods(list []any, biomes uint64, top bool) []placementMod {
	mods := make([]placementMod, len(list))
	for i, x := range list {
		mods[i] = compileMod(jobjOf(x), biomes, top)
	}
	return mods
}

func compileAnchor(v any) func(minY, height int32) int32 {
	o := jobjOf(v)
	for k, x := range o {
		value := jint(x)
		switch k {
		case "absolute":
			return func(_, _ int32) int32 { return value }
		case "above_bottom":
			return func(minY, _ int32) int32 { return minY + value }
		case "below_top":
			return func(minY, height int32) int32 { return minY + height - 1 - value }
		}
	}
	modelFail("unhandled vertical anchor %v", o)
	return nil
}

type heightSampler func(r *decorRegion, minY, height int32) int32

func compileHeight(v any) heightSampler {
	h := jobjOf(v)
	if !h.has("type") {
		anchor := compileAnchor(h)
		return func(_ *decorRegion, minY, height int32) int32 { return anchor(minY, height) }
	}
	switch jtype(h) {
	case "constant":
		jonly(h, "value")
		anchor := compileAnchor(h["value"])
		return func(_ *decorRegion, minY, height int32) int32 { return anchor(minY, height) }
	case "uniform":
		jonly(h, "min_inclusive", "max_inclusive")
		low, high := compileAnchor(h["min_inclusive"]), compileAnchor(h["max_inclusive"])
		return func(r *decorRegion, minY, height int32) int32 {
			lo, hi := low(minY, height), high(minY, height)
			if lo > hi {
				return lo
			}
			return r.rng.NextIntN(hi-lo+1) + lo
		}
	case "trapezoid":
		jonly(h, "min_inclusive", "max_inclusive", "plateau")
		low, high := compileAnchor(h["min_inclusive"]), compileAnchor(h["max_inclusive"])
		plateau := h.integerOr("plateau", 0)
		return func(r *decorRegion, minY, height int32) int32 {
			lo, hi := low(minY, height), high(minY, height)
			if lo > hi {
				return lo
			}
			rg := hi - lo
			if plateau >= rg {
				return r.rng.NextIntN(rg+1) + lo
			}
			start := (rg - plateau) / 2
			return lo + r.rng.NextIntN(rg-start+1) + r.rng.NextIntN(start+1)
		}
	case "biased_to_bottom", "very_biased_to_bottom":
		jonly(h, "min_inclusive", "max_inclusive", "inner")
		low, high := compileAnchor(h["min_inclusive"]), compileAnchor(h["max_inclusive"])
		inner := h.integerOr("inner", 1)
		if inner < 1 {
			modelFail("%s: inner must be at least 1", jtype(h))
		}
		very := jtype(h) == "very_biased_to_bottom"
		between := func(r *decorRegion, a, b int32) int32 {
			if a >= b {
				return a
			}
			return r.rng.NextIntN(b-a+1) + a
		}
		return func(r *decorRegion, minY, height int32) int32 {
			lo, hi := low(minY, height), high(minY, height)
			if hi-lo-inner+1 <= 0 {
				return lo
			}
			if very {
				upper := between(r, lo+inner, hi)
				biased := between(r, lo, upper-1)
				return between(r, lo, biased-1+inner)
			}
			limit := r.rng.NextIntN(hi - lo - inner + 1)
			return r.rng.NextIntN(limit+inner) + lo
		}
	case "weighted_list":
		jonly(h, "distribution")
		var provs []heightSampler
		var weights []int32
		for _, e := range h.arr("distribution") {
			e := jobjOf(e)
			provs = append(provs, compileHeight(e["data"]))
			weights = append(weights, jint(e["weight"]))
		}
		checkProviderWeights(weights, "height provider")
		return func(r *decorRegion, minY, height int32) int32 {
			return provs[pickWeighted(r.rng, weights)](r, minY, height)
		}
	}
	modelFail("unhandled height provider %q", jtype(h))
	return nil
}

func compileMod(o jobj, biomes uint64, top bool) placementMod {
	switch jtype(o) {
	case "count":
		jonly(o, "count")
		n := compileInt(o["count"])
		return func(r *decorRegion, p [3]int32, next walkNext) {
			for range n(r.rng) {
				next.call(p)
			}
		}
	case "in_square":
		jonly(o)
		return inSquareMod
	case "biome":
		jonly(o)
		if !top {
			modelFail("biome filter in a nested placed feature")
		}
		if biomes == 0 {
			return func(_ *decorRegion, p [3]int32, next walkNext) { next.call(p) }
		}
		return biomeMod(biomes)
	case "surface_water_depth_filter":
		jonly(o, "max_water_depth")
		maxDepth := jint(o["max_water_depth"])
		return func(r *decorRegion, p [3]int32, next walkNext) {
			if r.heightOf(hmWorldSurface, p[0], p[2])-r.heightOf(hmOceanFloor, p[0], p[2]) <= maxDepth {
				next.call(p)
			}
		}
	case "rarity_filter":
		jonly(o, "chance")
		return rarityMod(jint(o["chance"]))
	case "random_chance":
		jonly(o, "chance")
		chance := float32(jfloat(o["chance"]))
		return func(r *decorRegion, p [3]int32, next walkNext) {
			if r.rng.NextFloat() < chance {
				next.call(p)
			}
		}
	case "heightmap":
		jonly(o, "heightmap")
		kind, ok := heightmapKinds[o["heightmap"].(string)]
		if !ok {
			modelFail("unknown heightmap %v", o["heightmap"])
		}
		return func(r *decorRegion, p [3]int32, next walkNext) {
			if y := r.heightOf(kind, p[0], p[2]); y > r.minY {
				next.call([3]int32{p[0], y, p[2]})
			}
		}
	case "surface_relative_threshold_filter":
		jonly(o, "heightmap", "min_inclusive", "max_inclusive")
		kind, ok := heightmapKinds[o.str("heightmap")]
		if !ok {
			modelFail("unknown heightmap %v", o["heightmap"])
		}
		lo, hi := o.integerOr("min_inclusive", math.MinInt32), o.integerOr("max_inclusive", math.MaxInt32)
		return func(r *decorRegion, p [3]int32, next walkNext) {
			h, y := int64(r.heightOf(kind, p[0], p[2])), int64(p[1])
			if h+int64(lo) <= y && y <= h+int64(hi) {
				next.call(p)
			}
		}
	case "height_range":
		jonly(o, "height")
		sample := compileHeight(o["height"])
		return func(r *decorRegion, p [3]int32, next walkNext) {
			minY, height := r.minY, r.height
			if g, ok := r.src.(*OverworldGenerator); ok {
				minY = max(minY, g.minY())
			}
			if r.g != nil {
				height = min(height, netherTop)
			}
			next.call([3]int32{p[0], sample(r, minY, height), p[2]})
		}
	case "fixed_placement":
		jonly(o, "positions")
		var positions [][3]int32
		for _, v := range o.arr("positions") {
			c, ok := v.([]any)
			if !ok || len(c) != 3 {
				modelFail("fixed_placement position %v is not [x, y, z]", v)
			}
			positions = append(positions, [3]int32{jint(c[0]), jint(c[1]), jint(c[2])})
		}
		return func(_ *decorRegion, p [3]int32, next walkNext) {
			for _, q := range positions {
				if q[0]>>4 == p[0]>>4 && q[2]>>4 == p[2]>>4 {
					next.call(q)
				}
			}
		}
	case "count_on_every_layer":
		jonly(o, "count")
		return countOnEveryLayerMod(o.integer("count"))
	case "offset":
		jonly(o, "x", "y", "z")
		x, y, z := compileInt(o["x"]), compileInt(o["y"]), compileInt(o["z"])
		return func(r *decorRegion, p [3]int32, next walkNext) {
			next.call([3]int32{p[0] + x(r.rng), p[1] + y(r.rng), p[2] + z(r.rng)})
		}
	case "cuboid":
		jonly(o, "xz_size", "y_size", "include_edges", "include_interior")
		xz, ySize := compileInt(o["xz_size"]), compileInt(o["y_size"])
		edges, interior := o.flagOr("include_edges", true), o.flagOr("include_interior", true)
		return func(r *decorRegion, p [3]int32, next walkNext) {
			height := ySize(r.rng)
			width := xz(r.rng)
			length := xz(r.rng)
			for x := int32(0); x <= width; x++ {
				for y := int32(0); y <= height; y++ {
					for z := int32(0); z <= length; z++ {
						xe, ye, ze := x == 0 || x == width, y == 0 || y == height, z == 0 || z == length
						if edges || (!xe || !ye) && (!ze || !ye) && (!xe || !ze) {
							if interior || xe || ye || ze {
								next.call([3]int32{p[0] + x, p[1] + y, p[2] + z})
							}
						}
					}
				}
			}
		}
	case "random_offset":
		jonly(o, "xz_spread", "y_spread")
		xz, y := compileInt(o["xz_spread"]), compileInt(o["y_spread"])
		return func(r *decorRegion, p [3]int32, next walkNext) {
			x := p[0] + xz(r.rng)
			yy := p[1] + y(r.rng)
			next.call([3]int32{x, yy, p[2] + xz(r.rng)})
		}
	case "block_predicate_filter":
		jonly(o, "predicate")
		pred := compilePred(o["predicate"])
		return func(r *decorRegion, p [3]int32, next walkNext) {
			if pred(r, p) {
				next.call(p)
			}
		}
	case "noise_threshold_count":
		jonly(o, "noise_level", "below_noise", "above_noise")
		level, below, above := o["noise_level"].(float64), jint(o["below_noise"]), jint(o["above_noise"])
		return func(_ *decorRegion, p [3]int32, next walkNext) {
			n := above
			if float64(biomeInfoNoise.Get2D(float64(p[0])/200, float64(p[2])/200)) < level {
				n = below
			}
			for range n {
				next.call(p)
			}
		}
	case "noise_based_count":
		jonly(o, "noise_to_count_ratio", "noise_factor", "noise_offset")
		ratio, factor := jint(o["noise_to_count_ratio"]), o["noise_factor"].(float64)
		offset, _ := o["noise_offset"].(float64)
		return func(_ *decorRegion, p [3]int32, next walkNext) {
			n := int32(math.Ceil((float64(biomeInfoNoise.Get2D(float64(p[0])/factor, float64(p[2])/factor)) + offset) * float64(ratio)))
			for range n {
				next.call(p)
			}
		}
	case "environment_scan":
		return compileScan(o)
	case "randomly_selected":
		jonly(o, "placements")
		mods := compileMods(o.arr("placements"), biomes, top)
		if len(mods) == 0 {
			modelFail("randomly_selected with no placements")
		}
		return func(r *decorRegion, p [3]int32, next walkNext) {
			mods[r.rng.NextIntN(int32(len(mods)))](r, p, next)
		}
	}
	modelFail("unhandled placement modifier %q", jtype(o))
	return nil
}

func compileScan(o jobj) placementMod {
	jonly(o, "direction_of_search", "target_condition", "allowed_search_condition", "max_steps")
	dir := dirDelta[dirIndex(o["direction_of_search"].(string))][1]
	target, steps := compilePred(o["target_condition"]), int(jint(o["max_steps"]))
	allowed := blockPred(func(*decorRegion, [3]int32) bool { return true })
	if a, ok := o["allowed_search_condition"]; ok {
		allowed = compilePred(a)
	}
	return func(r *decorRegion, p [3]int32, next walkNext) {
		if !allowed(r, p) {
			return
		}
		for range steps {
			if target(r, p) {
				next.call(p)
				return
			}
			p[1] += dir
			if p[1] < r.minY || p[1] >= r.minY+r.height {
				return
			}
			if !allowed(r, p) {
				break
			}
		}
		if target(r, p) {
			next.call(p)
		}
	}
}

func compilePlaced(doc jobj, biomes uint64, top bool) ([]placementMod, featureFn) {
	if name, ok := doc["feature"].(string); ok {
		return compileMods(doc.arr("placement"), biomes, top), compileConfigured(registry.Qualify(name))
	}
	return compileMods(doc.arr("placement"), biomes, top), compileFeature(doc.obj("feature"))
}

func nestedPlaced(doc jobj) featureFn {
	mods, feature := compilePlaced(doc, 0, false)
	return func(r *decorRegion, p [3]int32) bool {
		placed := false
		r.walk(mods, p, func(r *decorRegion, q [3]int32) {
			if feature(r, q) {
				placed = true
			}
		})
		return placed
	}
}

func placedRef(v any) featureFn {
	if name, ok := v.(string); ok {
		f := treePlaced(registry.Qualify(name), 0)
		return func(r *decorRegion, p [3]int32) bool { return f.run(r, p) }
	}
	return nestedPlaced(jobjOf(v))
}

func compileJSONPlaced(f terrain.OverworldFeature) (overworldPlaced, bool) {
	data := levelgen.PlacedFeatureJSON(f.Name)
	if data == "" {
		return overworldPlaced{}, false
	}
	var doc jobj
	if err := json.Unmarshal([]byte(data), &doc); err != nil {
		modelFail("%s: %v", f.Name, err)
	}
	mods, feature := compilePlaced(doc, f.Biomes, true)
	return overworldPlaced{
		feature: f,
		mods:    mods,
		place:   func(r *decorRegion, p [3]int32) { feature(r, p) },
	}, true
}
