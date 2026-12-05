package rules

import (
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

type TemplateWater struct {
	sources map[[3]int32]bool
	pending [][3]int32
}

func (f *TemplateWater) Placed(pos [3]int32, state, old uint16, waterlog func([3]int32)) {
	if blocklogic.FluidOf(state).IsSource() {
		if f.sources == nil {
			f.sources = make(map[[3]int32]bool)
		}
		f.sources[pos] = true
		return
	}
	if !registry.StateHas(state, registry.PropWaterlogged) {
		return
	}
	fluid := blocklogic.FluidOf(old)
	if !fluid.IsSource() {
		f.pending = append(f.pending, pos)
	} else if fluid.Kind == blocklogic.FluidWater {
		waterlog(pos)
	}
}

func (f *TemplateWater) Fill(w BlockReader, waterlog func([3]int32)) {

	order := [5][3]int32{{0, 1, 0}, {0, 0, -1}, {1, 0, 0}, {0, 0, 1}, {-1, 0, 0}}
	for filled := true; filled && len(f.pending) > 0; {
		filled = false
		kept := f.pending[:0]
		for _, pos := range f.pending {
			fluid := blocklogic.FluidOf(w.BlockAt(pos[0], pos[1], pos[2]))
			for _, d := range order {
				if fluid.IsSource() {
					break
				}
				n := [3]int32{pos[0] + d[0], pos[1] + d[1], pos[2] + d[2]}
				if !f.sources[n] {
					fluid = blocklogic.FluidOf(w.BlockAt(n[0], n[1], n[2]))
				}
			}
			if !fluid.IsSource() {
				kept = append(kept, pos)
				continue
			}
			if fluid.Kind == blocklogic.FluidWater {
				waterlog(pos)
			}
			filled = true
		}
		f.pending = kept
	}
}

func IsLavaSource(state uint16) bool {
	f := blocklogic.FluidOf(state)
	return f.Kind == blocklogic.FluidLava && f.IsSource()
}
