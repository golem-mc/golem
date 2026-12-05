package entities

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func cartPlayer(t *testing.T, gameMode, name string, count int32) (*server.Server, *servertest.Client, func() *servertest.Client) {
	t.Helper()
	cfg := servertest.BlockTestConfig()
	cfg.GameMode = gameMode
	srv, connect := servertest.Start(t, cfg)
	c := connect().Join(name)
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
	if count > 0 {
		srv.GiveSlot(name, player.HotbarSlot,
			protocol.ItemStack{ItemID: servertest.MustItemID(t, "minecraft:minecart"), Count: count})
	}
	return srv, c, connect
}

func awaitMinecartSpawn(c *servertest.Client) servertest.BoatSpawn {
	c.T.Helper()
	return servertest.AwaitBoatSpawn(c, servertest.CartMinecartType(c.T))
}

func TestALaidMinecartStandsOnTheRailAndIsSpent(t *testing.T) {
	t.Parallel()
	srv, c, _ := cartPlayer(t, "survival", "Layer", 2)
	servertest.CartRails(t, srv, 2, 5)
	c.MoveTo(2.5, 64, 2.9, 0, 60) // south of the line, looking north at it
	c.Settle()

	c.PlaceBlock(2, 64, 1, protocol.FaceTop)
	spawned := awaitMinecartSpawn(c)
	if spawned.EntityID == 0 {
		t.Fatal("minecart spawn ID = 0, want a real entity ID")
	}
	if servertest.Abs64(spawned.X-2.5) > 0.001 || servertest.Abs64(spawned.Z-1.5) > 0.001 {
		t.Errorf("cart spawned at (%v, %v), want the clicked rail's centre (2.5, 1.5)", spawned.X, spawned.Z)
	}
	if got, want := spawned.Y, 64.0625; servertest.Abs64(got-want) > 0.001 {
		t.Errorf("cart spawned at y=%v, want the rail's lane %v", got, want)
	}
	servertest.PollUntil(t, 10*time.Second, func() bool {
		return srv.InventorySlot("Layer", player.HotbarSlot).Count == 1
	})
	if x, _, _, _, ok := srv.MinecartState(spawned.EntityID); !ok || math.Abs(x-2.5) > 0.001 {
		t.Errorf("the laid cart stands at x=%v (found %v), want where the item laid it", x, ok)
	}
}

func TestAPoweredRailShovesARestingCartAlongItsLine(t *testing.T) {
	t.Parallel()
	srv, c, _ := cartPlayer(t, "survival", "Driver", 1)
	servertest.CartRails(t, srv, 2, 14)
	if !srv.SetBlock(1, 64, 1, servertest.MustState(t, "minecraft:stone", nil)) ||
		!srv.SetBlock(2, 64, 1, servertest.MustState(t, "minecraft:powered_rail",
			map[string]string{"shape": "east_west", "powered": "true"})) {
		t.Fatal("the launcher's chunks are not loaded")
	}
	c.MoveTo(2.5, 64, 2.9, 0, 60)
	c.Settle()
	srv.StopTick()

	c.PlaceBlock(2, 64, 1, protocol.FaceTop)
	spawned := awaitMinecartSpawn(c)
	cartID := spawned.EntityID

	srv.TickMinecarts(2)
	x, _, z, _, ok := srv.MinecartState(cartID)
	if !ok {
		t.Fatal("the cart is gone from the world")
	}
	if x <= 2.5 {
		t.Fatalf("two ticks in the cart stands at x=%v, want shoved east of where it was laid", x)
	}
	if servertest.Abs64(z-1.5) > 0.001 {
		t.Errorf("the cart rides at z=%v, want pinned to its lane's z=1.5", z)
	}

	srv.TickMinecarts(200)
	x2, y, _, _, ok := srv.MinecartState(cartID)
	if !ok {
		t.Fatalf("the cart is gone from the world mid-line (last x=%v)", x2)
	}
	if x2 <= x {
		t.Fatalf("the cart stands at x=%v, want further east than the first step's %v", x2, x)
	}
	if x2 > 14.5 {
		t.Fatalf("the cart ran on to x=%v, want the line's end holding it", x2)
	}
	if got, want := y, 64.0625; servertest.Abs64(got-want) > 0.001 {
		t.Errorf("the cart rides the flat line at y=%v, want its lane %v", got, want)
	}
	if !c.ReadTicksSkipping(srv, 100, servertest.BoatSkip, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayEntityPosition, protocol.IDPlayEntityPositionRot:
			r := protocol.NewReader(data)
			if r.ReadVarInt() != cartID {
				return false
			}
			r.ReadVarInt() // properties
			dx := float64(r.ReadI16()) / 4096
			return dx > 0
		}
		return false
	}) {
		t.Error("no movement packet carried the cart east")
	}
}

func TestAMinecartClimbsASlopeOntoTheRaisedLine(t *testing.T) {
	t.Parallel()
	srv, c, _ := cartPlayer(t, "survival", "Climber", 1)
	stone := servertest.MustState(t, "minecraft:stone", nil)
	if !srv.SetBlock(1, 64, 1, stone) {
		t.Fatal("the pusher did not stand")
	}
	for x := int32(2); x <= 4; x++ {
		if !srv.SetBlock(x, 64, 1, servertest.MustState(t, "minecraft:powered_rail",
			map[string]string{"shape": "east_west", "powered": "true"})) {
			t.Fatalf("the launch rail at (%d, 64, 1) did not stand", x)
		}
	}
	for x := int32(5); x <= 6; x++ {
		if !srv.SetBlock(x, 64, 1, servertest.MustState(t, "minecraft:rail",
			map[string]string{"shape": "east_west"})) {
			t.Fatalf("the rail at (%d, 64, 1) did not stand", x)
		}
	}
	if !srv.SetBlock(7, 64, 1, servertest.MustState(t, "minecraft:rail",
		map[string]string{"shape": "ascending_east"})) {
		t.Fatal("the slope did not stand")
	}
	for x := int32(8); x <= 12; x++ {
		if !srv.SetBlock(x, 64, 1, stone) ||
			!srv.SetBlock(x, 65, 1, servertest.MustState(t, "minecraft:rail",
				map[string]string{"shape": "east_west"})) {
			t.Fatalf("the raised line at (%d, 65, 1) did not stand", x)
		}
	}
	c.MoveTo(2.5, 64, 2.9, 0, 60)
	c.Settle()
	srv.StopTick()

	c.PlaceBlock(2, 64, 1, protocol.FaceTop)
	spawned := awaitMinecartSpawn(c)
	cartID := spawned.EntityID

	srv.TickMinecarts(24)
	x, y, _, _, ok := srv.MinecartState(cartID)
	if !ok {
		t.Fatal("the cart is gone from the world")
	}
	if x < 8 || x > 12 {
		t.Fatalf("the cart stands at x=%v, want it up the slope onto the raised line", x)
	}
	if got, want := y, 65.0625; servertest.Abs64(got-want) > 0.001 {
		t.Errorf("the cart climbs to y=%v, want the raised line's lane %v", got, want)
	}
	srv.TickMinecarts(30)
	x2, _, _, _, ok := srv.MinecartState(cartID)
	if !ok {
		t.Fatal("the cart is gone from the world")
	}
	if x2 <= x {
		t.Errorf("the cart stands at x=%v, want the climb's run past %v east", x2, x)
	}
}

func TestAMinecartCarriesItsRiderAlongTheLine(t *testing.T) {
	t.Parallel()
	srv, c, _ := cartPlayer(t, "creative", "Rider", 1)
	stone := servertest.MustState(t, "minecraft:stone", nil)
	if !srv.SetBlock(1, 64, 1, stone) ||
		!srv.SetBlock(2, 64, 1, servertest.MustState(t, "minecraft:powered_rail",
			map[string]string{"shape": "east_west", "powered": "true"})) {
		t.Fatal("the launcher's chunks are not loaded")
	}
	for x := int32(3); x <= 9; x++ {
		if !srv.SetBlock(x, 64, 1, servertest.MustState(t, "minecraft:rail",
			map[string]string{"shape": "east_west"})) {
			t.Fatalf("the rail at (%d, 64, 1) did not stand", x)
		}
	}
	cartID := srv.SpawnMinecart(2.5, 64.0625, 1.5)
	if cartID == 0 {
		t.Fatal("SpawnMinecart came to nothing")
	}
	c.MoveTo(2.5, 64, 2.5, 0, 60)
	c.Settle()
	srv.StopTick()
	c.UseOn(cartID)
	if riders := servertest.AwaitPassengersFor(c, cartID); len(riders) != 1 {
		t.Fatalf("the cart holds %v, want the rider aboard", riders)
	}

	srv.TickMinecarts(2)
	x0, _, _, _, _ := srv.MinecartState(cartID)
	seated := srv.PlayerPosition("Rider")
	if servertest.Abs64(seated.X-x0) > 0.001 {
		t.Errorf("the rider stands at x=%v, want the cart's %v: the seat carries them", seated.X, x0)
	}
	srv.TickMinecarts(6)
	x1, _, _, _, _ := srv.MinecartState(cartID)
	carried := srv.PlayerPosition("Rider")
	if servertest.Abs64(carried.X-x1) > 0.001 {
		t.Errorf("the rider stands at x=%v after the ride, want the cart's %v", carried.X, x1)
	}
	if x1 <= x0 {
		t.Errorf("the ridden cart stands at x=%v, want east of %v", x1, x0)
	}
}

func TestADetectorRailSignalsWhileTheCartCrossesIt(t *testing.T) {
	t.Parallel()
	srv, c, _ := cartPlayer(t, "creative", "Watcher", 1)
	servertest.CartRails(t, srv, 3, 14)
	stone := servertest.MustState(t, "minecraft:stone", nil)
	if !srv.SetBlock(2, 64, 1, stone) ||
		!srv.SetBlock(3, 64, 1, servertest.MustState(t, "minecraft:powered_rail",
			map[string]string{"shape": "east_west", "powered": "true"})) {
		t.Fatal("the launcher's chunks are not loaded")
	}
	if !srv.SetBlock(6, 64, 1, servertest.MustState(t, "minecraft:detector_rail",
		map[string]string{"shape": "east_west", "powered": "false"})) {
		t.Fatal("the detector did not stand")
	}
	if !srv.SetBlock(6, 64, 2, servertest.MustState(t, "minecraft:redstone_lamp", nil)) {
		t.Fatal("the lamp did not stand")
	}
	c.MoveTo(3.5, 64, 2.9, 0, 60)
	c.Settle()

	c.PlaceBlock(3, 64, 1, protocol.FaceTop)
	spawned := awaitMinecartSpawn(c)
	cartID := spawned.EntityID

	pressed, _ := registry.FindState("minecraft:detector_rail",
		map[string]string{"shape": "east_west", "powered": "true"})
	lampOn, _ := registry.FindState("minecraft:redstone_lamp",
		map[string]string{"lit": "true"})
	servertest.WaitForTicks(t, srv, 400, func() bool {
		return srv.BlockAt(6, 64, 1) == pressed && srv.BlockAt(6, 64, 2) == lampOn
	}, "the cart never pressed the detector and lit the lamp")
	servertest.ExpectBlockNamed(t, srv, 6, 64, 2, "minecraft:redstone_lamp",
		map[string]string{"lit": "true"})
	servertest.ExpectBlockNamed(t, srv, 6, 64, 1, "minecraft:detector_rail",
		map[string]string{"powered": "true"})

	lampOff, _ := registry.FindState("minecraft:redstone_lamp",
		map[string]string{"lit": "false"})
	servertest.WaitForTicks(t, srv, 400, func() bool {
		return srv.BlockAt(6, 64, 2) == lampOff
	}, "the detector's press never came down with the lamp")
	servertest.ExpectBlockNamed(t, srv, 6, 64, 1, "minecraft:detector_rail",
		map[string]string{"powered": "false"})
	servertest.ExpectBlockNamed(t, srv, 6, 64, 2, "minecraft:redstone_lamp",
		map[string]string{"lit": "false"})
	if x, _, _, _, ok := srv.MinecartState(cartID); !ok || x < 7.5 {
		t.Errorf("the cart stands at x=%v (found %v), want east past the detector", x, ok)
	}
}

func TestASwordBlowBreaksAMinecartAndDropsItSelf(t *testing.T) {
	t.Parallel()
	srv, c, connect := cartPlayer(t, "survival", "Breaker", 1)
	servertest.CartRails(t, srv, 3, 6)
	cartID := srv.SpawnMinecart(4.5, 64.0625, 1.5)
	if cartID == 0 {
		t.Fatal("SpawnMinecart came to nothing")
	}
	watcher := connect().Join("Watcher")
	watcher.Settle()

	srv.GiveSlot("Breaker", player.HotbarSlot,
		protocol.ItemStack{ItemID: servertest.MustItemID(t, "minecraft:diamond_sword"), Count: 1})
	servertest.AwaitFullSwing(t, srv, "Breaker")
	c.MoveTo(4.5, 64, 2.7, 0, 60)
	c.Settle()
	c.Attack(cartID)

	removed := watcher.ReadTicksSkipping(srv, 100, servertest.BoatSkip, func(id int32, data []byte) bool {
		if id != protocol.IDPlayRemoveEntities {
			return false
		}
		r := protocol.NewReader(data)
		if count := r.ReadVarInt(); count != 1 {
			return false
		}
		return r.ReadVarInt() == cartID
	})
	if !removed {
		t.Error("the broken cart was never removed")
	}
	spawned := servertest.AwaitBoatSpawn(watcher, protocol.EntityTypeItem)
	if servertest.Abs64(spawned.X-4.5) > 0.001 || servertest.Abs64(spawned.Z-1.5) > 0.001 {
		t.Errorf("the drop stands at (%v, %v), want the wreck's column (4.5, 1.5)", spawned.X, spawned.Z)
	}
	if _, _, _, _, ok := srv.MinecartState(cartID); ok {
		t.Error("the wreck is still in the world")
	}
}

func expectItemToss(t *testing.T, got servertest.BoatSpawn) {
	t.Helper()
	if servertest.Abs64(got.Vy-0.2) > 0.01 {
		t.Errorf("drop vy = %v, want 0.2", got.Vy)
	}
	if servertest.Abs64(got.Vx) > 0.101 || servertest.Abs64(got.Vz) > 0.101 {
		t.Errorf("drop sideways velocity (%v, %v), want within 0.1", got.Vx, got.Vz)
	}
	if servertest.Abs64(got.Vx) < 1e-4 && servertest.Abs64(got.Vz) < 1e-4 {
		t.Errorf("drop sideways velocity (%v, %v), want a random nudge", got.Vx, got.Vz)
	}
}

func TestACreativeBlowDiscardsAMinecartWithNoDrop(t *testing.T) {
	t.Parallel()
	srv, c, _ := cartPlayer(t, "creative", "Dropper", 1)
	servertest.CartRails(t, srv, 3, 6)
	cartID := srv.SpawnMinecart(4.5, 64.0625, 1.5)
	if cartID == 0 {
		t.Fatal("SpawnMinecart came to nothing")
	}
	c.MoveTo(4.5, 64, 2.7, 0, 60)
	c.Settle()
	servertest.AwaitFullSwing(t, srv, "Dropper")
	c.Attack(cartID)
	servertest.PollUntil(t, 10*time.Second, func() bool {
		_, _, _, _, ok := srv.MinecartState(cartID)
		return !ok
	})
	if got := srv.ItemCount(); got != 0 {
		t.Errorf("items standing = %d, want none: the creative blow discards with no drop", got)
	}
}

func TestARiderCrossingAPortalTakesTheirCartAlong(t *testing.T) {
	t.Parallel()
	cfg := servertest.CrossingTestConfig(t)
	srv, c := servertest.Join(t, cfg, "Crosser")

	_, portalX, _, _ := servertest.PortalStates(t)
	servertest.BuildFrame(t, srv)
	servertest.Flint(t, c)
	c.PlaceBlock(servertest.PortalInnerX0, servertest.PortalFloorY-1, servertest.PortalInnerZ, protocol.FaceTop)
	c.Settle()
	if got := srv.BlockAt(servertest.PortalInnerX0, servertest.PortalFloorY, servertest.PortalInnerZ); got != portalX {
		t.Fatalf("the portal interior is %d, want the lit portal's %d", got, portalX)
	}

	servertest.HoldTicks(t, srv)
	cartID := srv.SpawnMinecart(float64(servertest.PortalInnerX0)+0.5, servertest.PortalFloorY, float64(servertest.PortalInnerZ)+0.5)
	if cartID == 0 {
		t.Fatal("SpawnMinecart came to nothing")
	}
	c.MoveTo(float64(servertest.PortalInnerX0)+0.5, servertest.PortalFloorY, float64(servertest.PortalInnerZ)+1.5, 0, 0)
	c.Settle()
	c.UseOn(cartID)
	if riders := servertest.AwaitPassengersFor(c, cartID); len(riders) != 1 {
		t.Fatalf("the cart holds %v, want the rider aboard", riders)
	}
	servertest.ReleaseTicks(t, srv)
	if _, ok := servertest.ReadUntil(t, c, servertest.ExpectTimeout, protocol.IDPlayRespawn); !ok {
		t.Fatal("no respawn arrived for the riding crossing")
	}
	if _, ok := servertest.ReadUntilViewSent(t, c); !ok {
		t.Fatal("the nether never arrived around the crossing")
	}
	if got := srv.PlayerDimension("Crosser"); got != world.NetherName {
		t.Fatalf("dimension after the crossing = %q, want the nether", got)
	}
	if dim := srv.MinecartDimension(cartID); dim != world.NetherName {
		t.Errorf("the cart is in %q, want the nether with its rider", dim)
	}
	if rider, ok := srv.MinecartRider(cartID); !ok || rider != "Crosser" {
		t.Errorf("the cart's rider = %q (%v), want Crosser still aboard", rider, ok)
	}
	if riders := srv.MinecartPassengerIDs(cartID); len(riders) != 1 {
		t.Errorf("passengers after the crossing = %v, want the rider", riders)
	}
}

func TestATeleportedRiderLeavesTheCartBehind(t *testing.T) {
	t.Parallel()
	cfg := servertest.CrossingTestConfig(t)
	srv, c := servertest.Join(t, cfg, "Teleporter", servertest.OpsListing(t, "Teleporter"))

	servertest.CartRails(t, srv, 3, 6)
	cartID := srv.SpawnMinecart(3.5, 64.0625, 1.5)
	if cartID == 0 {
		t.Fatal("SpawnMinecart came to nothing")
	}
	c.MoveTo(3.5, 64, 2.5, 0, 60)
	c.Settle()
	c.UseOn(cartID)
	if riders := servertest.AwaitPassengersFor(c, cartID); len(riders) != 1 {
		t.Fatalf("the cart holds %v, want the rider aboard", riders)
	}

	srv.RunLine("forceload add 0 0")
	c.ChatCommand("execute in minecraft:the_nether run tp @s 8 40 8")
	servertest.PollUntil(t, 20*time.Second, func() bool {
		return srv.PlayerDimension("Teleporter") == world.NetherName
	})
	if dim := srv.MinecartDimension(cartID); dim != world.DimensionName {
		t.Errorf("the cart is in %q, want left behind in the overworld", dim)
	}
	if rider, ok := srv.MinecartRider(cartID); ok {
		t.Errorf("the cart's rider = %q, want none after the teleport", rider)
	}
	if riders := srv.MinecartPassengerIDs(cartID); len(riders) != 0 {
		t.Errorf("passengers after the teleport = %v, want none", riders)
	}
	if _, ok := servertest.ReadUntil(t, c, servertest.ExpectTimeout, protocol.IDPlayRespawn); !ok {
		t.Fatal("no respawn arrived for the teleport")
	}
	if _, ok := servertest.ReadUntilViewSent(t, c); !ok {
		t.Fatal("the nether never arrived around the teleport")
	}
}

func TestARiderHoldingForwardNudgesTheCart(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		first string // the block under the cart at x=3
	}{
		{"rail", "minecraft:rail"},
		{"unpowered powered rail", "minecraft:powered_rail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c, _ := cartPlayer(t, "creative", "Rider", 1)
			servertest.CartRails(t, srv, 4, 8)
			if !srv.SetBlock(3, 64, 1, servertest.MustState(t, tc.first,
				map[string]string{"shape": "east_west"})) {
				t.Fatal("the first rail did not stand")
			}
			cartID := srv.SpawnMinecart(3.5, 64.0625, 1.5)
			if cartID == 0 {
				t.Fatal("SpawnMinecart came to nothing")
			}
			c.MoveTo(3.5, 64, 2.5, 0, 60)
			c.Settle()
			srv.StopTick()
			c.UseOn(cartID)
			if riders := servertest.AwaitPassengersFor(c, cartID); len(riders) != 1 {
				t.Fatalf("the cart holds %v, want the rider aboard", riders)
			}
			c.Send(protocol.IDPlayRotation, func(b *protocol.Buffer) {
				b.PutF32(-90)
				b.PutF32(0)
				b.PutU8(0)
			})
			c.Settle()
			srv.TickMinecarts(5)
			x0, _, _, _, _ := srv.MinecartState(cartID)
			if servertest.Abs64(x0-3.5) > 1e-9 {
				t.Fatalf("the cart stands at x=%v with no key held, want it still at 3.5", x0)
			}

			c.Send(protocol.IDPlayPlayerInput, func(b *protocol.Buffer) {
				b.PutU8(protocol.InputForward)
			})
			c.Settle()
			srv.TickMinecarts(60)
			x1, _, z1, _, _ := srv.MinecartState(cartID)
			if x1 < 4 {
				t.Errorf("the cart stands at x=%v after 60 ticks of forward, want it rolled east past 4", x1)
			}
			if servertest.Abs64(z1-1.5) > 1e-9 {
				t.Errorf("the cart stands at z=%v, want it kept on the rail's 1.5", z1)
			}
			if yaw := srv.PlayerPosition("Rider").Yaw; yaw != -90 {
				t.Errorf("the rider faces yaw %v after the ride, want the -90 they turned to: the seat moves, not turns, them", yaw)
			}
		})
	}
}

func TestACartMoveStopsAtMobsAndVehicles(t *testing.T) {
	for _, onRail := range []bool{true, false} {
		for _, kind := range []string{"cow", "boat", "cart"} {
			t.Run(fmt.Sprintf("%s/rail=%v", kind, onRail), func(t *testing.T) {
				t.Parallel()
				srv, _, _ := cartPlayer(t, "creative", "Watcher", 0)
				servertest.HoldTicks(t, srv)
				if onRail {
					rail := servertest.MustState(t, "minecraft:rail", map[string]string{"shape": "east_west"})
					for x := int32(2); x <= 6; x++ {
						srv.SetBlock(x, 64, 5, rail)
					}
				}
				cart := srv.SpawnMinecart(3, 64.0625, 5.5)
				halfWidth := 0.49
				switch kind {
				case "cow":
					halfWidth = 0.45
					cow := srv.SpawnMob("minecraft:cow", 4.2, 64, 5.5)
					srv.SetMobNoAI(cow)
				case "boat":
					halfWidth = 0.6875
					srv.SpawnBoat(4.2, 64, 5.5, "minecraft:oak_boat")
				case "cart":
					srv.SpawnMinecart(4.2, 64.0625, 5.5)
				}
				srv.SetMinecartMotion(cart, 0.4, 0, 0)
				servertest.RunTicks(t, srv, 1)
				wantX := 4.2 - halfWidth - 0.49
				if x, _, _, _, ok := srv.MinecartState(cart); !ok || math.Abs(x-wantX) > 1e-6 {
					t.Fatalf("cart x=%v (present %v), want contact with the %s at x=%v", x, ok, kind, wantX)
				}
			})
		}
	}
}
