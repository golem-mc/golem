package mobs

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

func TestAMobTiedToAFenceIsStillTiedAfterItsChunkReloads(t *testing.T) {
	for _, tc := range []struct {
		name   string
		kind   string
		tie    func(t *testing.T, srv *server.Server, c *servertest.Client)
		count  func(srv *server.Server) int
		ids    func(srv *server.Server) []int32
		holder func(srv *server.Server, id int32) int32
	}{
		{"a cow", "minecraft:cow",
			func(t *testing.T, srv *server.Server, c *servertest.Client) { leashedCowOnAKnot(t, srv, c, 6) },
			(*server.Server).MobCount,
			func(srv *server.Server) []int32 { return srv.MobIDsOfKind("minecraft:cow") },
			func(srv *server.Server, id int32) int32 { holder, _ := srv.MobLeashHolder(id); return holder }},
		{"a boat", "minecraft:oak_boat",
			func(t *testing.T, srv *server.Server, c *servertest.Client) { boatOnAKnot(t, srv, c) },
			(*server.Server).BoatCount,
			(*server.Server).BoatIDs,
			func(srv *server.Server, id int32) int32 { holder, _ := srv.BoatLeashHolder(id); return holder }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.MobTestConfig()
			cfg.LevelName = t.TempDir()
			srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Herder"))
			c := connect().Join("Herder")
			c.MoveToGround(2.5, 64, 5.5, true)
			c.Settle()
			tc.tie(t, srv, c)

			c.Disconnect()
			servertest.WaitFor(t, srv, 200, func() bool { return tc.count(srv) == 0 })
			srv.FlushMobs()
			servertest.EntityFileIs(t, cfg.LevelName, world.ChunkPos{X: 0, Z: 0}, tc.kind, func(compound nbt.Compound) {
				if got, _ := nbt.Get[nbt.IntArray](compound, "leash"); !slices.Equal(got, nbt.IntArray{6, 64, 5}) {
					t.Errorf("the saved leash = %v, want the fence's cell [6 64 5]", compound["leash"])
				}
			})

			connect().Join("Herder")
			servertest.WaitFor(t, srv, 200, func() bool {
				ids := tc.ids(srv)
				if len(ids) != 1 {
					return false
				}
				knotID, ok := srv.KnotAt(6, 64, 5)
				return ok && tc.holder(srv, ids[0]) == knotID
			})
		})
	}
}
