package blocks

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func TestWaterloggedScaffoldingStabilityAndFlowTicks(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Builder", servertest.OpsListing(t, "Builder"))
	servertest.HoldTicks(t, srv)

	servertest.Setblock(t, c, 8, 64, 8, "scaffolding[distance=5,bottom=true,waterlogged=true]")
	servertest.ExpectBlockNamed(t, srv, 8, 64, 8, "minecraft:scaffolding", map[string]string{
		"distance": "5", "bottom": "true", "waterlogged": "true",
	})

	side := [3]int32{9, 64, 8}
	servertest.RunTicks(t, srv, 1)
	servertest.ExpectBlockNamed(t, srv, 8, 64, 8, "minecraft:scaffolding", map[string]string{
		"distance": "0", "bottom": "false", "waterlogged": "true",
	})
	servertest.ExpectAir(t, srv, side)
	servertest.RunTicks(t, srv, 3)
	servertest.ExpectAir(t, srv, side)
	servertest.RunTicks(t, srv, 1)
	servertest.ExpectBlockNamed(t, srv, side[0], side[1], side[2], "minecraft:water", map[string]string{"level": "1"})
}

func scaffoldStateFor(t *testing.T, distance, bottom string) uint16 {
	t.Helper()
	s, ok := registry.FindState("minecraft:scaffolding", map[string]string{
		"bottom": bottom, "distance": distance, "waterlogged": "false",
	})
	if !ok {
		t.Fatalf("the registry has no scaffolding at distance %s, bottom %s", distance, bottom)
	}
	return s
}

func TestScaffoldingPlacementStates(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	scaffolding, _ := registry.ItemID("minecraft:scaffolding")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: scaffolding, Count: 1})
	watcher.ExpectEquipment(entityID)

	ground := scaffoldStateFor(t, "0", "false")
	cantilever := scaffoldStateFor(t, "1", "true")

	actor.PlaceBlock(5, 63, 0, protocol.FaceTop)
	if got := watcher.ExpectBlockUpdate(); got.State != ground || got.X != 5 || got.Y != 64 || got.Z != 0 {
		t.Errorf("scaffolding placed on the ground = %d, want %d (distance 0)", got.State, ground)
	}

	actor.PlaceBlock(5, 64, 0, protocol.FaceEast)
	if got := watcher.ExpectBlockUpdate(); got.State != ground || got.Y != 65 {
		t.Errorf("scaffolding stacked on scaffolding = %d, want %d (the distance the column below carries)",
			got.State, ground)
	}

	actor.FacePlayer(2.5, 64, 0.5, 90, -20)
	actor.PlaceBlock(5, 65, 0, protocol.FaceTop)
	if got := watcher.ExpectBlockUpdate(); got.State != cantilever || got.X != 4 || got.Y != 65 {
		t.Errorf("cantilevered scaffolding = %d, want %d (distance 1, bottom)", got.State, cantilever)
	}

	if got := srv.BlockAt(4, 65, 0); got != cantilever {
		t.Errorf("cantilever in the world = %d, want %d", got, cantilever)
	}
}

func TestScaffoldingBreaksWithItsLootWhenItsSupportGoes(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Builder", servertest.OpsListing(t, "Builder"))

	scaffolding, _ := registry.ItemID("minecraft:scaffolding")
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: scaffolding, Count: 1})

	c.PlaceBlock(5, 63, 0, protocol.FaceTop)
	c.PlaceBlock(5, 64, 0, protocol.FaceEast)
	c.FacePlayer(2.5, 64, 0.5, 90, -20)
	c.PlaceBlock(5, 65, 0, protocol.FaceTop)
	cantilever := scaffoldStateFor(t, "1", "true")
	servertest.WaitForBlock(t, srv, 4, 65, 0, func(s uint16) bool { return s == cantilever })

	c.BreakBlock(5, 64, 0)
	servertest.WaitFor(t, srv, 160, func() bool {
		return len(srv.ItemsInDimension(world.DimensionName)) == 2
	})
	for _, pos := range [][3]int32{{5, 64, 0}, {5, 65, 0}, {4, 65, 0}} {
		if got := srv.BlockAt(pos[0], pos[1], pos[2]); got != 0 {
			t.Errorf("block at (%d, %d, %d) after the collapse = %d, want 0 (air)",
				pos[0], pos[1], pos[2], got)
		}
	}
	for _, item := range srv.ItemsInDimension(world.DimensionName) {
		if item.Item != "minecraft:scaffolding" {
			t.Errorf("the collapse dropped %q, want scaffolding", item.Item)
		}
		if item.Count != 1 {
			t.Errorf("the collapse dropped a stack of %d, want one piece each", item.Count)
		}
	}
}

func placeBlockFromInside(c *servertest.Client, x, y, z, face int32, inside bool) {
	c.T.Helper()
	c.Send(protocol.IDPlayUseItemOn, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.HandMain)
		b.PutPosition(x, y, z)
		b.PutVarInt(face)
		b.PutF32(0.5)
		b.PutF32(0.5)
		b.PutF32(0.5)
		b.PutBool(inside)
		b.PutBool(false) // world border hit
		b.PutVarInt(1)   // sequence
	})
}

func TestClickingScaffoldingWithScaffoldingExtendsTheColumn(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	column := scaffoldStateFor(t, "0", "false")
	cases := []struct {
		desc         string
		click        [3]int32
		face         int32
		sneaking     bool
		inside       bool
		wantAt       [3]int32
		wantDistance string
		wantBottom   string
	}{
		{"a side click on a column's top",
			[3]int32{6, 66, 8}, protocol.FaceNorth, false, false,
			[3]int32{6, 67, 8}, "0", "false"},
		{"a top click looking south",
			[3]int32{16, 66, 8}, protocol.FaceTop, false, false,
			[3]int32{16, 66, 10}, "2", "true"},
		{"a sneaking side click",
			[3]int32{26, 64, 8}, protocol.FaceEast, true, false,
			[3]int32{28, 64, 8}, "0", "false"},
		{"a sneaking click from inside",
			[3]int32{36, 64, 8}, protocol.FaceSouth, true, true,
			[3]int32{36, 64, 7}, "0", "false"},
	}
	for _, y := range []int32{64, 65, 66} {
		if !srv.SetBlock(6, y, 8, column) || !srv.SetBlock(16, y, 8, column) {
			t.Fatal("the clicked column's chunk was not loaded")
		}
	}
	for _, p := range [][3]int32{{26, 64, 8}, {27, 64, 8}, {36, 64, 8}} {
		if !srv.SetBlock(p[0], p[1], p[2], column) {
			t.Fatalf("the piece at (%d,%d,%d) could not stand: its chunk was not loaded", p[0], p[1], p[2])
		}
	}
	srv.SetBlock(16, 66, 9, scaffoldStateFor(t, "1", "true"))

	scaffolding, _ := registry.ItemID("minecraft:scaffolding")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: scaffolding, Count: 1})
	watcher.ExpectEquipment(entityID)

	sneaking := false
	for _, tc := range cases {
		actor.FacePlayer(float64(tc.click[0])+0.5, 64, float64(tc.click[2])+2.5, 0, -30)
		if tc.sneaking != sneaking {
			actor.SendSneak(tc.sneaking)
			sneaking = tc.sneaking
		}
		if tc.inside {
			placeBlockFromInside(actor, tc.click[0], tc.click[1], tc.click[2], tc.face, true)
		} else {
			actor.PlaceBlock(tc.click[0], tc.click[1], tc.click[2], tc.face)
		}

		want := servertest.BlockChange{
			X: tc.wantAt[0], Y: tc.wantAt[1], Z: tc.wantAt[2],
			State: scaffoldStateFor(t, tc.wantDistance, tc.wantBottom),
		}
		if got := watcher.ExpectBlockUpdate(); got != want {
			t.Errorf("%s: watcher heard %+v, want %+v", tc.desc, got, want)
		}
		if state := srv.BlockAt(tc.wantAt[0], tc.wantAt[1], tc.wantAt[2]); state != want.State {
			t.Errorf("%s: world block at (%d,%d,%d) = %d, want %d",
				tc.desc, tc.wantAt[0], tc.wantAt[1], tc.wantAt[2], state, want.State)
		}
		if state := srv.BlockAt(tc.click[0], tc.click[1], tc.click[2]); state != column {
			t.Errorf("%s: the clicked piece at (%d,%d,%d) = %d, want the column's %d",
				tc.desc, tc.click[0], tc.click[1], tc.click[2], state, column)
		}
	}
}
