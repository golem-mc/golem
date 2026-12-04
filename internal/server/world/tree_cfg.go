package world

import (
	"github.com/golem-mc/golem/registry"
)

// treePos is a block position, x, y, z.
type treePos = [3]int32

type uniformBounds struct{ lo, hi int32 }

func parseUniformBounds(v any) uniformBounds {
	o := jobjOf(v)
	lo, hi := inclusiveIntBounds(o)
	return uniformBounds{lo, hi}
}

func at(p, off treePos) treePos { return treePos{p[0] + off[0], p[1] + off[1], p[2] + off[2]} }

// blockSetOf reads a HolderSet: one name, a list of names, or a #tag.
func blockSetOf(v any) func(registry.Block) bool {
	if name, ok := v.(string); ok && len(name) > 0 && name[0] == '#' {
		tag := registry.Qualify(name[1:])
		if _, ok := registry.BlockTagMembers(tag); !ok {
			modelFail("unknown block tag %q", tag)
		}
		id := registry.BlockTagOf(tag)
		return func(b registry.Block) bool { return b.InTag(id) }
	}
	set := new([registry.BlockCount]bool)
	for _, n := range jstrings(v) {
		b, ok := registry.BlockByName(registry.Qualify(n))
		if !ok {
			modelFail("unknown block %q", n)
		}
		set[b] = true
	}
	return func(b registry.Block) bool { return set[b] }
}
