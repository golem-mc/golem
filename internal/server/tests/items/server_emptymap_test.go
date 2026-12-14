package items

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

func mapFilePath(level, name string) string {
	return filepath.Join(level, "data", "minecraft", "maps", name)
}

func readSavedMap(t *testing.T, level, name string) nbt.Compound {
	t.Helper()
	root, _, err := servertest.ReadPlayerFileData(mapFilePath(level, name))
	if err != nil {
		t.Fatalf("read the saved map %s: %v", name, err)
	}
	data, ok := nbt.Get[nbt.Compound](root, "data")
	if !ok {
		t.Fatalf("the saved map %s has no data compound", name)
	}
	return data
}

func TestAnEmptyMapBecomesAFilledOneAtThePlayer(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	srv, c := servertest.Join(t, cfg, "Cartographer")

	if pos := srv.PlayerPosition("Cartographer"); pos.X != 0.5 || pos.Z != 0.5 {
		t.Fatalf("the cartographer stands at (%v, %v), want the spawn (0.5, 0.5)", pos.X, pos.Z)
	}
	servertest.HoldTicks(t, srv)

	empty := servertest.ItemID(t, "minecraft:map")
	filled := servertest.ItemID(t, "minecraft:filled_map")
	srv.GiveSlot("Cartographer", player.HotbarSlot, protocol.ItemStack{ItemID: empty, Count: 1})
	c.Settle()

	c.UseItemRightClicks(protocol.HandMain)

	heard := false
	gotMap := false
	var update servertest.MapDataUpdate
	c.ReadTicks(srv, 20, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayEntitySoundEffect:
			name, category, entityID, volume, pitch := servertest.ReadEntitySound(t, data)
			if name != "minecraft:ui.cartography_table.take_result" {
				return false
			}
			heard = true
			if category != protocol.SoundCategoryPlayer {
				t.Errorf("the take sound's category = %d, want the players category", category)
			}
			if entityID != c.PlayerEntityID {
				t.Errorf("the take sound follows entity %d, want the clicker's %d", entityID, c.PlayerEntityID)
			}
			if volume != 1 || pitch != 1 {
				t.Errorf("the take sound plays at volume %v pitch %v, want 1 and 1", volume, pitch)
			}
		case protocol.IDPlayMapData:
			if parsed := servertest.ParseMapData(t, data); parsed.ID() == 0 {
				update, gotMap = parsed, true
			}
		}
		return heard && gotMap
	})
	if !heard {
		t.Error("the cartography table's take sound never played for the click")
	}
	if !gotMap {
		t.Fatal("no Map Item Data arrived for the map the empty map made")
	}
	if update.Scale != 0 {
		t.Errorf("the new map's scale = %d, want 0", update.Scale)
	}
	if len(update.Icons) != 1 {
		t.Fatalf("the new map carries %d markers, want the holder's one", len(update.Icons))
	}
	if icon := update.Icons[0]; icon.TypeID != world.DecorationPlayer || icon.X != 1 || icon.Y != 1 || icon.Rot != 0 {
		t.Errorf("the holder's marker = %+v, want a player marker at (1, 1) facing 0", icon)
	}

	held := srv.InventorySlot("Cartographer", player.HotbarSlot)
	if held.ItemID != filled || held.Count != 1 {
		t.Errorf("the hand after the click = %+v, want one filled map", held)
	} else if id, ok := held.MapIDOf(); !ok || id != 0 {
		t.Errorf("the map in the hand names id %d (carried %v), want the first id 0", id, ok)
	}

	servertest.RunTicks(t, srv, 16)
	if !srv.SaveAll(true) {
		t.Fatal("save-all reported failure")
	}
	saved := readSavedMap(t, cfg.LevelName, "0.dat")
	if dimension, ok := nbt.Get[nbt.String](saved, "dimension"); !ok || string(dimension) != world.DimensionName {
		t.Errorf("the saved map's dimension = %q (present %v), want the overworld", dimension, ok)
	}
	if x, _ := nbt.IntValue(saved["xCenter"]); x != 0 {
		t.Errorf("the saved map's xCenter = %d, want 0", x)
	}
	if z, _ := nbt.IntValue(saved["zCenter"]); z != 0 {
		t.Errorf("the saved map's zCenter = %d, want 0", z)
	}
	const stone = 11
	if colours, ok := nbt.Get[nbt.ByteArray](saved, "colors"); !ok || len(colours) != servertest.MapSide*servertest.MapSide {
		t.Errorf("the saved map keeps %d colour bytes (present %v), want %d", len(colours), ok, servertest.MapSide*servertest.MapSide)
	} else {
		for i, colour := range colours {
			if colour>>2 != stone {
				t.Errorf("the saved map's pixel %d = %d, want stone (%d) with a brightness", i, colour, stone)
				break
			}
		}
	}
	counter := readSavedMap(t, cfg.LevelName, "last_id.dat")
	if last, ok := nbt.IntValue(counter["map"]); !ok || last != 0 {
		t.Errorf("the map id counter = %d (present %v), want the last allocated 0", last, ok)
	}

	srv.GiveSlot("Cartographer", player.HotbarSlot, protocol.ItemStack{ItemID: empty, Count: 2})
	srv.GiveSlot("Cartographer", player.HotbarSlot+1, protocol.ItemStack{})
	c.Settle()
	c.UseItemRightClicks(protocol.HandMain)
	c.Settle()

	if left := srv.InventorySlot("Cartographer", player.HotbarSlot); left.ItemID != empty || left.Count != 1 {
		t.Fatalf("the hand after using one of two empty maps = %+v, want one empty map", left)
	}
	unselected := srv.InventorySlot("Cartographer", player.HotbarSlot+1)
	if id, ok := unselected.MapIDOf(); unselected.ItemID != filled || unselected.Count != 1 || !ok || id != 1 {
		t.Fatalf("slot 2 after using one of two empty maps = %+v (id %d, carried %v), want filled map 1", unselected, id, ok)
	}

	servertest.RunTicks(t, srv, 16)
	if !srv.SaveAll(true) {
		t.Fatal("save-all reported failure")
	}
	blank := readSavedMap(t, cfg.LevelName, "1.dat")
	if colours, ok := nbt.Get[nbt.ByteArray](blank, "colors"); !ok || len(colours) != servertest.MapSide*servertest.MapSide {
		t.Fatalf("the unselected map keeps %d colour bytes (present %v), want %d", len(colours), ok, servertest.MapSide*servertest.MapSide)
	} else {
		for i, colour := range colours {
			if colour != 0 {
				t.Errorf("the unselected map's pixel %d = %d, want 0 (blank) until held", i, colour)
				break
			}
		}
	}

	c.SwapHotbarSlot(1)
	c.Settle()
	painted := c.ReadTicks(srv, 20, func(id int32, data []byte) bool {
		if id != protocol.IDPlayMapData {
			return false
		}
		u := servertest.ParseMapData(t, data)
		if u.ID() != 1 {
			return false
		}
		for _, colour := range u.Colours {
			if colour>>2 == stone {
				return true
			}
		}
		return false
	})
	if !painted {
		t.Fatal("selecting map 1 never sent terrain pixels")
	}
	servertest.RunTicks(t, srv, 16)
	if !srv.SaveAll(true) {
		t.Fatal("save-all reported failure")
	}
	drawn := readSavedMap(t, cfg.LevelName, "1.dat")
	if colours, ok := nbt.Get[nbt.ByteArray](drawn, "colors"); !ok || len(colours) != servertest.MapSide*servertest.MapSide {
		t.Fatalf("the held map keeps %d colour bytes (present %v), want %d", len(colours), ok, servertest.MapSide*servertest.MapSide)
	} else {
		for i, colour := range colours {
			if colour>>2 != stone {
				t.Errorf("the held map's pixel %d = %d, want stone (%d) with a brightness", i, colour, stone)
				break
			}
		}
	}
}

func TestACreativePlayerKeepsTheEmptyMapAndGainsAFilledOne(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Cartographer")

	empty := servertest.ItemID(t, "minecraft:map")
	srv.GiveSlot("Cartographer", player.HotbarSlot, protocol.ItemStack{ItemID: empty, Count: 1})
	c.Settle()

	c.UseItemRightClicks(protocol.HandMain)
	c.Settle()

	if held := srv.InventorySlot("Cartographer", player.HotbarSlot); held.ItemID != empty || held.Count != 1 {
		t.Errorf("the hand after the click = %+v, want the empty map still there", held)
	}
	filled := servertest.ItemID(t, "minecraft:filled_map")
	found := false
	for slot := player.MainSlot; slot <= player.OffHandSlot; slot++ {
		stack := srv.InventorySlot("Cartographer", slot)
		if stack.ItemID != filled {
			continue
		}
		found = true
		if id, ok := stack.MapIDOf(); !ok || id != 0 {
			t.Errorf("the filled map in slot %d names id %d (carried %v), want 0", slot, id, ok)
		}
	}
	if !found {
		t.Error("no filled map landed in the creative player's inventory")
	}
}

func TestTheMapCounterSurvivesARestart(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	srv, c := servertest.Join(t, cfg, "Cartographer")

	empty := servertest.ItemID(t, "minecraft:map")
	srv.GiveSlot("Cartographer", player.HotbarSlot, protocol.ItemStack{ItemID: empty, Count: 1})
	c.Settle()
	c.UseItemRightClicks(protocol.HandMain)
	c.Settle()
	if !srv.SaveAll(true) {
		t.Fatal("save-all reported failure")
	}
	srv.Shutdown()

	restarted := *cfg
	againSrv, again := servertest.Join(t, &restarted, "Cartographer")
	againSrv.GiveSlot("Cartographer", player.HotbarSlot, protocol.ItemStack{ItemID: empty, Count: 1})
	again.Settle()
	again.UseItemRightClicks(protocol.HandMain)
	again.Settle()

	held := againSrv.InventorySlot("Cartographer", player.HotbarSlot)
	if id, ok := held.MapIDOf(); held.ItemID != servertest.ItemID(t, "minecraft:filled_map") || !ok || id != 1 {
		t.Errorf("the map after the restart = %+v (id %d, carried %v), want a filled map naming id 1", held, id, ok)
	}
}
