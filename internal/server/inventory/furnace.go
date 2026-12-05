package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func IsCookingFuel(stack protocol.ItemStack) bool { return registry.HasCookingFuel(stack) }

func recipeKind(kind Kind) string {
	switch kind {
	case KindBlastFurnace:
		return "minecraft:blast_furnace"
	case KindSmoker:
		return "minecraft:smoker"
	}
	return "minecraft:furnace"
}
