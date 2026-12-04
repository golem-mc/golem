package entity

import (
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

var leavesBlocks = registry.BlockTagOf(registry.TagLeaves)

var infestedBlocks = registry.BlocksOf(rules.IsInfestedBlock)

var railBlocks = registry.BlockTagOf("minecraft:rails")

var visuallyEmptyBlocks = registry.BlocksOf(func(b registry.Block) bool {
	switch b.Type() {
	case registry.BlockTypeTransparent, registry.BlockTypeStainedGlass, registry.BlockTypeTintedGlass,
		registry.BlockTypeWaterloggedTransparent, registry.BlockTypeWeatheringCopperGrate, registry.BlockTypePowderSnow:
		return true
	}
	return b.InGroup(registry.GroupBars)
})
