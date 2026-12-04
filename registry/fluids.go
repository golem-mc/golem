package registry

import "strings"

// FluidStates marks, by block state ID, the states the chunk section "fluid count" field counts: every state of minecraft:water and minecraft:lava, plus every state of any block whose waterlogged property is true.
var FluidStates = func() *[1 << 16]bool {
	m := new([1 << 16]bool)
	for name, states := range AllStates {
		fluid := name == "minecraft:water" || name == "minecraft:lava"
		for _, s := range states {
			if fluid || strings.Contains(s.Props, "waterlogged=true") {
				m[s.ID] = true
			}
		}
	}
	return m
}()
