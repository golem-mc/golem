package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

// The dyeing crafting recipes: a shulker box or bundle plus a dye, and
// dyeable armour plus any dyes. vanilla: TransmuteRecipe, DyeRecipe

func dyedStack(t *testing.T, name string, rgb int32) protocol.ItemStack {
	t.Helper()
	stack := servertest.ItemStack(t, name, 1)
	stack.SetDyedColor(rgb)
	return stack
}
