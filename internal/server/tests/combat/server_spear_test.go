package combat

import (
	"fmt"
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

const zombieArmor = 2.0

func spearJab(t *testing.T, name string) float64 {
	t.Helper()
	return rules.DamageAfterArmour(1+float64(registry.AttackDamage(servertest.MustItemID(t, name))), zombieArmor, 0)
}

func mobHealthNow(t *testing.T, srv *server.Server, id int32) float64 {
	t.Helper()
	h, ok := srv.MobHealth(id)
	if !ok {
		t.Fatalf("mob %d is gone from the herd", id)
	}
	return h
}

func chargeByHand(t *testing.T, srv *server.Server, name string, ticks int32) {
	t.Helper()
	for i := int32(0); srv.AttackTicks(name) < ticks; i++ {
		if i == 2*ticks {
			t.Fatalf("%d hand ticks left %s's swing at %d", i, name, srv.AttackTicks(name))
		}
		srv.TickSurvival()
	}
}

func TestASpearJabHitsAZombieAlongTheLook(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.CombatTestConfig(), "Jabber")
	c.FacePlayer(5.5, 64, 5.5, 0, 0) // yaw 0 looks along +Z
	c.Settle()

	spear := servertest.MustItemID(t, "minecraft:wooden_spear")
	srv.StopTick()
	srv.GiveSlot("Jabber", player.HotbarSlot, protocol.ItemStack{ItemID: spear, Count: 1})
	srv.TickSurvival() // sees the new item and spends the charge
	zombie := srv.SpawnMob("minecraft:zombie", 5.5, 64, 8.5)
	full := mobHealthNow(t, srv, zombie)

	c.Stab()
	c.Settle()
	if got := mobHealthNow(t, srv, zombie); got != full {
		t.Errorf("an uncharged jab left the zombie at %v, want it untouched at %v", got, full)
	}
	if got := srv.InventorySlot("Jabber", player.HotbarSlot).Damage; got != 0 {
		t.Errorf("an uncharged jab wore the spear to %d, want 0", got)
	}

	chargeByHand(t, srv, "Jabber", 13) // 20 / (4 - 2.4615) ticks
	c.Stab()
	c.Settle()
	want := full - spearJab(t, "minecraft:wooden_spear")
	if got := mobHealthNow(t, srv, zombie); math.Abs(got-want) > 0.01 {
		t.Errorf("the charged jab left the zombie at %v, want %v", got, want)
	}
	if got := srv.InventorySlot("Jabber", player.HotbarSlot).Damage; got != 1 {
		t.Errorf("the spear's damage after one landed jab = %d, want 1", got)
	}
}

func TestASpearJabPiercesEveryBodyInItsReach(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.CombatTestConfig(), "Piercer")
	c.FacePlayer(5.5, 64, 5.5, 0, 0)
	c.Settle()

	spear := servertest.MustItemID(t, "minecraft:stone_spear")
	srv.StopTick()
	srv.GiveSlot("Piercer", player.HotbarSlot, protocol.ItemStack{ItemID: spear, Count: 1})
	srv.TickSurvival()
	near := srv.SpawnMob("minecraft:zombie", 5.5, 64, 6.5)
	mid := srv.SpawnMob("minecraft:zombie", 5.5, 64, 8.5)
	far := srv.SpawnMob("minecraft:zombie", 5.5, 64, 9.5)
	full := mobHealthNow(t, srv, near)

	chargeByHand(t, srv, "Piercer", 15) // 20 / (4 - 2.6667) ticks
	c.Stab()
	c.Settle()
	if got := mobHealthNow(t, srv, near); got != full {
		t.Errorf("the zombie inside the minimum reach was hurt to %v, want it untouched at %v", got, full)
	}
	want := full - spearJab(t, "minecraft:stone_spear")
	for _, id := range []int32{mid, far} {
		if got := mobHealthNow(t, srv, id); math.Abs(got-want) > 0.01 {
			t.Errorf("zombie %d after the jab = %v, want %v", id, got, want)
		}
	}
	if got := srv.InventorySlot("Piercer", player.HotbarSlot).Damage; got != 2 {
		t.Errorf("the spear's damage after a jab through two bodies = %d, want 2", got)
	}
}

func TestASpearJabHitsBodiesAcrossChunkBorders(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.CombatTestConfig(), "Piercer", func(s *server.Server) {
		servertest.FreezeUntilHeld(t, s)
	})
	servertest.HoldTicks(t, srv)
	c.FacePlayer(10.5, 64, -18.5, 0, 0)
	c.Settle()

	spear := servertest.MustItemID(t, "minecraft:wooden_spear")
	srv.GiveSlot("Piercer", player.HotbarSlot, protocol.ItemStack{ItemID: spear, Count: 1})
	srv.TickSurvival()
	cow := spawnScaledCow(t, srv, 16.25, 64, -14.5)
	zombie := srv.SpawnMob("minecraft:zombie", 10.5, 64, -15.2)
	srv.SetMobBaby(zombie, false)
	zombieFull, cowFull := mobHealthNow(t, srv, zombie), mobHealthNow(t, srv, cow)

	chargeByHand(t, srv, "Piercer", 13)
	c.Stab()
	c.Settle()
	if got := mobHealthNow(t, srv, zombie); got >= zombieFull {
		t.Errorf("the zombie across the negative Z border kept its health at %v", got)
	}
	if got := mobHealthNow(t, srv, cow); got >= cowFull {
		t.Errorf("the scaled cow across the X border kept its health at %v", got)
	}
	if got := srv.InventorySlot("Piercer", player.HotbarSlot).Damage; got != 2 {
		t.Errorf("the spear's damage after a jab through two bodies = %d, want 2", got)
	}
}

func TestASpearJabStopsAtAWall(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.CombatTestConfig(), "Waller")
	c.FacePlayer(5.5, 64, 5.5, 0, 0)
	c.Settle()

	stone, ok := registry.FindState("minecraft:stone", nil)
	if !ok {
		t.Fatal("no stone state")
	}
	if !srv.SetBlock(5, 65, 7, stone) {
		t.Fatal("the wall was not set")
	}
	spear := servertest.MustItemID(t, "minecraft:wooden_spear")
	srv.StopTick()
	srv.GiveSlot("Waller", player.HotbarSlot, protocol.ItemStack{ItemID: spear, Count: 1})
	srv.TickSurvival()
	zombie := srv.SpawnMob("minecraft:zombie", 5.5, 64, 8.5)
	full := mobHealthNow(t, srv, zombie)

	chargeByHand(t, srv, "Waller", 13)
	c.Stab()
	c.Settle()
	if got := mobHealthNow(t, srv, zombie); got != full {
		t.Errorf("the zombie behind the wall was hurt to %v, want it untouched at %v", got, full)
	}
	if got := srv.InventorySlot("Waller", player.HotbarSlot).Damage; got != 0 {
		t.Errorf("a jab into a wall wore the spear to %d, want 0", got)
	}

	air, _ := registry.FindState("minecraft:air", nil)
	srv.SetBlock(5, 65, 7, air)
	chargeByHand(t, srv, "Waller", 13)
	c.Stab()
	c.Settle()
	if got, want := mobHealthNow(t, srv, zombie), full-spearJab(t, "minecraft:wooden_spear"); math.Abs(got-want) > 0.01 {
		t.Errorf("the jab with the wall gone left the zombie at %v, want %v", got, want)
	}
}

func jabber(t *testing.T, srv *server.Server, c *servertest.Client, name string) {
	t.Helper()
	c.JoinAs(name)
	c.FacePlayer(5.5, 64, 5.5, 0, 0)
	c.Settle()
	srv.StopTick()
	srv.GiveSlot(name, player.HotbarSlot, protocol.ItemStack{ItemID: servertest.MustItemID(t, "minecraft:wooden_spear"), Count: 1})
	srv.TickSurvival()
}

func jabTarget(t *testing.T, connect func() *servertest.Client, name string) *servertest.Client {
	t.Helper()
	v := connect()
	v.JoinAs(name)
	v.MoveToGrounded(5.5, 64, 8.5, 180, 0, true)
	v.MoveToGrounded(5.5, 64, 8.5, 180, 0, true)
	v.Settle()
	return v
}

func selfShoves(c *servertest.Client) []float64 {
	c.T.Helper()
	var shoves []float64
	c.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlaySetEntityMotion {
			return
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != c.PlayerEntityID {
			return
		}
		_, _, vz := r.ReadLpVec3()
		shoves = append(shoves, vz)
	})
	return shoves
}

func TestASpearJabShovesAPlayerItHurts(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.CombatTestConfig())
	c := connect()
	jabber(t, srv, c, "Jabber")
	v := jabTarget(t, connect, "Target")

	chargeByHand(t, srv, "Jabber", 13)
	selfShoves(v)
	c.Stab()
	c.Settle()
	if got := srv.PlayerHealth("Target"); got >= 20 {
		t.Fatalf("health after the jab = %v, want a hurt", got)
	}
	shoves := selfShoves(v)
	if len(shoves) != 1 || math.Abs(shoves[0]-rules.StabKnockback) > 0.01 {
		t.Errorf("the hurt player was sent shoves with z %v, want one of %v", shoves, rules.StabKnockback)
	}
}

func TestASpearJabCountsTheSpearAsUsed(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.CombatTestConfig(), "Jabber")
	c.FacePlayer(5.5, 64, 5.5, 0, 0)
	c.Settle()
	spear := servertest.MustItemID(t, "minecraft:wooden_spear")
	srv.StopTick()
	srv.GiveSlot("Jabber", player.HotbarSlot, protocol.ItemStack{ItemID: spear, Count: 1})
	srv.TickSurvival()
	srv.SpawnMob("minecraft:zombie", 5.5, 64, 8.5)

	c.Stab()
	c.Settle()
	if got := srv.StatValue("Jabber", registry.StatUsed, "minecraft:wooden_spear"); got != 0 {
		t.Errorf("used after an uncharged jab = %d, want 0", got)
	}
	chargeByHand(t, srv, "Jabber", 13)
	c.Stab()
	c.Settle()
	if got := srv.StatValue("Jabber", registry.StatUsed, "minecraft:wooden_spear"); got != 1 {
		t.Errorf("used after a landed jab = %d, want 1", got)
	}
}

type lungeJab struct {
	motions    []float64 // horizontal speed of each Set Entity Motion naming the jabber
	motionY    []float64
	heard      bool // the second client heard item.spear.lunge_2
	wear       int32
	exhaustion float64
}

func jabLunge(t *testing.T, food int32, wet bool) lungeJab {
	t.Helper()
	srv, connect := servertest.Start(t, servertest.CombatTestConfig())
	c := connect()
	c.JoinAs("Lunger")
	c.FacePlayer(5.5, 64, 5.5, 0, 0)
	listener := connect()
	listener.Join("Listener")
	if wet {
		water := servertest.MustState(t, "minecraft:water", map[string]string{"level": "0"})
		srv.SetBlock(5, 64, 5, water)
		srv.SetBlock(5, 65, 5, water)
	}
	c.Settle()
	servertest.HoldTicks(t, srv)
	srv.GiveSlot("Lunger", player.HotbarSlot,
		servertest.EnchantedStack(t, "minecraft:wooden_spear", "minecraft:lunge", 2))
	srv.SetFood("Lunger", food)
	srv.TickSurvival()
	chargeByHand(t, srv, "Lunger", 13)
	before := srv.PlayerExhaustion("Lunger")

	var got lungeJab
	c.Stab()
	c.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlaySetEntityMotion {
			return
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != c.PlayerEntityID {
			return
		}
		vx, vy, vz := r.ReadLpVec3()
		got.motions = append(got.motions, math.Hypot(vx, vz))
		got.motionY = append(got.motionY, vy)
	})
	listener.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlaySoundEffect {
			name, _, _, _, _, _, _ := servertest.ReadAmbient(t, data)
			got.heard = got.heard || name == "minecraft:item.spear.lunge_2"
		}
	})
	got.wear = srv.InventorySlot("Lunger", player.HotbarSlot).Damage
	got.exhaustion = srv.PlayerExhaustion("Lunger") - before
	return got
}

func TestALungeSpearJabDashesTheUserForward(t *testing.T) {
	t.Parallel()
	got := jabLunge(t, 20, false)
	if len(got.motions) != 1 || math.Abs(got.motions[0]-0.916) > 0.01 {
		t.Errorf("the dash sent horizontal speeds %v, want one of 0.916", got.motions)
	}
	if len(got.motionY) == 1 && math.Abs(got.motionY[0]+0.0784) > 0.01 {
		t.Errorf("the dash changed the vertical speed to %v, want resting -0.0784 unchanged", got.motionY[0])
	}
	if got.wear != 1 {
		t.Errorf("the spear's wear = %d, want 1", got.wear)
	}
	if math.Abs(got.exhaustion-8) > 1e-6 {
		t.Errorf("exhaustion rose by %v, want 8", got.exhaustion)
	}
	if !got.heard {
		t.Error("the other player never heard item.spear.lunge_2")
	}
}

func chargeSpearTicks(t *testing.T, stride float64, ticks int, zombieZ float64) (before, after float64) {
	t.Helper()
	srv, c, _ := servertest.JoinAs(t, servertest.CombatTestConfig(), "Charger")
	c.FacePlayer(5.5, 64, 5.5, 0, 0) // yaw 0 looks along +Z
	c.Settle()
	srv.StopTick()
	srv.GiveSlot("Charger", player.HotbarSlot, protocol.ItemStack{
		ItemID: servertest.MustItemID(t, "minecraft:iron_spear"), Count: 1})
	srv.TickSurvival()
	zombie := srv.SpawnMob("minecraft:zombie", 5.5, 64, zombieZ)
	srv.SetMobBaby(zombie, false)
	before = mobHealthNow(t, srv, zombie)
	c.UseItemRightClicks(protocol.HandMain)
	c.Settle()
	z := 5.5
	for range ticks {
		z += stride
		c.MoveTo(5.5, 64, z, 0, 0)
		c.Settle()
		srv.TickSurvival()
	}
	return before, mobHealthNow(t, srv, zombie)
}

func TestAChargingSpearHurtsAZombieTheHolderRunsInto(t *testing.T) {
	t.Parallel()
	before, after := chargeSpearTicks(t, 0.3, 24, 12.5)
	if after >= before {
		t.Errorf("a charging holder left the zombie at %v, want it below %v", after, before)
	}
	before, after = chargeSpearTicks(t, 0, 24, 8.5)
	if after != before {
		t.Errorf("a still holder left the zombie at %v, want it untouched at %v", after, before)
	}
}

func TestASpearJabFromTheSaddleSparesTheMount(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.CombatTestConfig(), "Jabber")
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()

	srv.StopTick()
	ghast := srv.SpawnMob("minecraft:happy_ghast", 4.5, 64, 0.5)
	srv.SetMobNoAI(ghast)
	srv.SetMobEquipment(ghast, "body", protocol.ItemStack{ItemID: servertest.MustItemID(t, "minecraft:blue_harness"), Count: 1})
	c.UseOn(ghast)
	c.Settle()
	if got := srv.MobPassengerIDs(ghast); len(got) != 1 || got[0] != c.PlayerEntityID {
		t.Fatalf("passengers = %v, want the jabber %d", got, c.PlayerEntityID)
	}

	spear := servertest.MustItemID(t, "minecraft:wooden_spear")
	srv.GiveSlot("Jabber", player.HotbarSlot, protocol.ItemStack{ItemID: spear, Count: 1})
	srv.TickSurvival()
	pos := srv.PlayerPosition("Jabber")
	zombie := srv.SpawnMob("minecraft:zombie", pos.X, pos.Y, pos.Z+3)
	full := mobHealthNow(t, srv, ghast)
	zombieFull := mobHealthNow(t, srv, zombie)

	c.SendRotation(0, 90, false)
	c.Settle()
	chargeByHand(t, srv, "Jabber", 13)
	c.Stab()
	c.Settle()
	if got := mobHealthNow(t, srv, ghast); got != full {
		t.Errorf("a jab down from the saddle left the ghast at %v, want %v", got, full)
	}
	if got := srv.InventorySlot("Jabber", player.HotbarSlot).Damage; got != 0 {
		t.Errorf("the spear wore to %d on its own mount, want 0", got)
	}

	c.SendRotation(0, 0, false)
	c.Settle()
	chargeByHand(t, srv, "Jabber", 13)
	c.Stab()
	c.Settle()
	want := zombieFull - spearJab(t, "minecraft:wooden_spear")
	if got := mobHealthNow(t, srv, zombie); math.Abs(got-want) > 0.01 {
		t.Errorf("the level jab left the zombie at %v, want %v", got, want)
	}
}

func dataGet(srv *server.Server, selector, path string) (string, bool) {
	for _, text := range srv.RunLine("data get entity " + selector + " " + path) {
		if text.Translate == "commands.data.entity.query" && len(text.With) == 2 {
			return text.With[1].Plain(), true
		}
	}
	return "", false
}

func TestASpearJabHitsEveryKindOfBodyInItsReach(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, summon, selector, path string
		jabs                         int
		hit                          func(t *testing.T, srv *server.Server, c *servertest.Client, before string)
	}{
		{"armor stand", "summon minecraft:armor_stand 5.5 64 8.5", "@e[type=armor_stand,limit=1]", "Health", 2,
			func(t *testing.T, srv *server.Server, _ *servertest.Client, _ string) {
				if got, ok := dataGet(srv, "@e[type=armor_stand,limit=1]", "Health"); ok {
					t.Errorf("two jabs left the armor stand standing with health %s", got)
				}
			}},
		{"mannequin", "summon minecraft:mannequin 5.5 64 8.5", "@e[type=mannequin,limit=1]", "Health", 1,
			func(t *testing.T, srv *server.Server, _ *servertest.Client, before string) {
				got, _ := dataGet(srv, "@e[type=mannequin,limit=1]", "Health")
				if got == before {
					t.Errorf("the jab left the mannequin at %s", got)
				}
			}},
		{"painting", "summon minecraft:painting 5 65 9 {facing:2b,variant:\"minecraft:kebab\"}", "@e[type=painting,limit=1]", "variant", 1,
			func(t *testing.T, srv *server.Server, _ *servertest.Client, _ string) {
				if got, ok := dataGet(srv, "@e[type=painting,limit=1]", "variant"); ok {
					t.Errorf("the jab left the painting %s on the wall", got)
				}
			}},
		{"interaction", "summon minecraft:interaction 5.5 64 8.5 {width:1f,height:2f}", "@e[type=interaction,limit=1]", "attack.player", 1,
			func(t *testing.T, srv *server.Server, c *servertest.Client, _ string) {
				if _, ok := dataGet(srv, "@e[type=interaction,limit=1]", "attack.player"); !ok {
					t.Error("the jab left no attack record on the interaction")
				}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c, _ := servertest.JoinAs(t, servertest.CombatTestConfig(), "Jabber")
			c.FacePlayer(5.5, 64, 5.5, 0, 0)
			c.Settle()
			srv.StopTick()
			srv.GiveSlot("Jabber", player.HotbarSlot, protocol.ItemStack{
				ItemID: servertest.MustItemID(t, "minecraft:wooden_spear"), Count: 1})
			srv.TickSurvival()
			srv.RunLine(tc.summon)
			before, _ := dataGet(srv, tc.selector, tc.path)
			for range tc.jabs {
				chargeByHand(t, srv, "Jabber", 13)
				c.Stab()
				c.Settle()
			}
			tc.hit(t, srv, c, before)
		})
	}
}

func TestAChargingSpearHitsAnArmorStandTheHolderRunsInto(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.CombatTestConfig(), "Charger")
	c.FacePlayer(5.5, 64, 5.5, 0, 0)
	c.Settle()
	srv.StopTick()
	srv.GiveSlot("Charger", player.HotbarSlot, protocol.ItemStack{
		ItemID: servertest.MustItemID(t, "minecraft:iron_spear"), Count: 1})
	srv.TickSurvival()
	stand := srv.SpawnArmorStand(5.5, 64, 12.5)
	c.Settle()
	c.UseItemRightClicks(protocol.HandMain)
	c.Settle()
	shaken := false
	see := func(id int32, data []byte) {
		if id != protocol.IDPlayEntityEvent {
			return
		}
		r := protocol.NewReader(data)
		shaken = shaken || r.ReadI32() == stand && r.ReadU8() == protocol.EntityStatusArmorStandShake
	}
	z := 5.5
	for range 40 {
		z += 0.3
		c.MoveTo(5.5, 64, z, 0, 0)
		c.SettleAndCollect(see)
		srv.TickSurvival()
		c.SettleAndCollect(see)
	}
	if _, standing := dataGet(srv, "@e[type=armor_stand,limit=1]", "Health"); standing && !shaken {
		t.Error("a charging holder neither shook nor broke the armor stand in its way")
	}
}

func TestAChargingSpearContactsOnlyWithinItsKineticWindow(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		tick int // the use tick, counted from the one the use packet arrives in
		hurt bool
	}{{2, false}, {3, true}, {6, true}, {7, false}} {
		t.Run(fmt.Sprint(tc.tick), func(t *testing.T) {
			t.Parallel()
			srv, c, _ := servertest.JoinAs(t, servertest.CombatTestConfig(), "Charger")
			c.FacePlayer(5.5, 64, 5.5, 0, 0)
			c.Settle()
			srv.StopTick()
			srv.RunLine("item replace entity Charger weapon.mainhand with minecraft:iron_spear[kinetic_weapon={delay_ticks:2,damage_conditions:{max_duration_ticks:3}}]")
			srv.TickSurvival()
			c.UseItemRightClicks(protocol.HandMain)
			c.Settle()
			for range tc.tick - 1 {
				srv.TickSurvival()
			}
			zombie := srv.SpawnMob("minecraft:zombie", 5.5, 64, 7.5)
			srv.SetMobBaby(zombie, false)
			before := mobHealthNow(t, srv, zombie)
			srv.TickSurvival()
			if got := mobHealthNow(t, srv, zombie) < before; got != tc.hurt {
				t.Errorf("use tick %d: zombie hurt = %v, want %v", tc.tick, got, tc.hurt)
			}
		})
	}
}
