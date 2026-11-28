package commands

import (
	"fmt"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: Entity.teleport stops the riding before the move
func TestTeleportTakesMobOutOfBoatOrMinecart(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"oak_boat", "minecart"} {
		for _, across := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/across=%v", kind, across), func(t *testing.T) {
				t.Parallel()
				srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Teleporter", servertest.OpsListing(t, "Teleporter"))
				servertest.HoldTicks(t, srv)
				c.Settle()
				c.ChatCommand(fmt.Sprintf(`summon %s 3.5 64 3.5 {NoGravity:1b,Passengers:[{id:"minecraft:pig",NoAI:1b}]}`, kind))
				byType := make(map[int32]int32)
				c.SettleAndCollect(func(id int32, data []byte) {
					if id == protocol.IDPlaySpawnEntity {
						r := protocol.NewReader(data)
						body := r.ReadVarInt()
						r.ReadUUID()
						byType[r.ReadVarInt()] = body
					}
				})
				vehicleType, _ := registry.EntityTypeID("minecraft:" + kind)
				vehicle, pig := byType[vehicleType], byType[protocol.EntityTypePig]
				if vehicle == 0 || pig == 0 {
					t.Fatalf("spawned types = %v", byType)
				}
				passengers := srv.BoatPassengerIDs
				if kind == "minecart" {
					passengers = srv.MinecartPassengerIDs
				}
				if got := passengers(vehicle); !slices.Equal(got, []int32{pig}) {
					t.Fatalf("passengers before = %v, want [%d]", got, pig)
				}
				if across {
					c.ChatCommand(`execute as @e[type=pig] in minecraft:the_nether run tp @s 0 100 0`)
				} else {
					c.ChatCommand(`tp @e[type=pig] 40.5 70 40.5`)
				}
				c.Settle()
				servertest.RunTicks(t, srv, 2)
				c.Settle()
				if got := passengers(vehicle); len(got) != 0 {
					t.Errorf("vehicle passengers after = %v, want none", got)
				}
				if !across {
					x, y, z, ok := srv.MobPos(pig)
					if !ok || x != 40.5 || y != 70 || z != 40.5 {
						t.Errorf("pig at (%g, %g, %g) ok=%v, want 40.5 70 40.5", x, y, z, ok)
					}
				}
			})
		}
	}
}

// A teleported mob that was not riding gets no boarding cooldown, so a
// rolling cart still takes it aboard.
// vanilla: Entity.removeVehicle
func TestTeleportKeepsFreeMobBoardable(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Teleporter", servertest.OpsListing(t, "Teleporter"))
	servertest.HoldTicks(t, srv)
	c.Settle()
	servertest.CartRails(t, srv, 2, 14)
	cart := srv.SpawnMinecart(2.7, 64.0625, 1.5)
	pig := srv.SpawnMob("minecraft:pig", 30.5, 64, 30.5)
	c.ChatCommand(`tp @e[type=pig] 6.5 64 1.5`)
	c.Settle()
	servertest.RunTicks(t, srv, 2)
	c.Settle()
	srv.SetMinecartMotion(cart, 0.4, 0, 0)
	for range 20 {
		srv.TickMinecarts(1)
		if slices.Contains(srv.MinecartPassengerIDs(cart), pig) {
			return
		}
	}
	t.Fatalf("cart passengers %v, want the teleported pig %d taken aboard", srv.MinecartPassengerIDs(cart), pig)
}
