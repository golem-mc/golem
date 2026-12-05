package rules

import "github.com/golem-mc/golem/registry"

func blockNamed(name string) registry.Block {
	b, ok := registry.BlockByName(name)
	if !ok {
		panic("no block " + name)
	}
	return b
}
