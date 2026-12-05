package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

const (
	grindInput0  = int16(0)
	grindInput1  = int16(1)
	grindResult  = int16(2)
	grindHotbar0 = int16(3 + (player.HotbarSlot - player.MainSlot))
)

const sharpnessWorth = 1

func openGrindstoneSurvival(t *testing.T, srv *server.Server, w *servertest.WindowedClient) []protocol.ItemStack {
	t.Helper()
	srv.GiveSlot("Testificate", player.HotbarSlot, servertest.ItemStack(t, "minecraft:grindstone", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.SettleAndCollect(func(int32, []byte) {})
	srv.StopTick()
	w.UseBlock(4, 64, 0)
	return w.ExpectContainerOpen(protocol.MenuGrindstone, false, 4, 64, 0)
}

type grindstoneTakeAnswer struct {
	t       *testing.T
	w       *servertest.WindowedClient
	slots   map[int16]protocol.ItemStack
	carried *protocol.ItemStack
	events  []int32
	orbs    map[int32]int
	spotted map[int32][3]float64
}

func readGrindstoneTake(w *servertest.WindowedClient) *grindstoneTakeAnswer {
	a := &grindstoneTakeAnswer{
		t:       w.T,
		w:       w,
		slots:   make(map[int16]protocol.ItemStack),
		orbs:    make(map[int32]int),
		spotted: make(map[int32][3]float64),
	}
	for id, data := range w.Packets(servertest.ExpectTimeout) {
		a.see(id, data)
		if a.carried != nil {
			break
		}
	}
	if a.carried == nil {
		a.t.Fatalf("the take's cursor packet did not arrive within %s", servertest.ExpectTimeout)
	}
	w.SettleAndCollect(a.see)
	for a.pendingWorth() {
		w.SettleAndCollect(a.see)
	}
	return a
}

func (a *grindstoneTakeAnswer) pendingWorth() bool {
	for _, worth := range a.orbs {
		if worth == 0 {
			return true
		}
	}
	return false
}

func (a *grindstoneTakeAnswer) see(id int32, data []byte) {
	a.t.Helper()
	switch id {
	case protocol.IDPlayContainerSlot:
		r := protocol.NewReader(data)
		if got := r.ReadVarInt(); got != a.w.Window {
			a.t.Errorf("slot correction for window %d, want the one open (%d)", got, a.w.Window)
			return
		}
		a.w.TrackState(a.w.Window, r.ReadVarInt())
		slot := r.ReadI16()
		if stack, ok := r.ReadSlot(); ok {
			a.slots[slot] = stack
		}
	case protocol.IDPlaySetCursorItem:
		stack, ok := protocol.NewReader(data).ReadSlot()
		if !ok {
			a.t.Error("the cursor item did not read back")
			return
		}
		a.carried = &stack
	case protocol.IDPlayWorldEvent:
		a.events = append(a.events, protocol.NewReader(data).ReadI32())
	case protocol.IDPlaySpawnEntity:
		r := protocol.NewReader(data)
		entityID := r.ReadVarInt()
		r.ReadUUID()
		if r.ReadVarInt() != protocol.EntityTypeExperienceOrb {
			a.w.Record(id, data)
			return
		}
		a.orbs[entityID] = 0
		x, y, z := r.ReadF64(), r.ReadF64(), r.ReadF64()
		a.spotted[entityID] = [3]float64{x, y, z}
	case protocol.IDPlayEntityMetadata:
		r := protocol.NewReader(data)
		entityID := r.ReadVarInt()
		if _, orb := a.orbs[entityID]; !orb {
			a.w.Record(id, data)
			return
		}
		m, _ := servertest.ReadMetadata(r)
		for _, e := range m {
			if e.Typ != protocol.MetadataVarInt || e.Index != protocol.MetadataIndexOrbValue {
				a.t.Errorf("orb metadata field %d, want its integer worth", e.Index)
				return
			}
			a.orbs[entityID] = int(e.VarintVal)
		}
	default:
		a.w.Record(id, data)
	}
}

func (a *grindstoneTakeAnswer) expectSlots(want map[int16]protocol.ItemStack) {
	a.t.Helper()
	for slot, wantStack := range want {
		got, ok := a.slots[slot]
		if !ok {
			a.t.Errorf("slot %d was not corrected; corrected were %v", slot, a.slots)
			continue
		}
		if !got.Equal(wantStack) {
			a.t.Errorf("slot %d = %+v, want %+v", slot, got, wantStack)
		}
	}
}

func (a *grindstoneTakeAnswer) expectCarried(stack protocol.ItemStack) {
	a.t.Helper()
	if a.carried == nil || !a.carried.Equal(stack) {
		a.t.Errorf("carried = %+v, want %+v", a.carried, stack)
	}
}

func (a *grindstoneTakeAnswer) expectTakeEvent(x, y, z int32) {
	a.t.Helper()
	if len(a.events) != 1 || a.events[0] != protocol.WorldEventGrindstoneUsed {
		a.t.Fatalf("the take played %v, want its one event %d",
			a.events, protocol.WorldEventGrindstoneUsed)
	}
}

func (a *grindstoneTakeAnswer) expectOrbs(from, to int, x, y, z float64) {
	a.t.Helper()
	total := 0
	for id, worth := range a.orbs {
		if worth <= 0 {
			a.t.Errorf("orb %d was laid without being told its worth", id)
			continue
		}
		total += worth
	}
	if len(a.orbs) == 0 && to > 0 {
		a.t.Fatalf("the take laid no orbs, want some worth %d to %d", from, to)
	}
	if total < from || total > to {
		a.t.Errorf("the orbs are worth %d together, want %d to %d", total, from, to)
	}
	const within = 0.01
	for id, where := range a.spotted {
		if where[0]-x > within || where[0]-x < -within ||
			where[1]-y > within || where[1]-y < -within ||
			where[2]-z > within || where[2]-z < -within {
			a.t.Errorf("orb %d was laid at %v, want (%g, %g, %g)", id, where, x, y, z)
		}
	}
}

func TestTheGrindstoneDisenchantsASwordAndPaysTheRemovedLevels(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.SurvivalTestConfig())

	if slots := openGrindstoneSurvival(t, srv, w); len(slots) != 3+36 {
		t.Fatalf("the grindstone window has %d slots, want its 3 and the player's 36", len(slots))
	}

	sword := servertest.EnchantedStack(t, "minecraft:diamond_sword", "minecraft:sharpness", 1)
	sword.RepairCost = 3
	srv.GiveSlot("Testificate", player.HotbarSlot, sword)
	w.Drain()
	w.Click(grindHotbar0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{grindHotbar0: {}}, sword)
	stripped := servertest.ItemStack(t, "minecraft:diamond_sword", 1)
	w.Click(grindInput0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		grindInput0: sword,
		grindResult: stripped,
	}, protocol.ItemStack{})

	w.Click(grindResult, 0, protocol.ClickModePickup)
	answer := readGrindstoneTake(w)
	answer.expectSlots(map[int16]protocol.ItemStack{
		grindInput0: protocol.ItemStack{},
		grindInput1: protocol.ItemStack{},
		grindResult: protocol.ItemStack{},
	})
	answer.expectCarried(stripped)
	answer.expectTakeEvent(4, 64, 0)
	answer.expectOrbs(sharpnessWorth, sharpnessWorth, 4.5, 64.5, 0.5)

	w.Click(grindResult, 0, protocol.ClickModePickup)
	answer = readGrindstoneTake(w)
	answer.expectSlots(map[int16]protocol.ItemStack{})
	answer.expectCarried(stripped)
	if len(answer.events) != 0 {
		t.Errorf("the emptied window played %v, want nothing", answer.events)
	}
	if len(answer.orbs) != 0 {
		t.Errorf("the emptied window laid %d orbs, want none", len(answer.orbs))
	}

	w.CloseWindow()
	w.ExpectWindowZero()
	if got := srv.InventorySlot("Testificate", player.HotbarSlot); !got.Equal(stripped) {
		t.Errorf("after close, the hotbar holds %+v, want the %v the cursor handed back", got, stripped)
	}
}

func TestTheGrindstoneMergesTwoWornPickaxesIntoARepairedOne(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, item             string
		damage0, damage1, want int32
	}{
		{"worn", "minecraft:diamond_pickaxe", 1300, 1300, 961},
		{"overdamaged_first", "minecraft:iron_pickaxe", 400, 150, 138},
		{"overdamaged_second", "minecraft:iron_pickaxe", 150, 400, 138},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, w := servertest.OpenWindowed(t, servertest.SurvivalTestConfig())
			if slots := openGrindstoneSurvival(t, srv, w); len(slots) != 3+36 {
				t.Fatalf("the grindstone window has %d slots, want its 3 and the player's 36", len(slots))
			}

			pick0 := servertest.ItemStack(t, tc.item, 1)
			pick0.Damage = tc.damage0
			pick1 := pick0
			pick1.Damage = tc.damage1
			repaired := pick0
			repaired.Damage = tc.want
			srv.GiveSlot("Testificate", player.HotbarSlot, pick0)
			srv.GiveSlot("Testificate", player.HotbarSlot+1, pick1)
			w.Drain()
			w.Click(grindHotbar0, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{grindHotbar0: {}}, pick0)
			w.Click(grindInput0, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{grindInput0: pick0}, protocol.ItemStack{})
			w.Click(grindHotbar0+1, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{grindHotbar0 + 1: {}}, pick1)
			w.Click(grindInput1, 0, protocol.ClickModePickup)
			w.ExpectClickResult(map[int16]protocol.ItemStack{
				grindInput1: pick1,
				grindResult: repaired,
			}, protocol.ItemStack{})

			w.Click(grindResult, 0, protocol.ClickModePickup)
			answer := readGrindstoneTake(w)
			answer.expectSlots(map[int16]protocol.ItemStack{
				grindInput0: {},
				grindInput1: {},
				grindResult: {},
			})
			answer.expectCarried(repaired)
			answer.expectTakeEvent(4, 64, 0)
			answer.expectOrbs(0, 0, 4.5, 64.5, 0.5)

			w.CloseWindow()
			w.ExpectWindowZero()
			if got := srv.InventorySlot("Testificate", player.HotbarSlot); !got.Equal(repaired) {
				t.Errorf("after close, the hotbar holds %+v, want the %v the cursor handed back", got, repaired)
			}
		})
	}
}

func TestTheGrindstoneLeavesTheCursesOnAndPaysOnlyForTheRest(t *testing.T) {
	t.Parallel()
	srv, w := servertest.OpenWindowed(t, servertest.SurvivalTestConfig())

	openGrindstoneSurvival(t, srv, w)

	cursed := servertest.EnchantedStack(t, "minecraft:diamond_sword", "minecraft:vanishing_curse", 1)
	cursed.Enchantments[registry.MustID("minecraft:enchantment", "minecraft:sharpness")] = 1
	srv.GiveSlot("Testificate", player.HotbarSlot, cursed)
	w.Drain()
	w.Click(grindHotbar0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{grindHotbar0: {}}, cursed)
	kept := servertest.EnchantedStack(t, "minecraft:diamond_sword", "minecraft:vanishing_curse", 1)
	kept.RepairCost = 1
	w.Click(grindInput0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		grindInput0: cursed,
		grindResult: kept,
	}, protocol.ItemStack{})

	w.Click(grindResult, 0, protocol.ClickModePickup)
	answer := readGrindstoneTake(w)
	answer.expectSlots(map[int16]protocol.ItemStack{
		grindInput0: protocol.ItemStack{},
		grindInput1: protocol.ItemStack{},
		grindResult: protocol.ItemStack{},
	})
	answer.expectCarried(kept)
	answer.expectTakeEvent(4, 64, 0)
	answer.expectOrbs(sharpnessWorth, sharpnessWorth, 4.5, 64.5, 0.5)
}
