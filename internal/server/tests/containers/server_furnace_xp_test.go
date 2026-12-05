package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/registry"
)

const furnaceXpRecipe = "minecraft:iron_ingot_from_smelting_raw_iron"

func runTheSmelts(t *testing.T, srv *server.Server, ticks int) {
	t.Helper()
	for range ticks {
		srv.TickBlockEntities()
	}
}

func smeltedFurnace(t *testing.T, srv *server.Server, w *servertest.WindowedClient) {
	t.Helper()
	servertest.StopTheLoop(t, srv)
	servertest.LoadFurnace(t, srv, w, "minecraft:raw_iron", 10, 2)
	runTheSmelts(t, srv, 10*200+2)

	used, ok := srv.FurnaceRecipesUsed(4, 64, 0)
	if !ok {
		t.Fatal("the furnace's block entity went missing")
	}
	if len(used) != 1 || used[furnaceXpRecipe] != 10 {
		t.Errorf("the furnace's smelting history = %v, want ten of the raw iron recipe", used)
	}
	ingots := servertest.ItemStack(t, "minecraft:iron_ingot", 10)
	if got := srv.InventoryAt(4, 64, 0); len(got) != 3 || !got[2].Equal(ingots) {
		t.Errorf("the furnace's output = %+v, want ten ingots in the result slot", got)
	}
}

type furnaceOrb struct {
	id       int32
	value    int
	x, y, z  float64
	valueful bool
}

type furnaceOrbSighter struct {
	t    *testing.T
	c    *servertest.Client
	orbs []furnaceOrb
}

func (w *furnaceOrbSighter) readUntil(srv *server.Server, n int, stop func() bool) {
	w.t.Helper()
	done := func() bool { return stop != nil && stop() }
	if done() {
		return
	}
	w.c.ReadTicksSkipping(srv, n, nil, func(id int32, data []byte) bool {
		w.see(id, data)
		return done()
	})
}

func (w *furnaceOrbSighter) see(id int32, data []byte) {
	switch id {
	case protocol.IDPlaySpawnEntity:
		r := protocol.NewReader(data)
		entityID := r.ReadVarInt()
		r.ReadUUID()
		if r.ReadVarInt() != protocol.EntityTypeExperienceOrb {
			return
		}
		orb := furnaceOrb{id: entityID}
		orb.x, orb.y, orb.z = r.ReadF64(), r.ReadF64(), r.ReadF64()
		r.ReadLpVec3()
		r.ReadAngle()
		r.ReadAngle()
		r.ReadAngle()
		r.ReadVarInt()
		if err := r.Err(); err != nil {
			w.t.Fatalf("an orb's spawn packet did not read back: %v", err)
		}
		w.orbs = append(w.orbs, orb)
	case protocol.IDPlayEntityMetadata:
		w.readOrbMetadata(data)
	}
}

func (w *furnaceOrbSighter) readOrbMetadata(data []byte) {
	w.t.Helper()
	r := protocol.NewReader(data)
	entityID := r.ReadVarInt()
	for i := range w.orbs {
		if w.orbs[i].id != entityID {
			continue
		}
		m, _ := servertest.ReadMetadata(r)
		for _, e := range m {
			if e.Index != protocol.MetadataIndexOrbValue || e.Typ != protocol.MetadataVarInt {
				w.t.Fatalf("orb metadata field %d of type %d, want the orb's integer worth", e.Index, e.Typ)
			}
			w.orbs[i].value = int(e.VarintVal)
			w.orbs[i].valueful = true
		}
		return
	}
}

func expectFurnaceOrbs(t *testing.T, orbs []furnaceOrb, wantValue int, x, y, z float64) {
	t.Helper()
	if len(orbs) != 1 {
		t.Fatalf("the payout left %d orbs (%v), want one worth %d", len(orbs), orbs, wantValue)
	}
	orb := orbs[0]
	if !orb.valueful {
		t.Fatal("the orb's worth never arrived")
	}
	if orb.value != wantValue {
		t.Errorf("the orb is worth %d, want %d", orb.value, wantValue)
	}
	const within = 0.01
	if math.Abs(orb.x-x) > within || math.Abs(orb.y-y) > within || math.Abs(orb.z-z) > within {
		t.Errorf("the orb was laid at (%g, %g, %g), want (%g, %g, %g)", orb.x, orb.y, orb.z, x, y, z)
	}
}

func sightPayout(srv *server.Server, t *testing.T, w *servertest.WindowedClient, wantValue int, x, y, z float64) {
	t.Helper()
	sighter := &furnaceOrbSighter{t: t, c: w.Client}
	sighter.readUntil(srv, 100, func() bool {
		return len(sighter.orbs) > 0 && sighter.orbs[len(sighter.orbs)-1].valueful
	})
	expectFurnaceOrbs(t, sighter.orbs, wantValue, x, y, z)
}

func TestFurnacePaysItsSmeltingExperienceWhenTheResultIsTaken(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
	smeltedFurnace(t, srv, w)

	w.UseBlock(4, 64, 0)
	slots := w.ExpectContainerOpen(protocol.MenuFurnace, true, 4, 64, 0)
	if got := slots[2]; !got.Equal(servertest.ItemStack(t, "minecraft:iron_ingot", 10)) {
		w.T.Errorf("the reopened window's result slot = %+v, want the ten ingots", got)
	}

	w.Click(2, 0, protocol.ClickModePickup)
	sightPayout(srv, t, w, 7, 0.5, 64, 0.5)

	if used, _ := srv.FurnaceRecipesUsed(4, 64, 0); len(used) != 0 {
		t.Errorf("after the take, the furnace still owes %v", used)
	}
	if got := srv.InventoryAt(4, 64, 0); len(got) != 3 || !got[2].Empty() {
		t.Errorf("after the take, the furnace's result slot = %+v, want it empty", got)
	}

	w.Click(2, 0, protocol.ClickModePickup)
	w.ExpectWindowContent()
	w.Click(2, 0, protocol.ClickModePickup)
	sighter := &furnaceOrbSighter{t: t, c: w.Client}
	sighter.readUntil(srv, 0, nil)
	if len(sighter.orbs) != 0 {
		t.Errorf("the second take left %v, want nothing", sighter.orbs)
	}
}

func TestTakingASmeltedResultUnlocksItsRecipe(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
	smeltedFurnace(t, srv, w)
	w.UseBlock(4, 64, 0)
	w.ExpectContainerOpen(protocol.MenuFurnace, true, 4, 64, 0)

	w.WatchBook = true
	w.Click(2, 0, protocol.ClickModePickup)
	want := registry.FurnaceDisplayOfName(furnaceXpRecipe).ID
	found := 0
	w.ReadTicks(srv, 0, func(id int32, data []byte) bool {
		if id != protocol.IDPlayRecipeBookAdd {
			return false
		}
		if add := readBookAdd(t, data); len(add.entries) == 1 && add.entries[0].id == want {
			found++
			if add.entries[0].flags != 0x03 {
				t.Errorf("the smelting recipe's flags = %#x, want notified and highlighted 0x03", add.entries[0].flags)
			}
		}
		return false
	})
	if found != 1 {
		t.Errorf("the take sent %d Recipe Book Adds of the smelting recipe, want 1", found)
	}
}

func TestFurnacePaysItsSmeltingExperienceWhenItIsBroken(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
	smeltedFurnace(t, srv, w)

	w.BreakBlock(4, 64, 0)
	sightPayout(srv, t, w, 7, 4.5, 64.5, 0.5)

	if got := srv.InventoryAt(4, 64, 0); got != nil {
		t.Errorf("the broken furnace still holds %+v", got)
	}
	w.Settle()
	if got := srv.ItemCount(); got != 1 {
		t.Errorf("the break left %d items on the ground, want the furnace's ten ingots", got)
	}
}

func TestFurnaceRemembersWhatItOwesAcrossARestart(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()

	srv, w := servertest.OpenWindowed(t, cfg)
	smeltedFurnace(t, srv, w)
	w.Disconnect()
	srv.Shutdown()

	back, w := servertest.OpenWindowed(t, cfg)
	used, ok := back.FurnaceRecipesUsed(4, 64, 0)
	if !ok {
		t.Fatal("the furnace's block entity did not come back with the chunk")
	}
	if len(used) != 1 || used[furnaceXpRecipe] != 10 {
		t.Errorf("after the restart, the furnace's smelting history = %v, want the ten it owed", used)
	}

	back.StopTick()
	w.UseBlock(4, 64, 0)
	slots := w.ExpectContainerOpen(protocol.MenuFurnace, true, 4, 64, 0)
	if got := slots[2]; !got.Equal(servertest.ItemStack(t, "minecraft:iron_ingot", 10)) {
		w.T.Errorf("after the restart, the window's result slot = %+v, want the ten ingots", got)
	}
	w.Click(2, 0, protocol.ClickModePickup)
	sightPayout(back, t, w, 7, 0.5, 64, 0.5)
	if used, _ := back.FurnaceRecipesUsed(4, 64, 0); len(used) != 0 {
		t.Errorf("after the paid take, the restarted furnace still owes %v", used)
	}
}
