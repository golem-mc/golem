package blocks

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func TestPlacingIntoAMobIsRejected(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.SurvivalTestConfig())
	srv.StopTick()

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	stone, _ := registry.ItemID("minecraft:stone")
	srv.GiveSlot("Actor", player.HotbarSlot, protocol.ItemStack{ItemID: stone, Count: 5})

	srv.SpawnMob("minecraft:chicken", 3.5, 64, 0.5)
	actor.Settle()
	watcher.Settle()

	actor.PlaceBlock(3, 63, 0, protocol.FaceTop)
	actor.SettleKeeping()
	srv.FlushBlockAcks()

	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("block ack sequence = %d, want 1", seq)
	}
	if echoes := actor.ExpectUseEchoes(3, 63, 0, protocol.FaceTop); echoes[0] != 1 || echoes[1] != 0 {
		t.Errorf("refused placement's echoes = (%d, %d), want (1, 0) — the ground and air",
			echoes[0], echoes[1])
	}

	if got := srv.BlockAt(3, 64, 0); got != 0 {
		t.Errorf("block after rejected place = %d, want 0 (air)", got)
	}
	if got := srv.InventorySlot("Actor", player.HotbarSlot); got.Count != 5 {
		t.Errorf("held stack after rejected place = %d of 5, want all 5 (unspent)", got.Count)
	}

	watcher.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(1) })
	watcher.ExpectPlay(protocol.IDPlayPingResponse)

	actor.PlaceBlock(2, 63, 2, protocol.FaceTop)
	actor.SettleKeeping()
	srv.FlushBlockAcks()
	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("block ack sequence = %d, want 1", seq)
	}

	if got := srv.BlockAt(2, 64, 2); got != 1 {
		t.Errorf("block after the free place = %d, want 1 (stone)", got)
	}
	if got := srv.InventorySlot("Actor", player.HotbarSlot); got.Count != 4 {
		t.Errorf("held stack after the free place = %d of 4, want one spent", got.Count)
	}

	fence, _ := registry.ItemID("minecraft:oak_fence")
	srv.GiveSlot("Actor", player.HotbarSlot, protocol.ItemStack{ItemID: fence, Count: 5})
	actor.Settle()
	actor.PlaceBlock(3, 63, 0, protocol.FaceTop)
	actor.SettleKeeping()
	srv.FlushBlockAcks()
	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("fence ack sequence = %d, want 1", seq)
	}
	if echoes := actor.ExpectUseEchoes(3, 63, 0, protocol.FaceTop); echoes[0] != 1 || echoes[1] != 0 {
		t.Errorf("refused fence's echoes = (%d, %d), want (1, 0) — the ground and air",
			echoes[0], echoes[1])
	}
	if got := srv.BlockAt(3, 64, 0); got != 0 {
		t.Errorf("block after the refused fence = %d, want 0 (air)", got)
	}
	if got := srv.InventorySlot("Actor", player.HotbarSlot); got.Count != 5 {
		t.Errorf("held stack after the refused fence = %d of 5, want all 5 (unspent)", got.Count)
	}

	actor.PlaceBlock(0, 63, 3, protocol.FaceTop)
	actor.SettleKeeping()
	srv.FlushBlockAcks()
	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("free fence ack sequence = %d, want 1", seq)
	}
	if got := srv.BlockAt(0, 64, 3); got != fenceState(t, nil) {
		t.Errorf("block after the free fence = %d, want the unconnected fence", got)
	}
	if got := srv.InventorySlot("Actor", player.HotbarSlot); got.Count != 4 {
		t.Errorf("held stack after the free fence = %d of 4, want one spent", got.Count)
	}
}

func expectPlacementIntoBodyRefused(t *testing.T, srv *server.Server, actor *servertest.Client) {
	t.Helper()

	actor.PlaceBlock(3, 63, 0, protocol.FaceTop)
	actor.SettleKeeping()
	srv.FlushBlockAcks()
	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("block ack sequence = %d, want 1", seq)
	}
	if echoes := actor.ExpectUseEchoes(3, 63, 0, protocol.FaceTop); echoes[0] != 1 || echoes[1] != 0 {
		t.Errorf("refused placement's echoes = (%d, %d), want (1, 0) — the ground and air",
			echoes[0], echoes[1])
	}
	if got := srv.BlockAt(3, 64, 0); got != 0 {
		t.Errorf("block after rejected place = %d, want 0 (air)", got)
	}
	if got := srv.InventorySlot("Actor", player.HotbarSlot); got.Count != 5 {
		t.Errorf("held stack after rejected place = %d of 5, want all 5 (unspent)", got.Count)
	}

	actor.PlaceBlock(2, 63, 2, protocol.FaceTop)
	actor.SettleKeeping()
	srv.FlushBlockAcks()
	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("free place ack sequence = %d, want 1", seq)
	}
	if got := srv.BlockAt(2, 64, 2); got != 1 {
		t.Errorf("block after the free place = %d, want 1 (stone)", got)
	}
	if got := srv.InventorySlot("Actor", player.HotbarSlot); got.Count != 4 {
		t.Errorf("held stack after the free place = %d of 4, want one spent", got.Count)
	}
}

func TestPlacingIntoASpectatorIsAllowed(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.SurvivalTestConfig(), servertest.OpsListing(t, "Ghost"))

	watcher := connect().Join("Watcher")

	ghost := connect().Join("Ghost")
	ghost.MoveTo(5.5, 64, 5.5, 0, 0)
	ghost.Settle()
	ghost.ChatCommand("gamemode spectator")
	ghost.ExpectModePackets(protocol.OfflineUUID("Ghost"), protocol.GameModeSpectator, true)

	actor := connect().Join("Placer")
	actor.MoveToGround(4.5, 64, 6.5, true)
	actor.Settle()
	watcher.Settle()

	stone, _ := registry.ItemID("minecraft:stone")
	srv.GiveSlot("Placer", player.HotbarSlot, protocol.ItemStack{ItemID: stone, Count: 5})
	actor.Settle()

	actor.PlaceBlock(5, 63, 5, protocol.FaceTop)

	got := watcher.ExpectBlockUpdate()
	if got.X != 5 || got.Y != 64 || got.Z != 5 {
		t.Errorf("block update at (%d, %d, %d), want the spectator's cell (5, 64, 5)",
			got.X, got.Y, got.Z)
	}
	if got.State != 1 {
		t.Errorf("block state = %d, want 1 (stone)", got.State)
	}
	if seq := actor.ExpectBlockAck(); seq != 1 {
		t.Errorf("block ack sequence = %d, want 1", seq)
	}
	if got := srv.BlockAt(5, 64, 5); got != 1 {
		t.Errorf("world block after the place = %d, want 1 (stone)", got)
	}
	if got := srv.InventorySlot("Placer", player.HotbarSlot); got.Count != 4 {
		t.Errorf("held stack after the place = %d of 5, want one spent", got.Count)
	}
}

func TestBlockChangesSurviveAChunkReload(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()

	srv, c := servertest.Join(t, cfg, "Testificate")

	const x, y, z = int32(0), int32(63), int32(0)
	c.BreakBlock(x, y, z)
	c.ExpectBlockChange()

	if got := srv.BlockAt(x, y, z); got != 0 {
		t.Fatalf("block after break = %d, want 0", got)
	}

	c.MoveTo(80.5, 64, 0.5, 0, 0)
	c.Settle()

	c.MoveTo(0.5, 64, 0.5, 0, 0)
	c.Settle()

	if got := srv.BlockAt(x, y, z); got != 0 {
		t.Errorf("block after reload = %d, want 0 (change did not persist)", got)
	}
}

func TestPlacingOrientedBlocks(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()

	srv, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	state := func(name string, props map[string]string) uint16 {
		return servertest.MustState(t, name, props)
	}
	var (
		logAxisY = state("minecraft:oak_log", map[string]string{"axis": "y"}) // placed on ground
		logAxisZ = state("minecraft:oak_log", map[string]string{"axis": "z"}) // placed against N/S wall
		logAxisX = state("minecraft:oak_log", map[string]string{"axis": "x"}) // placed against E/W wall

		furnaceNorth = state("minecraft:furnace", map[string]string{"facing": "north", "lit": "false"}) // player faces south
		furnaceSouth = state("minecraft:furnace", map[string]string{"facing": "south", "lit": "false"}) // player faces north

		slabBottom = state("minecraft:oak_slab", map[string]string{"type": "bottom", "waterlogged": "false"}) // on ground
		slabTop    = state("minecraft:oak_slab", map[string]string{"type": "top", "waterlogged": "false"})    // against wall, high cursor

		stairsNorthBottom = state("minecraft:oak_stairs", map[string]string{
			"facing": "north", "half": "bottom", "shape": "straight", "waterlogged": "false",
		})
		stairsSouthTop = state("minecraft:oak_stairs", map[string]string{
			"facing": "south", "half": "top", "shape": "straight", "waterlogged": "false",
		})
	)

	actor.MoveToGround(4.5, 64, 6.5, true)
	actor.Settle()

	oakLog, _ := registry.ItemID("minecraft:oak_log")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: oakLog, Count: 1})
	watcher.ExpectEquipment(entityID)

	actor.PlaceBlock(0, 63, 5, protocol.FaceTop)
	if got := watcher.ExpectBlockUpdate().State; got != logAxisY {
		t.Errorf("log on ground: state=%d, want %d (axis=y)", got, logAxisY)
	}

	actor.PlaceBlock(0, 64, 5, protocol.FaceNorth)
	if got := watcher.ExpectBlockUpdate().State; got != logAxisZ {
		t.Errorf("log against N face: state=%d, want %d (axis=z)", got, logAxisZ)
	}

	actor.PlaceBlock(0, 64, 5, protocol.FaceEast)
	if got := watcher.ExpectBlockUpdate().State; got != logAxisX {
		t.Errorf("log against E face: state=%d, want %d (axis=x)", got, logAxisX)
	}

	furnace, _ := registry.ItemID("minecraft:furnace")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: furnace, Count: 1})
	watcher.ExpectEquipment(entityID)

	actor.FacePlayer(4.5, 64, 6.5, 0, 0)
	actor.PlaceBlock(3, 63, 5, protocol.FaceTop)
	if got := watcher.ExpectBlockUpdate().State; got != furnaceNorth {
		t.Errorf("furnace facing south player: state=%d, want %d (facing=north)", got, furnaceNorth)
	}

	actor.FacePlayer(4.5, 64, 6.5, 180, 0)
	actor.PlaceBlock(4, 63, 5, protocol.FaceTop)
	if got := watcher.ExpectBlockUpdate().State; got != furnaceSouth {
		t.Errorf("furnace facing north player: state=%d, want %d (facing=south)", got, furnaceSouth)
	}

	slab, _ := registry.ItemID("minecraft:oak_slab")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: slab, Count: 1})
	watcher.ExpectEquipment(entityID)

	actor.PlaceBlock(5, 63, 5, protocol.FaceTop)
	if got := watcher.ExpectBlockUpdate().State; got != slabBottom {
		t.Errorf("slab on ground: state=%d, want %d (type=bottom)", got, slabBottom)
	}

	actor.Send(protocol.IDPlayPlayerInput, func(b *protocol.Buffer) { b.PutU8(protocol.InputSneak) })
	watcher.ExpectMetadata()
	actor.PlaceBlockAt(3, 64, 5, protocol.FaceNorth, 0.8)
	if got := watcher.ExpectBlockUpdate().State; got != slabTop {
		t.Errorf("slab against wall, high cursor: state=%d, want %d (type=top)", got, slabTop)
	}

	stairs, _ := registry.ItemID("minecraft:oak_stairs")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: stairs, Count: 1})
	watcher.ExpectEquipment(entityID)

	actor.FacePlayer(4.5, 64, 6.5, 180, 0)
	actor.PlaceBlock(7, 63, 5, protocol.FaceTop)
	if got := watcher.ExpectBlockUpdate().State; got != stairsNorthBottom {
		t.Errorf("stairs placed looking north: state=%d, want %d", got, stairsNorthBottom)
	}

	actor.FacePlayer(4.5, 64, 6.5, 0, 0)
	actor.PlaceBlockAt(4, 64, 5, protocol.FaceNorth, 0.8)
	if got := watcher.ExpectBlockUpdate().State; got != stairsSouthTop {
		t.Errorf("stairs placed looking south: state=%d, want %d", got, stairsSouthTop)
	}

	if got := srv.BlockAt(0, 64, 5); got != logAxisY {
		t.Errorf("world log at (0,64,5) = %d, want %d", got, logAxisY)
	}
	if got := srv.BlockAt(3, 64, 5); got != furnaceNorth {
		t.Errorf("world furnace at (3,64,5) = %d, want %d", got, furnaceNorth)
	}
	if got := srv.BlockAt(7, 64, 5); got != stairsNorthBottom {
		t.Errorf("world stairs at (7,64,5) = %d, want %d", got, stairsNorthBottom)
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(entityID, "Actor")
}

func trapdoorState(t *testing.T, facing, half string) uint16 {
	t.Helper()
	s, ok := registry.FindState("minecraft:oak_trapdoor", map[string]string{
		"facing": facing, "half": half,
	})
	if !ok {
		t.Fatalf("FindState oak_trapdoor facing=%s half=%s: not found", facing, half)
	}
	return s
}

func observerState(t *testing.T, facing string) uint16 {
	t.Helper()
	s, ok := registry.FindState("minecraft:observer", map[string]string{"facing": facing})
	if !ok {
		t.Fatalf("FindState observer facing=%s: not found", facing)
	}
	return s
}

func pistonState(t *testing.T, facing string) uint16 {
	t.Helper()
	s, ok := registry.FindState("minecraft:piston", map[string]string{"facing": facing})
	if !ok {
		t.Fatalf("FindState piston facing=%s: not found", facing)
	}
	return s
}

func commandBlockState(t *testing.T, name, facing string) uint16 {
	t.Helper()
	s, ok := registry.FindState(name, map[string]string{"facing": facing})
	if !ok {
		t.Fatalf("FindState %s facing=%s: not found", name, facing)
	}
	return s
}

func TestBreakingAFenceUpdatesNeighbours(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()

	srv, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	actor.MoveToGround(4.5, 64, 4.5, true)
	actor.Settle()

	fence, _ := registry.ItemID("minecraft:oak_fence")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: fence, Count: 1})
	watcher.ExpectEquipment(entityID)
	actor.PlaceBlock(5, 63, 5, protocol.FaceTop)
	watcher.ExpectBlockUpdate()
	actor.PlaceBlock(6, 63, 5, protocol.FaceTop)
	watcher.ExpectBlockUpdate() // new fence (west=true)
	watcher.ExpectBlockUpdate() // first fence reconnected (east=true)

	fenceNone := fenceState(t, nil)

	actor.BreakBlock(6, 64, 5)

	got := watcher.ExpectBlockUpdate()
	if got.X != 6 || got.Y != 64 || got.Z != 5 || got.State != 0 {
		t.Errorf("break update = (%d,%d,%d) state %d, want (6,64,5) air", got.X, got.Y, got.Z, got.State)
	}
	got = watcher.ExpectBlockUpdate()
	if got.X != 5 || got.Y != 64 || got.Z != 5 {
		t.Errorf("reconnect update at (%d,%d,%d), want (5,64,5)", got.X, got.Y, got.Z)
	}
	if got.State != fenceNone {
		t.Errorf("reconnected fence state = %d, want %d (no connections)", got.State, fenceNone)
	}
	if got := srv.BlockAt(5, 64, 5); got != fenceNone {
		t.Errorf("world fence after break = %d, want %d", got, fenceNone)
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(entityID, "Actor")
}

func stairsState(t *testing.T, overrides map[string]string) uint16 {
	t.Helper()
	s, ok := registry.FindState("minecraft:oak_stairs", overrides)
	if !ok {
		t.Fatalf("no oak_stairs state for %v", overrides)
	}
	return s
}

func TestPlacingStairsConnects(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()

	srv, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	actor.MoveToGround(4.5, 64, 4.5, true)
	actor.Settle()

	stairs, _ := registry.ItemID("minecraft:oak_stairs")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: stairs, Count: 1})
	watcher.ExpectEquipment(entityID)

	actor.FacePlayer(4.5, 64, 4.5, 180, 0)
	actor.PlaceBlock(5, 63, 5, protocol.FaceTop)
	got := watcher.ExpectBlockUpdate()
	if got.X != 5 || got.Y != 64 || got.Z != 5 || got.State != stairsState(t, map[string]string{"facing": "north", "shape": "straight"}) {
		t.Fatalf("first stair = (%d,%d,%d) state %d, want (5,64,5) north straight", got.X, got.Y, got.Z, got.State)
	}

	actor.FacePlayer(4.5, 64, 4.5, 270, 0)
	actor.PlaceBlock(5, 63, 4, protocol.FaceTop)
	got = watcher.ExpectBlockUpdate()
	if got.X != 5 || got.Y != 64 || got.Z != 4 || got.State != stairsState(t, map[string]string{"facing": "east", "shape": "straight"}) {
		t.Errorf("second stair = (%d,%d,%d) state %d, want (5,64,4) east straight", got.X, got.Y, got.Z, got.State)
	}
	got = watcher.ExpectBlockUpdate()
	if got.X != 5 || got.Y != 64 || got.Z != 5 || got.State != stairsState(t, map[string]string{"facing": "north", "shape": "outer_right"}) {
		t.Errorf("first stair reshape = (%d,%d,%d) state %d, want (5,64,5) north outer_right", got.X, got.Y, got.Z, got.State)
	}

	actor.BreakBlock(5, 64, 4)
	got = watcher.ExpectBlockUpdate()
	if got.X != 5 || got.Y != 64 || got.Z != 4 || got.State != 0 {
		t.Errorf("break update = (%d,%d,%d) state %d, want (5,64,4) air", got.X, got.Y, got.Z, got.State)
	}
	got = watcher.ExpectBlockUpdate()
	if got.X != 5 || got.Y != 64 || got.Z != 5 || got.State != stairsState(t, map[string]string{"facing": "north", "shape": "straight"}) {
		t.Errorf("first stair after break = (%d,%d,%d) state %d, want (5,64,5) north straight", got.X, got.Y, got.Z, got.State)
	}

	actor.FacePlayer(4.5, 64, 4.5, 180, 0)
	actor.PlaceBlock(7, 63, 5, protocol.FaceTop)
	got = watcher.ExpectBlockUpdate()
	if got.X != 7 || got.Y != 64 || got.Z != 5 || got.State != stairsState(t, map[string]string{"facing": "north", "shape": "straight"}) {
		t.Errorf("half test stair = (%d,%d,%d) state %d, want (7,64,5) north straight", got.X, got.Y, got.Z, got.State)
	}
	actor.FacePlayer(4.5, 64, 4.5, 270, 0)
	actor.PlaceBlockAt(7, 64, 5, protocol.FaceNorth, 0.8)
	got = watcher.ExpectBlockUpdate()
	if got.X != 7 || got.Y != 64 || got.Z != 4 || got.State != stairsState(t, map[string]string{"facing": "east", "half": "top", "shape": "straight"}) {
		t.Errorf("top stair = (%d,%d,%d) state %d, want (7,64,4) east top straight", got.X, got.Y, got.Z, got.State)
	}
	if got := srv.BlockAt(7, 64, 5); got != stairsState(t, map[string]string{"facing": "north", "shape": "straight"}) {
		t.Errorf("stair beside a top-half stair = %d, want north straight", got)
	}

	actor.BreakBlock(7, 64, 4)
	got = watcher.ExpectBlockUpdate()
	if got.X != 7 || got.Y != 64 || got.Z != 4 || got.State != 0 {
		t.Errorf("top break update = (%d,%d,%d) state %d, want (7,64,4) air", got.X, got.Y, got.Z, got.State)
	}
	actor.PlaceBlock(7, 63, 4, protocol.FaceTop)
	got = watcher.ExpectBlockUpdate()
	if got.X != 7 || got.Y != 64 || got.Z != 4 || got.State != stairsState(t, map[string]string{"facing": "east", "shape": "straight"}) {
		t.Errorf("second bottom stair = (%d,%d,%d) state %d, want (7,64,4) east straight", got.X, got.Y, got.Z, got.State)
	}
	got = watcher.ExpectBlockUpdate()
	if got.X != 7 || got.Y != 64 || got.Z != 5 || got.State != stairsState(t, map[string]string{"facing": "north", "shape": "outer_right"}) {
		t.Errorf("half test reshape = (%d,%d,%d) state %d, want (7,64,5) north outer_right", got.X, got.Y, got.Z, got.State)
	}

	if got := srv.BlockAt(7, 64, 5); got != stairsState(t, map[string]string{"facing": "north", "shape": "outer_right"}) {
		t.Errorf("world stair = %d, want north outer_right", got)
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(entityID, "Actor")
}

func TestPlacingAStairInWaterWaterlogsIt(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()

	srv, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	actor.MoveToGround(4.5, 64, 4.5, true)
	actor.Settle()

	water, ok := registry.FindState("minecraft:water", map[string]string{"level": "0"})
	if !ok || !srv.SetBlock(5, 64, 5, water) {
		t.Fatal("could not stand the water")
	}

	stairs, _ := registry.ItemID("minecraft:oak_stairs")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: stairs, Count: 1})
	watcher.ExpectEquipment(entityID)

	actor.FacePlayer(4.5, 64, 4.5, 180, 0)
	actor.PlaceBlock(5, 63, 5, protocol.FaceTop)

	want := stairsState(t, map[string]string{"facing": "north", "waterlogged": "true"})
	got := watcher.ExpectBlockUpdate()
	if got.X != 5 || got.Y != 64 || got.Z != 5 || got.State != want {
		t.Fatalf("stair in water = (%d,%d,%d) state %d, want (5,64,5) north waterlogged=true", got.X, got.Y, got.Z, got.State)
	}
	if srv.BlockAt(5, 64, 5) != want {
		t.Errorf("world stair in water = %d, want %d", srv.BlockAt(5, 64, 5), want)
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(entityID, "Actor")
}

func TestPlacingWallsConnects(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()

	_, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	actor.MoveToGround(4.5, 64, 4.5, true)
	actor.Settle()

	wall, _ := registry.ItemID("minecraft:cobblestone_wall")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: wall, Count: 1})
	watcher.ExpectEquipment(entityID)

	actor.PlaceBlock(5, 63, 5, protocol.FaceTop)
	wallPost := wallState(t, map[string]string{
		"up": "true", "north": "none", "south": "none", "east": "none", "west": "none",
	})
	if got := watcher.ExpectBlockUpdate(); got.State != wallPost {
		t.Errorf("first wall state = %d, want %d (post up, no connections)", got.State, wallPost)
	}

	actor.PlaceBlock(6, 63, 5, protocol.FaceTop)
	wallWestLow := wallState(t, map[string]string{
		"up": "true", "north": "none", "south": "none", "east": "none", "west": "low",
	})
	wallEastLow := wallState(t, map[string]string{
		"up": "true", "north": "none", "south": "none", "east": "low", "west": "none",
	})

	got := watcher.ExpectBlockUpdate()
	if got.State != wallWestLow {
		t.Errorf("second wall state = %d, want %d (west=low)", got.State, wallWestLow)
	}
	got = watcher.ExpectBlockUpdate()
	if got.State != wallEastLow {
		t.Errorf("first wall reconnected state = %d, want %d (east=low)", got.State, wallEastLow)
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(entityID, "Actor")
}

func TestPickBlockFillsEmptySelectedSlot(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()

	_, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	stone, _ := registry.ItemID("minecraft:stone")
	if state := registry.BlockStates["minecraft:stone"]; state == 0 {
		t.Fatalf("stone block state is 0; the registry did not load")
	}

	actor.PickBlock(0, 63, 0)

	heldData := actor.ExpectPlay(protocol.IDPlayHeldItem)
	if got := protocol.NewReader(heldData).ReadVarInt(); got != 0 {
		t.Errorf("held item = %d, want 0 (the selection stays put)", got)
	}
	slotData := actor.ExpectPlay(protocol.IDPlayContainerSlot)
	r := protocol.NewReader(slotData)
	if got := r.ReadVarInt(); got != 0 {
		t.Errorf("window ID = %d, want 0 (the player's inventory)", got)
	}
	r.ReadVarInt() // state ID
	if got := r.ReadI16(); got != player.HotbarSlot {
		t.Errorf("slot = %d, want %d (the selected hotbar slot)", got, player.HotbarSlot)
	}
	stack, _ := r.ReadSlot()
	if stack.ItemID != stone || stack.Count != 1 {
		t.Errorf("slot = %+v, want a single stone", stack)
	}
	if err := r.Err(); err != nil {
		t.Fatalf("set container slot: %v", err)
	}

	entries := watcher.ExpectEquipment(entityID)
	if got := servertest.EquipEntry(entries, protocol.EquipMainHand); got.ItemID != stone || got.Count != 1 {
		t.Errorf("main hand = %+v, want a single stone", got)
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(entityID, "Actor")
}

var blockNoise = servertest.EntityMoves.With(
	protocol.IDPlayUpdateTime)

func TestPickBlockSurvivalSwapsTheHeldSlotForTheInventoryItem(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalConfig()

	srv, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	stone, _ := registry.ItemID("minecraft:stone")
	diamond, _ := registry.ItemID("minecraft:diamond")
	srv.GiveSlot("Actor", player.HotbarSlot, protocol.ItemStack{ItemID: diamond, Count: 1})
	srv.GiveSlot("Actor", player.MainSlot, protocol.ItemStack{ItemID: stone, Count: 32})

	actor.PickBlock(0, 63, 0)

	sawHeld, sawHotbar, sawMain := false, false, false
	for gotID, data := range actor.Packets(servertest.ExpectTimeout) {
		if blockNoise.Has(gotID) {
			continue
		}
		switch gotID {
		case protocol.IDPlayHeldItem:
			if got := protocol.NewReader(data).ReadVarInt(); got != 1 {
				t.Errorf("held item = %d, want 1 (the empty slot the pick chose)", got)
			}
			sawHeld = true
		case protocol.IDPlayContainerSlot:
			r := protocol.NewReader(data)
			if got := r.ReadVarInt(); got != 0 {
				t.Errorf("window ID = %d, want 0 (the player's inventory)", got)
			}
			r.ReadVarInt() // state ID
			slot := r.ReadI16()
			stack, _ := r.ReadSlot()
			switch slot {
			case player.HotbarSlot + 1:
				if stack.ItemID != stone || stack.Count != 32 {
					t.Errorf("held slot = %+v, want the stone from the main inventory", stack)
				}
				sawHotbar = true
			case player.MainSlot:
				if !stack.Empty() {
					t.Errorf("main slot = %+v, want it emptied by the swap", stack)
				}
				sawMain = true
			default:
				t.Errorf("container slot = %d, want %d or %d", slot, player.HotbarSlot+1, player.MainSlot)
			}
			if err := r.Err(); err != nil {
				t.Fatalf("set container slot: %v", err)
			}
		default:
			t.Fatalf("unexpected packet 0x%02X after pick block", gotID)
		}
		if sawHeld && sawHotbar && sawMain {
			break
		}
	}
	if !sawHeld || !sawHotbar || !sawMain {
		t.Fatalf("pick block response incomplete within %s (held %v, hotbar %v, main %v)", servertest.ExpectTimeout, sawHeld, sawHotbar, sawMain)
	}

	actor.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(1) })
	actor.ExpectPlay(protocol.IDPlayPingResponse)

	if got := srv.InventorySlot("Actor", player.HotbarSlot+1); got.ItemID != stone || got.Count != 32 {
		t.Errorf("hotbar slot 1 = %+v, want the stone", got)
	}
	if got := srv.InventorySlot("Actor", player.HotbarSlot); got.ItemID != diamond || got.Count != 1 {
		t.Errorf("hotbar slot 0 = %+v, want the diamond it kept", got)
	}
	if got := srv.InventorySlot("Actor", player.MainSlot); !got.Empty() {
		t.Errorf("main slot = %+v, want it emptied by the swap", got)
	}
	entries := watcher.ExpectEquipment(entityID)
	if got := servertest.EquipEntry(entries, protocol.EquipMainHand); got.ItemID != stone || got.Count != 32 {
		t.Errorf("main hand = %+v, want the stone from the main inventory", got)
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(entityID, "Actor")
}

func TestPlacingABlockReplacesShortGrass(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()

	srv, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	actor.MoveToGround(4.5, 64, 4.5, true)
	actor.Settle()

	dirt, _ := registry.ItemID("minecraft:dirt")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: dirt, Count: 1})
	watcher.ExpectEquipment(entityID)
	actor.PlaceBlock(5, 63, 5, protocol.FaceTop)

	dirtState := registry.BlockStates["minecraft:dirt"]
	if got := watcher.ExpectBlockUpdate(); got.State != dirtState {
		t.Errorf("dirt state = %d, want %d", got.State, dirtState)
	}
	if got := actor.ExpectBlockChange(); got.State != dirtState {
		t.Errorf("actor dirt state = %d, want %d", got.State, dirtState)
	}

	grass, _ := registry.ItemID("minecraft:short_grass")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: grass, Count: 1})
	watcher.ExpectEquipment(entityID)
	actor.PlaceBlock(5, 64, 5, protocol.FaceTop)

	grassState := registry.BlockStates["minecraft:short_grass"]
	if got := watcher.ExpectBlockUpdate(); got.State != grassState {
		t.Errorf("grass state = %d, want %d", got.State, grassState)
	}
	if got := actor.ExpectBlockChange(); got.State != grassState {
		t.Errorf("actor grass state = %d, want %d", got.State, grassState)
	}

	stone, _ := registry.ItemID("minecraft:stone")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: stone, Count: 1})
	watcher.ExpectEquipment(entityID)
	actor.PlaceBlock(5, 65, 5, protocol.FaceTop)

	got := watcher.ExpectBlockUpdate()
	if got.State != 1 {
		t.Errorf("stone state = %d, want 1 (stone)", got.State)
	}
	if got.X != 5 || got.Y != 65 || got.Z != 5 {
		t.Errorf("stone placed at (%d,%d,%d), want (5,65,5) (replacing grass)", got.X, got.Y, got.Z)
	}
	if got := actor.ExpectBlockChange(); got.State != 1 {
		t.Errorf("actor stone state = %d, want 1 (stone)", got.State)
	}

	if got := srv.BlockAt(5, 65, 5); got != 1 {
		t.Errorf("world block at (5,65,5) = %d, want 1 (stone replaced grass)", got)
	}
	if got := srv.BlockAt(5, 66, 5); got != 0 {
		t.Errorf("world block at (5,66,5) = %d, want 0 (stone did not go above)", got)
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(entityID, "Actor")
}

func TestPlacingABlockReplacesWater(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()

	srv, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	actor.MoveToGround(4.5, 64, 4.5, true)
	actor.Settle()

	waterState := registry.AllStates["minecraft:water"][0].ID
	srv.SetBlock(5, 64, 5, waterState)
	if got := srv.BlockAt(5, 64, 5); got != waterState {
		t.Fatalf("setup: water = %d, want %d", got, waterState)
	}

	stone, _ := registry.ItemID("minecraft:stone")
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: stone, Count: 1})
	watcher.ExpectEquipment(entityID)
	actor.PlaceBlock(5, 64, 5, protocol.FaceTop)

	got := watcher.ExpectBlockUpdate()
	if got.State != 1 {
		t.Errorf("stone state = %d, want 1 (stone)", got.State)
	}
	if got.X != 5 || got.Y != 64 || got.Z != 5 {
		t.Errorf("stone placed at (%d,%d,%d), want (5,64,5) (replacing water)", got.X, got.Y, got.Z)
	}
	if got := actor.ExpectBlockChange(); got.State != 1 {
		t.Errorf("actor stone state = %d, want 1 (stone)", got.State)
	}

	if got := srv.BlockAt(5, 64, 5); got != 1 {
		t.Errorf("world block = %d, want 1 (stone replaced water)", got)
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(entityID, "Actor")
}

func TestADigBeyondReachBreaksNothing(t *testing.T) {
	t.Parallel()
	cfg := servertest.CombatTestConfig() // survival, the mode a dig costs something in
	srv, actor, _ := servertest.JoinAs(t, cfg, "Digger")
	actor.MoveToGround(2.5, 64, 5.5, true)
	actor.Settle()
	srv.GiveSlot("Digger", player.HotbarSlot, servertest.EnchantedStack(t, "minecraft:diamond_pickaxe", "minecraft:efficiency", 5))
	servertest.RunTicks(t, srv, 1)

	stone := servertest.BlockState(t, "minecraft:stone")
	srv.SetBlock(8, 65, 5, stone) // the box's near face 5.5 from the eye
	srv.SetBlock(7, 65, 5, stone) // the box's near face 4.5 from the eye

	actor.BreakBlock(8, 65, 5)
	if got := actor.ExpectBlockAck(); got != 1 {
		actor.T.Errorf("the refused dig acked sequence %d, want 1", got)
	}
	if got := srv.BlockAt(8, 65, 5); got != stone {
		actor.T.Errorf("the block past the reach broke, want it standing")
	}

	actor.BreakBlock(7, 65, 5)
	if got := actor.ExpectBlockAck(); got != 1 {
		actor.T.Errorf("the taken dig acked sequence %d, want 1", got)
	}
	if got := srv.BlockAt(7, 65, 5); got != 0 {
		actor.T.Errorf("the block within the reach stands, want it broken")
	}
}

func TestAPlacementBeyondReachPlacesNothing(t *testing.T) {
	t.Parallel()
	srv, builder, _ := servertest.JoinAs(t, servertest.CombatTestConfig(), "Builder")
	builder.MoveToGround(2.5, 64, 5.5, true)
	builder.Settle()

	stone := servertest.BlockState(t, "minecraft:stone")
	dirt := servertest.MustItemID(t, "minecraft:dirt")
	srv.SetBlock(8, 65, 5, stone) // the box's near face 5.5 from the eye
	srv.GiveSlot("Builder", player.HotbarSlot, protocol.ItemStack{ItemID: dirt, Count: 1})

	builder.PlaceBlock(8, 65, 5, protocol.FaceTop)
	if got := builder.ExpectBlockAck(); got != 1 {
		builder.T.Errorf("the refused placement acked sequence %d, want 1", got)
	}
	if got := srv.BlockAt(8, 66, 5); got != 0 {
		builder.T.Errorf("a block was built past the reach, want nothing placed")
	}

	builder.PlaceBlock(7, 65, 5, protocol.FaceTop)
	if got := builder.ExpectBlockAck(); got != 1 {
		builder.T.Errorf("the taken placement acked sequence %d, want 1", got)
	}
	if got := srv.BlockAt(7, 65, 5); got == 0 {
		builder.T.Errorf("nothing was built within the reach, want the dirt placed")
	}
}

func TestPlacingConnectingBlocksConnects(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, item string }{
		{"fence", "minecraft:oak_fence"},
		{"bars", "minecraft:iron_bars"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			state := func(overrides map[string]string) uint16 {
				s, ok := registry.FindState(tc.item, overrides)
				if !ok {
					t.Fatalf("FindState %s %v: not found", tc.item, overrides)
				}
				return s
			}
			srv, connect := servertest.Start(t, servertest.BlockTestConfig())
			watcher := connect().Join("Watcher")
			actor := connect().Join("Actor")
			entityID := watcher.ExpectPlayerAdded("Actor")
			watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

			actor.MoveToGround(4.5, 64, 4.5, true)
			actor.Settle()

			item, _ := registry.ItemID(tc.item)
			actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: item, Count: 1})
			watcher.ExpectEquipment(entityID)

			actor.PlaceBlock(5, 63, 5, protocol.FaceTop)
			none := state(nil)
			if got := watcher.ExpectBlockUpdate(); got.State != none {
				t.Errorf("first state = %d, want %d (no connections)", got.State, none)
			}

			actor.PlaceBlock(6, 63, 5, protocol.FaceTop)
			west := state(map[string]string{"west": "true"})
			east := state(map[string]string{"east": "true"})

			got := watcher.ExpectBlockUpdate()
			if got.State != west {
				t.Errorf("second state = %d, want %d (west=true)", got.State, west)
			}
			if got.X != 6 || got.Y != 64 || got.Z != 5 {
				t.Errorf("second at (%d,%d,%d), want (6,64,5)", got.X, got.Y, got.Z)
			}
			got = watcher.ExpectBlockUpdate()
			if got.State != east {
				t.Errorf("first reconnected state = %d, want %d (east=true)", got.State, east)
			}
			if got.X != 5 || got.Y != 64 || got.Z != 5 {
				t.Errorf("first reconnect at (%d,%d,%d), want (5,64,5)", got.X, got.Y, got.Z)
			}

			if got := srv.BlockAt(5, 64, 5); got != east {
				t.Errorf("world at (5,64,5) = %d, want %d", got, east)
			}
			if got := srv.BlockAt(6, 64, 5); got != west {
				t.Errorf("world at (6,64,5) = %d, want %d", got, west)
			}

			actor.Conn.Close()
			watcher.ExpectPlayerRemoved(entityID, "Actor")
		})
	}
}

func TestBlockChangeReachesEveryone(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		stone      bool
		x, y, z    int32
		wantBefore uint16
		wantAfter  uint16
	}{
		{"break", false, 0, 63, 0, 1, 0},
		{"place", true, 5, 64, 0, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, connect := servertest.Start(t, servertest.BlockTestConfig())
			watcher := connect().Join("Watcher")
			actor := connect().Join("Actor")
			entityID := watcher.ExpectPlayerAdded("Actor")
			watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

			if tc.stone {
				stone, _ := registry.ItemID("minecraft:stone")
				actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: stone, Count: 1})
				watcher.ExpectEquipment(entityID)
			}

			if got := srv.BlockAt(tc.x, tc.y, tc.z); got != tc.wantBefore {
				t.Fatalf("block before = %d, want %d", got, tc.wantBefore)
			}
			if tc.stone {
				actor.PlaceBlock(tc.x, tc.y-1, tc.z, protocol.FaceTop)
			} else {
				actor.BreakBlock(tc.x, tc.y, tc.z)
			}

			got := watcher.ExpectBlockUpdate()
			if got.X != tc.x || got.Y != tc.y || got.Z != tc.z {
				t.Errorf("block update at (%d, %d, %d), want (%d, %d, %d)", got.X, got.Y, got.Z, tc.x, tc.y, tc.z)
			}
			if got.State != tc.wantAfter {
				t.Errorf("block state after = %d, want %d", got.State, tc.wantAfter)
			}
			if seq := actor.ExpectBlockAck(); seq != 1 {
				t.Errorf("block ack sequence = %d, want 1", seq)
			}
			if got := srv.BlockAt(tc.x, tc.y, tc.z); got != tc.wantAfter {
				t.Errorf("block after = %d, want %d", got, tc.wantAfter)
			}

			actor.Conn.Close()
			watcher.ExpectPlayerRemoved(entityID, "Actor")
		})
	}
}

func TestPlacingOnAnOccupiedSpotIsRejected(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		reach   bool
		x, y, z int32
		want    uint16
	}{
		{"player", false, 0, 63, 0, 0},
		{"stone", true, 5, 63, 5, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, connect := servertest.Start(t, servertest.BlockTestConfig())
			watcher := connect().Join("Watcher")
			actor := connect().Join("Actor")
			entityID := watcher.ExpectPlayerAdded("Actor")
			watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

			if tc.reach {
				actor.MoveToGround(4.5, 64, 4.5, true)
				actor.Settle()
			}

			stone, _ := registry.ItemID("minecraft:stone")
			actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: stone, Count: 1})
			watcher.ExpectEquipment(entityID)

			if tc.reach {
				actor.PlaceBlock(tc.x, tc.y, tc.z, protocol.FaceTop)
				if got := watcher.ExpectBlockUpdate(); got.State != 1 {
					t.Errorf("first stone state = %d, want 1", got.State)
				}
				actor.ExpectBlockChange()
			}

			actor.PlaceBlock(tc.x, tc.y, tc.z, protocol.FaceTop)
			if seq := actor.ExpectBlockAck(); seq != 1 {
				t.Errorf("rejected place ack = %d, want 1", seq)
			}
			if got := srv.BlockAt(tc.x, tc.y+1, tc.z); got != tc.want {
				t.Errorf("world block = %d, want %d", got, tc.want)
			}

			watcher.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(1) })
			watcher.ExpectPlay(protocol.IDPlayPingResponse)

			actor.Conn.Close()
			watcher.ExpectPlayerRemoved(entityID, "Actor")
		})
	}
}
