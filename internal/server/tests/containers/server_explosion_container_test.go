package containers

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/world"
)

func itemTotal(srv *server.Server, name string, id int32, slots []protocol.ItemStack) int32 {
	var n int32
	for _, s := range slots {
		if s.ItemID == id {
			n += s.Count
		}
	}
	for _, it := range srv.ItemsInDimension(world.DimensionName) {
		if it.Item == name {
			n += it.Count
		}
	}
	return n
}
