package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"math"
	"math/rand"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func nightWorld(srv *server.Server, c *servertest.Client) {
	srv.SetPaused(true)
	srv.SetDayTime(servertest.Midnight)
	c.Settle()
}

func awaitFullDraw(srv *server.Server, c *servertest.Client, name string) {
	c.T.Helper()
	servertest.UntilTicks(c.T, srv, 100, "the bow draw reaching its full twenty ticks", func() bool {
		return srv.BowTicks(name) >= 24
	})
}

func groundThePlayer(c *servertest.Client) {
	c.T.Helper()
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()
}

func mobMetadataID(data []byte) int32 {
	return protocol.NewReader(data).ReadVarInt()
}

func TestSharpnessAddsItsDamageToAMob(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalConfig(), "Slayer", func(s *server.Server) { s.SetTimeSync(0) })
	c.MarkLoaded()
	groundThePlayer(c)
	nightWorld(srv, c)

	srv.GiveSlot("Slayer", player.HotbarSlot, servertest.EnchantedStack(t, "minecraft:iron_sword", "minecraft:sharpness", 5))

	zombieID := srv.SpawnMob("minecraft:zombie", 2.5, 64, 0.5)
	c.ExpectMobSpawn(protocol.EntityTypeZombie)
	servertest.AwaitFullSwing(t, srv, "Slayer")
	c.Attack(zombieID)

	c.ReadTicksSkipping(srv, servertest.HostileTicks, servertest.HostileSkip, func(id int32, data []byte) bool {
		if id != protocol.IDPlayEntityMetadata || mobMetadataID(data) != zombieID {
			return false
		}
		m := servertest.ReadZombieMetadata(c, data)
		if !m.HasHealth || m.Health >= 20 {
			return false
		}
		if math.Abs(float64(m.Health)-11.144) > 1e-5 {
			c.T.Errorf("the zombie's health after a sharpness V hit = %v, want the armoured 11.144 of twenty", m.Health)
		}
		return true
	})
}

func TestProtectionIVTurnsTheBlow(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.SurvivalConfig())

	victim := connect()
	knightID := victim.JoinAs("Knight")

	attacker := connect()
	attackerID := attacker.JoinAs("Brute")

	victim.ExpectPlayerAdded("Brute")
	victim.ExpectAnnouncement("multiplayer.player.joined", "Brute")

	attacker.MoveToGround(0.5, 64, 0.5, true)
	victim.MoveToGround(3.5, 64, 0.5, true)
	attacker.Settle()
	victim.Settle()
	srv.SetFood("Knight", 17)

	srv.GiveSlot("Knight", player.ArmorSlot+1, servertest.EnchantedStack(t, "minecraft:diamond_chestplate", "minecraft:protection", 4))

	servertest.AwaitFullSwing(t, srv, "Brute")
	attacker.Send(protocol.IDPlayAttackIn, func(b *protocol.Buffer) { b.PutVarInt(knightID) })

	got := victim.ExpectHealthAfterWear()
	armour := 1 * (1 - 7.6/25)
	want := float32(20 - armour*(1-4.0/25))
	if math.Abs(float64(got.Health-want)) > 1e-5 {
		t.Errorf("the knight's health = %v, want %v (the armour's share, then the enchantment's)", got.Health, want)
	}
	victim.ExpectDamageEvent(knightID, "minecraft:player_attack", attackerID+1)
}

func TestFeatherFallingCushionsTheFall(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalConfig(), "Jumper")
	c.MarkLoaded()
	srv.SetFood("Jumper", 17)

	srv.GiveSlot("Jumper", player.ArmorSlot+3, servertest.EnchantedStack(t, "minecraft:diamond_boots", "minecraft:feather_falling", 4))

	c.MoveToGround(0.5, 70, 0.5, false)
	c.MoveToGround(0.5, 67, 0.5, false)
	c.MoveToGround(0.5, 64, 0.5, true)

	c.AwaitPlay(protocol.IDPlayLevelParticles)
	got := c.ExpectHealthAfterWear()
	want := float32(20 - 3*(1-12.0/25))
	if math.Abs(float64(got.Health-want)) > 1e-5 {
		t.Errorf("the jumper's health = %v, want %v (the fall's three, cut by the boots' twelve points)", got.Health, want)
	}
}

func findFirstRoll(below bool, bound float64) int64 {
	for seed := range int64(100000) {
		roll := rand.New(rand.NewSource(seed)).Float64()
		if (roll < bound) == below {
			return seed
		}
	}
	return -1
}

func TestUnbreakingSparesTheWear(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalConfig(), "Quarrier")
	c.MarkLoaded()
	groundThePlayer(c)

	srv.GiveSlot("Quarrier", player.HotbarSlot, servertest.EnchantedStack(t, "minecraft:iron_pickaxe", "minecraft:unbreaking", 3))

	spared := findFirstRoll(true, 0.75)
	taken := findFirstRoll(false, 0.75)

	srv.SetWearSeed(spared)
	c.BreakBlock(1, 63, 1)
	c.WaitBlockChanged()
	if stack := srv.InventorySlot("Quarrier", player.HotbarSlot); stack.Damage != 0 {
		t.Errorf("the pickaxe's wear after a spared dig = %d, want none", stack.Damage)
	}

	srv.SetWearSeed(taken)
	c.BreakBlock(2, 63, 2)
	c.WaitBlockChanged()
	if stack := srv.InventorySlot("Quarrier", player.HotbarSlot); stack.Damage != 1 {
		t.Errorf("the pickaxe's wear after a kept dig = %d, want the one the roll kept", stack.Damage)
	}
}

func bowShotDraws(srv *server.Server, c *servertest.Client, name string, x, z float64, yaw float32) {
	c.T.Helper()
	c.Send(protocol.IDPlayPositionAndRotation, func(b *protocol.Buffer) {
		b.PutF64(x)
		b.PutF64(64)
		b.PutF64(z)
		b.PutF32(yaw)
		b.PutF32(0)
		b.PutU8(0x01)
	})
	c.Settle()
	c.Send(protocol.IDPlayUseItem, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.HandMain)
		b.PutVarInt(1) // sequence
		b.PutF32(yaw)  // the aim the shot leaves along
		b.PutF32(0)
	})
	awaitFullDraw(srv, c, name)
	c.ReleaseUseItem()
}

func TestPowerBowAddsItsDamage(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalConfig(), "Archer", func(s *server.Server) { s.SetTimeSync(0) })
	c.MarkLoaded()
	nightWorld(srv, c)

	srv.GiveSlot("Archer", player.HotbarSlot, servertest.EnchantedStack(t, "minecraft:bow", "minecraft:power", 5))
	arrow, _ := registry.ItemID("minecraft:arrow")
	srv.GiveSlot("Archer", player.HotbarSlot+1, protocol.ItemStack{ItemID: arrow, Count: 16})

	powerZombie := srv.SpawnMob("minecraft:zombie", 2.5, 64, 0.5)
	c.ExpectMobSpawn(protocol.EntityTypeZombie)
	bowShotDraws(srv, c, "Archer", 0.5, 0.5, -90)

	low, killed, dead := false, false, false
	c.ReadTicksSkipping(srv, servertest.HostileTicks, servertest.HostileSkip, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayEntityMetadata:
			if mobMetadataID(data) != powerZombie {
				return false
			}
			m := servertest.ReadZombieMetadata(c, data)
			if m.HasHealth && m.Health <= 5.24+1e-5 {
				low = true
				killed = killed || m.Health <= 0
			}
		case protocol.IDPlayEntityEvent:
			r := protocol.NewReader(data)
			if got := r.ReadI32(); got == powerZombie && r.ReadU8() == protocol.EntityStatusDeath {
				low, dead = true, true
			}
		}
		return low && (!killed || dead)
	})
	if !low {
		t.Error("a power V shot left the zombie standing above what its armour turns fifteen to")
	}

	c.MoveToGround(0.5, 64, -10.5, true)
	c.Settle()
	plainZombie := srv.SpawnMob("minecraft:zombie", 0.5, 64, -14.5)
	spawned := false
	c.ReadTicksSkipping(srv, servertest.HostileTicks, servertest.HostileSkip, func(id int32, data []byte) bool {
		if id == protocol.IDPlaySpawnEntity && protocol.NewReader(data).ReadVarInt() == plainZombie {
			spawned = true
		}
		return spawned
	})
	if !spawned {
		t.Fatal("the control zombie never arrived")
	}
	bow, _ := registry.ItemID("minecraft:bow")
	srv.GiveSlot("Archer", player.HotbarSlot, protocol.ItemStack{ItemID: bow, Count: 1})
	bowShotDraws(srv, c, "Archer", 0.5, -10.5, 180)

	high := false
	c.ReadTicksSkipping(srv, servertest.HostileTicks, servertest.HostileSkip, func(id int32, data []byte) bool {
		if id != protocol.IDPlayEntityMetadata || mobMetadataID(data) != plainZombie {
			return false
		}
		m := servertest.ReadZombieMetadata(c, data)
		if !m.HasHealth || m.Health >= 20 {
			return false
		}
		if m.Health < 9 {
			c.T.Errorf("the plain bow's shot left the zombie at %v, want nine or more", m.Health)
		}
		high = true
		return true
	})
	if !high {
		t.Error("the plain bow's control shot never landed")
	}
}
