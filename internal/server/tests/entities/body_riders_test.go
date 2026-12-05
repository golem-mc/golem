package entities

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

func plainFeedback(lines []protocol.Text) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = line.Plain()
	}
	return out
}

func TestNonlivingBodyRiders(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, livingSavedConfig(), "Observer")
	servertest.HoldTicks(t, srv)

	feedback := func(t *testing.T, command, key string) []protocol.Text {
		t.Helper()
		got := srv.RunRconLine(command)
		if len(got) != 1 || got[0].Translate != key {
			t.Fatalf("%s = %v, want %s", command, plainFeedback(got), key)
		}
		return got[0].With
	}
	query := func(t *testing.T, selector, path string) string {
		t.Helper()
		return feedback(t, "data get entity "+selector+" "+path, "commands.data.entity.query")[1].Plain()
	}
	xOf := func(t *testing.T, selector string) float64 {
		t.Helper()
		x, err := strconv.ParseFloat(strings.TrimSuffix(query(t, selector, "Pos[0]"), "d"), 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}

	const pig = "@e[tag=seat,limit=1]"
	const rider = "@e[tag=rider,limit=1]"
	feedback(t, `summon pig 2.5 68 3.5 {NoAI:1b,NoGravity:1b,Tags:["seat"]}`, "commands.summon.success")
	for _, tc := range []struct {
		kind, data string
	}{
		{"item_frame", "Fixed:1b,"},
		{"glow_item_frame", "Fixed:1b,"},
		{"experience_orb", "Value:1s,Age:50s,"},
		{"item", `Item:{id:"minecraft:stone",count:1},Age:50s,PickupDelay:50s,`},
		{"tnt", "fuse:40s,"},
		{"falling_block", `BlockState:{Name:"minecraft:sand"},Time:50,`},
		{"end_crystal", "ShowBottom:0b,"},
		{"area_effect_cloud", "Duration:40,Age:2,"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Cleanup(func() { srv.RunRconLine("kill " + rider) })
			srv.RunRconLine("tp " + pig + " 2.5 68 3.5")
			feedback(t, fmt.Sprintf(`summon %s 4.5 70 3.5 {%sMotion:[1.0d,0.0d,0.0d],Tags:["rider"]}`, tc.kind, tc.data), "commands.summon.success")
			args := feedback(t, "ride "+rider+" mount "+pig, "commands.ride.mount.success")
			if len(args) != 2 || args[1].Translate != "entity.minecraft.pig" {
				t.Fatalf("ride feedback = %v, want Pig as the vehicle", args)
			}
			if got := strings.Trim(query(t, pig, "Passengers[0].id"), `"`); got != "minecraft:"+tc.kind {
				t.Fatalf("passenger id = %s, want minecraft:%s", got, tc.kind)
			}

			servertest.RunTicks(t, srv, 1)
			before := xOf(t, rider)
			srv.RunRconLine("tp " + pig + " 12.5 68 3.5")
			servertest.RunTicks(t, srv, 2)
			if got := xOf(t, rider) - before; got != 10 {
				t.Errorf("passenger moved %v blocks, want 10", got)
			}
			if got := query(t, rider, "Motion[0]"); got != "0.0d" {
				t.Errorf("passenger's x motion = %s, want 0.0d", got)
			}
			for path, want := range map[string]map[string]string{
				"item":              {"Age": "53s", "PickupDelay": "47s"},
				"experience_orb":    {"Age": "53s"},
				"falling_block":     {"Time": "53"},
				"area_effect_cloud": {"Age": "5"},
			}[tc.kind] {
				if got := query(t, rider, path); got != want {
					t.Errorf("%s = %s, want %s", path, got, want)
				}
			}
			if tc.kind == "item" {
				feedback(t, "kill "+rider, "commands.kill.success.single")
				feedback(t, "execute unless data entity "+pig+" Passengers[0]", "commands.execute.conditional.pass")
				return
			}
			feedback(t, "ride "+rider+" dismount", "commands.ride.dismount.success")
		})
	}

	for _, tc := range []struct{ kind, data, want string }{
		{"oak_boat", "", "-0.04d"},
		{"minecart", "", "-0.037999999523162846d"},
		{"oak_boat", "NoGravity:1b,", "0.0d"},
		{"minecart", "NoGravity:1b,", "0.0d"},
	} {
		t.Run(tc.kind+" motion "+tc.want, func(t *testing.T) {
			t.Cleanup(func() { srv.RunRconLine("kill " + rider) })
			feedback(t, "summon "+tc.kind+" 2.5 68 3.5 {"+tc.data+"Tags:[\"rider\"]}", "commands.summon.success")
			feedback(t, "ride "+rider+" mount "+pig, "commands.ride.mount.success")
			servertest.RunTicks(t, srv, 21)
			if got := query(t, rider, "Motion[1]"); got != tc.want {
				t.Errorf("passenger's y motion = %s, want %s", got, tc.want)
			}
		})
	}

	t.Run("falling block lands", func(t *testing.T) {
		feedback(t, `summon pig 6.5 64 6.5 {NoAI:1b,Passengers:[{id:"minecraft:falling_block",BlockState:{Name:"minecraft:sand"}}]}`, "commands.summon.success")
		servertest.RunTicks(t, srv, 1)
		feedback(t, "execute unless entity @e[type=falling_block]", "commands.execute.conditional.pass")
		feedback(t, "execute if block 6 64 6 sand", "commands.execute.conditional.pass")
		feedback(t, "summon pig 8.5 69 8.5 {NoAI:1b,NoGravity:1b,Passengers:[{id:\"minecraft:falling_block\",BlockState:{Name:\"minecraft:sand\"}}]}", "commands.summon.success")
		servertest.RunTicks(t, srv, 21)
		feedback(t, "execute if entity @e[type=falling_block]", "commands.execute.conditional.pass_count")
	})

	t.Run("fuse", func(t *testing.T) {
		feedback(t, `setblock 12 68 4 minecraft:glass`, "commands.setblock.success")
		feedback(t, `summon tnt 2.5 68 3.5 {fuse:4s,Tags:["rider"]}`, "commands.summon.success")
		feedback(t, "ride "+rider+" mount "+pig, "commands.ride.mount.success")
		servertest.RunTicks(t, srv, 4)
		feedback(t, "execute unless entity "+rider, "commands.execute.conditional.pass")
		feedback(t, "execute if block 12 68 4 air", "commands.execute.conditional.pass")
	})

	t.Run("happy ghast home", func(t *testing.T) {
		const ghast = "@e[type=happy_ghast,limit=1]"
		feedback(t, `summon happy_ghast 4.5 68 4.5 {home_pos:[I;4,68,4],home_radius:64,Passengers:[{id:"item",Item:{id:"minecraft:stone",count:1},PickupDelay:32767s,Tags:["rider"]}]}`, "commands.summon.success")
		feedback(t, "item replace entity "+ghast+" armor.body with white_harness", "commands.item.entity.replace.success.single.known_item")
		servertest.RunTicks(t, srv, 1)
		if got := query(t, ghast, "home_radius"); got != "64" {
			t.Fatalf("home radius with a summoned passenger = %s, want 64", got)
		}
		feedback(t, "ride "+rider+" dismount", "commands.ride.dismount.success")
		feedback(t, "execute unless data entity "+ghast+" home_radius", "commands.execute.conditional.pass")
	})
}

func TestNonlivingBodyRidersSurviveRestart(t *testing.T) {
	t.Parallel()
	cfg := livingSavedConfig()
	cfg.LevelName = t.TempDir()
	srv, c := servertest.Join(t, cfg, "Rider")
	servertest.HoldTicks(t, srv)
	c.Settle()

	const summon = `summon pig 3.5 68 3.5 {NoAI:1b,NoGravity:1b,Tags:["seat"],Passengers:[{id:"item",Item:{id:"minecraft:stone",count:1},PickupDelay:32767s,Passengers:[{id:"armor_stand",Passengers:[{id:"area_effect_cloud",Duration:100,Tags:["cloud"]}]}]}]}`
	if got := srv.RunRconLine(summon); len(got) != 1 || got[0].Translate != "commands.summon.success" {
		t.Fatalf("summon = %v", plainFeedback(got))
	}
	spawned := map[int32]int32{}
	seats := map[int32][]int32{}
	servertest.RunTicks(t, srv, 2)
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			body := r.ReadVarInt()
			r.ReadUUID()
			spawned[r.ReadVarInt()] = body
		case protocol.IDPlaySetPassengers:
			vehicle, riders := servertest.ReadPassengers(c, data)
			seats[vehicle] = riders
		}
	})
	for vehicle, passenger := range map[int32]int32{
		protocol.EntityTypePig:        protocol.EntityTypeItem,
		protocol.EntityTypeItem:       protocol.EntityTypeArmorStand,
		protocol.EntityTypeArmorStand: protocol.EntityTypeAreaEffectCloud,
	} {
		if spawned[vehicle] == 0 || spawned[passenger] == 0 || !slices.Equal(seats[spawned[vehicle]], []int32{spawned[passenger]}) {
			t.Fatalf("vehicle type %d did not seat type %d; spawned %v, seats %v", vehicle, passenger, spawned, seats)
		}
	}

	for _, line := range []string{
		`summon pig 5.5 68 3.5 {NoAI:1b,NoGravity:1b,Tags:["seatb"],Passengers:[{id:"oak_boat",Tags:["boat"]}]}`,
		`summon pig 9.5 68 3.5 {NoAI:1b,NoGravity:1b,Tags:["seatc"],Passengers:[{id:"minecart",Passengers:[{id:"zombie",NoAI:1b,NoGravity:1b,Tags:["zombie"]}]}]}`,
	} {
		if got := srv.RunRconLine(line); len(got) != 1 || got[0].Translate != "commands.summon.success" {
			t.Fatalf("summon = %v", plainFeedback(got))
		}
	}
	srv.FlushMobs()
	srv.Shutdown()
	servertest.EntityFileIs(t, cfg.LevelName, world.ChunkPos{}, "minecraft:pig", func(tag nbt.Compound) {
		for _, kind := range []string{"minecraft:item", "minecraft:armor_stand", "minecraft:area_effect_cloud"} {
			list, ok := nbt.Get[nbt.List](tag, "Passengers")
			if !ok || len(list.Items) != 1 {
				t.Fatalf("saved passenger list = %v, want one %s", list, kind)
			}
			tag = list.Items[0].(nbt.CompoundTag).Entries()
			if tag["id"] != nbt.String(kind) {
				t.Fatalf("saved passenger id = %v, want %s", tag["id"], kind)
			}
		}
	})
	saved := map[string]bool{}
	var walk func(nbt.Compound)
	walk = func(compound nbt.Compound) {
		kind, _ := nbt.Get[nbt.String](compound, "id")
		list, _ := nbt.Get[nbt.List](compound, "Passengers")
		for _, item := range list.Items {
			rider := item.(nbt.CompoundTag).Entries()
			riderKind, _ := nbt.Get[nbt.String](rider, "id")
			saved[string(kind)+">"+string(riderKind)] = true
			walk(rider)
		}
	}
	for _, compound := range servertest.ReadChunkEntities(t, cfg.LevelName, world.ChunkPos{}) {
		walk(compound)
	}
	for _, link := range []string{"minecraft:pig>minecraft:oak_boat", "minecraft:pig>minecraft:minecart", "minecraft:minecart>minecraft:zombie"} {
		if !saved[link] {
			t.Fatalf("saved passengers = %v, missing %s", saved, link)
		}
	}
	restarted := *cfg
	srv, _ = servertest.Join(t, &restarted, "Rider")
	servertest.HoldTicks(t, srv)
	srv.RunRconLine("tp @e[tag=seat,limit=1] 13.5 68 3.5")
	srv.RunRconLine("tp @e[tag=seatb,limit=1] 5.5 70 13.5")
	srv.RunRconLine("tp @e[tag=seatc,limit=1] 9.5 70 13.5")
	servertest.RunTicks(t, srv, 2)
	for _, want := range []struct{ selector, axis, pos string }{
		{"@e[tag=cloud,limit=1]", "Pos[0]", "13.5d"},
		{"@e[type=oak_boat,limit=1]", "Pos[2]", "13.5d"},
		{"@e[type=zombie,tag=zombie,limit=1]", "Pos[2]", "13.5d"},
	} {
		got := srv.RunRconLine("data get entity " + want.selector + " " + want.axis)
		if len(got) != 1 || got[0].Translate != "commands.data.entity.query" || got[0].With[1].Plain() != want.pos {
			t.Fatalf("reloaded %s %s = %v, want %s", want.selector, want.axis, plainFeedback(got), want.pos)
		}
	}
}

func TestProjectileBodyRiders(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, livingSavedConfig(), "Observer")
	servertest.HoldTicks(t, srv)

	srv.RunRconLine("fill 0 67 0 5 67 6 stone")
	const onPig = "execute as @e[tag=rider] on vehicle if entity @s[tag=seat]"
	rides := func() bool {
		got := srv.RunRconLine(onPig)
		return len(got) == 1 && got[0].Translate == "commands.execute.conditional.pass_count"
	}
	for _, tc := range []struct {
		kind  string
		data  string
		ticks int
		stays bool
	}{
		{kind: "arrow", ticks: 21, stays: true},
		{kind: "spectral_arrow", ticks: 21, stays: true},
		{kind: "trident", ticks: 21, stays: true},
		{kind: "fireball", ticks: 21, stays: true},
		{kind: "small_fireball", ticks: 21, stays: true},
		{kind: "dragon_fireball", ticks: 21, stays: true},
		{kind: "wither_skull", ticks: 21, stays: true},
		{kind: "wind_charge", ticks: 21, stays: true},
		{kind: "breeze_wind_charge", ticks: 21, stays: true},
		{kind: "llama_spit", ticks: 21, stays: true},
		{kind: "snowball", ticks: 1},
		{kind: "egg", ticks: 1},
		{kind: "ender_pearl", ticks: 1},
		{kind: "splash_potion", ticks: 1},
		{kind: "experience_bottle", ticks: 1},
		{kind: "shulker_bullet", ticks: 1},
		{kind: "firework_rocket", ticks: 1},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Cleanup(func() { srv.RunRconLine("kill @e[tag=seat]"); srv.RunRconLine("kill @e[tag=rider]") })
			srv.RunRconLine(fmt.Sprintf(`summon pig 2.5 68 3.5 {NoAI:1b,Tags:["seat"],Passengers:[{id:"minecraft:%s",Tags:["rider"]}]}`, tc.kind))
			if !rides() {
				t.Fatalf("%s does not ride the pig at tick 0", tc.kind)
			}
			servertest.RunTicks(t, srv, tc.ticks)
			if got := rides(); got != tc.stays {
				t.Fatalf("%s rides after %d ticks = %v, want %v", tc.kind, tc.ticks, got, tc.stays)
			}
		})
	}

	t.Run("portal", func(t *testing.T) {
		srv, _ := servertest.Join(t, servertest.CrossingTestConfig(t), "Sailor", servertest.OpsListing(t, "Sailor"))
		servertest.HoldTicks(t, srv)
		srv.RunLine("fill 2 64 1 2 68 4 obsidian")
		srv.RunLine("fill 2 65 2 2 67 3 nether_portal[axis=z]")
		for _, tc := range []struct {
			kind  string
			stays bool
		}{{"arrow", true}, {"fireball", false}} {
			srv.RunLine(fmt.Sprintf(`summon pig 2.5 65 2.5 {NoAI:1b,Tags:["pseat"],Passengers:[{id:"minecraft:%s",Tags:["prider"]}]}`, tc.kind))
			for _, id := range srv.MobIDsOfKind("minecraft:pig") {
				srv.SetMobPortalCooldown(id, 1<<20)
			}
			servertest.RunTicks(t, srv, 200)
			if got := portalCensusFound(srv, "execute in minecraft:overworld if entity @e[tag=prider,x=2,y=65,z=2,distance=..20]"); got != tc.stays {
				t.Fatalf("seated %s still in the overworld portal = %v, want %v", tc.kind, got, tc.stays)
			}
			srv.RunLine("kill @e[tag=pseat]")
			srv.RunLine("kill @e[tag=prider]")
		}
	})

	t.Run("ride command", func(t *testing.T) {
		t.Cleanup(func() { srv.RunRconLine("kill @e[tag=seat]"); srv.RunRconLine("kill @e[tag=rider]") })
		srv.RunRconLine(`summon pig 2.5 68 3.5 {NoAI:1b,Tags:["seat"]}`)
		srv.RunRconLine(`summon arrow 4.5 70 3.5 {Tags:["rider"]}`)
		got := srv.RunRconLine("ride @e[tag=rider,limit=1] mount @e[tag=seat,limit=1]")
		if len(got) != 1 || got[0].Translate != "commands.ride.mount.success" {
			t.Fatalf("ride = %v", plainFeedback(got))
		}
		servertest.RunTicks(t, srv, 21)
		if !rides() {
			t.Fatal("arrow stopped riding after 21 ticks")
		}
	})
}

func TestRidersSaveAtVehicleXZ(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, livingSavedConfig(), "Observer")
	servertest.HoldTicks(t, srv)

	query := func(t *testing.T, selector, path string) string {
		t.Helper()
		got := srv.RunRconLine("data get entity " + selector + " " + path)
		if len(got) != 1 || got[0].Translate != "commands.data.entity.query" {
			t.Fatalf("data get %s %s = %v", selector, path, plainFeedback(got))
		}
		return got[0].With[1].Plain()
	}
	const tnt = `{id:"tnt",fuse:200s,Tags:["r1"]}`
	const orb = `{id:"experience_orb",Value:1s,Tags:["r2"]}`
	const item = `{id:"item",Item:{id:"minecraft:stone",count:1},PickupDelay:32767s,Tags:["r1"]}`
	const stand = `{id:"armor_stand",Tags:["r2"]}`
	const pigA = `{id:"pig",NoAI:1b,Tags:["r1"]}`
	const pigB = `{id:"pig",NoAI:1b,Tags:["r2"]}`
	for _, tc := range []struct {
		name, vehicle, riders string
		motion                map[string]string
	}{
		{"boat with pigs", "oak_boat", pigA + "," + pigB, nil},
		{"boat with item and stand", "oak_boat", item + "," + stand, map[string]string{"@e[tag=r2,limit=1]": "-0.0784d"}},
		{"pig with tnt and orb", "pig", tnt + "," + orb, map[string]string{"@e[tag=r1,limit=1]": "-0.0392d", "@e[tag=r2,limit=1]": "-0.0294d"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv.RunRconLine("kill @e[type=!player]")
			srv.RunRconLine(fmt.Sprintf(`summon %s 8.5 68 8.5 {NoAI:1b,NoGravity:1b,Tags:["vehicle"],Passengers:[%s]}`, tc.vehicle, tc.riders))
			servertest.RunTicks(t, srv, 21)
			for _, selector := range []string{"@e[tag=r1,limit=1]", "@e[tag=r2,limit=1]"} {
				for path, want := range map[string]string{"Pos[0]": "8.5d", "Pos[2]": "8.5d"} {
					if got := query(t, selector, path); got != want {
						t.Errorf("%s %s = %s, want %s", selector, path, got, want)
					}
				}
			}
			for selector, want := range tc.motion {
				if got := query(t, selector, "Motion[1]"); got != want {
					t.Errorf("%s Motion[1] = %s, want %s", selector, got, want)
				}
			}
			if got := query(t, "@e[tag=vehicle,limit=1]", "Passengers[0].Pos[2]"); got != "8.5d" {
				t.Errorf("Passengers[0].Pos[2] = %s, want 8.5d", got)
			}
		})
	}

	t.Run("nested rider saves at the direct vehicle", func(t *testing.T) {
		srv.RunRconLine("kill @e[type=!player]")
		srv.RunRconLine(`summon oak_boat 8.5 68 8.5 {NoAI:1b,NoGravity:1b,Passengers:[{id:"pig",NoAI:1b,Tags:["mid"]},{id:"pig",NoAI:1b}]}`)
		srv.RunRconLine(`summon armor_stand 8.5 70 8.5 {Tags:["top"]}`)
		srv.RunRconLine("ride @e[tag=top,limit=1] mount @e[tag=mid,limit=1]")
		servertest.RunTicks(t, srv, 21)
		if got := query(t, "@e[tag=mid,limit=1]", "Pos[2]"); got != "8.5d" {
			t.Errorf("pig Pos[2] = %s, want the boat's 8.5d", got)
		}
		if got := query(t, "@e[tag=top,limit=1]", "Pos[2]"); got == "8.5d" {
			t.Errorf("stand Pos[2] = %s, want the pig's live seat z, not the boat's", got)
		}
		if got := query(t, "@e[tag=mid,limit=1]", "Passengers[0].Pos[2]"); got == "8.5d" {
			t.Errorf("Passengers[0].Pos[2] = %s, want the pig's live seat z, not the boat's", got)
		}
	})
}

func TestHangingAndShortLivedBodyRiders(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, livingSavedConfig(), "Observer")
	servertest.HoldTicks(t, srv)

	const onPig = "execute as @e[tag=rider] on vehicle if entity @s[tag=seat]"
	rides := func() bool {
		got := srv.RunRconLine(onPig)
		return len(got) == 1 && got[0].Translate == "commands.execute.conditional.pass_count"
	}
	for _, tc := range []struct {
		kind, data string
		gone       int
		snapX      string
	}{
		{"painting", `variant:"minecraft:kebab",facing:2b,`, 121, "2.3d"},
		{"leash_knot", "", 121, "2.3d"},
		{"cushion", "", 121, ""},
		{"evoker_fangs", "Warmup:100,", 0, ""},
		{"eye_of_ender", "", 0, ""},
		{"ominous_item_spawner", `item:{id:"minecraft:stone",count:1},spawn_item_after_ticks:100L,`, 0, ""},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Cleanup(func() { srv.RunRconLine("kill @e[tag=seat]"); srv.RunRconLine("kill @e[tag=rider]") })
			srv.RunRconLine(fmt.Sprintf(`summon pig 2.3 68 3.7 {NoAI:1b,NoGravity:1b,Tags:["seat"],Passengers:[{id:"minecraft:%s",%sTags:["rider"]}]}`, tc.kind, tc.data))
			if !rides() {
				t.Fatalf("%s does not ride the pig at tick 0", tc.kind)
			}
			servertest.RunTicks(t, srv, 21)
			if !rides() {
				t.Fatalf("%s stopped riding within 21 ticks", tc.kind)
			}
			if tc.snapX != "" {
				got := srv.RunRconLine("data get entity @e[tag=rider,limit=1] Pos[0]")
				if len(got) != 1 || len(got[0].With) < 2 || got[0].With[1].Plain() != tc.snapX {
					t.Fatalf("%s Pos[0] = %v, want the vehicle x %s", tc.kind, plainFeedback(got), tc.snapX)
				}
			}
			if tc.gone > 0 {
				servertest.RunTicks(t, srv, tc.gone-21)
				if got := srv.RunRconLine("execute if entity @e[tag=rider]"); len(got) != 1 || !namesTranslation(got[0], "commands.execute.conditional.fail") {
					t.Fatalf("%s is still alive at tick %d: %v", tc.kind, tc.gone, plainFeedback(got))
				}
			}
		})
	}
}

func TestVehiclesRideOtherEntities(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, livingSavedConfig(), "Observer")
	servertest.HoldTicks(t, srv)

	pass := func(t *testing.T, command string) {
		t.Helper()
		got := srv.RunRconLine(command)
		if len(got) != 1 || !strings.HasPrefix(got[0].Translate, "commands.") || strings.Contains(got[0].Translate, "failed") {
			t.Fatalf("%s = %v", command, plainFeedback(got))
		}
	}
	pass(t, `summon pig 8.5 68 3.5 {NoAI:1b,NoGravity:1b,Tags:["seat2"]}`)
	pass(t, `summon pig 2.5 68 3.5 {NoAI:1b,NoGravity:1b,Tags:["seat3"],Passengers:[{id:"oak_boat",Tags:["boat"]}]}`)
	pass(t, `summon pig 6.5 68 3.5 {NoAI:1b,NoGravity:1b,Tags:["seat4"],Passengers:[{id:"minecart",Tags:["cart"],Passengers:[{id:"zombie",NoAI:1b,Tags:["zombie"]}]}]}`)

	servertest.RunTicks(t, srv, 21)
	pass(t, "execute as @e[type=oak_boat,tag=boat] on vehicle if entity @s[tag=seat3]")
	pass(t, "execute as @e[type=minecart,tag=cart] on vehicle if entity @s[tag=seat4]")
	pass(t, "execute as @e[tag=seat3] at @s positioned ~ ~0.86875 ~ if entity @e[tag=boat,distance=..0.001]")
	pass(t, "execute as @e[type=minecart,tag=cart] on passengers if entity @s[type=zombie]")

	pass(t, "summon minecart 8.5 68 3.5 {Tags:[\"mounted\"]}")
	pass(t, "ride @e[tag=mounted,limit=1] mount @e[tag=seat2,limit=1]")
	servertest.RunTicks(t, srv, 21)
	pass(t, "execute as @e[tag=mounted] on vehicle if entity @s[tag=seat2]")
}
