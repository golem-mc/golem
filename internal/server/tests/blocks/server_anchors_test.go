package blocks

import (
	"math"
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

func anchorStateOf(charges int) uint16 {
	state, ok := registry.FindState("minecraft:respawn_anchor",
		map[string]string{"charges": strconv.Itoa(charges)})
	if !ok {
		panic("no respawn anchor state with " + strconv.Itoa(charges) + " charges")
	}
	return state
}

func clearedByBlast(state uint16) bool {
	name, _ := servertest.StateProps(state)
	return state == 0 || name == "minecraft:fire"
}

func expectAnchorCharges(t *testing.T, srv *server.Server, dimension string, x, y, z int32, want int) {
	t.Helper()
	state := srv.BlockAt(x, y, z)
	if dimension != "" {
		state = srv.BlockInDimension(dimension, x, y, z)
	}
	if name, props := servertest.StateProps(state); name != "minecraft:respawn_anchor" || props["charges"] != strconv.Itoa(want) {
		gotName, gotProps := name, props["charges"]
		if gotName != "minecraft:respawn_anchor" {
			t.Fatalf("block at (%d,%d,%d) is %q, want the anchor", x, y, z, gotName)
		}
		t.Errorf("anchor at (%d,%d,%d) holds %q charges, want %d", x, y, z, gotProps, want)
	}
}

func useBlockWith(c *servertest.Client, hand, x, y, z int32) {
	c.T.Helper()
	c.Send(protocol.IDPlayUseItemOn, func(b *protocol.Buffer) {
		b.PutVarInt(hand)
		b.PutPosition(x, y, z)
		b.PutVarInt(protocol.FaceTop)
		b.PutF32(0.5)
		b.PutF32(0.5)
		b.PutF32(0.5)
		b.PutBool(false)
		b.PutBool(false)
		b.PutVarInt(1)
	})
}

func anchorScene(t *testing.T, name string, charges int) (*server.Server, *servertest.Client, int32, [3]int32) {
	t.Helper()
	cfg := servertest.SurvivalTestConfig()
	cfg.ViewDistance = config.MinDistance
	srv, c, entityID := servertest.JoinAs(t, cfg, name, servertest.OpsListing(t, name))

	srv.SetPlayerGameMode(name, 1)
	srv.MovePlayerToDimension(name, world.NetherName, 85, 40, 85)
	if !c.Pump(servertest.JoinTimeout, nil, func(int32, []byte) bool {
		return srv.PlayerDimension(name) == world.NetherName &&
			srv.ChunkLoadedInDimension(world.NetherName, 88, 88)
	}) {
		t.Fatal("the nether never arrived around the anchor's room")
	}
	netherrack, ok := registry.FindState("minecraft:netherrack", nil)
	if !ok {
		t.Fatal("the block registry has no minecraft:netherrack")
	}
	for x := int32(86); x <= 90; x++ {
		for z := int32(86); z <= 90; z++ {
			srv.SetBlockInDimension(world.NetherName, x, 39, z, netherrack)
			for y := int32(40); y <= 43; y++ {
				srv.SetBlockInDimension(world.NetherName, x, y, z, 0)
			}
		}
	}
	for _, cell := range [][3]int32{{88, 39, 88}, {88, 40, 88}, {88, 43, 88}, {88, 41, 87}} {
		want := netherrack
		if cell[1] > 39 {
			want = 0
		}
		if got := srv.BlockInDimension(world.NetherName, cell[0], cell[1], cell[2]); got != want {
			t.Fatalf("the anchor's room came out wrong at (%d,%d,%d): %d, want %d",
				cell[0], cell[1], cell[2], got, want)
		}
	}
	if !srv.SetBlockInDimension(world.NetherName, 88, 40, 88, anchorStateOf(charges)) {
		t.Fatal("could not stand the anchor")
	}
	c.StandAt(85.5, 40, 85.5, 0)
	srv.SetPlayerGameMode(name, 0)
	return srv, c, entityID, [3]int32{88, 40, 88}
}

func expectAnchorDeplete(c *servertest.Client, x, y, z int32) {
	c.T.Helper()
	soundID, ok := registry.SoundEventID("minecraft:block.respawn_anchor.deplete")
	if !ok {
		c.T.Fatal("the sound registry has no respawn anchor deplete")
	}
	if !c.Pump(servertest.ExpectTimeout, nil, func(id int32, data []byte) bool {
		if id != protocol.IDPlaySoundEffect {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != soundID+1 || r.ReadVarInt() != protocol.SoundCategoryBlock {
			return false
		}
		if r.ReadI32() != x*8 || r.ReadI32() != y*8 || r.ReadI32() != z*8 {
			return false
		}
		volume, pitch := r.ReadF32(), r.ReadF32()
		return volume == 1 && pitch == 1
	}) {
		c.T.Fatal("the anchor's spent charge never sounded for the fresh body")
	}
}

func TestGlowstoneChargesARespawnAnchorUntilItIsFull(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Miner")

	if !srv.SetBlock(5, 64, 0, anchorStateOf(0)) {
		t.Fatal("could not stand the anchor")
	}
	c.StandAt(0.5, 64, 0.5, 0)

	c.UseBlock(5, 64, 0)
	c.Settle()
	expectAnchorCharges(t, srv, "", 5, 64, 0, 0)
	if _, _, ok := srv.SpawnPointOf("Miner"); ok {
		t.Error("a bare click on the empty anchor set a spawn point")
	}

	srv.GiveSlot("Miner", player.HotbarSlot,
		protocol.ItemStack{ItemID: servertest.ItemIDOrDie(t, "minecraft:glowstone"), Count: 5})
	for i := 1; i <= 4; i++ {
		c.PlaceBlock(5, 64, 0, protocol.FaceTop)
		c.Settle()
		expectAnchorCharges(t, srv, "", 5, 64, 0, i)
		if got := srv.InventorySlot("Miner", player.HotbarSlot); got.Count != int32(5-i) {
			t.Errorf("after the %dth charge the glowstone count = %d, want %d", i, got.Count, 5-i)
		}
	}

	c.PlaceBlock(5, 64, 0, protocol.FaceTop)
	c.Settle()
	for _, pos := range [][3]int32{{5, 64, 0}, {5, 63, 1}} {
		if state := srv.BlockAt(pos[0], pos[1], pos[2]); !clearedByBlast(state) {
			name, _ := servertest.StateProps(state)
			t.Errorf("block at (%d,%d,%d) survived the anchor: %q", pos[0], pos[1], pos[2], name)
		}
	}
	if got := srv.InventorySlot("Miner", player.HotbarSlot); got.Count != 1 {
		t.Errorf("the refused glowstone's count = %d, want 1", got.Count)
	}
}

func TestAFullAnchorInTheNetherRefusesAGlowstone(t *testing.T) {
	t.Parallel()
	srv, c, _, at := anchorScene(t, "Anchorer", 4)
	srv.GiveSlot("Anchorer", player.HotbarSlot,
		protocol.ItemStack{ItemID: servertest.ItemIDOrDie(t, "minecraft:glowstone"), Count: 1})

	c.PlaceBlock(at[0], at[1], at[2], protocol.FaceTop)
	c.ExpectSystemChat("block.minecraft.set_spawn", false)
	c.Settle()
	expectAnchorCharges(t, srv, world.NetherName, at[0], at[1], at[2], 4)
	if got := srv.InventorySlot("Anchorer", player.HotbarSlot); got.Count != 1 {
		t.Errorf("the refused glowstone's count = %d, want 1", got.Count)
	}
	if spawn, forced, ok := srv.SpawnPointOf("Anchorer"); !ok || forced ||
		spawn != (world.SpawnPos{X: at[0], Y: at[1], Z: at[2]}) {
		t.Errorf("spawn point after the click = (%d,%d,%d) forced %v, %v; want the anchor's cell, unforced, true",
			spawn.X, spawn.Y, spawn.Z, forced, ok)
	}
}

func TestTheNetherAnchorSetsItsSpawnPoint(t *testing.T) {
	t.Parallel()
	srv, c, _, at := anchorScene(t, "Sleeper", 2)

	c.UseBlock(at[0], at[1], at[2])
	c.ExpectSystemChat("block.minecraft.set_spawn", false)
	c.Settle()
	if spawn, forced, ok := srv.SpawnPointOf("Sleeper"); !ok || forced ||
		spawn != (world.SpawnPos{X: at[0], Y: at[1], Z: at[2]}) {
		t.Errorf("spawn point after the click = (%d,%d,%d) forced %v, %v; want the anchor's cell, unforced, true",
			spawn.X, spawn.Y, spawn.Z, forced, ok)
	}
	expectAnchorCharges(t, srv, world.NetherName, at[0], at[1], at[2], 2)

	c.UseBlock(at[0], at[1], at[2])
	if chats := c.SystemChatsBeforeSettle(); len(chats) != 0 {
		t.Errorf("the second click produced %d system chats, want none: the point did not move", len(chats))
	}
	expectAnchorCharges(t, srv, world.NetherName, at[0], at[1], at[2], 2)
}

func TestAChargedAnchorExplodesInTheEnd(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Ender")

	arrival := world.EndArrival()
	ax, ay, az := arrival.X+2, arrival.Y, arrival.Z
	srv.MovePlayerToDimension("Ender", world.EndName,
		float64(arrival.X), float64(arrival.Y), float64(arrival.Z))
	if !c.Pump(servertest.JoinTimeout, nil, func(int32, []byte) bool {
		return srv.PlayerDimension("Ender") == world.EndName &&
			srv.ChunkLoadedInDimension(world.EndName, ax, az)
	}) {
		t.Fatal("the end never arrived around the anchor")
	}
	if !srv.SetBlockInDimension(world.EndName, ax, ay, az, anchorStateOf(3)) {
		t.Fatal("could not stand the anchor on the platform")
	}
	obsidian, ok := registry.FindState("minecraft:obsidian", nil)
	if !ok {
		t.Fatal("the block registry has no minecraft:obsidian")
	}

	c.UseBlock(ax, ay, az)
	c.Settle()
	if got := srv.BlockInDimension(world.EndName, ax, ay, az); !clearedByBlast(got) {
		name, _ := servertest.StateProps(got)
		t.Errorf("the anchor at (%d,%d,%d) survived its use: %q", ax, ay, az, name)
	}
	if got := srv.BlockInDimension(world.EndName, ax, ay-1, az); got != obsidian {
		name, _ := servertest.StateProps(got)
		t.Errorf("the platform under the anchor at (%d,%d,%d) = %q, want obsidian", ax, ay-1, az, name)
	}
}

func TestANetherAnchorRespawnSpendsItsCharge(t *testing.T) {
	t.Parallel()
	srv, c, entityID, at := anchorScene(t, "Wanderer", 0)
	release := srv.HoldChunkInDimension(world.NetherName, at[0], at[2])
	defer release()
	beside := player.Position{X: 88.5, Y: 40, Z: 87.5}
	srv.GiveSlot("Wanderer", player.HotbarSlot,
		protocol.ItemStack{ItemID: servertest.ItemIDOrDie(t, "minecraft:glowstone"), Count: 2})
	for i := 1; i <= 2; i++ {
		c.PlaceBlock(at[0], at[1], at[2], protocol.FaceTop)
		c.Settle()
		expectAnchorCharges(t, srv, world.NetherName, at[0], at[1], at[2], i)
	}
	c.UseBlock(at[0], at[1], at[2])
	c.ExpectSystemChat("block.minecraft.set_spawn", false)
	c.Settle()

	pos, noBlock := servertest.KillAndRespawn(t, c, entityID, "Wanderer")
	if noBlock {
		t.Error("the first respawn said no respawn block")
	}
	if pos.X != beside.X || pos.Y != beside.Y || pos.Z != beside.Z {
		t.Errorf("the first respawn = (%v, %v, %v), want the cell beside the anchor (%v, %v, %v)",
			pos.X, pos.Y, pos.Z, beside.X, beside.Y, beside.Z)
	}
	const wantYaw = 0xb6a5cfad // -4.94156E-6f
	if got := math.Float32bits(pos.Yaw); got != wantYaw {
		t.Errorf("respawn yaw = %v (%#08x), want %#08x", pos.Yaw, got, wantYaw)
	}
	if got := srv.PlayerDimension("Wanderer"); got != world.NetherName {
		t.Errorf("the respawn left the body in %s, want the nether", got)
	}
	expectAnchorCharges(t, srv, world.NetherName, at[0], at[1], at[2], 1)
	expectAnchorDeplete(c, at[0], at[1], at[2])
	c.MarkLoaded()

	pos, noBlock = servertest.KillAndRespawn(t, c, entityID, "Wanderer")
	if noBlock {
		t.Error("the second respawn said no respawn block")
	}
	if pos.X != beside.X || pos.Z != beside.Z {
		t.Errorf("the second respawn = (%v, %v, %v), want the cell beside the anchor",
			pos.X, pos.Y, pos.Z)
	}
	expectAnchorCharges(t, srv, world.NetherName, at[0], at[1], at[2], 0)
	if spawn, _, ok := srv.SpawnPointOf("Wanderer"); !ok ||
		spawn != (world.SpawnPos{X: at[0], Y: at[1], Z: at[2]}) {
		t.Errorf("the point after the second respawn = (%d,%d,%d), %v; want the anchor's cell, kept",
			spawn.X, spawn.Y, spawn.Z, ok)
	}
	c.MarkLoaded()

	pos, noBlock = servertest.KillAndRespawn(t, c, entityID, "Wanderer")
	if !noBlock {
		t.Error("the out-of-charges anchor's respawn told no missing block")
	}
	if pos.X != 0.5 || pos.Y != 64 || pos.Z != 0.5 {
		t.Errorf("the third respawn = (%v, %v, %v), want the world spawn (0.5, 64, 0.5)",
			pos.X, pos.Y, pos.Z)
	}
	if got := srv.PlayerDimension("Wanderer"); got != world.DimensionName {
		t.Errorf("the third respawn left the body in %s, want the overworld", got)
	}
	if _, _, ok := srv.SpawnPointOf("Wanderer"); ok {
		t.Error("the refused point was kept")
	}
	expectAnchorCharges(t, srv, world.NetherName, at[0], at[1], at[2], 0)
	c.MarkLoaded()
	c.Settle()

	c.ChatCommand("execute in minecraft:the_nether run spawnpoint @s 88 40 88")
	cx, cy, cz := int64(at[0]), int64(at[1]), int64(at[2])
	zero := float32(0)
	servertest.AwaitCommandFeedbackText(t, c, "commands.spawnpoint.success.single",
		protocol.Text{Number: &cx}, protocol.Text{Number: &cy}, protocol.Text{Number: &cz},
		protocol.Text{Float: &zero}, protocol.Text{Float: &zero},
		protocol.Text{Text: world.NetherName}, servertest.PlayerDisplayComponent("Wanderer"))
	pos, noBlock = servertest.KillAndRespawn(t, c, entityID, "Wanderer")
	if noBlock {
		t.Error("the forced point's respawn said no respawn block")
	}
	if pos.X != beside.X || pos.Z != beside.Z {
		t.Errorf("the fourth respawn = (%v, %v, %v), want the cell beside the anchor",
			pos.X, pos.Y, pos.Z)
	}
	if got := srv.PlayerDimension("Wanderer"); got != world.NetherName {
		t.Errorf("the fourth respawn brought the body to %s, want the nether", got)
	}
	expectAnchorCharges(t, srv, world.NetherName, at[0], at[1], at[2], 0)
	if spawn, forced, ok := srv.SpawnPointOf("Wanderer"); !ok || !forced ||
		spawn != (world.SpawnPos{X: at[0], Y: at[1], Z: at[2]}) {
		t.Errorf("the forced point after its respawn = (%d,%d,%d) forced %v, %v; want the anchor's cell, forced, kept",
			spawn.X, spawn.Y, spawn.Z, forced, ok)
	}
	expectAnchorDeplete(c, at[0], at[1], at[2])
}

func TestBiomeRespawnAnchor(t *testing.T) {
	t.Cleanup(func() {
		entity.ApplyPackBiomeSpawns(nil)
		registry.ApplyPackBiomeClimates(nil)
		registry.ApplyPackRegistries(nil)
		registry.ApplyPackBiomeEnvAttributes(nil)
	})
	cfg := servertest.SurvivalTestConfig()
	cfg.LevelName = t.TempDir()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	servertest.WritePackFile(t, cfg, "plains_anchors", "minecraft/worldgen/biome/plains.json", `{
		"has_precipitation": true, "temperature": 0.8, "downfall": 0.4,
		"effects": {"water_color": "#3f76e4"}, "carvers": [], "features": [],
		"attributes": {"minecraft:gameplay/respawn_anchor_works": true}
	}`)
	const name = "Anchorer"
	events := make(chan plugin.PlayerRespawnEvent, 1)
	srv := servertest.NewTestServerWithPlugins(t, cfg, []plugin.Registration{
		{Name: "observe_respawn", Plugin: observeRespawn{events}},
	}, servertest.OpsListing(t, name))
	c := servertest.DialServer(t, srv)
	entityID := c.JoinAs(name)
	c.Settle()
	servertest.HoldTicks(t, srv)
	const plainsX, desertX, y, z = 16, 14, 64, 8
	srv.SetOverworldBiome(plainsX, z, "minecraft:plains")
	srv.SetOverworldBiome(desertX, z, "minecraft:desert")
	if !srv.SetBlock(plainsX, y, z, anchorStateOf(0)) {
		t.Fatal("could not place the plains anchor")
	}
	srv.GiveSlot(name, player.HotbarSlot, protocol.ItemStack{ItemID: int32(registry.ItemGlowstone), Count: 2})
	c.StandAt(13.5, y, z+0.5, 0)
	for charges := 1; charges <= 2; charges++ {
		c.PlaceBlock(plainsX, y, z, protocol.FaceTop)
		c.Settle()
		expectAnchorCharges(t, srv, "", plainsX, y, z, charges)
	}
	c.UseBlock(plainsX, y, z)
	c.SettleKeeping()
	expectAnchorCharges(t, srv, "", plainsX, y, z, 2)
	c.ExpectSystemChat("block.minecraft.set_spawn", false)

	c.ChatCommand("tp @s 112 64 8")
	c.Settle()
	c.StandAt(112.5, y, z+0.5, 0)
	c.Settle()
	servertest.UntilTicks(t, srv, 200, "the anchor chunk to unload", func() bool {
		return !srv.ChunkLoadedInDimension(world.DimensionName, plainsX, z)
	})
	srv.SetOverworldBiome(112, z, "minecraft:desert")
	servertest.ReleaseTicks(t, srv)
	pos, noBlock := servertest.KillAndRespawn(t, c, entityID, name)
	if noBlock || pos.X != plainsX+0.5 || pos.Y != y || pos.Z != z-0.5 {
		t.Fatalf("respawn at %v, missing block %v, want the cell north of the plains anchor", pos, noBlock)
	}
	select {
	case e := <-events:
		if !e.Anchor || e.Bed {
			t.Errorf("respawn event has anchor=%v bed=%v, want true and false", e.Anchor, e.Bed)
		}
	default:
		t.Error("player respawn event did not fire")
	}
	c.MarkLoaded()
	c.Settle()
	servertest.HoldTicks(t, srv)
	release := srv.HoldChunkInDimension(world.DimensionName, plainsX, z)
	defer release()
	expectAnchorCharges(t, srv, "", plainsX, y, z, 1)

	releaseDesert := srv.HoldChunkInDimension(world.DimensionName, desertX, z)
	defer releaseDesert()
	srv.SetOverworldBiome(desertX, z, "minecraft:desert")
	if !srv.SetBlock(desertX, y, z, anchorStateOf(1)) {
		t.Fatal("could not place the charged desert anchor")
	}
	c.StandAt(17.5, y, z+0.5, 0)
	c.UseBlock(desertX, y, z)
	c.Settle()
	if state := srv.BlockAt(desertX, y, z); !clearedByBlast(state) {
		t.Fatalf("desert anchor survived use from plains: state %d", state)
	}
}

type observeRespawn struct {
	events chan<- plugin.PlayerRespawnEvent
}

func (p observeRespawn) Enable(s plugin.Server) error {
	plugin.Listen(s, func(e *plugin.PlayerRespawnEvent) { p.events <- *e })
	return nil
}

func (observeRespawn) Disable() {}

func expectNoAnchorDeplete(c *servertest.Client) {
	c.T.Helper()
	soundID, ok := registry.SoundEventID("minecraft:block.respawn_anchor.deplete")
	if !ok {
		c.T.Fatal("the sound registry has no respawn anchor deplete")
	}
	saw := false
	if !c.Pump(servertest.ExpectTimeout, nil, func(id int32, data []byte) bool {
		if id == protocol.IDPlaySoundEffect && protocol.NewReader(data).ReadVarInt() == soundID+1 {
			saw = true
		}
		return id == protocol.IDPlayChunkBatchFinished
	}) {
		c.T.Fatal("the credits' arrival never completed")
	}
	if saw {
		c.T.Error("the credits' respawn sounded the anchor deplete, want none: no charge was spent")
	}
}

func TestARemovedAnchorDropsTheSpawnPoint(t *testing.T) {
	t.Parallel()
	srv, c, entityID, at := anchorScene(t, "Wanderer", 2)
	c.UseBlock(at[0], at[1], at[2])
	c.ExpectSystemChat("block.minecraft.set_spawn", false)
	c.Settle()

	netherrack, ok := registry.FindState("minecraft:netherrack", nil)
	if !ok {
		t.Fatal("the block registry has no minecraft:netherrack")
	}
	if !srv.SetBlockInDimension(world.NetherName, at[0], at[1], at[2], netherrack) {
		t.Fatal("could not replace the anchor")
	}

	pos, noBlock := servertest.KillAndRespawn(t, c, entityID, "Wanderer")
	if !noBlock {
		t.Error("the removed anchor's respawn told no missing block")
	}
	if pos.X != 0.5 || pos.Y != 64 || pos.Z != 0.5 {
		t.Errorf("the respawn = (%v, %v, %v), want the world spawn (0.5, 64, 0.5)",
			pos.X, pos.Y, pos.Z)
	}
	if _, _, ok := srv.SpawnPointOf("Wanderer"); ok {
		t.Error("the removed anchor's point was kept")
	}
}
