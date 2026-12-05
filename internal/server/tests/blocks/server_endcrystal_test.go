package blocks

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

// crystalPacket is the next packet with the given ID, the acknowledgements
// and background traffic before it skipped.
func crystalPacket(c *servertest.Client, id int32) []byte {
	c.T.Helper()
	var got []byte
	if !c.Pump(servertest.ExpectTimeout, func(pid int32) bool { return pid != id }, func(_ int32, data []byte) bool {
		got = data
		return true
	}) {
		c.T.Fatalf("no packet 0x%02X arrived", id)
	}
	return got
}

var endCrystalItemID = servertest.RegistryItemID("minecraft:end_crystal")

// endCrystalPlayer logs a creative player in holding an end crystal, three
// blocks south of the cell (3, 64, 3).
func endCrystalPlayer(t *testing.T) (*server.Server, *servertest.Client) {
	t.Helper()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Placer")
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: endCrystalItemID, Count: 1})
	c.MoveToGrounded(3.5, 64, 5.5, 180, 20, true)
	c.Settle()
	return srv, c
}

func TestEndCrystalGlowing(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
	servertest.HoldTicks(t, srv)
	c.MoveToGrounded(0.5, 64, 0.5, 0, 0, true)
	c.ChatCommand("fill -4 64 4 4 68 4 stone")

	record := servertest.NewMetadataRecorder(t, srv, c)
	pairing := record.Run("summon end_crystal 0.5 64 7.5 {Glowing:1b}")
	id := servertest.SpawnedID(pairing, protocol.EntityTypeEndCrystal)
	if id == 0 {
		t.Fatal("summon did not pair the end crystal")
	}
	checkFlags := func(action string, packets []servertest.PushedPacket, want uint8) {
		t.Helper()
		for _, p := range packets {
			if p.Id != protocol.IDPlayEntityMetadata {
				continue
			}
			r := protocol.NewReader(p.Data)
			if r.ReadVarInt() != id {
				continue
			}
			fields, ok := servertest.ReadMetadata(r)
			if !ok {
				t.Fatalf("%s: invalid end crystal metadata", action)
			}
			if flags := servertest.MetaOf(fields, protocol.MetadataIndexEntityFlags); flags != nil {
				if flags.Typ != protocol.MetadataByte || flags.ByteVal != want {
					t.Errorf("%s: shared flags = %+v, want byte %#x", action, *flags, want)
				}
				return
			}
		}
		t.Errorf("%s: no shared flags for end crystal, want %#x", action, want)
	}
	checkFlags("pairing", pairing, protocol.EntityFlagGlowing)

	const target = "@e[type=end_crystal,limit=1,sort=nearest]"
	c.ChatCommand("data get entity " + target + " Glowing")
	reply, ok := protocol.ReadText(protocol.NewReader(c.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)))
	if !ok || reply.Translate != "commands.data.entity.query" || len(reply.With) != 2 || reply.With[1].Plain() != "1b" {
		t.Errorf("data get Glowing = %q, want 1b", reply.Plain())
	}
	checkFlags("data remove", record.Run("data remove entity "+target+" Glowing"), 0)
}

// TestAnEndCrystalStandsOnObsidian uses the item on obsidian and on bedrock:
// the crystal appears centred over the block, with its bottom hidden.
// vanilla: EndCrystalItem.useOn
func TestAnEndCrystalStandsOnObsidian(t *testing.T) {
	t.Parallel()
	for _, base := range []string{"minecraft:obsidian", "minecraft:bedrock"} {
		t.Run(base, func(t *testing.T) {
			t.Parallel()
			srv, c := endCrystalPlayer(t)
			srv.SetBlock(3, 63, 3, registry.MustState(base, nil))
			c.PlaceBlock(3, 63, 3, protocol.FaceTop)
			data := crystalPacket(c, protocol.IDPlaySpawnEntity)
			r := protocol.NewReader(data)
			r.ReadVarInt()
			r.ReadUUID()
			if got := r.ReadVarInt(); got != protocol.EntityTypeEndCrystal {
				t.Fatalf("spawned entity type = %d, want the end crystal %d", got, protocol.EntityTypeEndCrystal)
			}
			if x, y, z := r.ReadF64(), r.ReadF64(), r.ReadF64(); x != 3.5 || y != 64 || z != 3.5 {
				t.Errorf("crystal at (%v, %v, %v), want (3.5, 64, 3.5)", x, y, z)
			}
			meta := protocol.NewReader(crystalPacket(c, protocol.IDPlayEntityMetadata))
			meta.ReadVarInt()
			// Only the field that differs from its default is sent.
			if idx := meta.ReadU8(); idx != protocol.MetadataIndexEndCrystalShowBottom {
				t.Fatalf("first metadata index = %d, want the show-bottom flag", idx)
			}
			meta.ReadVarInt()
			if meta.ReadBool() {
				t.Error("a placed crystal shows its bottom, want it hidden")
			}
			if end := meta.ReadU8(); end != 0xFF {
				t.Errorf("metadata continues at index %d, want the end marker", end)
			}
			if got := srv.EndCrystalCount(); got != 1 {
				t.Errorf("%d end crystals stand, want 1", got)
			}
		})
	}
}

// TestEndCrystalPlacementInAirVariants places from survival over each air
// block and over glass: air, cave air and void air all count as empty.
// vanilla: EndCrystalItem.useOn, LevelReader.isEmptyBlock
func TestEndCrystalPlacementInAirVariants(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Placer")
	c.MoveToGrounded(6.5, 64, 5.5, 180, 20, true)
	c.Settle()
	for i, tc := range []struct {
		above string
		want  int
	}{
		{"minecraft:air", 1},
		{"minecraft:cave_air", 1},
		{"minecraft:void_air", 1},
		{"minecraft:glass", 0},
	} {
		x := int32(3 + 2*i)
		c.Run(t, tc.above, func(t *testing.T) {
			srv.GiveSlot("Placer", player.HotbarSlot, protocol.ItemStack{ItemID: endCrystalItemID, Count: 2})
			srv.SetBlock(x, 63, 3, registry.MustState("minecraft:obsidian", nil))
			srv.SetBlock(x, 64, 3, registry.MustState(tc.above, nil))
			before := srv.EndCrystalCount()
			c.PlaceBlock(x, 63, 3, protocol.FaceTop)
			c.Settle()
			if got := srv.EndCrystalCount() - before; got != tc.want {
				t.Errorf("%d end crystals placed, want %d", got, tc.want)
			}
			if got, want := srv.InventorySlot("Placer", player.HotbarSlot).Count, int32(2-tc.want); got != want {
				t.Errorf("%d crystals left, want %d", got, want)
			}
		})
	}
}

// TestAnEndCrystalNeedsObsidianAndRoom refuses stone, an occupied cell above
// and a body in the way.
func TestAnEndCrystalNeedsObsidianAndRoom(t *testing.T) {
	t.Parallel()
	srv, c := endCrystalPlayer(t)
	c.PlaceBlock(3, 63, 3, protocol.FaceTop) // stone
	obsidian := registry.MustState("minecraft:obsidian", nil)
	srv.SetBlock(5, 63, 3, obsidian)
	srv.SetBlock(5, 64, 3, obsidian)
	c.PlaceBlock(5, 63, 3, protocol.FaceTop) // covered
	srv.SetBlock(7, 63, 3, obsidian)
	srv.SpawnArmorStand(7.5, 64, 3.5)
	c.PlaceBlock(7, 63, 3, protocol.FaceTop) // a body in the cell
	c.Settle()
	servertest.RunTicks(t, srv, 4)
	if got := srv.EndCrystalCount(); got != 0 {
		t.Errorf("%d end crystals stand, want none", got)
	}
}

// vanilla: EndCrystalItem.useOn
func TestItemFrameBlocksEndCrystalPlacement(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		item registry.Item
		typ  int32
	}{
		{"item_frame", registry.ItemItemFrame, protocol.EntityTypeItemFrame},
		{"glow_item_frame", registry.ItemGlowItemFrame, protocol.EntityTypeGlowItemFrame},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const name = "Placer"
			srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), name, servertest.OpsListing(t, name))
			servertest.HoldTicks(t, srv)
			stone := registry.MustState("minecraft:stone", nil)
			srv.SetBlock(22, 79, 3, stone)
			srv.SetBlock(22, 80, 5, registry.MustState("minecraft:obsidian", nil))
			srv.SetBlock(22, 81, 6, stone)
			c.MoveTo(22.5, 80, 3.5, 0, 0)
			srv.GiveSlot(name, player.HotbarSlot, protocol.ItemStack{ItemID: int32(tc.item), Count: 1})
			c.PlaceBlockAtCursor(22, 81, 6, protocol.FaceNorth, 0.5, 0.5, 0)
			frame := c.AwaitSpawn(tc.typ)
			if frame.X != 22.5 || frame.Y != 81.5 || frame.Z != 5.96875 || frame.Data != protocol.FaceNorth {
				t.Fatalf("frame at (%g, %g, %g) facing %d, want (22.5, 81.5, 5.96875) facing north", frame.X, frame.Y, frame.Z, frame.Data)
			}
			c.Settle()
			srv.GiveSlot(name, player.HotbarSlot, protocol.ItemStack{ItemID: endCrystalItemID, Count: 2})

			c.PlaceBlockAtCursor(22, 80, 5, protocol.FaceNorth, 0.5, 0.5, 0)
			c.Settle()
			if got := srv.EndCrystalCount(); got != 0 {
				t.Errorf("placed crystals with an overlapping frame = %d, want 0", got)
			}
			if got := srv.InventorySlot(name, player.HotbarSlot).Count; got != 2 {
				t.Errorf("held count with an overlapping frame = %d, want 2", got)
			}
			if t.Failed() {
				return
			}

			// Discard the frame without a dropped item inside the placement box.
			c.ChatCommand("kill @e[type=" + tc.name + ",limit=1]")
			servertest.AwaitRemovalsOfTicks(t, c, srv, 0, frame.EntityID)
			c.PlaceBlockAtCursor(22, 80, 5, protocol.FaceNorth, 0.5, 0.5, 0)
			c.AwaitSpawn(protocol.EntityTypeEndCrystal)
			c.Settle()
			if got := srv.EndCrystalCount(); got != 1 {
				t.Errorf("placed crystals after removing the frame = %d, want 1", got)
			}
			if got := srv.InventorySlot(name, player.HotbarSlot).Count; got != 1 {
				t.Errorf("held count after removing the frame = %d, want 1", got)
			}
		})
	}
}

// TestHittingAnEndCrystalExplodesIt removes the crystal and sets off a
// power-6 blast at it.
// vanilla: EndCrystal.hurtServer
func TestHittingAnEndCrystalExplodesIt(t *testing.T) {
	t.Parallel()
	srv, c := endCrystalPlayer(t)
	id := srv.SpawnEndCrystal(3.5, 64, 3.5)
	crystalPacket(c, protocol.IDPlaySpawnEntity)

	c.Attack(id)
	removed, exploded := false, false
	c.Pump(servertest.ExpectTimeout, nil, func(pid int32, data []byte) bool {
		switch pid {
		case protocol.IDPlayRemoveEntities:
			removed = true
		case protocol.IDPlayExplosion:
			if boom := servertest.ReadExplosion(c, data); boom.Radius != 6 || boom.X != 3.5 || boom.Y != 64 || boom.Z != 3.5 {
				t.Errorf("explosion %+v, want power 6 at the crystal", boom)
			}
			exploded = true
		}
		return removed && exploded
	})
	if !removed || !exploded {
		t.Fatalf("removed = %v, exploded = %v, want both", removed, exploded)
	}
	if got := srv.EndCrystalCount(); got != 0 {
		t.Errorf("%d end crystals stand after the hit, want none", got)
	}
}

// TestABlockCannotBePlacedIntoAnEndCrystal refuses stone in the crystal's
// cell, and an armor stand there.
// vanilla: EndCrystal.canBeCollidedWith, BlockItem.canPlace
func TestABlockCannotBePlacedIntoAnEndCrystal(t *testing.T) {
	t.Parallel()
	srv, c := endCrystalPlayer(t)
	srv.SpawnEndCrystal(3.5, 64, 3.5)
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.RegistryItemID("minecraft:stone"), Count: 1})
	c.PlaceBlock(3, 63, 3, protocol.FaceTop)
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: servertest.RegistryItemID("minecraft:armor_stand"), Count: 1})
	c.PlaceBlock(3, 63, 3, protocol.FaceTop)
	c.Settle()
	servertest.RunTicks(t, srv, 4)
	if got := srv.BlockAt(3, 64, 3); got != 0 {
		t.Errorf("block %d stands in the crystal's cell, want air", got)
	}
	if got := srv.ArmorStandCount(); got != 0 {
		t.Errorf("%d armor stands stand, want none placed into the crystal", got)
	}
}

// TestAnEndCrystalLightsFireOnlyInTheEnd ticks a crystal in the End and one
// in the overworld: the End's fills its air cell with fire.
// vanilla: EndCrystal.tick
func TestAnEndCrystalLightsFireOnlyInTheEnd(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Start(t, servertest.BlockTestConfig())
	srv.StopTick()
	t.Cleanup(srv.HoldChunkInDimension(world.EndName, 8, 8))
	srv.SetBlockInDimension(world.EndName, 8, 69, 8, registry.MustState("minecraft:obsidian", nil))
	srv.SetBlockInDimension(world.EndName, 8, 70, 8, 0)
	srv.SpawnEndCrystalInDimension(world.EndName, 8.5, 70, 8.5)
	srv.SetBlock(3, 63, 3, registry.MustState("minecraft:obsidian", nil))
	srv.SpawnEndCrystal(3.5, 64, 3.5)
	srv.TickEndCrystals()
	if srv.BlockInDimension(world.EndName, 8, 70, 8) == 0 {
		t.Error("the End crystal's cell is still air, want fire")
	}
	if srv.BlockAt(3, 64, 3) != 0 {
		t.Error("an overworld crystal lit a fire")
	}
}

// TestAPlacedEndCrystalUsesUpTheItemInSurvival keeps the stack in creative
// and takes one in survival.
// vanilla: EndCrystalItem.useOn
func TestAPlacedEndCrystalUsesUpTheItemInSurvival(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Placer")
	srv.GiveSlot("Placer", 36, protocol.ItemStack{ItemID: endCrystalItemID, Count: 2})
	srv.SetBlock(3, 63, 3, registry.MustState("minecraft:obsidian", nil))
	c.MoveToGrounded(3.5, 64, 5.5, 180, 20, true)
	c.Settle()
	c.PlaceBlock(3, 63, 3, protocol.FaceTop)
	servertest.WaitFor(t, srv, 100, func() bool { return srv.EndCrystalCount() == 1 })
	servertest.WaitFor(t, srv, 100, func() bool { return srv.InventorySlot("Placer", 36).Count == 1 })
}

func TestAnOverlappingEntityBlocksEntityPlacement(t *testing.T) {
	t.Parallel()
	const arrow = "summon arrow 8.7 64.55 0.6 {NoGravity:1b}"
	const cloud = "summon area_effect_cloud 3.5 64 5.5 {Duration:12000,Radius:0.9f,RadiusPerTick:0f,WaitTime:0}"
	for _, tc := range []struct {
		name     string
		item     registry.Item
		base     string
		bx, bz   int32
		px, pz   float64
		face     int32
		cursorY  float32
		summon   string
		blocker  int32
		clearCmd string
		typ      int32
		count    func(*server.Server) int
	}{
		{"arrow and end crystal", registry.ItemEndCrystal, "minecraft:obsidian", 8, 0, 8.5, -2.5, protocol.FaceTop, 1, arrow, protocol.EntityTypeArrow,
			"tp @e[type=arrow,limit=1] 9.25 64.55 0.6", protocol.EntityTypeEndCrystal, (*server.Server).EndCrystalCount},
		{"arrow and armor stand", registry.ItemArmorStand, "minecraft:obsidian", 8, 0, 8.5, -2.5, protocol.FaceTop, 1, arrow, protocol.EntityTypeArrow,
			"tp @e[type=arrow,limit=1] 9 64.55 0.6", protocol.EntityTypeArmorStand, (*server.Server).ArmorStandCount},
		{"cloud and end crystal", registry.ItemEndCrystal, "minecraft:obsidian", 3, 5, 3.5, 2.5, protocol.FaceNorth, 0.5, cloud, protocol.EntityTypeAreaEffectCloud,
			"tp @e[type=area_effect_cloud,limit=1] 5 64 5.5", protocol.EntityTypeEndCrystal, (*server.Server).EndCrystalCount},
		{"cloud and armor stand", registry.ItemArmorStand, "minecraft:mycelium", 3, 5, 3.5, 2.5, protocol.FaceTop, 0.5, cloud, protocol.EntityTypeAreaEffectCloud,
			"tp @e[type=area_effect_cloud,limit=1] 5 64 5.5", protocol.EntityTypeArmorStand, (*server.Server).ArmorStandCount},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const name = "Placer"
			srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), name, servertest.OpsListing(t, name))
			servertest.HoldTicks(t, srv)
			srv.SetBlock(tc.bx, 63, tc.bz, registry.MustState(tc.base, nil))
			srv.GiveSlot(name, player.HotbarSlot, protocol.ItemStack{ItemID: int32(tc.item), Count: 2})
			c.MoveToGrounded(tc.px, 64, tc.pz, 0, 30, true)
			c.ChatCommand(tc.summon)
			c.AwaitSpawn(tc.blocker)

			c.PlaceBlockAt(tc.bx, 63, tc.bz, tc.face, tc.cursorY)
			c.Settle()
			if got := tc.count(srv); got != 0 {
				t.Errorf("placed entities with an overlapping blocker = %d, want 0", got)
			}
			if got := srv.InventorySlot(name, player.HotbarSlot).Count; got != 2 {
				t.Errorf("held count with an overlapping blocker = %d, want 2", got)
			}
			if t.Failed() {
				return
			}

			c.ChatCommand(tc.clearCmd)
			servertest.AwaitSystemChatSaying(t, c, "commands.teleport.success.location.single")
			c.PlaceBlockAt(tc.bx, 63, tc.bz, tc.face, tc.cursorY)
			c.AwaitSpawn(tc.typ)
			c.Settle()
			if got := tc.count(srv); got != 1 {
				t.Errorf("placed entities after moving the blocker = %d, want 1", got)
			}
			if got := srv.InventorySlot(name, player.HotbarSlot).Count; got != 1 {
				t.Errorf("held count after moving the blocker = %d, want 1", got)
			}
		})
	}
}
