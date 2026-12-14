package mobs

import (
	"math"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const wolfEquippableStick = `stick[equippable={slot:"body",allowed_entities:"minecraft:wolf"}]`

type wolfSeen struct {
	sounds   []string
	statuses []uint8
	body     []string // body-slot equipment updates, "" for an emptied slot
	particle bool
	meta     []wolfMeta
}

func watchWolf(t *testing.T, c *servertest.Client, srv *server.Server, id int32, n int) wolfSeen {
	t.Helper()
	var seen wolfSeen
	c.ReadTicks(srv, n, func(pid int32, data []byte) bool {
		r := protocol.NewReader(data)
		switch pid {
		case protocol.IDPlaySoundEffect:
			if sound := r.ReadVarInt(); sound > 0 {
				name, _ := servertest.SoundEventName(sound - 1)
				seen.sounds = append(seen.sounds, name)
			}
		case protocol.IDPlayEntityEvent:
			if r.ReadI32() == id {
				seen.statuses = append(seen.statuses, r.ReadU8())
			}
		case protocol.IDPlayLevelParticles:
			seen.particle = true
		case protocol.IDPlayEntityEquipment:
			if r.ReadVarInt() != id {
				return false
			}
			for {
				slot := r.ReadU8()
				stack, _ := r.ReadSlot()
				if slot&0x7F == 6 {
					name, _ := registry.ItemName(stack.ItemID)
					seen.body = append(seen.body, name)
				}
				if slot&0x80 == 0 || r.Err() != nil {
					break
				}
			}
		case protocol.IDPlayEntityMetadata:
			if r.ReadVarInt() == id {
				seen.meta = append(seen.meta, readWolfMeta(t, r))
			}
		}
		return false
	})
	return seen
}

func (w wolfSeen) heard(sound string) bool {
	return slices.Contains(w.sounds, sound)
}

func (w wolfSeen) status(status uint8) bool {
	return slices.Contains(w.statuses, status)
}

func ownedWolf(t *testing.T) (*server.Server, *servertest.Client, int32) {
	t.Helper()
	srv, c := wolfScene(t, "Owner")
	id := srv.SpawnMob(wolfType, 1.5, 64, 0.5)
	srv.SetMobNoAI(id)
	srv.TameMobFor(id, "Owner")
	srv.GiveSlot("Owner", player.HotbarSlot, protocol.ItemStack{})
	return srv, c, id
}

func TestTheOwnerDressesATameWolfInArmor(t *testing.T) {
	t.Parallel()
	srv, c, id := ownedWolf(t)
	giveHand(t, srv, "Owner", "minecraft:wolf_armor", 3)
	c.UseOn(id)
	seen := watchWolf(t, c, srv, id, 2)
	if item, _ := srv.WolfArmor(id); item != "minecraft:wolf_armor" {
		t.Fatalf("body = %q, want wolf armor", item)
	}
	if left := srv.InventorySlot("Owner", player.HotbarSlot).Count; left != 2 {
		t.Errorf("armor left = %d, want 2", left)
	}
	if !seen.heard("minecraft:item.armor.equip_wolf") {
		t.Errorf("no equip sound in %v", seen.sounds)
	}
	if len(seen.body) == 0 || seen.body[len(seen.body)-1] != "minecraft:wolf_armor" {
		t.Errorf("body slot updates %v, want wolf armor", seen.body)
	}
	c.UseOn(id)
	watchWolf(t, c, srv, id, 1)
	if left := srv.InventorySlot("Owner", player.HotbarSlot).Count; left != 2 {
		t.Errorf("a second armor was spent: %d left", left)
	}
	srv.SetWolfArmor(id, "", 0)
	srv.SetMobBaby(id, true)
	c.UseOn(id)
	watchWolf(t, c, srv, id, 1)
	if item, _ := srv.WolfArmor(id); item != "" {
		t.Errorf("a pup was dressed in %q", item)
	}

	srv.SetMobBaby(id, false)
	for _, tc := range []struct{ held, body string }{
		{`wolf_armor[!equippable]`, ""},
		{`wolf_armor[equippable={slot:"head"}]`, ""},
		{`wolf_armor[equippable={slot:"body",allowed_entities:"minecraft:horse"}]`, ""},
		{`stick[equippable={slot:"body",allowed_entities:[]}]`, ""},
		{wolfEquippableStick, "minecraft:stick"},
	} {
		srv.SetWolfArmor(id, "", 0)
		if out := srv.RunRconLine("item replace entity Owner weapon.mainhand with " + tc.held); len(out) != 1 || out[0].Translate != "commands.item.entity.replace.success.single.known_item" {
			t.Fatalf("giving %s: %v", tc.held, out)
		}
		sitting := tamable(t, srv, id).OrderedToSit
		c.UseOn(id)
		seen := watchWolf(t, c, srv, id, 0)
		if body, _ := srv.WolfArmor(id); body != tc.body {
			t.Errorf("using %s: body = %q, want %q", tc.held, body, tc.body)
		}
		if toggled := tamable(t, srv, id).OrderedToSit != sitting; toggled != (tc.body == "") {
			t.Errorf("using %s: toggled sitting = %t", tc.held, toggled)
		}
		if seen.heard("minecraft:item.armor.equip_wolf") || seen.heard("minecraft:item.armor.equip_generic") != (tc.body != "") {
			t.Errorf("using %s: sounds %v", tc.held, seen.sounds)
		}
	}
}

func TestTheOwnerRepairsCustomWolfBodyEquipment(t *testing.T) {
	t.Parallel()
	srv, c, id := ownedWolf(t)
	const helmet = `iron_helmet[damage=40,equippable={slot:"body",allowed_entities:"minecraft:wolf"}]`
	if out := srv.RunRconLine("item replace entity Owner weapon.mainhand with " + helmet); len(out) != 1 || out[0].Translate != "commands.item.entity.replace.success.single.known_item" {
		t.Fatalf("giving %s: %v", helmet, out)
	}
	c.UseOn(id)
	watchWolf(t, c, srv, id, 1)
	if item, damage := srv.WolfArmor(id); item != "minecraft:iron_helmet" || damage != 40 {
		t.Fatalf("equipped body = (%q, %d), want (minecraft:iron_helmet, 40)", item, damage)
	}
	srv.SetMobSitting(id, true)
	giveHand(t, srv, "Owner", "minecraft:iron_ingot", 3)
	sitting := tamable(t, srv, id).OrderedToSit
	c.UseOn(id)
	seen := watchWolf(t, c, srv, id, 1)
	if left := srv.InventorySlot("Owner", player.HotbarSlot).Count; left != 2 {
		t.Errorf("iron ingots left = %d, want 2", left)
	}
	wantDamage := 40 - int32(float32(registry.MaxDamage(int32(registry.ItemIronHelmet)))*0.125)
	if item, damage := srv.WolfArmor(id); item != "minecraft:iron_helmet" || damage != wantDamage {
		t.Errorf("body after repair = (%q, %d), want (minecraft:iron_helmet, %d)", item, damage, wantDamage)
	}
	if !seen.heard("minecraft:item.wolf_armor.repair") {
		t.Errorf("no repair sound in %v", seen.sounds)
	}
	if tamable(t, srv, id).OrderedToSit != sitting {
		t.Error("repair toggled the wolf's sitting order")
	}

	srv.SetWolfArmor(id, "minecraft:iron_helmet", 40)
	c.UseOn(id)
	watchWolf(t, c, srv, id, 1)
	if left := srv.InventorySlot("Owner", player.HotbarSlot).Count; left != 2 {
		t.Errorf("iron ingots left after invalid body item = %d, want 2", left)
	}
	if _, damage := srv.WolfArmor(id); damage != 40 {
		t.Errorf("invalid body item damage = %d, want 40", damage)
	}
}

func TestDressingASilentWolfTriggersCalibratedSensors(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, _, c := wolfSceneWith(t, "Owner", cfg)
	id := srv.SpawnMob(wolfType, 1.5, 64, 0.5)
	srv.SetMobNoAI(id)
	srv.TameMobFor(id, "Owner")
	srv.SetMobSilent(id, true)
	sensor := servertest.MustState(t, "minecraft:calibrated_sculk_sensor", map[string]string{"facing": "north"})
	for freq := 5; freq <= 6; freq++ {
		target, _ := registry.WithInt(registry.BlockTarget.DefaultState(), registry.PropPower, freq)
		srv.SetBlock(int32(freq), 64, 5, target)
	}
	wolf, _ := srv.MobUUID(id)
	owner := protocol.OfflineUUID("Owner").String()
	sensorCandidate := func(freq int32) (gameEvent, source string, ok bool) {
		tag, _ := srv.BlockEntityTagAt(freq, 64, 4)
		listener, _ := nbt.Get[nbt.Compound](tag, "listener")
		selector, _ := nbt.Get[nbt.Compound](listener, "selector")
		event, ok := nbt.Get[nbt.Compound](selector, "event")
		if !ok {
			return "", "", false
		}
		ev, _ := nbt.Get[nbt.String](event, "game_event")
		src, _ := nbt.UUIDField(event, "source")
		return string(ev), src.String(), true
	}

	for _, tc := range []struct {
		held   string
		events [2]struct{ name, source string }
	}{
		{
			held:   `wolf_armor[!equippable]`,
			events: [2]struct{ name, source string }{{}, {"minecraft:entity_interact", owner}},
		},
		{
			held: wolfEquippableStick,
			events: [2]struct{ name, source string }{
				{"minecraft:equip", wolf},
				{"minecraft:entity_interact", owner},
			},
		},
	} {
		for freq := int32(5); freq <= 6; freq++ {
			srv.SetBlock(freq, 64, 4, registry.BlockAir.DefaultState())
			srv.SetBlock(freq, 64, 4, sensor)
		}
		srv.RunRconLine("item replace entity Owner weapon.mainhand with " + tc.held)
		c.UseOn(id)
		if seen := watchWolf(t, c, srv, id, 0); seen.heard("minecraft:item.armor.equip_generic") {
			t.Errorf("using %s: heard an equip sound from the silent wolf", tc.held)
		}
		for i, want := range tc.events {
			freq := int32(5 + i)
			gotEvent, gotSource, ok := sensorCandidate(freq)
			if want.name == "" {
				if ok {
					t.Errorf("using %s: frequency %d heard %s from %s, want none", tc.held, freq, gotEvent, gotSource)
				}
				continue
			}
			if !ok || gotEvent != want.name || gotSource != want.source {
				t.Errorf("using %s: frequency %d = (%q, %s, %t), want (%q, %s, true)",
					tc.held, freq, gotEvent, gotSource, ok, want.name, want.source)
			}
		}
	}
}

func TestWolfArmorSoaksBlowsAndCracks(t *testing.T) {
	t.Parallel()
	srv, c, id := ownedWolf(t)
	srv.SetWolfSoundVariant(id, "minecraft:classic")
	srv.SetWolfArmor(id, "minecraft:wolf_armor", 0)
	start, _ := srv.MobHealth(id)
	srv.HurtMobByWorld(id, 2.5, "minecraft:cactus")
	if hp, _ := srv.MobHealth(id); hp != start {
		t.Errorf("health = %v, want %v (armor takes the blow)", hp, start)
	}
	if _, damage := srv.WolfArmor(id); damage != 3 {
		t.Errorf("armor damage = %d, want 3 (2.5 rounded up)", damage)
	}
	if seen := watchWolf(t, c, srv, id, 25); seen.heard("minecraft:item.wolf_armor.crack") {
		t.Error("a crack below the first threshold was heard")
	}
	if _, hurt, _ := srv.WolfVoice(id); hurt != "minecraft:item.wolf_armor.damage" {
		t.Errorf("armor hurt sound = %q", hurt)
	}
	srv.HurtMobByWorld(id, 1, "minecraft:cactus")
	seen := watchWolf(t, c, srv, id, 25)
	if !seen.heard("minecraft:item.wolf_armor.crack") || !seen.particle {
		t.Errorf("crossing a threshold: sounds %v particles %v", seen.sounds, seen.particle)
	}
	srv.HurtMobByWorld(id, 3, "minecraft:drown")
	if hp, _ := srv.MobHealth(id); hp != start-3 {
		t.Errorf("health after a bypassing blow = %v, want %v", hp, start-3)
	}
	if _, damage := srv.WolfArmor(id); damage != 4 {
		t.Errorf("a bypassing blow wore the armor: damage %d, want 4", damage)
	}
	if _, hurt, _ := srv.WolfVoice(id); hurt != "minecraft:entity.wolf.hurt" {
		t.Errorf("hurt sound after a bypassing blow = %q", hurt)
	}
}

func TestWolfArmorBreaksAtItsLimit(t *testing.T) {
	t.Parallel()
	srv, c, id := ownedWolf(t)
	srv.SetWolfArmor(id, "minecraft:wolf_armor", 63)
	srv.HurtMobByWorld(id, 1, "minecraft:cactus")
	seen := watchWolf(t, c, srv, id, 2)
	if item, _ := srv.WolfArmor(id); item != "" {
		t.Errorf("body = %q after the last point, want none", item)
	}
	if !seen.status(protocol.EntityStatusBreakBody) || !seen.heard("minecraft:item.wolf_armor.break") {
		t.Errorf("break not told: statuses %v sounds %v", seen.statuses, seen.sounds)
	}
}

func TestAHurtWildWolfStaysAngryAndRefusesBones(t *testing.T) {
	t.Parallel()
	srv, c := wolfScene(t, "Owner")
	id := srv.SpawnMob(wolfType, 6.5, 64, 0.5)
	giveHand(t, srv, "Owner", "minecraft:diamond_sword", 1)
	c.Attack(id)
	watchWolf(t, c, srv, id, 3)
	ticks := srv.MobAngerTicks(id)
	if ticks < 400-3 || ticks > 780 {
		t.Fatalf("anger after a blow = %d ticks, want 400 to 780", ticks)
	}
	giveHand(t, srv, "Owner", "minecraft:bone", 64)
	id = srv.SpawnMob(wolfType, 6.5, 64, 2.5)
	srv.SetMobNoAI(id)
	srv.AngerMob(id, 100)
	before := srv.InventorySlot("Owner", player.HotbarSlot).Count
	if got := useAndStatuses(c, srv, id); len(got) != 0 {
		t.Errorf("a bone on an angry wolf drew statuses %v", got)
	}
	if after := srv.InventorySlot("Owner", player.HotbarSlot).Count; after != before {
		t.Errorf("a bone was spent on an angry wolf: %d to %d", before, after)
	}
	if now := srv.MobAngerTicks(id); now >= 100 || now < 90 {
		t.Errorf("anger after a few ticks = %d, want it counting down from 100", now)
	}
	servertest.AwaitTicks(t, srv, 120)
	if srv.MobAngerTicks(id) != 0 {
		t.Error("the anger did not run out")
	}
	if got := useAndStatuses(c, srv, id); len(got) != 1 {
		t.Errorf("a bone on a calm wolf drew statuses %v, want a roll", got)
	}
}

func TestAWildWolfHuntsSheepButATameOneDoesNot(t *testing.T) {
	t.Parallel()
	for _, tame := range []bool{false, true} {
		srv, c := wolfScene(t, "Owner")
		id := srv.SpawnMob(wolfType, 6.5, 64, 6.5)
		sheep := srv.SpawnMob("minecraft:sheep", 10.5, 64, 6.5)
		srv.SetMobNoAI(sheep)
		if tame {
			srv.TameMobFor(id, "Owner")
		}
		hunted := false
		for i := 0; i < 40 && !hunted; i++ {
			watchWolf(t, c, srv, id, 5)
			hunted = srv.MobTargetID(id) == sheep
		}
		if hunted == tame {
			t.Errorf("tame=%v: hunted the sheep = %v", tame, hunted)
		}
	}
}

func TestAnAngryWolfTargetsThePlayerItIsAngryAt(t *testing.T) {
	t.Parallel()
	for _, universal := range []bool{false, true} {
		t.Run(map[bool]string{false: "off", true: "on"}[universal], func(t *testing.T) {
			t.Parallel()
			srv, c := wolfScene(t, "Owner")
			srv.SetGameRule("universal_anger", universal)
			id := srv.SpawnMob(wolfType, 6.5, 64, 0.5)
			srv.AngerMob(id, 600)
			targeted := false
			for i := 0; i < 20 && !targeted; i++ {
				watchWolf(t, c, srv, id, 5)
				targeted = srv.MobTargetID(id) != 0
			}
			if targeted != universal {
				t.Errorf("universal_anger %v: targeted = %v", universal, targeted)
			}
		})
	}
}

func TestWolfArmorWearsByAQuarterWhenOnlyArmorPointsApply(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		tamed  bool
		damage string
		lost   float64
		worn   int32
	}{
		{"wild thorns", false, "minecraft:thorns", 4.9, 1},
		{"tamed thorns", true, "minecraft:thorns", 4.9, 1},
		{"tamed dry out", true, "minecraft:dry_out", 4.9, 1},
		{"tamed magic", true, "minecraft:magic", 7, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, _ := wolfScene(t, "Owner")
			id := srv.SpawnMob(wolfType, 1.5, 64, 0.5)
			srv.SetMobNoAI(id)
			if tc.tamed {
				srv.TameMobFor(id, "Owner")
			}
			srv.SetWolfArmor(id, "minecraft:wolf_armor", 0)
			srv.SetMobHealth(id, 10)
			srv.HurtMobByWorld(id, 7, tc.damage)
			hp, _ := srv.MobHealth(id)
			if lost := 10 - hp; math.Abs(lost-tc.lost) > 0.01 {
				t.Errorf("health lost = %v, want %v", lost, tc.lost)
			}
			if _, damage := srv.WolfArmor(id); damage != tc.worn {
				t.Errorf("armor damage = %d, want %d", damage, tc.worn)
			}
		})
	}
}
