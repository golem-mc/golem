package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func StackMiningSpeed(stack protocol.ItemStack, b registry.Block) float32 {
	if stack.Removes(protocol.DataComponentTool) {
		return 1
	}
	tool, ok := stack.ToolOf()
	if !ok {
		return registry.MiningSpeed(stack.ItemID, b)
	}
	for _, rule := range tool.Rules {
		if rule.HasSpeed && toolRuleCovers(rule, b) {
			return rule.Speed
		}
	}
	return tool.DefaultMiningSpeed
}

func StackCorrectForDrops(stack protocol.ItemStack, b registry.Block) bool {
	if stack.Removes(protocol.DataComponentTool) {
		return false
	}
	tool, ok := stack.ToolOf()
	if !ok {
		return registry.CorrectForDrops(stack.ItemID, b)
	}
	for _, rule := range tool.Rules {
		if rule.HasCorrect && toolRuleCovers(rule, b) {
			return rule.Correct
		}
	}
	return false
}

func StackCanDestroyInCreative(stack protocol.ItemStack) bool {
	if stack.Removes(protocol.DataComponentTool) {
		return true
	}
	if tool, ok := stack.ToolOf(); ok {
		return tool.CanDestroyBlocksInCreative
	}
	return registry.CanDestroyBlocksInCreative(stack.ItemID)
}

func StackIsTool(stack protocol.ItemStack) bool {
	if stack.Removes(protocol.DataComponentTool) {
		return false
	}
	if _, ok := stack.ToolOf(); ok {
		return true
	}
	return registry.HasTool(stack.ItemID)
}

func StackDamagePerBlock(stack protocol.ItemStack) int32 {
	if stack.Removes(protocol.DataComponentTool) {
		return 0
	}
	if tool, ok := stack.ToolOf(); ok {
		return tool.DamagePerBlock
	}
	return registry.DamagePerBlock(stack.ItemID)
}

func toolRuleCovers(rule protocol.ToolRule, b registry.Block) bool {
	return blockSetMatchesBlock(rule.Blocks, b)
}
