package items

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

var dyeNoise = servertest.Background.Or(servertest.EntityMoves).Or(servertest.BlockChanges).With(
	protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment, protocol.IDPlayEntityEvent,
	protocol.IDPlayEntitySoundEffect, protocol.IDPlayRemoveEntities,
	protocol.IDPlaySetEntityMotion, protocol.IDPlaySoundEffect, protocol.IDPlayUnloadChunk)

func awaitSheepColour(srv *server.Server, c *servertest.Client, entityID int32) uint8 {
	c.T.Helper()
	var colour uint8
	if c.ReadTicks(srv, 200, func(packetID int32, data []byte) bool {
		if dyeNoise.Has(packetID) {
			return false
		}
		switch packetID {
		case protocol.IDPlayEntityMetadata:
			meta, ok := servertest.MetadataFor(c.T, data, entityID)
			if !ok {
				c.T.Fatalf("metadata for another entity while the sheep's colour was waited for, want %d", entityID)
			}
			if len(meta) != 1 || meta[0].Index != protocol.MetadataIndexSheepColour || meta[0].Typ != protocol.MetadataByte {
				c.T.Fatalf("the sheep's update carried %+v, want the colour byte alone", meta)
			}
			colour = meta[0].ByteVal
			return true
		case protocol.IDPlaySpawnEntity:
			drop := servertest.ParseItemSpawn(data)
			if drop.EntityID == 0 {
				c.T.Fatalf("unexpected packet 0x%02X waiting for the sheep's colour", packetID)
			}
			c.ReadDropStack(&drop)
		default:
			c.T.Fatalf("unexpected packet 0x%02X waiting for the sheep's colour", packetID)
		}
		return false
	}) {
		return colour
	}
	c.T.Fatalf("the sheep's colour byte never arrived within 10s")
	return 0
}

func TestDyeingASheepRecoloursItAndSpendsTheDye(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig(), servertest.OpsListing(t, "Dyer"))
	dyer := connect().Join("Dyer")
	dyer.MoveToGround(2.5, 64, 5.5, true)
	dyer.Settle()
	srv.StopTick()

	dyer.ChatCommand("summon minecraft:sheep 5.5 64 5.5 {Color:0b}")
	sheep := dyer.ExpectMobSpawn(protocol.EntityTypeSheep)
	if sheep.HasSheepByte && sheep.SheepByte&0x0f != 0 {
		dyer.T.Fatalf("the summoned sheep wore %s, want the white its tag named", servertest.SheepDyeNameOf(sheep.SheepByte&0x0f))
	}

	blue, ok := registry.ItemID("minecraft:blue_dye")
	if !ok {
		t.Fatal("the item registry has no blue dye")
	}
	srv.GiveSlot("Dyer", player.HotbarSlot, protocol.ItemStack{ItemID: blue, Count: 3})
	dyer.Settle()

	watcher := connect().Join("Watcher")
	watcher.Settle()
	dyer.Settle() // the watcher's arrival, out of the way of the dyeing

	dyer.UseOn(sheep.EntityID)
	if got := awaitSheepColour(srv, dyer, sheep.EntityID); got != 0x0b {
		dyer.T.Errorf("the dyed sheep's byte = %#02x, want blue's 0x0b", got)
	}
	dyer.Settle()
	if got := srv.InventorySlot("Dyer", player.HotbarSlot); got.ItemID != blue || got.Count != 2 {
		dyer.T.Errorf("the dyer holds %d blue dye, want the 2 left of 3", got.Count)
	}

	dyer.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlayEntitySoundEffect && servertest.SoundOf(data) == "minecraft:item.dye.use" {
			dyer.T.Error("the clicker was sent its own dyeing's sound")
		}
	})

	heard := 0
	watcher.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlayEntitySoundEffect || servertest.SoundOf(data) != "minecraft:item.dye.use" {
			return
		}
		heard++
		sound, category, entityID, volume, pitch := servertest.ReadEntitySound(watcher.T, data)
		if sound != "minecraft:item.dye.use" || category != protocol.SoundCategoryPlayer {
			watcher.T.Errorf("the dye sound = %q in category %d, want item.dye.use in the players one", sound, category)
		}
		if entityID != sheep.EntityID {
			watcher.T.Errorf("the dye sound named entity %d, want the sheep %d", entityID, sheep.EntityID)
		}
		if volume != 1 || pitch != 1 {
			watcher.T.Errorf("the dye sound at volume %v pitch %v, want vanilla's 1.0 and 1.0", volume, pitch)
		}
	})
	if heard != 1 {
		watcher.T.Errorf("the watcher heard %d dye sounds, want one", heard)
	}

	dyer.UseOn(sheep.EntityID)
	dyer.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlayEntityMetadata {
			dyer.T.Error("the same-colour dye recoloured the sheep, want no change")
		}
	})
	if got := srv.InventorySlot("Dyer", player.HotbarSlot); got.Count != 2 {
		dyer.T.Errorf("the same-colour dye left %d in the hand, want the 2 kept", got.Count)
	}
}

func TestTheOffHandDyesTheSheep(t *testing.T) {
	t.Parallel()
	srv, c := servertest.BreedingPlayer(t, "survival", "Dyer", "", 0, servertest.OpsListing(t, "Dyer"))
	srv.StopTick()

	c.ChatCommand("summon minecraft:sheep 1.5 64 0.5 {Color:0b}")
	sheep := c.ExpectMobSpawn(protocol.EntityTypeSheep)

	blue, ok := registry.ItemID("minecraft:blue_dye")
	if !ok {
		t.Fatal("the item registry has no blue dye")
	}
	srv.GiveSlot("Dyer", player.OffHandSlot, protocol.ItemStack{ItemID: blue, Count: 2})
	c.Settle()

	c.InteractAt(sheep.EntityID, protocol.HandOff, 0.1, 0.9, 0.2)
	if got := awaitSheepColour(srv, c, sheep.EntityID); got != 0x0b {
		c.T.Errorf("the off-hand dyer's sheep = %#02x, want blue's 0x0b", got)
	}
	c.Settle()
	if got := srv.InventorySlot("Dyer", player.OffHandSlot); got.ItemID != blue || got.Count != 1 {
		c.T.Errorf("the off-hand dyer holds %+v, want the 1 left of 2", got)
	}
}
