package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func dyedStack(t *testing.T, name string, rgb int32) protocol.ItemStack {
	t.Helper()
	stack := servertest.ItemStack(t, name, 1)
	stack.SetDyedColor(rgb)
	return stack
}
