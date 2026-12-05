package movement

import (
	"math"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

func TestBoatsCartsAndTNTBounceOnSlime(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Dropper")
	servertest.HoldTicks(t, srv)
	slime := servertest.BlockState(t, "minecraft:slime_block")
	stone := servertest.BlockState(t, "minecraft:stone")
	for _, x := range []int32{4, 8, 12} {
		srv.SetBlock(x, 63, 20, slime)
	}
	for _, x := range []int32{16, 20} {
		srv.SetBlock(x, 63, 20, stone)
	}

	boat := srv.SpawnBoat(4.5, 68.5, 20.5, "minecraft:oak_boat")
	cart := srv.SpawnMinecart(8.5, 68.5, 20.5)
	srv.SpawnTNT(12.5, 68.5, 20.5, 200)
	srv.SpawnTNT(16.5, 68.5, 20.5, 200)
	stoneBoat := srv.SpawnBoat(20.5, 68.5, 20.5, "minecraft:oak_boat")

	var boatVY, cartVY float64
	var boatTold, cartTold bool
	var boatMoves, cartMoves [2]bool
	boatSince, cartSince := -1, -1
	var tntLanded, tntBounced, stoneTNTLanded, stoneTNTBounced, stoneBoatLanded, stoneUp bool
	moved := func(id int32) func(int32, []byte) bool {
		return func(pid int32, data []byte) bool {
			switch pid {
			case protocol.IDPlayEntityPosition, protocol.IDPlayEntityPositionRot, protocol.IDPlayTeleportEntity:
				return protocol.NewReader(data).ReadVarInt() == id
			}
			return false
		}
	}
	for range 25 {
		var boatMoved, cartMoved bool
		bm, cm := moved(boat), moved(cart)
		c.ReadTicks(srv, 1, func(id int32, data []byte) bool {
			boatMoved = boatMoved || bm(id, data)
			cartMoved = cartMoved || cm(id, data)
			return false
		})
		if boatSince >= 0 && boatSince < 2 {
			boatMoves[boatSince] = boatMoved
			boatSince++
		}
		if cartSince >= 0 && cartSince < 2 {
			cartMoves[cartSince] = cartMoved
			cartSince++
		}
		if _, vy, _, _ := srv.BoatVelocity(boat); vy > 0 && boatVY == 0 {
			boatVY, boatSince = vy, 0
			boatMoves[0] = boatMoved
			boatSince = 1
		}
		if vy, _ := srv.MinecartVelocityY(cart); vy > 0 && cartVY == 0 {
			cartVY, cartSince = vy, 0
			cartMoves[0] = cartMoved
			cartSince = 1
		}
		for _, tnt := range srv.TNTsInDimension(world.DimensionName) {
			switch tnt.X {
			case 12.5:
				tntLanded = tntLanded || tnt.Y == 64
				tntBounced = tntBounced || (tnt.Y == 64 && tnt.VY < -0.01)
			case 16.5:
				stoneTNTLanded = stoneTNTLanded || tnt.Y == 64
				stoneTNTBounced = stoneTNTBounced || (tnt.Y == 64 && tnt.VY != 0)
			}
		}
		if _, vy, _, _ := srv.BoatVelocity(stoneBoat); vy > 0 {
			stoneUp = true
		} else if !stoneBoatLanded && vy == 0 {
			stoneBoatLanded = true
		}
		if boatSince == 2 && cartSince == 2 && tntLanded && stoneTNTLanded && stoneBoatLanded {
			break
		}
	}
	boatTold, cartTold = boatMoves[0] || boatMoves[1], cartMoves[0] || cartMoves[1]
	if math.Abs(boatVY-0.496000007390976) > 1e-9 {
		t.Errorf("boat landing VY = %v, want 0.496000007390976", boatVY)
	}
	if math.Abs(cartVY-0.37811525639048) > 1e-9 {
		t.Errorf("cart landing VY = %v, want 0.37811525639048", cartVY)
	}
	if !boatTold {
		t.Error("the boat's landing bounce was not told to its watcher that tick")
	}
	if !cartTold {
		t.Error("the minecart's landing bounce was not told to its watcher that tick")
	}
	if !tntLanded || !stoneTNTLanded || !stoneBoatLanded {
		t.Fatalf("a body never landed: slime TNT %v, stone TNT %v, stone boat %v", tntLanded, stoneTNTLanded, stoneBoatLanded)
	}
	if !tntBounced {
		t.Error("the primed TNT kept no bounce velocity on the slime")
	}
	if stoneTNTBounced {
		t.Error("the TNT on stone kept a vertical velocity")
	}
	if stoneUp {
		t.Error("the boat rose off stone")
	}
}

func TestRestingBoatOnSlimeDoesNotBounce(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Rester")
	servertest.HoldTicks(t, srv)
	srv.SetBlock(4, 63, 20, servertest.BlockState(t, "minecraft:slime_block"))
	boat := srv.SpawnBoat(4.5, 64, 20.5, "minecraft:oak_boat")
	for range 3 {
		servertest.RunTicks(t, srv, 1)
		if _, vy, _, _ := srv.BoatVelocity(boat); vy > 0 {
			t.Fatalf("a boat at rest on slime rose with VY %v", vy)
		}
	}
}

func TestBodyBounceEventsAreDeliveredOnTheLandingTick(t *testing.T) {
	t.Parallel()
	bounces := func(t *testing.T, fuse int, stop int) (landing int, count func(id int32) int, tnt int32, tntUUID uuid.UUID) {
		srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Dropper")
		servertest.HoldTicks(t, srv)
		for _, x := range []int32{4, 8, 12} {
			srv.SetBlock(x, 63, 20, servertest.BlockState(t, "minecraft:slime_block"))
		}
		boat := srv.SpawnBoat(4.5, 68.5, 20.5, "minecraft:oak_boat")
		cart := srv.SpawnMinecart(8.5, 68.5, 20.5)
		tnt = srv.SpawnTNT(12.5, 68.5, 20.5, fuse)
		ids := []int32{boat, cart, tnt}
		tntUUID = srv.BodyUUID(tnt)
		uuids := map[int32]uuid.UUID{}
		for _, id := range ids {
			uuids[id] = srv.BodyUUID(id)
		}
		var mu sync.Mutex
		sources := map[uuid.UUID]int{}
		srv.ObserveGameEventContexts(func(event string, x, y, z float64, ctx rules.GameEventContext) {
			if event == "minecraft:bounce" {
				mu.Lock()
				sources[ctx.Mob]++
				mu.Unlock()
			}
		})
		count = func(id int32) int {
			mu.Lock()
			defer mu.Unlock()
			return sources[uuids[id]]
		}
		up := map[int32]bool{}
		for tick := 1; tick <= 30; tick++ {
			servertest.RunTicks(t, srv, 1)
			if stop > 0 {
				if tick == stop {
					return tick, count, tnt, tntUUID
				}
				continue
			}
			_, bvy, _, _ := srv.BoatVelocity(boat)
			cvy, _ := srv.MinecartVelocityY(cart)
			var tvy float64
			for _, b := range srv.TNTsInDimension(world.DimensionName) {
				if b.ID == tnt && b.Y <= 64 {
					tvy = 1 // landed: the slime turns its velocity downward
				}
			}
			for id, vy := range map[int32]float64{boat: bvy, cart: cvy, tnt: tvy} {
				if vy > 0 && !up[id] {
					up[id] = true
					if count(id) == 0 {
						t.Errorf("the bounce of body %d was not posted with the body as its source on the landing tick %d", id, tick)
					}
				}
			}
			if len(up) == len(ids) {
				return tick, count, tnt, tntUUID
			}
		}
		t.Fatalf("only %d of the bodies bounced", len(up))
		return 0, nil, 0, uuid.Nil
	}
	var landing int
	t.Run("surviving", func(t *testing.T) { landing, _, _, _ = bounces(t, 200, 0) })
	t.Run("expiring", func(t *testing.T) {
		if landing == 0 {
			t.Skip("no landing tick")
		}
		_, count, tnt, _ := bounces(t, landing, landing)
		if count(tnt) == 0 {
			t.Error("the TNT whose fuse ran out as it landed posted no bounce event")
		}
	})
}
