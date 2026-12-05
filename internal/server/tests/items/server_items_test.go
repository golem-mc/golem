package items

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"math"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func TestBreakingStoneWithAPickaxeDropsCobblestone(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalConfig()

	srv, c := servertest.Join(t, cfg, "Miner")

	pickaxe, ok := registry.ItemID("minecraft:wooden_pickaxe")
	if !ok {
		t.Fatal("the item registry has no wooden pickaxe")
	}
	srv.GiveSlot("Miner", player.HotbarSlot, protocol.ItemStack{ItemID: pickaxe, Count: 1})

	const x, y, z = int32(2), int32(63), int32(2)
	c.MoveStep(0.5, 64, 0.5, true)
	c.BreakBlock(x, y, z)

	change, item := c.WaitBreakSettled()
	if change.X != x || change.Y != y || change.Z != z {
		t.Errorf("block update at (%d, %d, %d), want the block that was broken", change.X, change.Y, change.Z)
	}
	if change.State != 0 {
		t.Errorf("block after break = %d, want 0 (air)", change.State)
	}
	cobblestone, _ := registry.ItemID("minecraft:cobblestone")
	if item.Stack.ItemID != cobblestone || item.Stack.Count != 1 {
		t.Errorf("the drop = %+v, want one cobblestone (item %d)", item.Stack, cobblestone)
	}
	const jitter = 0.25 + 1e-9
	if math.Abs(item.X-float64(x)-0.5) > jitter ||
		math.Abs(item.Y-float64(y)-0.375) > jitter ||
		math.Abs(item.Z-float64(z)-0.5) > jitter {
		t.Errorf("the drop spawned at (%v, %v, %v), want its box within a quarter block of the centre of (%d, %d, %d)",
			item.X, item.Y, item.Z, x, y, z)
	}
	if got := srv.BlockAt(x, y, z); got != 0 {
		t.Errorf("world block after break = %d, want 0 (air)", got)
	}
}

func TestDirtDropsAndIsPickedUpWhenWalkedOnto(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalConfig()

	srv, c := servertest.Dial(t, cfg)
	c.Login("Digger")
	c.Configure()
	entityID := c.EnterWorldAndReportEntity("Digger")

	dirt := registry.BlockStates["minecraft:dirt"]
	if dirt == 0 {
		t.Fatal("the block registry has no dirt")
	}
	servertest.PollUntil(t, 10*time.Second, func() bool { return srv.ChunkLoadedInDimension(world.DimensionName, 0, 0) })
	if !srv.SetBlock(3, 63, 3, dirt) {
		t.Fatal("the world did not take the dirt")
	}
	c.BreakBlock(3, 63, 3)

	item := c.ExpectDroppedItem()
	dirtItem, _ := registry.ItemID("minecraft:dirt")
	if item.Stack.ItemID != dirtItem || item.Stack.Count != 1 {
		t.Errorf("the drop = %+v, want one dirt (item %d)", item.Stack, dirtItem)
	}

	c.MoveStep(3.5, 63, 3.5, true)

	slot, stack := c.ExpectContainerSlot()
	if slot != int16(player.HotbarSlot) {
		t.Errorf("pickup filled slot %d, want %d (the first empty hotbar slot)", slot, player.HotbarSlot)
	}
	if stack.ItemID != dirtItem || stack.Count != 1 {
		t.Errorf("slot %d = %+v, want the picked-up dirt", slot, stack)
	}
	c.ExpectPickup(item.EntityID, entityID)
}

func TestCreativePlayerPicksUpADroppedStack(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalConfig()
	cfg.GameMode = "creative"

	srv, c := servertest.Dial(t, cfg)
	c.Login("Builder")
	c.Configure()
	entityID := c.EnterWorldAndReportEntity("Builder")

	srv.SpawnItemEntity(0.5, 64.125, 0.5, "minecraft:dirt", 1)
	item := c.ExpectDroppedItem()

	slot, stack := c.ExpectContainerSlot()
	if slot != int16(player.HotbarSlot) {
		t.Errorf("pickup filled slot %d, want %d (the first empty hotbar slot)", slot, player.HotbarSlot)
	}
	dirtItem, _ := registry.ItemID("minecraft:dirt")
	if stack.ItemID != dirtItem || stack.Count != 1 {
		t.Errorf("slot %d = %+v, want the picked-up dirt", slot, stack)
	}
	c.ExpectPickup(item.EntityID, entityID)
}

func TestDropKeyThrowsOneItem(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalConfig()

	srv, c := servertest.Join(t, cfg, "Dropper")

	stone, _ := registry.ItemID("minecraft:stone")
	srv.GiveSlot("Dropper", player.HotbarSlot, protocol.ItemStack{ItemID: stone, Count: 3})
	c.DropKey(false)

	slot, stack := c.ExpectContainerSlot()
	if slot != int16(player.HotbarSlot) {
		t.Errorf("corrected slot = %d, want %d (the held one)", slot, player.HotbarSlot)
	}
	if stack.ItemID != stone || stack.Count != 2 {
		c.T.Errorf("held slot = %+v, want two stones left of three", stack)
	}

	item := c.ExpectDroppedItem()
	if item.Stack.ItemID != stone || item.Stack.Count != 1 {
		c.T.Errorf("thrown item = %+v, want one stone", item.Stack)
	}
	const nearEnough = 0.021 // the spread's two hundredths, and rounding room
	if math.Abs(item.Vz-0.3) > nearEnough || math.Abs(item.Vx) > nearEnough {
		c.T.Errorf("throw velocity = (%v, %v, %v), want 0.3 south (+Z) and nothing sideways but the spread",
			item.Vx, item.Vy, item.Vz)
	}
	if item.Vy <= 0 || item.Vy >= 0.2 {
		c.T.Errorf("throw lift = %v, want the vanilla drop's rise of a tenth under a triangle spread a tenth either way", item.Vy)
	}
	if math.Abs(item.X-0.5) > 1e-9 || math.Abs(item.Z-0.5) > 1e-9 ||
		math.Abs(item.Y-(64+1.62-entity.ThrowSpawnBelow)) > 1e-9 {
		c.T.Errorf("thrown from (%v, %v, %v), want the thrower's own x and z with the feet at %v",
			item.X, item.Y, item.Z, 64+1.62-entity.ThrowSpawnBelow)
	}
}

var itemNoise = servertest.Background.Or(servertest.ChunkLoad).With(
	protocol.IDPlayCombatDeath, protocol.IDPlayContainerSlot, protocol.IDPlayEntityEvent,
	protocol.IDPlayEntityPosition, protocol.IDPlayEntityPositionRot,
	protocol.IDPlayRemoveEntities, protocol.IDPlaySetEntityMotion, protocol.IDPlaySystemChat,
	protocol.IDPlayTeleportEntity)

func TestDeathDropsTheInventory(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalConfig()

	srv, c := servertest.Join(t, cfg, "Dier")

	diamond, _ := registry.ItemID("minecraft:diamond")
	stone, _ := registry.ItemID("minecraft:stone")
	srv.GiveSlot("Dier", player.HotbarSlot, protocol.ItemStack{ItemID: diamond, Count: 7})
	srv.GiveSlot("Dier", 9, protocol.ItemStack{ItemID: stone, Count: 3})

	c.MoveStep(0.5, 94, 0.5, false)
	c.MoveStep(0.5, 64, 0.5, true)

	gotDiamond, gotStone := false, false
	for !gotDiamond || !gotStone {
		item := c.ExpectDroppedItem()
		switch {
		case item.Stack.ItemID == diamond && item.Stack.Count == 7:
			gotDiamond = true
		case item.Stack.ItemID == stone && item.Stack.Count == 3:
			gotStone = true
		default:
			c.T.Errorf("death dropped an unexpected %+v", item.Stack)
		}
	}

	c.Send(protocol.IDPlayClientCommandIn, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.ClientCommandPerformRespawn)
	})
	var sawRespawn, sawHealth bool
	for packetID, data := range c.Packets(servertest.ExpectTimeout) {
		if itemNoise.Has(packetID) {
			continue
		}
		switch packetID {
		case protocol.IDPlayRespawn:
			sawRespawn = true
		case protocol.IDPlaySetHealth:
			if !sawRespawn {
				c.T.Fatal("the bars arrived before the respawn they belong to")
			}
			r := protocol.NewReader(data)
			if got := r.ReadF32(); got != 20 {
				c.T.Errorf("health after respawn = %v, want 20 (the bars a death empties)", got)
			}
			r.ReadVarInt() // food
			r.ReadF32()    // saturation
			if err := r.Err(); err != nil {
				c.T.Fatalf("set health: %v", err)
			}
			if r.Remaining() != 0 {
				c.T.Errorf("set health has %d bytes left over", r.Remaining())
			}
			sawHealth = true
		default:
			c.T.Fatalf("unexpected packet 0x%02X in the respawn sequence", packetID)
		}
		if sawHealth {
			break
		}
	}
	if !sawHealth {
		c.T.Fatalf("no health after the respawn within %s", servertest.ExpectTimeout)
	}
}

func TestLateJoinerSeesTheItemsOnTheGround(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalConfig()

	srv, connect := servertest.Start(t, cfg)

	digger := connect().Join("Digger")

	dirt := registry.BlockStates["minecraft:dirt"]
	if dirt == 0 {
		t.Fatal("the block registry has no dirt")
	}
	if !srv.SetBlock(4, 63, 4, dirt) {
		t.Fatal("the world did not take the dirt")
	}
	digger.BreakBlock(4, 63, 4)
	digger.ExpectDroppedItem()

	late := connect()
	late.Login("Latecomer")
	late.Configure()

	var items []protocol.ItemStack
	itemSpawnsSeen := 0
	for packetID, data := range late.Packets(servertest.JoinTimeout) {
		if len(items) > 0 {
			break
		}
		switch packetID {
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			r.ReadVarInt() // entity ID
			r.ReadUUID()
			if r.ReadVarInt() != protocol.EntityTypeItem {
				continue // a player's body, which the join already tells them about
			}
			r.ReadF64()
			r.ReadF64()
			r.ReadF64()
			r.ReadLpVec3()
			r.ReadAngle()
			r.ReadAngle()
			r.ReadAngle()
			r.ReadVarInt() // data, of which an item carries none
			if err := r.Err(); err != nil {
				late.T.Fatalf("spawn entity (item): %v", err)
			}
			itemSpawnsSeen++
		case protocol.IDPlayEntityMetadata:
			if itemSpawnsSeen == 0 {
				continue // the player bodies the join spawns
			}
			itemSpawnsSeen--
			m := protocol.NewReader(data)
			m.ReadVarInt() // entity ID, already counted above
			if index := m.ReadU8(); index != protocol.MetadataIndexItemSlot {
				late.T.Fatalf("item metadata index %d, want %d", index, protocol.MetadataIndexItemSlot)
			}
			if fieldType := m.ReadVarInt(); fieldType != protocol.MetadataSlot {
				late.T.Fatalf("item metadata field type %d, want %d", fieldType, protocol.MetadataSlot)
			}
			stack, ok := m.ReadSlot()
			if !ok {
				late.T.Fatal("the late joiner's item stack did not read back")
			}
			items = append(items, stack)
		}
	}
	if len(items) == 0 {
		t.Fatalf("the late joiner saw no item within %s", servertest.JoinTimeout)
	}

	late.ReadTicks(srv, 10, func(id int32, data []byte) bool {
		if id != protocol.IDPlaySpawnEntity {
			return false
		}
		r := protocol.NewReader(data)
		r.ReadVarInt()
		r.ReadUUID()
		if r.ReadVarInt() == protocol.EntityTypeItem {
			items = append(items, protocol.ItemStack{})
		}
		return false
	})

	dirtItem, _ := registry.ItemID("minecraft:dirt")
	if len(items) != 1 || items[0].ItemID != dirtItem || items[0].Count != 1 {
		t.Errorf("the late joiner was shown %v, want the single dirt lying on the ground", items)
	}
}
