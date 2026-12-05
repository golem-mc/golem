package redstone

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestLoadedObserverTicksOrderAcrossChunkLoadOrders(t *testing.T) {
	lampLit, _ := registry.WithBool(registry.BlockRedstoneLamp.DefaultState(), registry.PropLit, true)
	tickTag := func(id string, x, y, z, delay int32) nbt.Tag {
		return nbt.Compound{
			"i": nbt.String(id),
			"x": nbt.Int(x), "y": nbt.Int(y), "z": nbt.Int(z),
			"t": nbt.Int(delay), "p": nbt.Int(0),
		}
	}
	setBlockTicks := func(t *testing.T, level string, pos world.ChunkPos, items ...nbt.Tag) {
		t.Helper()
		path := servertest.ChunkRegionPath(level, pos)
		root := servertest.ReadBlockChunkNBT(t, path, pos)
		root["block_ticks"] = nbt.List{Elem: nbt.TypeCompound, Items: items}
		rec := servertest.ZlibChunkRecord(t, root)
		servertest.EditChunkRecord(t, path, pos, func([]byte) []byte { return rec })
	}

	for _, tc := range []struct {
		name string
		tp   string
	}{
		{"chunk 0 loads first", ""},
		{"chunk 1 loads first", "tp Keeper 24 65 8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.BlockTestConfig()
			cfg.LevelName = t.TempDir()
			cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
			freeze := func(s *server.Server) { servertest.FreezeUntilHeld(t, s) }

			srv, c := servertest.Join(t, cfg, "Keeper", servertest.OpsListing(t, "Keeper"), freeze)
			servertest.HoldTicks(t, srv)
			servertest.Setblock(t, c, 14, 65, 5, "redstone_lamp")
			servertest.Setblock(t, c, 15, 65, 7, "redstone_lamp")
			servertest.Setblock(t, c, 15, 65, 5, "observer[facing=east] strict")
			servertest.Setblock(t, c, 16, 65, 7, "observer[facing=east] strict")
			if tc.tp != "" {
				c.ChatCommand(tc.tp)
				servertest.AwaitSystemChatSaying(t, c, "commands.teleport.success.location.single")
			}
			c.Conn.Close()
			srv.Shutdown()

			setBlockTicks(t, cfg.LevelName, world.ChunkPos{X: 0, Z: 0},
				tickTag("minecraft:observer", 15, 65, 5, 2),
				tickTag("minecraft:stone", 14, 64, 5, 2),
				tickTag("minecraft:stone", 13, 64, 5, 2),
			)
			setBlockTicks(t, cfg.LevelName, world.ChunkPos{X: 1, Z: 0},
				tickTag("minecraft:observer", 16, 65, 7, 2),
			)

			restarted := *cfg
			back, again := servertest.Join(t, &restarted, "Keeper", servertest.OpsListing(t, "Keeper"), freeze)
			servertest.HoldTicks(t, back)
			servertest.RunTicks(t, back, 2)

			var litOrder [][3]int32
			again.ReadTicks(back, 0, func(id int32, data []byte) bool {
				for _, ch := range servertest.BlockChangesIn(t, id, data) {
					if ch.State == lampLit {
						litOrder = append(litOrder, [3]int32{ch.X, ch.Y, ch.Z})
					}
				}
				return false
			})
			want := [][3]int32{{14, 65, 5}, {15, 65, 7}}
			if !slices.Equal(litOrder, want) {
				t.Fatalf("powered lamp update order = %v, want %v", litOrder, want)
			}
		})
	}
}
