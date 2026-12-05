package combat

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func thornsWearer(t *testing.T, srv *server.Server, name string) {
	t.Helper()
	srv.GiveSlot(name, player.OffHandSlot, servertest.EnchantedStack(t, "minecraft:diamond_chestplate", "minecraft:thorns", 3))
	for slot, item := range map[int]string{
		player.ArmorSlot + 1: "minecraft:diamond_chestplate",
		player.ArmorSlot:     "minecraft:diamond_helmet",
		player.ArmorSlot + 2: "minecraft:diamond_leggings",
		player.ArmorSlot + 3: "minecraft:diamond_boots",
	} {
		id, ok := registry.ItemID(item)
		if !ok {
			t.Fatalf("the item registry has no %s", item)
		}
		srv.GiveSlot(name, slot, protocol.ItemStack{ItemID: id, Count: 1})
	}
}

func TestThornsHurtsAPlayerWhoPunchesItsWearer(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.SurvivalConfig())

	victim := connect()
	knightID := victim.JoinAs("Knight")

	attacker := connect()
	attacker.JoinAs("Brute")

	victim.ExpectPlayerAdded("Brute")
	victim.ExpectAnnouncement("multiplayer.player.joined", "Brute")

	attacker.MoveToGround(0.5, 64, 0.5, true)
	victim.MoveToGround(3.5, 64, 0.5, true)
	attacker.Settle()
	victim.Settle()
	thornsWearer(t, srv, "Knight")

	for hits := 0; hits < 60 && srv.PlayerHealth("Brute") >= 20; hits++ {
		servertest.AwaitFullSwing(t, srv, "Brute")
		attacker.Send(protocol.IDPlayAttackIn, func(b *protocol.Buffer) { b.PutVarInt(knightID) })
		since := srv.TicksRun()
		servertest.UntilTicks(t, srv, 200, "condition", func() bool { return srv.TicksRun() >= since+12 })
	}
	lost := 20 - srv.PlayerHealth("Brute")
	if lost < 1 || lost > 5 {
		t.Errorf("the puncher lost %v health to the thorns, want 1 to 5", lost)
	}
	if wear := srv.InventorySlot("Knight", player.OffHandSlot).Damage; wear != 2 {
		t.Errorf("the chestplate took %d wear for one thorns hit, want 2", wear)
	}
}

func TestThornsHurtsAMobThatHitsItsWearer(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.HostileTestConfig(), "Knight")
	servertest.NightWorld(srv, c)
	thornsWearer(t, srv, "Knight")

	servertest.HoldTicks(t, srv)
	zombieID := srv.SpawnMob("minecraft:zombie", 4.5, 64, 4.5)
	var health float64
	servertest.UntilTicks(t, srv, servertest.HostileTicks, "condition", func() bool {
		health, _ = srv.MobHealth(zombieID)
		return health < 20
	})
	if lost := 20 - health; lost < 1 || lost > 5 {
		t.Errorf("the zombie lost %v health to the thorns, want 1 to 5", lost)
	}
	if wear := srv.InventorySlot("Knight", player.OffHandSlot).Damage; wear%2 != 0 || wear < 2 {
		t.Errorf("the chestplate took %d wear, want a multiple of the two a thorns hit costs", wear)
	}
}

func TestAMobKilledByThornsCreditsItsWearer(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.HostileTestConfig(), "Knight")
	servertest.NightWorld(srv, c)
	thornsWearer(t, srv, "Knight")

	servertest.HoldTicks(t, srv)
	zombieID := srv.SpawnMob("minecraft:zombie", 4.5, 64, 4.5)
	if !srv.SetMobHealth(zombieID, 0.5) {
		t.Fatal("the zombie is not in the herd")
	}
	w := servertest.NewOrbWatcher(t, c)
	worth := func() int {
		total := 0
		for _, v := range w.OrbIDs {
			total += v
		}
		return total
	}
	w.ReadUntilTicks(srv, 2400, func() bool { return worth() >= 5 })
	got := worth()
	if got != 5 {
		t.Errorf("the zombie killed by thorns left orbs worth %d, want the 5 of a player's kill", got)
	}
}

func TestThornsHurtsAProjectileShooter(t *testing.T) {
	for _, projectile := range []string{"arrow", "trident", "mob arrow"} {
		for _, enchanted := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/thorns=%v", projectile, enchanted), func(t *testing.T) {
				t.Parallel()
				srv, connect := servertest.Start(t, servertest.SurvivalConfig())
				victim := connect()
				victimID := victim.JoinAs("Knight")
				shooter := connect()
				shooterID := shooter.JoinAs("Archer")
				victim.MoveToGround(4.5, 64, 0.5, true)
				shooter.MoveToGround(0.5, 64, 0.5, true)
				victim.Settle()
				shooter.Settle()
				servertest.HoldTicks(t, srv)
				thornsWearer(t, srv, "Knight")
				srv.GiveSlot("Knight", player.OffHandSlot, protocol.ItemStack{})
				if enchanted {
					srv.GiveSlot("Knight", player.ArmorSlot+1, servertest.EnchantedStack(t, "minecraft:diamond_chestplate", "minecraft:thorns", 3))
				}
				if projectile == "mob arrow" {
					shooterID = srv.SpawnMob("minecraft:cow", 0.5, 64, 4.5)
				}
				thornsID := registry.MustID("minecraft:damage_type", "minecraft:thorns")
				answered := false
				landed := 0
				for shots := 0; shots < 40 && !answered; shots++ {
					victim.MoveToGround(4.5, 64, 0.5, true)
					victim.Settle()
					srv.SetHealth("Knight", 20)
					switch projectile {
					case "arrow":
						srv.ShootPlayerArrow("Archer", 1.5, 65, 0.5, 2, 0, 0)
					case "mob arrow":
						srv.ShootMobArrow(shooterID, 1.5, 65, 0.5, 2, 0, 0)
					case "trident":
						giveTrident(srv, "Archer")
						startTridentCharge(t, srv, shooter, "Archer", -90, 0, 12)
						endTridentCharge(t, srv, shooter, "Archer")
					}
					victim.PumpTicks(srv, 14, func(id int32, data []byte) bool {
						if id == protocol.IDPlayDamageEvent {
							r := protocol.NewReader(data)
							entityID, damageType := r.ReadVarInt(), r.ReadVarInt()
							if entityID == victimID {
								landed++
							}
							if entityID == shooterID {
								if damageType != thornsID {
									t.Errorf("shooter damage type = %d, want thorns %d", damageType, thornsID)
								}
								answered = true
							}
						}
						return false
					})
				}
				if landed == 0 {
					t.Fatal("no projectile hurt the wearer")
				}
				if !enchanted && landed != 40 {
					t.Errorf("unenchanted control landed %d hits, want 40", landed)
				}
				if !enchanted && srv.PlayerHealth("Archer") != 20 {
					t.Errorf("unenchanted wearer hurt the shooter: health %v", srv.PlayerHealth("Archer"))
				}
				if answered != enchanted {
					t.Errorf("shooter hurt = %v, want %v", answered, enchanted)
				}
			})
		}
	}
}
