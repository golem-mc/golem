package redstone

import (
	"fmt"
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

// The hopper's absorb of an item entity as the wire tells it: a stack taken
// whole is a Remove Entities for its watchers, a partly taken one keeps its
// body and has its count sent again as Set Entity Metadata. These watch a
// second client, whose view is where a body left drawn by a silent take
// would stay.

// removeEntitiesContain reports whether a Remove Entities packet takes the
// entity named.
func removeEntitiesContain(data []byte, id int32) bool {
	r := protocol.NewReader(data)
	for n := r.ReadVarInt(); n > 0; n-- {
		if r.ReadVarInt() == id {
			return true
		}
	}
	return false
}

// TestAHopperRemovesAnAbsorbedItemForItsWatchers ticks a hopper with a drop
// in its mouth and checks removal against each client's view of the drop.
func TestAHopperRemovesAnAbsorbedItemForItsWatchers(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, connect := servertest.Start(t, cfg)
	placer := connect().Join("Placer")
	watcher := connect().Join("Watcher")
	distant := connect().Join("Distant")
	srv.StopTick()
	srv.RunLine("tp Distant 256.5 64 0.5")
	if got := servertest.ExpectTeleport(t, distant); got.X != 256.5 {
		t.Fatalf("the distant player teleported to %+v, want x=256.5", got)
	}

	if !srv.PlaceContainer(4, 64, 0, "minecraft:hopper") {
		t.Fatal("the hopper would not stand")
	}
	itemID := srv.SpawnItemEntity(4.5, 65.0, 0.5, "minecraft:dirt", 1)
	if itemID == 0 {
		t.Fatal("the item entity did not spawn")
	}
	spawned := servertest.PacketAbout(itemID, protocol.IDPlaySpawnEntity)
	for _, viewer := range []*servertest.Client{watcher, placer} {
		if !viewer.ReadTicks(srv, 0, spawned) {
			t.Fatalf("a nearby player did not see item %d spawn", itemID)
		}
	}
	distant.ExpectNoneWithinTicks(srv, 0, spawned)

	servertest.TickBlockEntitiesByHand(srv, 1)

	if got := srv.InventoryAt(4, 64, 0); servertest.NothingIn(got) || got[0].Count != 1 {
		t.Fatalf("the hopper holds %+v, want the absorbed dirt", got)
	}
	removed := func(id int32, data []byte) bool {
		return id == protocol.IDPlayRemoveEntities && removeEntitiesContain(data, itemID)
	}
	for _, viewer := range []*servertest.Client{watcher, placer} {
		if !viewer.ReadTicks(srv, 0, removed) {
			t.Errorf("a nearby player was never told the absorbed item %d is gone", itemID)
		}
	}
	distant.ExpectNoneWithinTicks(srv, 0, removed)
	if got := srv.ItemsInDimension(world.DimensionName); len(got) != 0 {
		t.Errorf("the world still holds %+v, want the item absorbed", got)
	}
}

func TestHopperMouthTracksBlockReplacement(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		before, after string
		absorbed      bool
	}{
		{"stone to air", "minecraft:stone", "minecraft:air", true},
		{"air to stone", "minecraft:air", "minecraft:stone", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := servertest.NewTestServer(t, servertest.BlockTestConfig())
			srv.StopTick()
			t.Cleanup(srv.HoldChunk(4, 0))
			if !srv.PlaceContainer(4, 64, 0, "minecraft:hopper") {
				t.Fatal("the hopper would not stand")
			}
			srv.SetBlock(4, 65, 0, servertest.MustState(t, tc.before, nil))
			servertest.TickBlockEntitiesByHand(srv, 1)

			if !srv.SetBlock(4, 65, 0, servertest.MustState(t, tc.after, nil)) {
				t.Fatalf("could not replace %s with %s", tc.before, tc.after)
			}
			itemID := srv.SpawnItemEntity(4.5, 64.72, 0.5, "minecraft:dirt", 1)
			if itemID == 0 {
				t.Fatal("the item entity did not spawn")
			}
			servertest.TickBlockEntitiesByHand(srv, 1)

			slots := srv.InventoryAt(4, 64, 0)
			if len(slots) == 0 {
				t.Fatal("the hopper inventory is missing")
			}
			items := srv.ItemsInDimension(world.DimensionName)
			if tc.absorbed {
				dirt := servertest.ItemStack(t, "minecraft:dirt", 1)
				if !slots[0].Equal(dirt) || !servertest.NothingIn(slots[1:]) || len(items) != 0 {
					t.Fatalf("hopper slot 0 has item %d (count %d), other slots empty: %t, world item count: %d, want one dirt in the hopper only",
						slots[0].ItemID, slots[0].Count, servertest.NothingIn(slots[1:]), len(items))
				}
				return
			}
			if !servertest.NothingIn(slots) || len(items) != 1 || items[0].ID != itemID {
				t.Fatalf("hopper empty: %t, world holds %+v, want an empty hopper and item %d", servertest.NothingIn(slots), items, itemID)
			}
		})
	}
}

// TestAHopperPicksUpTheLowerXSectionFirst registers the diamond before the
// straddling emerald and moves it into the eastern chunk: vanilla visits the
// lower-X section first, so the emerald wins the one free slot.
func TestAHopperPicksUpTheLowerXSectionFirst(t *testing.T) {
	t.Parallel()
	srv := servertest.NewTestServer(t, servertest.BlockTestConfig())
	srv.StopTick()
	t.Cleanup(srv.HoldChunk(15, 0))
	t.Cleanup(srv.HoldChunk(16, 0))

	if !srv.PlaceContainer(16, 64, 0, "minecraft:hopper") {
		t.Fatal("the hopper would not stand")
	}
	cobble := protocol.ItemStack{ItemID: servertest.MustItemID(t, "minecraft:cobblestone"), Count: 64}
	for slot := range 4 {
		if !srv.SetInventoryAt(16, 64, 0, slot, cobble) {
			t.Fatalf("could not fill hopper slot %d", slot)
		}
	}

	firstID := srv.SpawnItemEntity(14.5, 65.125, 0.5, "minecraft:diamond", 1)
	secondID := srv.SpawnItemEntity(15.95, 65.125, 0.5, "minecraft:emerald", 1)
	if firstID == 0 || secondID == 0 {
		t.Fatalf("drops did not spawn: first=%d second=%d", firstID, secondID)
	}
	srv.RunLine("tp @e[type=item,x=14.5,y=65,z=0.5,distance=..1] 16.5 65 0.5")

	servertest.TickBlockEntitiesByHand(srv, 1)

	emerald := servertest.MustItemID(t, "minecraft:emerald")
	if got := srv.InventoryAt(16, 64, 0)[4]; got.ItemID != emerald || got.Count != 1 {
		t.Fatalf("hopper slot 4 holds %+v, want straddling emerald (%d)", got, emerald)
	}
	rem := srv.ItemsInDimension(world.DimensionName)
	if len(rem) != 1 || rem[0].ID != firstID {
		t.Fatalf("remaining items = %+v, want only diamond %d", rem, firstID)
	}
}

func TestAHopperPickupOrderAfterItemPosWrite(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		startX float64
		startY int
		// viaY, when set, is a height the diamond visits on its way.
		viaY   float64
		picked string
		left   string
	}{
		{"across vertical sections", 0.5, 236, 0, "emerald", "diamond"},
		{"across chunks", 16.5, 201, 0, "emerald", "diamond"},
		{"within the same section", 0.5, 204, 0, "diamond", "emerald"},
		// 2^24 blocks up is 2^20 sections, the same packed section key.
		// vanilla: SectionPos.asLong
		{"to a section with the same packed key", 0.5, 201, 201.125 + 1<<24, "diamond", "emerald"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := servertest.NewTestServer(t, servertest.BlockTestConfig())
			servertest.HoldTicks(t, srv)
			t.Cleanup(srv.HoldChunk(0, 2))
			if tc.startX >= 16 {
				t.Cleanup(srv.HoldChunk(int32(tc.startX), 2))
			}
			if !srv.PlaceContainer(0, 200, 2, "minecraft:hopper") {
				t.Fatal("the hopper would not stand")
			}
			cobble := servertest.ItemStack(t, "minecraft:cobblestone", 64)
			for slot := range 4 {
				if !srv.SetInventoryAt(0, 200, 2, slot, cobble) {
					t.Fatalf("could not fill hopper slot %d", slot)
				}
			}

			diamond := fmt.Sprintf(`summon item %g %d 2.5 {Item:{id:"minecraft:diamond",count:1},Tags:["diamond"],NoGravity:1b}`, tc.startX, tc.startY)
			emerald := `summon item 0.5 201.125 2.5 {Item:{id:"minecraft:emerald",count:1},NoGravity:1b}`
			for _, line := range []string{diamond, emerald} {
				if got := srv.RunLine(line); len(got) != 1 || got[0].Translate != "commands.summon.success" {
					t.Fatalf("%s returned %+v", line, got)
				}
			}
			ys := []float64{201.125}
			if tc.viaY != 0 {
				ys = []float64{tc.viaY, 201.125}
			}
			for _, y := range ys {
				merge := fmt.Sprintf(`data merge entity @e[type=item,tag=diamond,limit=1] {Pos:[0.5d,%.3fd,2.5d]}`, y)
				if got := srv.RunLine(merge); len(got) != 1 || got[0].Translate != "commands.data.entity.modified" {
					t.Fatalf("%s returned %+v", merge, got)
				}
			}

			servertest.RunTicks(t, srv, 1)

			want := servertest.ItemStack(t, "minecraft:"+tc.picked, 1)
			if got := srv.InventoryAt(0, 200, 2)[4]; !got.Equal(want) {
				t.Errorf("hopper slot 4 holds %+v, want one %s", got, tc.picked)
			}
			left := srv.ItemsInDimension(world.DimensionName)
			if len(left) != 1 || left[0].Item != "minecraft:"+tc.left ||
				left[0].X != 0.5 || left[0].Y != 201.25 || left[0].Z != 2.5 {
				t.Errorf("remaining items = %+v, want one %s above the hopper", left, tc.left)
			}
		})
	}
}

// TestAHopperTellsWatchersTheRemainderOfAPartlyTakenItem protects that a
// partial pickup can change the tracked stack even when no whole item entity
// was taken.
func TestAHopperTellsWatchersTheRemainderOfAPartlyTakenItem(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, watcher := servertest.Join(t, cfg, "Watcher")
	watcher.Settle()
	srv.StopTick()

	if !srv.PlaceContainer(4, 64, 0, "minecraft:hopper") {
		t.Fatal("the hopper would not stand")
	}
	srv.SetBlock(4, 63, 0, servertest.MustState(t, "minecraft:stone", nil)) // false if the floor is already stone
	cobble := protocol.ItemStack{ItemID: servertest.MustItemID(t, "minecraft:cobblestone"), Count: 64}
	for slot := range 4 {
		if !srv.SetInventoryAt(4, 64, 0, slot, cobble) {
			t.Fatalf("could not fill hopper slot %d", slot)
		}
	}
	stone := servertest.MustItemID(t, "minecraft:stone")
	if !srv.SetInventoryAt(4, 64, 0, 4, protocol.ItemStack{ItemID: stone, Count: 32}) {
		t.Fatal("could not set the fifth slot")
	}
	itemID := srv.SpawnItemEntity(4.5, 65.0, 0.5, "minecraft:stone", 33)
	if itemID == 0 {
		t.Fatal("the item entity did not spawn")
	}
	itemStack := func() protocol.ItemStack {
		var stack protocol.ItemStack
		watcher.ReadTicks(srv, 0, func(id int32, data []byte) bool {
			if id != protocol.IDPlayEntityMetadata || servertest.MetadataEntityID(data) != itemID {
				return false
			}
			stack = servertest.ItemStackMetadata(data)
			return !stack.Empty()
		})
		return stack
	}
	if got := itemStack(); got.Count != 33 {
		t.Fatalf("the spawn sent %+v for the item, want 33 stone", got)
	}

	servertest.TickBlockEntitiesByHand(srv, 1)

	if got := srv.InventoryAt(4, 64, 0)[4]; got.ItemID != stone || got.Count != 64 {
		t.Fatalf("hopper slot 4 holds %+v, want 64 stone", got)
	}
	got := itemStack()
	if got.ItemID != stone || got.Count != 1 {
		t.Errorf("the watcher was sent %+v for the item, want one stone", got)
	}
}

func TestAHopperRemainderPairsWithALateWatcher(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, connect := servertest.Start(t, cfg)
	srv.StopTick()
	t.Cleanup(srv.HoldChunk(4, 0))

	if !srv.PlaceContainer(4, 64, 0, "minecraft:hopper") {
		t.Fatal("the hopper would not stand")
	}
	srv.SetBlock(4, 63, 0, servertest.MustState(t, "minecraft:stone", nil))
	stone := servertest.MustItemID(t, "minecraft:stone")
	for slot := range 5 {
		stack := protocol.ItemStack{ItemID: stone, Count: 64}
		if slot == 4 {
			stack.Count--
		}
		if !srv.SetInventoryAt(4, 64, 0, slot, stack) {
			t.Fatalf("could not fill hopper slot %d", slot)
		}
	}
	itemID := srv.SpawnItemEntity(4.5, 65, 0.5, "minecraft:stone", 2)
	if itemID == 0 {
		t.Fatal("the item entity did not spawn")
	}
	servertest.TickBlockEntitiesByHand(srv, 1)

	watcher := connect().JoinKeeping("Watcher")
	if got := watcher.AwaitSpawn(protocol.EntityTypeItem).EntityID; got != itemID {
		t.Fatalf("the watcher was shown item %d, want item %d", got, itemID)
	}
	item := servertest.MetaOf(watcher.AwaitMetadataFor(itemID), protocol.MetadataIndexItemSlot)
	if item == nil || item.SlotVal.ItemID != stone || item.SlotVal.Count != 1 {
		t.Fatalf("the watcher was sent %+v for item %d, want one stone", item, itemID)
	}
}

// TestAHopperPicksUpAcrossAChunkBorder covers an item whose centre is in
// the next chunk, including arrivals after another hopper searched that chunk.
// vanilla: HopperBlockEntity.getItemsAtAndAbove
func TestAHopperPicksUpAcrossAChunkBorder(t *testing.T) {
	t.Parallel()
	for _, arrival := range []string{"present", "spawned", "teleported"} {
		t.Run(arrival, func(t *testing.T) {
			srv := servertest.NewTestServer(t, servertest.BlockTestConfig())
			srv.StopTick()
			t.Cleanup(srv.HoldChunk(15, 0))
			t.Cleanup(srv.HoldChunk(16, 0))

			// The first hopper searches both chunks before the second takes its turn.
			for _, z := range []int32{1, 0} {
				if !srv.PlaceContainer(16, 64, z, "minecraft:hopper") {
					t.Fatalf("could not place hopper at z=%d", z)
				}
			}
			spawn := func(x float64) {
				t.Helper()
				if srv.SpawnItemEntity(x, 65, 0.5, "minecraft:stone", 1) == 0 {
					t.Fatal("the drop did not spawn")
				}
			}
			switch arrival {
			case "present":
				spawn(15.95)
			case "teleported":
				spawn(17.5)
			}
			srv.BlockEntityTickBetween(func(be *world.BlockEntity) {
				if be.X != 16 || be.Y != 64 || be.Z != 0 {
					return
				}
				switch arrival {
				case "spawned":
					spawn(15.95)
				case "teleported":
					srv.RunLine("tp @e[type=item] 15.95 65 0.5")
				}
			})
			servertest.TickBlockEntitiesByHand(srv, 1)

			stone := servertest.MustItemID(t, "minecraft:stone")
			if got := srv.InventoryAt(16, 64, 0)[0]; got.ItemID != stone || got.Count != 1 {
				t.Fatalf("hopper slot 0 holds %+v, want the straddling stone", got)
			}
		})
	}
}

func TestAHopperPicksUpAcrossVerticalEdges(t *testing.T) {
	t.Parallel()
	srv := servertest.NewTestServer(t, servertest.BlockTestConfig())
	srv.StopTick()
	t.Cleanup(srv.HoldChunk(4, 0))

	// vanilla: Hopper.SUCK_AABB, from Y+11/16 to Y+2.
	const y = -16
	cases := []struct {
		name     string
		dropY    float64
		absorbed bool
	}{
		{"straddles bottom", y + 10.0/16, true},
		{"touches bottom", y + 9.0/16, false},
		{"straddles top", y + 33.0/16, true},
		{"touches top", y + 34.0/16, false},
		{"stays high above", 192, false},
		{"teleports down", 192, true},
	}
	air := servertest.MustState(t, "minecraft:air", nil)
	var dropIDs []int32
	for i, tc := range cases {
		x := 4 + int32(i)
		if !srv.PlaceContainer(x, y, 0, "minecraft:hopper") {
			t.Fatalf("could not place hopper for %s", tc.name)
		}
		srv.SetBlock(x, y+1, 0, air)
		srv.SetBlock(x, y+2, 0, air)
		id := srv.SpawnItemEntity(float64(x)+0.5, tc.dropY, 0.5, "minecraft:stone", 1)
		if id == 0 {
			t.Fatalf("could not spawn drop for %s", tc.name)
		}
		dropIDs = append(dropIDs, id)
	}
	// The earlier hoppers have already searched this chunk when the drop moves.
	srv.BlockEntityTickBetween(func(be *world.BlockEntity) {
		if be.X == 9 && be.Y == y && be.Z == 0 {
			srv.RunLine("tp @e[type=item,x=9.5,y=192,z=0.5,distance=..0.5] 9.5 -15 0.5")
		}
	})
	servertest.TickBlockEntitiesByHand(srv, 1)

	stone := servertest.ItemStack(t, "minecraft:stone", 1)
	remaining := make(map[int32]bool)
	for _, item := range srv.ItemsInDimension(world.DimensionName) {
		remaining[item.ID] = true
	}
	for i, tc := range cases {
		slots := srv.InventoryAt(4+int32(i), y, 0)
		if len(slots) == 0 {
			t.Fatalf("%s: hopper inventory is missing", tc.name)
		}
		if got := slots[0].Equal(stone); got != tc.absorbed {
			t.Errorf("%s: picked up stone = %t, want %t", tc.name, got, tc.absorbed)
		}
		if got := remaining[dropIDs[i]]; got != !tc.absorbed {
			t.Errorf("%s: drop still in world = %t, want %t", tc.name, got, !tc.absorbed)
		}
	}
}

// TestAHopperPicksUpTheDropThatEnteredTheSectionFirst teleports an older drop
// from another section into the emerald's: it is appended behind the emerald,
// which wins the one free slot.
// vanilla: PersistentEntitySectionManager.Callback.onMove, ClassInstanceMultiMap.add
func TestAHopperPicksUpTheDropThatEnteredTheSectionFirst(t *testing.T) {
	t.Parallel()
	srv := servertest.NewTestServer(t, servertest.BlockTestConfig())
	srv.StopTick()
	t.Cleanup(srv.HoldChunk(0, 0))

	if !srv.PlaceContainer(0, 64, 0, "minecraft:hopper") {
		t.Fatal("the hopper would not stand")
	}
	cobble := protocol.ItemStack{ItemID: servertest.MustItemID(t, "minecraft:cobblestone"), Count: 64}
	for slot := range 4 {
		if !srv.SetInventoryAt(0, 64, 0, slot, cobble) {
			t.Fatalf("could not fill hopper slot %d", slot)
		}
	}

	diamondID := srv.SpawnItemEntity(0.5, 100, 0.5, "minecraft:diamond", 1)
	emeraldID := srv.SpawnItemEntity(0.5, 65.125, 0.5, "minecraft:emerald", 1)
	if diamondID == 0 || emeraldID == 0 {
		t.Fatalf("drops did not spawn: diamond=%d emerald=%d", diamondID, emeraldID)
	}
	srv.RunLine("tp @e[type=item,y=99,dy=2] 0.5 65.125 0.5")
	assertDropAbove(t, srv, diamondID, 0, 64, 0)

	servertest.TickBlockEntitiesByHand(srv, 1)

	emerald := servertest.MustItemID(t, "minecraft:emerald")
	if got := srv.InventoryAt(0, 64, 0)[4]; got.ItemID != emerald || got.Count != 1 {
		t.Fatalf("hopper slot 4 holds %+v, want the emerald (%d)", got, emerald)
	}
	rem := srv.ItemsInDimension(world.DimensionName)
	if len(rem) != 1 || rem[0].ID != diamondID {
		t.Fatalf("remaining items = %+v, want only diamond %d", rem, diamondID)
	}
}

// TestAHopperPicksUpTheDropThatFellIntoTheSectionFirst lets an older drop fall
// from the section above into the emerald's while the hopper is off: the item
// tick appends it behind the emerald, which wins the one free slot.
// vanilla: ItemEntity.tick, PersistentEntitySectionManager.Callback.onMove
func TestAHopperPicksUpTheDropThatFellIntoTheSectionFirst(t *testing.T) {
	t.Parallel()
	srv := servertest.NewTestServer(t, servertest.BlockTestConfig())
	t.Cleanup(srv.HoldChunk(0, 0))
	servertest.HoldTicks(t, srv)

	if !srv.PlaceContainer(0, 78, 0, "minecraft:hopper") {
		t.Fatal("the hopper would not stand")
	}
	off, ok := registry.FindState("minecraft:hopper", map[string]string{"facing": "down", "enabled": "false"})
	if !ok || !srv.SetBlock(0, 78, 0, off) {
		t.Fatal("could not switch the hopper off")
	}
	cobble := protocol.ItemStack{ItemID: servertest.MustItemID(t, "minecraft:cobblestone"), Count: 64}
	for slot := range 4 {
		if !srv.SetInventoryAt(0, 78, 0, slot, cobble) {
			t.Fatalf("could not fill hopper slot %d", slot)
		}
	}

	// The diamond is registered first, in the section above.
	diamondID := srv.SpawnItemEntity(0.5, 80.145, 0.5, "minecraft:diamond", 1)
	emeraldID := srv.SpawnItemEntity(0.5, 79.125, 0.5, "minecraft:emerald", 1)
	if diamondID == 0 || emeraldID == 0 {
		t.Fatalf("drops did not spawn: diamond=%d emerald=%d", diamondID, emeraldID)
	}
	servertest.RunTicks(t, srv, 1)
	assertDropAbove(t, srv, diamondID, 0, 78, 0)

	on, ok := registry.FindState("minecraft:hopper", map[string]string{"facing": "down", "enabled": "true"})
	if !ok || !srv.SetBlock(0, 78, 0, on) {
		t.Fatal("could not switch the hopper on")
	}
	servertest.RunTicks(t, srv, 1)

	emerald := servertest.MustItemID(t, "minecraft:emerald")
	if got := srv.InventoryAt(0, 78, 0)[4]; got.ItemID != emerald || got.Count != 1 {
		t.Fatalf("hopper slot 4 holds %+v, want the emerald (%d)", got, emerald)
	}
	rem := srv.ItemsInDimension(world.DimensionName)
	if len(rem) != 1 || rem[0].ID != diamondID {
		t.Fatalf("remaining items = %+v, want only diamond %d", rem, diamondID)
	}
}

// assertDropAbove fails unless the drop id has its feet in the block above
// the hopper at x, y, z, within its pickup reach, and in that block's entity
// section.
func assertDropAbove(t *testing.T, srv *server.Server, id int32, x, y, z int) {
	t.Helper()
	for _, it := range srv.ItemsInDimension(world.DimensionName) {
		if it.ID != id {
			continue
		}
		feet := it.Y - entity.ItemHalfSize
		if int(math.Floor(it.X)) != x || int(math.Floor(it.Z)) != z || int(math.Floor(feet)) != y+1 ||
			world.ChunkOf(feet) != world.ChunkOf(float64(y+1)) {
			t.Fatalf("drop %d has its feet at %.3f %.3f %.3f, not in the block over the hopper", id, it.X, feet, it.Z)
		}
		return
	}
	t.Fatalf("drop %d is gone", id)
}
