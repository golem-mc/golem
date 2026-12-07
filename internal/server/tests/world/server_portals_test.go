package world

import (
	"fmt"
	"github.com/golem-mc/golem/internal/server/servertest"
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func blockOfFloor(coordinate float64) int32 {
	return int32(math.Floor(coordinate))
}

func TestLightingAFilledFrameAndBreakingIt(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig() // creative, so the break drops nothing
	srv, c := servertest.Join(t, cfg, "Lighter")

	_, portalX, _, _ := servertest.PortalStates(t)
	servertest.BuildFrame(t, srv)

	servertest.Flint(t, c)
	c.PlaceBlock(servertest.PortalInnerX0, servertest.PortalFloorY-1, servertest.PortalInnerZ, protocol.FaceTop)
	c.Settle()

	for _, cell := range servertest.FrameInterior() {
		if got := srv.BlockAt(cell[0], cell[1], cell[2]); got != portalX {
			t.Errorf("interior block at (%d, %d, %d) = %d, want the portal's %d",
				cell[0], cell[1], cell[2], got, portalX)
		}
	}

	c.StartDigging(servertest.PortalInnerX0-1, servertest.PortalFloorY, servertest.PortalInnerZ)
	c.Settle()

	for _, cell := range servertest.FrameInterior() {
		if got := srv.BlockAt(cell[0], cell[1], cell[2]); got != 0 {
			t.Errorf("interior block at (%d, %d, %d) = %d after the frame broke, want air",
				cell[0], cell[1], cell[2], got)
		}
	}
}

func TestFlintAndSteelLightsPlainFire(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	srv, c := servertest.Join(t, cfg, "Camper")
	c.MoveToGround(11.5, 64, 11.5, true)
	c.Settle()

	fire, ok := registry.FindState("minecraft:fire", nil)
	if !ok {
		t.Fatal("the block registry has no minecraft:fire")
	}
	servertest.Flint(t, c)
	c.PlaceBlock(12, servertest.PortalFloorY-1, 12, protocol.FaceTop)
	c.Settle()

	if got := srv.BlockAt(12, servertest.PortalFloorY, 12); got != fire {
		t.Errorf("the open ground lights %d, want the plain fire %d", got, fire)
	}
	c.PlaceBlock(20, servertest.PortalFloorY+5, 20, protocol.FaceWest)
	c.Settle()
	if got := srv.BlockAt(19, servertest.PortalFloorY+5, 20); got != 0 {
		t.Errorf("fire standing on nothing = %d, want no block", got)
	}
}

func TestStandingInAPortalTravelsToTheNether(t *testing.T) {
	t.Parallel()
	cfg := servertest.NetherTestConfig(t, servertest.BlockTestConfig())
	srv, c := servertest.Join(t, cfg, "Traveller")
	servertest.HoldTicks(t, srv)

	_, portalX, portalZ, bedrock := servertest.PortalStates(t)
	servertest.BuildFrame(t, srv)
	servertest.Flint(t, c)
	c.PlaceBlock(servertest.PortalInnerX0, servertest.PortalFloorY-1, servertest.PortalInnerZ, protocol.FaceTop)
	c.Settle()

	c.MoveTo(float64(servertest.PortalInnerX0)+0.5, servertest.PortalFloorY, servertest.PortalInnerZ+0.5, 0, 0)
	c.Settle()
	servertest.RunTicks(t, srv, 1)

	data := c.AwaitPacket(protocol.IDPlayRespawn)
	r := protocol.NewReader(data)
	if got := r.ReadVarInt(); got != registry.MustID("minecraft:dimension_type", world.NetherType) {
		t.Errorf("respawn dimension type = %d, want the nether's", got)
	}
	if got := r.ReadString(32767); got != world.NetherName {
		t.Errorf("respawn dimension = %q, want %q", got, world.NetherName)
	}
	r.ReadI64() // hashed seed
	if mode := uint8(r.ReadVarInt()); mode != protocol.GameModeCreative {
		t.Errorf("respawn game mode = %d, want creative", mode)
	}
	r.ReadVarInt() // previous game mode
	r.ReadBool()
	r.ReadBool()
	r.ReadBool() // debug, superflat, death location
	if cooldown := r.ReadVarInt(); cooldown != 10 {
		t.Errorf("respawn portal cooldown = %d, want 10", cooldown)
	}
	r.ReadVarInt() // sea level
	if kept := r.ReadU8(); kept != 0x03 {
		t.Errorf("respawn data kept = %#02x, want 0x03 (a living crossing keeps everything)", kept)
	}
	if err := r.Err(); err != nil {
		t.Fatalf("respawn: %v", err)
	}

	servertest.AwaitViewSent(t, c)

	if got := srv.PlayerDimension("Traveller"); got != world.NetherName {
		t.Fatalf("dimension = %q, want the nether", got)
	}
	pos := srv.PlayerPosition("Traveller")
	x, z := blockOfFloor(pos.X), blockOfFloor(pos.Z)
	feet := srv.BlockInDimension(world.NetherName, x, int32(pos.Y), z)
	if feet != portalX && feet != portalZ {
		t.Errorf("the nether arrival stands in block %d, want a nether portal's", feet)
	}
	if pos.X < -160 || pos.X > 160 || pos.Z < -160 || pos.Z > 160 {
		t.Errorf("nether arrival = (%v, %v), want within the safe-spot search of x/8", pos.X, pos.Z)
	}

	if got := srv.LoadBlockInDimension(world.NetherName, x, 0, z); got != bedrock {
		t.Errorf("block under the Nether arrival at y=0 = %d, want bedrock", got)
	}
}

func TestNetherPortalPreservesPlayerOffsetAndLook(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name              string
		rotated, crouched bool
	}{
		{name: "aligned"},
		{name: "rotated", rotated: true},
		{name: "crouched-larger-exit", crouched: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := servertest.NetherTestConfig(t, servertest.BlockTestConfig())
			srv, c := servertest.Join(t, cfg, "Traveller")
			servertest.HoldTicks(t, srv)
			servertest.PortalFrame(t, srv)
			releaseExit := srv.HoldChunkInDimension(world.NetherName, 0, 0)
			obsidian, portalX, portalZ, _ := servertest.PortalStates(t)
			for x := int32(2); x <= 7; x++ {
				for y := int32(69); y <= 74; y++ {
					for z := int32(2); z <= 7; z++ {
						srv.SetBlockInDimension(world.NetherName, x, y, z, 0)
					}
				}
			}
			exitWidth, exitHeight := int32(2), int32(3)
			if tc.crouched {
				exitWidth, exitHeight = 3, 4
				c.SendSneak(true)
				c.Settle()
			}
			for along := int32(-1); along <= exitWidth; along++ {
				for y := int32(69); y <= 70+exitHeight; y++ {
					x, z, state := 4+along, int32(4), obsidian
					if along >= 0 && along < exitWidth && y >= 70 && y < 70+exitHeight {
						state = portalX
						if tc.rotated {
							state = portalZ
						}
					}
					if tc.rotated {
						x, z = z, x
					}
					if !srv.SetBlockInDimension(world.NetherName, x, y, z, state) {
						t.Fatal("building the exit failed")
					}
				}
			}
			releaseExit()
			srv.FlushSaves()
			entry := player.Position{X: 4.6, Y: 64.25, Z: 3.82, Yaw: 37, Pitch: 24}
			c.MoveTo(entry.X, entry.Y, entry.Z, entry.Yaw, entry.Pitch)
			c.Settle()
			cross := func(trips int64, dimension string) {
				t.Helper()
				servertest.RunTicks(t, srv, 1)
				if srv.PortalCooldown("Traveller") == 0 {
					t.Fatal("the player's edge contact did not trigger a crossing")
				}
				c.AwaitPacket(protocol.IDPlayRespawn)
				c.AwaitPacket(protocol.IDPlaySyncPosition)
				servertest.PollUntil(t, servertest.ExpectTimeout, func() bool {
					return srv.PortalTripsDecided() >= trips
				})
				if got := srv.PlayerDimension("Traveller"); got != dimension {
					t.Fatalf("dimension = %q, want %q", got, dimension)
				}
			}
			cross(1, world.NetherName)
			want := player.Position{X: 4.6, Y: 70.25, Z: 4.5, Yaw: 37, Pitch: 24}
			if tc.rotated {
				want.X, want.Z, want.Yaw = 4.5, 4.6, 127
			}
			if tc.crouched {
				want.X, want.Y = 4.814285714285714, 70.41666666666667
			}
			assertArrival := func(want player.Position) {
				t.Helper()
				for _, got := range []player.Position{c.LastTeleport, srv.PlayerPosition("Traveller")} {
					if math.Abs(got.X-want.X) > 1e-6 || math.Abs(got.Y-want.Y) > 1e-6 || math.Abs(got.Z-want.Z) > 1e-6 || math.Mod(float64(got.Yaw-want.Yaw), 360) != 0 || got.Pitch != want.Pitch {
						t.Errorf("arrival = %+v, want %+v", got, want)
					}
				}
			}
			assertArrival(want)

			srv.SetPortalCooldown("Traveller", 0)
			cross(2, world.DimensionName)
			entry.Z = 4.5
			if tc.rotated {
				entry.Yaw = 217
			}
			assertArrival(entry)
		})
	}
}

func TestReturningFindsTheExistingPortal(t *testing.T) {
	t.Parallel()
	cfg := servertest.NetherTestConfig(t, servertest.BlockTestConfig())
	srv, c := servertest.Join(t, cfg, "Returner")
	servertest.HoldTicks(t, srv)

	_, portalX, _, _ := servertest.PortalStates(t)
	servertest.BuildFrame(t, srv)
	servertest.Flint(t, c)
	c.PlaceBlock(servertest.PortalInnerX0, servertest.PortalFloorY-1, servertest.PortalInnerZ, protocol.FaceTop)
	c.Settle()

	c.MoveTo(float64(servertest.PortalInnerX0)+0.5, servertest.PortalFloorY, servertest.PortalInnerZ+0.5, 0, 0)
	c.Settle()
	servertest.RunTicks(t, srv, 1)
	c.AwaitPacket(protocol.IDPlayRespawn)
	servertest.AwaitViewSent(t, c)
	servertest.PollUntil(t, servertest.ExpectTimeout, func() bool {
		return srv.PortalTripsDecided() >= 1
	})
	if got := srv.PlayerDimension("Returner"); got != world.NetherName {
		t.Fatalf("dimension = %q, want %q", got, world.NetherName)
	}

	srv.SetPortalCooldown("Returner", 0)
	servertest.RunTicks(t, srv, 1)
	c.AwaitPacket(protocol.IDPlayRespawn)
	servertest.AwaitViewSent(t, c)
	if got := srv.PlayerDimension("Returner"); got != world.DimensionName {
		t.Fatalf("dimension = %q, want %q", got, world.DimensionName)
	}

	pos := srv.PlayerPosition("Returner")
	x, y, z := blockOfFloor(pos.X), int32(pos.Y), blockOfFloor(pos.Z)
	if got := srv.LoadBlockInDimension(world.DimensionName, x, y, z); got != portalX {
		t.Fatalf("the return stands in block %d at (%d, %d, %d), want the original portal's",
			got, x, y, z)
	}
	if x < servertest.PortalInnerX0 || x > servertest.PortalInnerX1 || y != servertest.PortalFloorY || z != servertest.PortalInnerZ {
		t.Errorf("the return arrived at (%d, %d, %d), want the original portal's interior at its foot",
			x, y, z)
	}
}

func crossIntoPreparedNether(t *testing.T, name string, columns [][2]int32) (x, y, z int32, inPortal bool) {
	t.Helper()
	cfg := servertest.NetherTestConfig(t, servertest.BlockTestConfig())
	srv, c := servertest.Join(t, cfg, name)

	_, portalX, _, _ := servertest.PortalStates(t)
	for _, col := range columns {
		t.Cleanup(srv.HoldChunkInDimension(world.NetherName, col[0], col[1]))
		for dy := range int32(2) {
			if !srv.SetBlockInDimension(world.NetherName, col[0], servertest.PortalFloorY+dy, col[1], portalX) {
				t.Fatalf("placing a nether portal block at (%d, %d) failed", col[0], col[1])
			}
		}
	}
	servertest.BuildFrame(t, srv)
	servertest.Flint(t, c)
	c.PlaceBlock(servertest.PortalInnerX0, servertest.PortalFloorY-1, servertest.PortalInnerZ, protocol.FaceTop)
	c.Settle()

	c.MoveTo(float64(servertest.PortalInnerX0)+0.5, servertest.PortalFloorY, servertest.PortalInnerZ+0.5, 0, 0)
	c.ExpectWithinTicks(srv, 200, protocol.IDPlayRespawn)
	servertest.WaitFor(t, srv, 200, func() bool {
		return srv.PlayerDimension(name) == world.NetherName
	})
	pos := srv.PlayerPosition(name)
	x, y, z = blockOfFloor(pos.X), blockOfFloor(pos.Y), blockOfFloor(pos.Z)
	return x, y, z, srv.LoadBlockInDimension(world.NetherName, x, y, z) == portalX
}

func TestEndPortalGoesBothWays(t *testing.T) {
	tests := []struct {
		name                string
		bed                 bool
		x                   int32
		clearX, clearY      float64
		enterX              float64
		wantX, wantY, wantZ float64
	}{
		{"WorldSpawn", false, 10, 9.69, 64, 9.86, 0.5, 64, 0.5},
		{"BedStandUp", true, 14, 14.5, 64.76, 13.69, 4.5, 64, 1.5},
	}
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			player := tt.name
			c := connect().Join(player)
			if tt.bed {
				servertest.StandABedAndSetTheSpawn(t, srv, c)
			}
			servertest.HoldTicks(t, srv)
			defer servertest.ReleaseTicks(t, srv)

			endPortal := srv.EndPortalState()
			arrival := world.EndArrival()
			obsidian, _, _, _ := servertest.PortalStates(t)

			c.MoveTo(tt.clearX, tt.clearY, 10.5, 0, 0)
			c.Settle()
			servertest.RunTicks(t, srv, 1)
			if !srv.SetBlock(tt.x, servertest.PortalFloorY, 10, endPortal) {
				t.Fatal("placing the end portal block failed")
			}
			servertest.RunTicks(t, srv, 1)
			if srv.PortalCooldown(player) != 0 || srv.PlayerDimension(player) != world.DimensionName {
				t.Fatalf("the end portal triggered with the player clear at (%v, %v, 10.5)", tt.clearX, tt.clearY)
			}

			c.MoveTo(tt.enterX, servertest.PortalFloorY, 10.5, 0, 0)
			c.Settle()
			servertest.RunTicks(t, srv, 1)
			if srv.PortalCooldown(player) == 0 {
				t.Fatalf("the end portal missed the move from (%v, %v) to (%v, %v) at Z=10.5", tt.clearX, tt.clearY, tt.enterX, servertest.PortalFloorY)
			}
			data := c.AwaitPacket(protocol.IDPlayRespawn)
			r := protocol.NewReader(data)
			if got := r.ReadVarInt(); got != registry.MustID("minecraft:dimension_type", world.EndType) {
				t.Errorf("respawn dimension type = %d, want the end's", got)
			}
			if got := r.ReadString(32767); got != world.EndName {
				t.Errorf("respawn dimension = %q, want %q", got, world.EndName)
			}
			if _, ok := servertest.ReadUntilViewSent(t, c); !ok {
				t.Fatal("the end never arrived around the crossing")
			}
			servertest.WaitFor(t, srv, 200, func() bool {
				return srv.PlayerDimension(player) == world.EndName
			})

			pos := srv.PlayerPosition(player)
			if pos.X != float64(arrival.X)+0.5 || pos.Y != float64(arrival.Y) || pos.Z != float64(arrival.Z)+0.5 {
				t.Errorf("end arrival = (%v, %v, %v), want the arrival platform (%v, %v, %v)",
					pos.X, pos.Y, pos.Z, float64(arrival.X)+0.5, arrival.Y, float64(arrival.Z)+0.5)
			}
			servertest.WaitFor(t, srv, 200, func() bool {
				return srv.LoadBlockInDimension(world.EndName, arrival.X, arrival.Y-1, arrival.Z) == obsidian
			})

			servertest.WaitFor(t, srv, 200, func() bool {
				return srv.BlockInDimension(world.EndName, arrival.X, arrival.Y, arrival.Z) == 0 &&
					srv.BlockInDimension(world.EndName, arrival.X, arrival.Y-1, arrival.Z) == obsidian
			})
			if !srv.SetBlockInDimension(world.EndName, arrival.X, arrival.Y, arrival.Z, endPortal) {
				t.Fatal("placing the end's own end portal failed")
			}
			servertest.ExpectEndCredits(t, c, srv)
			c.PerformRespawn()
			if _, ok := servertest.ReadUntil(t, c, servertest.ExpectTimeout, protocol.IDPlayRespawn); !ok {
				t.Fatal("no respawn arrived for the way back from the end")
			}
			if _, ok := servertest.ReadUntilViewSent(t, c); !ok {
				t.Fatal("the overworld never arrived around the way back")
			}
			if got := srv.PlayerDimension(player); got != world.DimensionName {
				t.Fatalf("return dimension = %q, want %q", got, world.DimensionName)
			}
			back := srv.PlayerPosition(player)
			if back.X != tt.wantX || back.Y != tt.wantY || back.Z != tt.wantZ {
				t.Errorf("the return from the end = (%v, %v, %v), want (%v, %v, %v)",
					back.X, back.Y, back.Z, tt.wantX, tt.wantY, tt.wantZ)
			}
			c.Disconnect()
		})
	}
}

func TestTheEndsExitPortalShowsTheCreditsFirst(t *testing.T) {
	t.Parallel()
	cfg := servertest.CrossingTestConfig(t)
	srv, c := servertest.Join(t, cfg, "Ender")

	arrival := servertest.EnterTheEndByItsPortal(t, srv, c, "Ender")
	endPortal := srv.EndPortalState()

	servertest.WaitFor(t, srv, 200, func() bool {
		return srv.BlockInDimension(world.EndName, arrival.X, arrival.Y, arrival.Z) == 0
	})
	if !srv.SetBlockInDimension(world.EndName, arrival.X, arrival.Y, arrival.Z, endPortal) {
		t.Fatal("placing the end's own end portal failed")
	}

	servertest.ExpectEndCredits(t, c, srv)
	c.ExpectNoneWithinTicks(srv, 40, servertest.PacketIs(protocol.IDPlayRespawn))
	if got := srv.PlayerDimension("Ender"); got != world.EndName {
		t.Errorf("dimension while the credits hold = %q, want %q", got, world.EndName)
	}
	c.MoveTo(60.5, servertest.PortalFloorY, 60.5, 0, 0)
	servertest.AwaitTicks(t, srv, 2)
	pos := srv.PlayerPosition("Ender")
	if pos.X != float64(arrival.X)+0.5 || pos.Y != float64(arrival.Y) || pos.Z != float64(arrival.Z)+0.5 {
		t.Errorf("a step while the credits hold moved the body to (%v, %v, %v), want the arrival platform",
			pos.X, pos.Y, pos.Z)
	}

	c.PerformRespawn()
	data, ok := servertest.ReadUntil(t, c, servertest.ExpectTimeout, protocol.IDPlayRespawn)
	if !ok {
		t.Fatal("no respawn arrived for the command that ends the credits")
	}
	servertest.CheckRespawn(t, data,
		registry.MustID("minecraft:dimension_type", world.DimensionType), world.DimensionName,
		-63, 0x01, "the credits' respawn")
	if _, ok := servertest.ReadUntilViewSent(t, c); !ok {
		t.Fatal("the overworld never arrived behind the credits")
	}
	servertest.WaitFor(t, srv, 200, func() bool {
		return srv.PlayerDimension("Ender") == world.DimensionName
	})
	back := srv.PlayerPosition("Ender")
	if back.X != 0.5 || back.Y != 64 || back.Z != 0.5 {
		t.Errorf("the credits' respawn = (%v, %v, %v), want the world spawn (0.5, 64, 0.5)",
			back.X, back.Y, back.Z)
	}
}

func TestTheCreditsRespawnStartsADeathCounter(t *testing.T) {
	t.Parallel()
	cfg := servertest.CrossingTestConfig(t)
	cfg.LevelName = t.TempDir()
	saved := servertest.PlayerFile(cfg.LevelName, "Ender")
	servertest.WritePlayerFile(t, saved, nbt.Compound{
		"DataVersion": nbt.Int(4800),
		"Health":      nbt.Float(12),
		"DeathTime":   nbt.Short(15),
	})
	srv, c := servertest.Join(t, cfg, "Ender")

	arrival := servertest.EnterTheEndByItsPortal(t, srv, c, "Ender")
	servertest.WaitFor(t, srv, 200, func() bool {
		return srv.BlockInDimension(world.EndName, arrival.X, arrival.Y, arrival.Z) == 0
	})
	if !srv.SetBlockInDimension(world.EndName, arrival.X, arrival.Y, arrival.Z, srv.EndPortalState()) {
		t.Fatal("placing the end's own end portal failed")
	}
	servertest.ExpectEndCredits(t, c, srv)
	c.PerformRespawn()
	servertest.WaitFor(t, srv, 200, func() bool {
		return srv.PlayerDimension("Ender") == world.DimensionName
	})
	c.Disconnect()

	root := servertest.ReadPlayerFile(t, saved)
	if got, _ := nbt.Get[nbt.Float](root, "Health"); got < 12 || got >= 20 {
		t.Errorf("Health = %v, want the 12 the credits carry over", got)
	}
	if got, ok := nbt.Get[nbt.Short](root, "DeathTime"); !ok || got != 0 {
		t.Errorf("DeathTime = %v, %v; want 0, true", got, ok)
	}
}

func TestPlayersAndItemsAcrossDimensions(t *testing.T) {
	t.Parallel()
	cfg := servertest.CrossingTestConfig(t)
	srv, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")

	mover := connect()
	moverID := mover.JoinAs("Mover")
	if got := watcher.ExpectPlayerAdded("Mover"); got != moverID {
		t.Fatalf("entity ID disagreement: watcher saw %d, mover is %d", got, moverID)
	}
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Mover")

	srv.MovePlayerToDimension("Mover", world.NetherName, 88, 40, 88)
	if _, ok := servertest.ReadUntilViewSent(t, mover); !ok {
		t.Fatal("the nether never arrived for the mover")
	}

	remove, ok := servertest.ReadUntil(t, watcher, servertest.ExpectTimeout, protocol.IDPlayRemoveEntities)
	if !ok {
		t.Fatal("the watcher was not told the mover's body left their dimension")
	}
	rr := protocol.NewReader(remove)
	if got := rr.ReadVarInt(); got != 1 {
		t.Fatalf("removed entities = %d, want 1", got)
	}
	if got := rr.ReadVarInt(); got != moverID {
		t.Errorf("removed entity = %d, want %d", got, moverID)
	}
	watcher.ExpectNoneWithinTicks(srv, 10, servertest.PacketIs(protocol.IDPlayPlayerInfoRemove))

	mover.MoveTo(88.5, 40, 88.5, 0, 0)
	watcher.ExpectNoneWithinTicks(srv, 10, servertest.PacketIs(protocol.IDPlayEntityPosition))

	stone, ok := registry.ItemID("minecraft:stone")
	if !ok {
		t.Fatal("the item registry has no minecraft:stone")
	}
	mover.SetCreativeSlot(36, protocol.ItemStack{ItemID: stone, Count: 1})
	servertest.DropHeld(mover, 88, 40, 88)
	if _, ok := servertest.ReadUntil(t, mover, servertest.ExpectTimeout, protocol.IDPlaySpawnEntity); !ok {
		t.Fatal("the mover's own drop never arrived for the mover")
	}
	watcher.ExpectNoneWithinTicks(srv, 10, servertest.PacketIs(protocol.IDPlaySpawnEntity))

	watcher.SetCreativeSlot(36, protocol.ItemStack{ItemID: stone, Count: 1})
	servertest.DropHeld(watcher, 2, 64, 2)
	if _, ok := servertest.ReadUntil(t, watcher, servertest.ExpectTimeout, protocol.IDPlaySpawnEntity); !ok {
		t.Fatal("the watcher's own drop never arrived for the watcher")
	}
	mover.ExpectNoneWithinTicks(srv, 10, servertest.PacketIs(protocol.IDPlaySpawnEntity))

	srv.MovePlayerToDimension("Mover", world.DimensionName, 4, 64, 4)
	if _, ok := servertest.ReadUntilViewSent(t, mover); !ok {
		t.Fatal("the overworld never arrived for the mover's return")
	}
	data, ok := servertest.ReadUntil(t, watcher, servertest.ExpectTimeout, protocol.IDPlaySpawnEntity)
	if !ok {
		t.Fatal("the watcher was not told the mover's body came back")
	}
	back := protocol.NewReader(data)
	if got := back.ReadVarInt(); got != moverID {
		t.Errorf("the returning body has entity %d, want %d", got, moverID)
	}
	watcher.ExpectNoneWithinTicks(srv, 10, servertest.PacketIs(protocol.IDPlayPlayerInfoUpdate))
}

func crossTo(t *testing.T, srv *server.Server, c *servertest.Client, name, want string) {
	t.Helper()
	if srv.TickEnded() == nil {
		c.AwaitPacket(protocol.IDPlayRespawn)
		servertest.AwaitViewSent(t, c)
	} else {
		c.ExpectWithinTicks(srv, 200, protocol.IDPlayRespawn)
		c.ExpectViewWithinTicks(srv, 200)
	}
	if got := srv.PlayerDimension(name); got != want {
		t.Fatalf("crossed to %q, want %q", got, want)
	}
}

func stepOutThenBack(t *testing.T, srv *server.Server, c *servertest.Client, name string, standTicks int) {
	t.Helper()
	crossTo(t, srv, c, name, world.NetherName)

	arrival := srv.PlayerPosition(name)
	out := arrival
	out.Z++
	c.MoveTo(out.X, out.Y, out.Z, 0, 0)
	c.Settle()
	if got := srv.PlayerPosition(name).Z; got != out.Z {
		t.Fatalf("the step out left the player at z %v, want %v", got, out.Z)
	}
	for range 30 {
		srv.RunTick()
	}

	c.MoveTo(arrival.X, arrival.Y, arrival.Z, 0, 0)
	c.Settle()
	for range standTicks {
		srv.TickPortals()
	}
	crossTo(t, srv, c, name, world.DimensionName)
}

func TestSurvivalCrossesOnTheEightyFirstPortalTick(t *testing.T) {
	t.Parallel()
	cfg := servertest.NetherTestConfig(t, servertest.SurvivalTestConfig())
	srv, c := servertest.Join(t, cfg, "Returner")

	servertest.HoldTicks(t, srv)
	zPortal(t, srv)
	c.MoveTo(float64(servertest.PortalInnerX0)-0.18, servertest.PortalFloorY, 4.5, 0, 0)
	c.Settle()

	const standTicks = 80
	servertest.RunTicks(t, srv, standTicks)
	if got := srv.PlayerDimension("Returner"); got != world.DimensionName {
		t.Fatalf("dimension after %d ticks = %q, want overworld", standTicks, got)
	}
	if got := srv.PortalTime("Returner"); got != standTicks {
		t.Fatalf("portal time after %d ticks of edge contact = %d", standTicks, got)
	}
	servertest.RunTicks(t, srv, 1)
	if got := srv.PortalTime("Returner"); got != standTicks+1 {
		t.Fatalf("the count after the 81st tick = %d, want the kept %d", got, standTicks+1)
	}
	c.AwaitPacket(protocol.IDPlayRespawn)
	servertest.AwaitViewSent(t, c)
	pos := srv.PlayerPosition("Returner")
	if got := srv.PlayerDimension("Returner"); got != world.NetherName {
		t.Fatalf("dimension after tick 81 = %q, want nether", got)
	}
	_, _, portalZ, _ := servertest.PortalStates(t)
	if got := srv.BlockInDimension(world.NetherName, blockOfFloor(pos.X), blockOfFloor(pos.Y), blockOfFloor(pos.Z)); got != portalZ || pos.Yaw != 0 {
		t.Errorf("arrival state = %d, yaw = %v, want a Z-axis exit (%d) and yaw 0", got, pos.Yaw, portalZ)
	}
}

func lookAroundInArrivalPortal(t *testing.T, srv *server.Server, c *servertest.Client, name string, n int) {
	t.Helper()
	srv.StopTick()
	arrival := srv.PlayerPosition(name)
	for i := range n {
		yaw := float32(i % 360)
		if i%2 == 0 {
			c.SendRotation(yaw, 0, true)
		} else {
			c.MoveToGrounded(arrival.X, arrival.Y, arrival.Z, yaw, 0, true)
		}
		c.Settle()
		srv.RunTick()
		if got := srv.PlayerDimension(name); got != world.NetherName {
			t.Fatalf("the player left the arrival dimension at tick %d (look %v): %q", i, yaw, got)
		}
	}
}

func TestABuiltPortalFramesItsCorners(t *testing.T) {
	t.Parallel()
	cfg := servertest.NetherTestConfig(t, servertest.BlockTestConfig())
	srv, c := servertest.Join(t, cfg, "Cornerer")
	servertest.HoldTicks(t, srv)

	obsidian, portalX, portalZ, _ := servertest.PortalStates(t)
	servertest.BuildFrame(t, srv)
	servertest.Flint(t, c)
	c.PlaceBlock(servertest.PortalInnerX0, servertest.PortalFloorY-1, servertest.PortalInnerZ, protocol.FaceTop)
	c.Settle()
	c.MoveTo(float64(servertest.PortalInnerX0)+0.5, servertest.PortalFloorY, servertest.PortalInnerZ+0.5, 0, 0)
	c.Settle()
	servertest.RunTicks(t, srv, 1)
	c.AwaitPacket(protocol.IDPlayRespawn)
	servertest.AwaitViewSent(t, c)

	pos := srv.PlayerPosition("Cornerer")
	fx, fy, fz := blockOfFloor(pos.X), int32(pos.Y), blockOfFloor(pos.Z)
	at := func(x, y, z int32) uint16 { return srv.BlockInDimension(world.NetherName, x, y, z) }
	isPortal := func(s uint16) bool { return s == portalX || s == portalZ }
	for isPortal(at(fx, fy-1, fz)) {
		fy--
	}
	for isPortal(at(fx-1, fy, fz)) {
		fx--
	}
	for dx := int32(-1); dx <= 2; dx++ {
		for dy := int32(-1); dy <= 3; dy++ {
			if dx != -1 && dx != 2 && dy != -1 && dy != 3 {
				continue
			}
			if got := at(fx+dx, fy+dy, fz); got != obsidian {
				t.Errorf("frame cell (%d, %d, %d) = %d, want obsidian", fx+dx, fy+dy, fz, got)
			}
		}
	}
}

func zPortal(t *testing.T, srv *server.Server) {
	t.Helper()
	obsidian, _, portalZ, _ := servertest.PortalStates(t)
	x := int32(servertest.PortalInnerX0)
	for z := int32(3); z <= 6; z++ {
		for y := int32(servertest.PortalFloorY - 1); y <= servertest.PortalFloorY+3; y++ {
			state := portalZ
			if z == 3 || z == 6 || y == servertest.PortalFloorY-1 || y == servertest.PortalFloorY+3 {
				state = obsidian
			}
			if !srv.SetBlock(x, y, z, state) {
				t.Fatalf("placing (%d, %d, %d) failed", x, y, z)
			}
		}
	}
}

func netherExit(t *testing.T, srv *server.Server, x int32) {
	t.Helper()
	_, portalX, _, _ := servertest.PortalStates(t)
	t.Cleanup(srv.HoldChunkInDimension(world.NetherName, x, 0))
	for dy := range int32(2) {
		if !srv.SetBlockInDimension(world.NetherName, x, servertest.PortalFloorY+dy, 0, portalX) {
			t.Fatal("placing the nether's exit portal failed")
		}
	}
}

func spectatorBesidePortal(t *testing.T) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := servertest.Join(t, servertest.NetherTestConfig(t, servertest.BlockTestConfig()), "Ghost", servertest.OpsListing(t, "Ghost"))
	servertest.PortalFrame(t, srv)
	srv.StopTick()
	c.ChatCommand("gamemode spectator")
	servertest.WaitFor(t, srv, 100, func() bool {
		return srv.PlayerGameMode("Ghost") == protocol.GameModeSpectator
	})
	return srv, c
}

func TestNetherArrivalIsClampedIntoTheNetherBorder(t *testing.T) {
	t.Parallel()
	const name = "Borderer"
	cfg := servertest.NetherTestConfig(t, servertest.BlockTestConfig())
	srv, c := servertest.Join(t, cfg, name, servertest.OpsListing(t, name))
	obsidian, portalX, _, _ := servertest.PortalStates(t)

	const x0, z = 1000, int32(servertest.PortalInnerZ)
	t.Cleanup(srv.HoldChunk(x0, z))
	for x := int32(x0 - 1); x <= x0+2; x++ {
		for y := int32(servertest.PortalFloorY - 1); y <= servertest.PortalFloorY+3; y++ {
			state := portalX
			if x == x0-1 || x == x0+2 || y == servertest.PortalFloorY-1 || y == servertest.PortalFloorY+3 {
				state = obsidian
			}
			if !srv.SetBlock(x, y, z, state) {
				t.Fatalf("placing (%d, %d, %d) failed", x, y, z)
			}
		}
	}

	const exitX = 20
	netherExit(t, srv, exitX)
	c.ChatCommand("execute in minecraft:the_nether run worldborder set 64")
	c.ChatCommand(fmt.Sprintf("tp @s %d.5 %d %d.5", x0, servertest.PortalFloorY, z))
	c.ExpectWithinTicks(srv, 400, protocol.IDPlayRespawn)
	servertest.WaitFor(t, srv, 200, func() bool { return srv.PlayerDimension(name) == world.NetherName })

	pos := srv.PlayerPosition(name)
	if x, bz := blockOfFloor(pos.X), blockOfFloor(pos.Z); x != exitX || bz != 0 {
		t.Errorf("nether arrival = (%v, %v), want the exit portal's column (%d, 0)", pos.X, pos.Z, exitX)
	}
}
