package rules

import "github.com/golem-mc/golem/registry"

var (
	obsidianState = registry.MustState("minecraft:obsidian", nil)
	bedrockState  = registry.MustState("minecraft:bedrock", nil)
)

func EndCrystalBase(state uint16) bool {
	return state == obsidianState || state == bedrockState
}
