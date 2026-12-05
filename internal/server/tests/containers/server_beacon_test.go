package containers

import (
	"bytes"
	"fmt"
	"github.com/golem-mc/golem/internal/server/servertest"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

const (
	beaconPaymentSlot = int16(0)
	beaconHotbar0     = int16(1 + 27) // the payment slot, then 27 of the player's
)

func stepBeaconCycle(t *testing.T, srv *server.Server, clock *servertest.StepClock) int64 {
	t.Helper()
	for {
		servertest.StepTicks(t, srv, clock, 1)
		if age, _ := srv.Time(); age%80 == 0 {
			return age
		}
	}
}

func beaconCycleServer(t *testing.T) (*server.Server, func() *servertest.Client, *servertest.StepClock) {
	t.Helper()
	clock := servertest.NewStepClock()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig(), func(s *server.Server) {
		s.SetTickClock(clock, nil)
		s.SetKeepAlive(time.Hour, time.Hour)
	})
	return srv, connect, clock
}

func buildPyramid(t *testing.T, srv *server.Server) {
	t.Helper()
	for dx := int32(-1); dx <= 1; dx++ {
		for dz := int32(-1); dz <= 1; dz++ {
			if !srv.SetBlock(4+dx, 63, dz, registry.BlockStates["minecraft:iron_block"]) {
				t.Fatalf("the chunk at (%d,63,%d) was not loaded for the pyramid", 4+dx, dz)
			}
		}
	}
}

func placeBeacon(t *testing.T, srv *server.Server, clock *servertest.StepClock, w *servertest.WindowedClient) {
	t.Helper()
	w.SetCreativeSlot(36, servertest.ItemStack(t, "minecraft:beacon", 1))
	w.PlaceBlock(4, 63, 0, protocol.FaceTop)
	w.SettleAndCollect(func(int32, []byte) {})
	servertest.StepTicks(t, srv, clock, 1)
	w.ExpectBlockAck()
}

func openBeacon(t *testing.T, w *servertest.WindowedClient) []protocol.ItemStack {
	t.Helper()
	w.UseBlock(4, 64, 0)
	slots := w.ExpectContainerOpen(protocol.MenuBeacon, false, 4, 64, 0)
	if len(slots) != 1+36 {
		t.Fatalf("the beacon window has %d slots, want its 1 and the player's 36", len(slots))
	}
	return slots
}

func payBeacon(t *testing.T, w *servertest.WindowedClient) {
	t.Helper()
	ingot := servertest.ItemStack(t, "minecraft:iron_ingot", 1)
	w.SetCreativeSlot(36, ingot)
	w.Click(beaconHotbar0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{beaconHotbar0: {}}, ingot)
	w.Click(beaconPaymentSlot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{beaconPaymentSlot: ingot}, protocol.ItemStack{})
}

func chooseBeaconSpeed(w *servertest.WindowedClient) {
	w.T.Helper()
	w.ChooseBeaconEffects(servertest.OptionalEffect{Present: true, Effect: registry.MustMobEffect("minecraft:speed")}, servertest.OptionalEffect{})
}

func TestTheBeaconOnItsIronPyramidGrantsTheSpeedPaidFor(t *testing.T) {
	t.Parallel()
	srv, connect, clock := beaconCycleServer(t)

	far := servertest.WindowedOf(t, "Faraway", connect())
	far.MoveTo(30.5, 64, 0.5, 0, 0)
	far.Settle()

	near := servertest.WindowedOf(t, "Testificate", connect())

	buildPyramid(t, srv)
	placeBeacon(t, srv, clock, near)

	stepBeaconCycle(t, srv, clock)
	openBeacon(t, near)
	props := servertest.CollectWindowProps(near)
	wantProps := map[int32]int32{
		protocol.BeaconPropertyLevels:    1,
		protocol.BeaconPropertyPrimary:   0, // no choice: the encode's zero
		protocol.BeaconPropertySecondary: 0,
	}
	expectBeaconProps(near, props, wantProps)
	if len(props) != len(wantProps) {
		t.Errorf("the open sent %d properties, want the beacon's own 3", len(props))
	}

	payBeacon(t, near)
	servertest.ForgetWindowProps(near)
	chooseBeaconSpeed(near)

	corrected, props, chimed := expectBeaconConfirm(near)
	if !chimed {
		t.Error("the confirm did not play the power-select chime")
	}
	if got, ok := corrected[beaconPaymentSlot]; !ok {
		t.Error("the spent payment slot was never corrected")
	} else if !got.Empty() {
		t.Errorf("the payment slot = %+v, want the paid ingot spent", got)
	}
	expectBeaconProps(near, props, map[int32]int32{
		protocol.BeaconPropertyPrimary: registry.MustMobEffect("minecraft:speed") + 1,
	})
	if len(props) != 1 {
		t.Errorf("the confirm moved %d properties, want the primary alone", len(props))
	}

	speed := registry.MustMobEffect("minecraft:speed")
	stepBeaconCycle(t, srv, clock)
	got := near.AwaitMobEffect()
	want := servertest.MobEffect{Entity: near.PlayerEntityID, Effect: speed, Amplifier: 0, Duration: 220, Flags: 0x01 | 0x02 | 0x04 | 0x08}
	if got != want {
		t.Errorf("update mob effect = %+v, want %+v", got, want)
	}

	stepBeaconCycle(t, srv, clock)
	got = near.AwaitMobEffect()
	want = servertest.MobEffect{Entity: near.PlayerEntityID, Effect: speed, Amplifier: 0, Duration: 220, Flags: 0x01 | 0x02 | 0x04}
	if got != want {
		t.Errorf("the second update mob effect = %+v, want %+v", got, want)
	}

	far.SettleAndCollect(func(id int32, _ []byte) {
		switch id {
		case protocol.IDPlayUpdateMobEffect, protocol.IDPlayRemoveMobEffect:
			t.Error("the player out of the beacon's reach received an effect packet")
		}
	})
	far.Chat("far away")
	far.ExpectChat("Faraway", "far away")

	near.CloseWindow()
	near.SettleAndCollect(func(int32, []byte) {})
	openBeacon(t, near)
	props = servertest.CollectWindowProps(near)
	wantProps = map[int32]int32{
		protocol.BeaconPropertyLevels:    1,
		protocol.BeaconPropertyPrimary:   speed + 1,
		protocol.BeaconPropertySecondary: 0,
	}
	expectBeaconProps(near, props, wantProps)
	if len(props) != len(wantProps) {
		t.Errorf("the reopening sent %d properties, want all %d", len(props), len(wantProps))
	}

	if got := srv.InventorySlot("Testificate", player.HotbarSlot); !got.Empty() {
		t.Errorf("the hotbar slot = %+v, want the paid ingot gone", got)
	}
}

func buildFullPyramid(t *testing.T, srv *server.Server) {
	t.Helper()
	iron := registry.BlockStates["minecraft:iron_block"]
	for step := int32(1); step <= 4; step++ {
		for dx := -step; dx <= step; dx++ {
			for dz := -step; dz <= step; dz++ {
				if !srv.SetBlock(4+dx, 64-step, dz, iron) {
					t.Fatalf("the chunk at (%d,%d,%d) was not loaded for the pyramid", 4+dx, 64-step, dz)
				}
			}
		}
	}
}

func beaconSoundName(id int32, data []byte) string {
	if id != protocol.IDPlaySoundEffect {
		return ""
	}
	r := protocol.NewReader(data)
	sound := r.ReadVarInt()
	if sound == 0 {
		return r.ReadString(32767)
	}
	name, _ := servertest.SoundEventName(sound - 1)
	return name
}

func awaitBeaconSound(w *servertest.WindowedClient, want string) {
	w.T.Helper()
	w.AwaitWindowPackets(func(id int32, data []byte) bool {
		return beaconSoundName(id, data) == want
	})
}

func TestABeaconWindowTakesOnlyItsPaymentItem(t *testing.T) {
	t.Parallel()
	srv, connect, clock := beaconCycleServer(t)
	w := servertest.WindowedOf(t, "Testificate", connect())
	buildPyramid(t, srv)
	placeBeacon(t, srv, clock, w)
	stepBeaconCycle(t, srv, clock)
	openBeacon(t, w)

	stone := servertest.ItemStack(t, "minecraft:stone", 1)
	w.SetCreativeSlot(36, stone)
	w.Click(beaconHotbar0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{beaconHotbar0: {}}, stone)
	w.Click(beaconPaymentSlot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(nil, stone)

	w.Click(beaconHotbar0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{beaconHotbar0: stone}, protocol.ItemStack{})

	ingot := servertest.ItemStack(t, "minecraft:iron_ingot", 1)
	w.SetCreativeSlot(36, ingot)
	w.Click(beaconHotbar0, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{beaconHotbar0: {}}, ingot)
	w.Click(beaconPaymentSlot, 0, protocol.ClickModePickup)
	w.ExpectClickResult(map[int16]protocol.ItemStack{beaconPaymentSlot: ingot}, protocol.ItemStack{})
}

func TestABeaconShiftClickFeedsAndEmptiesItsPaymentSlot(t *testing.T) {
	t.Parallel()
	srv, connect, clock := beaconCycleServer(t)
	w := servertest.WindowedOf(t, "Testificate", connect())
	buildPyramid(t, srv)
	placeBeacon(t, srv, clock, w)
	stepBeaconCycle(t, srv, clock)
	openBeacon(t, w)

	ingot := servertest.ItemStack(t, "minecraft:iron_ingot", 1)
	w.SetCreativeSlot(36, ingot)
	w.Drain()
	w.Click(beaconHotbar0, 0, protocol.ClickModeQuickMove)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		beaconHotbar0:     {},
		beaconPaymentSlot: ingot,
	}, protocol.ItemStack{})

	w.Drain()
	w.Click(beaconPaymentSlot, 0, protocol.ClickModeQuickMove)
	w.ExpectClickResult(map[int16]protocol.ItemStack{
		beaconPaymentSlot: {},
		36:                ingot,
	}, protocol.ItemStack{})
}

func TestABeaconOnAFullPyramidGrantsBothChoices(t *testing.T) {
	t.Parallel()
	srv, connect, clock := beaconCycleServer(t)
	w := servertest.WindowedOf(t, "Testificate", connect())
	buildFullPyramid(t, srv)
	placeBeacon(t, srv, clock, w)
	stepBeaconCycle(t, srv, clock)
	openBeacon(t, w)
	payBeacon(t, w)
	speed := registry.MustMobEffect("minecraft:speed")
	regeneration := registry.MustMobEffect("minecraft:regeneration")
	w.ChooseBeaconEffects(servertest.OptionalEffect{Present: true, Effect: speed},
		servertest.OptionalEffect{Present: true, Effect: regeneration})
	w.Drain()

	stepBeaconCycle(t, srv, clock)
	primary := w.AwaitMobEffect()
	if primary.Effect != speed || primary.Amplifier != 0 || primary.Duration != 340 {
		t.Errorf("the primary applied as %+v, want speed at tier 0 for 340 ticks", primary)
	}
	secondary := w.AwaitMobEffect()
	if secondary.Effect != regeneration || secondary.Amplifier != 0 || secondary.Duration != 340 {
		t.Errorf("the secondary applied as %+v, want regeneration at tier 0 for 340 ticks", secondary)
	}
}

func expectBeaconConfirm(w *servertest.WindowedClient) (map[int16]protocol.ItemStack, map[int32]int32, bool) {
	w.T.Helper()
	corrected, chimed := make(map[int16]protocol.ItemStack), false
	w.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlaySoundEffect:
			r := protocol.NewReader(data)
			sound := r.ReadVarInt()
			var name string
			if sound == 0 {
				name = r.ReadString(32767)
			} else {
				name, _ = servertest.SoundEventName(sound - 1)
			}
			if name == "minecraft:block.beacon.power_select" {
				chimed = true
			}
		case protocol.IDPlayContainerSlot:
			r := protocol.NewReader(data)
			window := r.ReadVarInt()
			state := r.ReadVarInt()
			slot := r.ReadI16()
			stack, ok := r.ReadSlot()
			if !ok {
				w.T.Error("a slot correction did not read back")
				return
			}
			w.TrackState(window, state)
			corrected[slot] = stack
		default:
			w.Record(id, data)
		}
	})
	props := make(map[int32]int32, len(w.Props))
	maps.Copy(props, w.Props)
	return corrected, props, chimed
}

func expectBeaconProps(w *servertest.WindowedClient, props map[int32]int32, want map[int32]int32) {
	w.T.Helper()
	for property, value := range want {
		got, ok := props[property]
		if !ok {
			w.T.Errorf("property %d was not sent; sent were %v", property, props)
			continue
		}
		if got != value {
			w.T.Errorf("property %d = %d, want %d", property, got, value)
		}
	}
}

func TestABeaconWithoutItsPyramidRefusesItsChoices(t *testing.T) {
	t.Parallel()
	srv, connect, clock := beaconCycleServer(t)
	_ = srv

	w := servertest.WindowedOf(t, "Testificate", connect())

	placeBeacon(t, srv, clock, w)
	chooseBeaconSpeed(w)
	w.Chat("still here")
	w.ExpectChat("Testificate", "still here")

	stepBeaconCycle(t, srv, clock)
	openBeacon(t, w)
	props := servertest.CollectWindowProps(w)
	expectBeaconProps(w, props, map[int32]int32{protocol.BeaconPropertyLevels: 0})

	payBeacon(t, w)
	chooseBeaconSpeed(w)

	var want protocol.Buffer
	want.PutText(protocol.Text{Translate: "multiplayer.disconnect.generic"})
	if reason := w.ExpectPlay(protocol.IDPlayDisconnect); !bytes.Equal(reason, want.Bytes()) {
		t.Errorf("disconnect reason % X, want % X", reason, want.Bytes())
	}
}

func TestACoveredBeaconGrantsNothing(t *testing.T) {
	t.Parallel()
	srv, connect, clock := beaconCycleServer(t)

	w := servertest.WindowedOf(t, "Testificate", connect())
	buildPyramid(t, srv)
	placeBeacon(t, srv, clock, w)
	stepBeaconCycle(t, srv, clock)
	openBeacon(t, w)
	payBeacon(t, w)
	chooseBeaconSpeed(w)
	w.SettleAndCollect(func(int32, []byte) {})

	stepBeaconCycle(t, srv, clock)
	if got := w.AwaitMobEffect(); got.Effect != registry.MustMobEffect("minecraft:speed") {
		t.Fatalf("the first cycle applied effect %d, want speed", got.Effect)
	}

	if !srv.SetBlock(4, 65, 0, registry.BlockStates["minecraft:stone"]) {
		t.Fatal("the chunk at (4,65,0) was not loaded for the cover")
	}
	for range 2 {
		stepBeaconCycle(t, srv, clock)
	}
	w.SettleAndCollect(func(id int32, _ []byte) {
		switch id {
		case protocol.IDPlayUpdateMobEffect, protocol.IDPlayRemoveMobEffect:
			t.Error("the covered beacon sent an effect packet")
		}
	})

	w.Chat("under the cover")
	w.ExpectChat("Testificate", "under the cover")
}

func TestBeaconUsesPlayerBounds(t *testing.T) {
	t.Parallel()
	srv, connect, clock := beaconCycleServer(t)
	owner := servertest.WindowedOf(t, "Testificate", connect())
	buildPyramid(t, srv)
	placeBeacon(t, srv, clock, owner)
	stepBeaconCycle(t, srv, clock)
	openBeacon(t, owner)
	payBeacon(t, owner)
	chooseBeaconSpeed(owner)
	owner.Settle()

	servertest.WindowedOf(t, "Smallfry", connect())
	has := func(name string) bool {
		return strings.Contains(fmt.Sprint(srv.RunLine("data get entity "+name+" active_effects")), "speed")
	}
	cycle := func() {
		srv.RunLine("effect clear Testificate")
		srv.RunLine("effect clear Smallfry")
		stepBeaconCycle(t, srv, clock)
	}
	srv.RunLine("attribute Testificate minecraft:scale base set 4")
	srv.RunLine("tp Testificate 26.2 64 0.5")
	srv.RunLine("tp Smallfry 25.75 64 0.5")
	cycle()
	if !has("Testificate") {
		t.Error("a scale-4 player whose box overlaps the area got no speed")
	}
	if has("Smallfry") {
		t.Error("a scale-1 player outside the area got speed")
	}

	srv.RunLine("tp Smallfry 25.3 64 0.5")
	srv.RunLine("attribute Testificate minecraft:scale base set 16")
	srv.RunLine("tp Testificate 29.8000001 64 0.5")
	cycle()
	if !has("Smallfry") {
		t.Error("a scale-1 player overlapping the side by float32 rounding got no speed")
	}
	if !has("Testificate") {
		t.Error("a scale-16 player overlapping the side by float32 rounding got no speed")
	}

	top := 64 + 1 + 20 + 384
	srv.RunLine("attribute Testificate minecraft:scale base set 1")
	srv.RunLine("tp Testificate 4.5 " + fmt.Sprint(top) + " 0.5")
	srv.RunLine("tp Smallfry 4.5 " + fmt.Sprint(top-1) + " 0.5")
	cycle()
	if has("Testificate") {
		t.Error("a player standing on the upper face got speed")
	}
	if !has("Smallfry") {
		t.Error("a player just under the upper face got no speed")
	}
}

func beaconTraffic(w *servertest.WindowedClient) (order []string, level int32) {
	w.T.Helper()
	level = -1
	w.SettleAndCollect(func(id int32, data []byte) {
		if name := beaconSoundName(id, data); name != "" {
			order = append(order, name)
			return
		}
		_, had := w.Props[protocol.BeaconPropertyLevels]
		w.Record(id, data)
		if _, has := w.Props[protocol.BeaconPropertyLevels]; has && !had {
			order = append(order, "level")
		}
	})
	if v, ok := w.Props[protocol.BeaconPropertyLevels]; ok {
		level = v
	}
	w.Props = nil
	return order, level
}

func beaconSoundsAndLevel(w *servertest.WindowedClient) (sounds []string, level int32) {
	w.T.Helper()
	order, level := beaconTraffic(w)
	for _, name := range order {
		if name != "level" {
			sounds = append(sounds, name)
		}
	}
	return sounds, level
}

func stepToBeaconAge(t *testing.T, srv *server.Server, clock *servertest.StepClock, age int64) {
	t.Helper()
	for {
		servertest.StepTicks(t, srv, clock, 1)
		if got, _ := srv.Time(); got >= age {
			return
		}
	}
}

func beaconScanBoundary(t *testing.T, glassY int32, placeAge int64, want []string) {
	t.Helper()
	srv, connect, clock := beaconCycleServer(t)
	w := servertest.WindowedOf(t, "Testificate", connect())
	buildPyramid(t, srv)
	srv.SetBlock(4, glassY, 0, registry.BlockStates["minecraft:glass"])

	stepToBeaconAge(t, srv, clock, placeAge)
	placeBeacon(t, srv, clock, w)
	openBeacon(t, w)
	if _, level := beaconSoundsAndLevel(w); level != 0 {
		t.Fatalf("the window opened on level %d, want the property 0 sent", level)
	}

	servertest.StepTicks(t, srv, clock, 80-int(placeAge)-1)
	if age, _ := srv.Time(); age != 80 {
		t.Fatalf("game time %d, want the cycle's 80", age)
	}
	sounds, level := beaconSoundsAndLevel(w)
	if level > 0 || len(sounds) != 0 {
		t.Errorf("tick 80: level %d sounds %v, want level 0 and silence", level, sounds)
	}

	stepBeaconCycle(t, srv, clock)
	order, level := beaconTraffic(w)
	if level != 1 || !slices.Equal(order, want) {
		t.Errorf("tick 160: level %d traffic %v, want level 1 and %v", level, order, want)
	}
}

func TestBeaconBeamScanPublishesBeforeTheFirstCycleCounts(t *testing.T) {
	t.Parallel()
	beaconScanBoundary(t, 94, 78, []string{"minecraft:block.beacon.ambient", "level"})
}

func TestBeaconBeamScanRunsThroughTheFirstFreeCell(t *testing.T) {
	t.Parallel()
	beaconScanBoundary(t, 93, 76, []string{"minecraft:block.beacon.ambient",
		"minecraft:block.beacon.activate", "level"})
}

func TestBeaconBeamScanPowerSelectUsesLastCompletedScan(t *testing.T) {
	t.Parallel()
	srv, connect, clock := beaconCycleServer(t)
	w := servertest.WindowedOf(t, "Testificate", connect())
	buildPyramid(t, srv)
	srv.SetBlock(4, 94, 0, registry.BlockStates["minecraft:glass"])
	stepToBeaconAge(t, srv, clock, 78)
	placeBeacon(t, srv, clock, w)
	stepBeaconCycle(t, srv, clock)
	stepBeaconCycle(t, srv, clock)
	openBeacon(t, w)
	servertest.CollectWindowProps(w)

	confirm := func() bool {
		payBeacon(t, w)
		servertest.ForgetWindowProps(w)
		chooseBeaconSpeed(w)
		_, _, chimed := expectBeaconConfirm(w)
		return chimed
	}
	if !confirm() {
		t.Fatal("a published clear beam did not chime")
	}

	srv.SetBlock(4, 90, 0, registry.BlockStates["minecraft:stone"])
	if !confirm() {
		t.Error("a scan not yet at the stone chimed no more: the previous result must stand")
	}
	servertest.StepTicks(t, srv, clock, 1)
	if confirm() {
		t.Error("the scan found the stone and published, yet the confirm still chimed")
	}
}
