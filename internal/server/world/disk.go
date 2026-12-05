package world

import "github.com/golem-mc/golem/registry"

func (r *decorRegion) markAbove(x, y, z int32) {
	for i := int32(1); i <= 2; i++ {
		if r.src.isAir(r.get(x, y+i, z)) {
			return
		}
		ps := r.protoAt(x, z)
		ps.shapes = append(ps.shapes, posKey{x & 15, y + i - r.minY, z & 15})
	}
}

func (r *decorRegion) dropUnsupported(x, y, z int32) {
	state := r.get(x, y, z)
	if pos := [3]int32{x, y, z}; !stateSurvives(r, state, pos) {
		if b := registry.BlockOf(state); b == registry.BlockSugarCane || b == registry.BlockBigDripleafStem {
			r.scheduleTick(x, y, z)
			return
		}
		if registry.BlockOf(state).InTag(registry.TagIDRails) {
			return
		}
		r.set(x, y, z, airState)
	}
}
