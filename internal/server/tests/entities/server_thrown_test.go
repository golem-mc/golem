package entities

import (
	"math"
	"math/rand"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/registry"
)

func TestAThrownEggFliesAndBreaksTheWayTheWireTellsIt(t *testing.T) {
	t.Parallel()
	cfg := servertest.BowTestConfig()
	cfg.SimulationDistance = 2
	srv, c, playerID := servertest.JoinAs(t, cfg, "Thrower")
	srv.GiveSlot("Thrower", 36, protocol.ItemStack{ItemID: servertest.MustItem("minecraft:egg"), Count: 16})

	c.MoveTo(0.5, 64, 0.5, -90, 45)
	servertest.UseHeld(c, -90, 45)

	traffic := servertest.ReadThrownTraffic(c, srv, 60)
	egg := traffic.SpawnOfType(protocol.EntityTypeEgg)
	if egg == nil {
		t.Fatal("no egg came into the world for the throw")
	}
	if egg.OwnerID != playerID {
		t.Errorf("the egg's data field names entity %d, want the thrower's %d", egg.OwnerID, playerID)
	}
	if d := egg.Y - (64 + 1.62 - 0.1); d < -0.01 || d > 0.01 {
		t.Errorf("the egg was born at y=%v, want the thrower's eye less its tenth", egg.Y)
	}
	if d := egg.Z - 0.5; d < -0.01 || d > 0.01 {
		t.Errorf("the egg was born at z=%v, want the thrower's own", egg.Z)
	}
	speed := egg.Vx*egg.Vx + egg.Vy*egg.Vy + egg.Vz*egg.Vz
	if speed < 2.1 || speed > 2.4 {
		t.Errorf("the egg flies at %v blocks a tick squared, want the one and a half's square's neighbourhood", speed)
	}
	if egg.Vy >= 0 {
		t.Errorf("a throw pitched down flew up: vy=%v", egg.Vy)
	}

	var throwSound *servertest.ThrownSound
	for i := range traffic.Sounds {
		if traffic.Sounds[i].Name == "minecraft:entity.egg.throw" {
			throwSound = &traffic.Sounds[i]
			break
		}
	}
	if throwSound == nil {
		t.Fatal("no egg throw sound was played")
	}
	if throwSound.Category != protocol.SoundCategoryPlayer {
		t.Errorf("the throw's sound category = %d, want the players'", throwSound.Category)
	}
	if throwSound.X != 0.5 || throwSound.Y != 64 || throwSound.Z != 0.5 {
		t.Errorf("the throw's sound played from (%v %v %v), want the thrower's feet", throwSound.X, throwSound.Y, throwSound.Z)
	}
	if throwSound.Volume != 0.5 {
		t.Errorf("the throw's sound volume = %v, want the vanilla half", throwSound.Volume)
	}
	if throwSound.Pitch < 0.3 || throwSound.Pitch > 0.51 {
		t.Errorf("the throw's sound pitch = %v, want the roll's third to a half", throwSound.Pitch)
	}

	metas := traffic.MetasOf(egg.EntityID)
	if len(metas) != 2 {
		t.Fatalf("the egg's metadata arrived %d times, want the spawn's and the first pass's", len(metas))
	}
	for i, m := range metas {
		if m.Count != 1 || m.Item != servertest.MustItem("minecraft:egg") {
			t.Errorf("metadata %d carried %d of item %d, want one egg", i, m.Count, m.Item)
		}
	}

	positions := traffic.PositionsOf(egg.EntityID)
	if len(positions) != 1 {
		t.Fatalf("the egg's position packets = %d, want the first pass's one", len(positions))
	}
	if p := positions[0]; p.Dx != 0 || p.Dy != 0 || p.Dz != 0 || p.OnGround {
		t.Errorf("the first pass carried deltas (%d %d %d) on ground %v, want the noughts and off the ground", p.Dx, p.Dy, p.Dz, p.OnGround)
	}

	events := traffic.EventsOf(egg.EntityID)
	if len(events) != 1 || events[0].Status != protocol.EntityStatusDeath {
		t.Fatalf("the egg's entity events = %#v, want the break's one of status three", events)
	}
	if !traffic.RemovedOnce(egg.EntityID) {
		t.Error("the egg was not taken out of the world exactly once")
	}

	if left := srv.InventorySlot("Thrower", 36); left.Count != 15 {
		t.Errorf("the hotbar holds %d eggs after the throw, want the fifteen one throw left", left.Count)
	}
}

func oneChickSeed(t *testing.T) int64 {
	t.Helper()
	for seed := int64(1); seed < 100000; seed++ {
		rng := rand.New(rand.NewSource(seed))
		for range 6 {
			rng.Float64()
		}
		if rng.Intn(8) == 0 && rng.Intn(32) != 0 {
			return seed
		}
	}
	t.Fatal("no seed under a hundred thousand hatched one chick")
	return 0
}

func TestAnEggBreaksIntoChicksShownAsBabies(t *testing.T) {
	t.Parallel()
	srv, c, playerID := servertest.JoinAs(t, servertest.BowTestConfig(), "Hatcher")

	oneSeed := oneChickSeed(t)
	srv.ThrowThrown(entity.ThrownEgg, 0.5, 64+1.62-0.1, 0.5, -90, 45, playerID, oneSeed)

	var (
		chick   *servertest.ThrownSpawn
		chickID int32
		baby    bool
		hasMeta bool
	)
	c.ReadTicks(srv, 60, func(gotID int32, data []byte) bool {
		switch gotID {
		case protocol.IDPlaySpawnEntity:
			spawn := servertest.ReadThrownSpawn(c, data)
			if spawn.EntityType == protocol.EntityTypeChicken && chick == nil {
				chick = &spawn
				chickID = spawn.EntityID
			}
		case protocol.IDPlayEntityMetadata:
			if chick == nil {
				return false
			}
			m, ok := servertest.MetadataFor(t, data, chickID)
			if !ok {
				return false
			}
			if e := servertest.MetaOf(m, protocol.MetadataIndexBaby); e != nil {
				if e.Typ != protocol.MetadataBoolean {
					t.Fatalf("the chick's baby field type = %d, want %d (a boolean)", e.Typ, protocol.MetadataBoolean)
				}
				baby, hasMeta = e.FlagVal, true
			}
		}
		return false
	})
	if chick == nil {
		t.Fatal("the egg's break hatched no chicken the client was shown")
	}
	if !hasMeta {
		t.Fatal("the chick's metadata never said what it is")
	}
	if !baby {
		t.Error("the chick's metadata carried no baby flag")
	}
	if d := chick.X - 0.5; d < -2.5 || d > 2.5 {
		t.Errorf("the chick hatched at x=%v, want the break's neighbourhood of the feet", chick.X)
	}
}

func TestAThrowRidesItsThrower(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.BowTestConfig(), "Thrower")
	srv.GiveSlot("Thrower", 36, protocol.ItemStack{ItemID: servertest.MustItem("minecraft:snowball"), Count: 16})

	c.MoveTo(0.5, 64, 0.5, -90, 0)
	c.MoveTo(0.5, 64, 0.5, -90, 0) // the same spot again, the movement the standing throw rides nought
	servertest.UseHeld(c, -90, 0)
	standing := c.ExpectThrownSpawn(srv, protocol.EntityTypeSnowball)

	c.MoveToGrounded(3.5, 64, 0.5, -90, 0, true)
	servertest.UseHeld(c, -90, 0)
	running := c.ExpectThrownSpawn(srv, protocol.EntityTypeSnowball)

	c.MoveToGrounded(3.5, 64.42, 0.5, -90, 0, true)
	servertest.UseHeld(c, -90, 0)
	grounded := c.ExpectThrownSpawn(srv, protocol.EntityTypeSnowball)

	c.MoveToGrounded(3.5, 64.84, 0.5, -90, 0, false)
	servertest.UseHeld(c, -90, 0)
	airborne := c.ExpectThrownSpawn(srv, protocol.EntityTypeSnowball)

	if got := running.Vx - standing.Vx; math.Abs(got-3) > 0.12 {
		t.Errorf("the running throw left %v faster than the standing one, want the reported step's three", got)
	}
	if got := grounded.Vy - standing.Vy; math.Abs(got) > 0.12 {
		t.Errorf("a rise reported with the feet on the ground rode the throw %v, want the vertical part left out", got)
	}
	if got := airborne.Vy - standing.Vy; math.Abs(got-0.42) > 0.12 {
		t.Errorf("a rise reported off the ground rode the throw %v, want the reported rise's 0.42", got)
	}
	if got := airborne.Pitch; got > 2 && got < 358 {
		t.Errorf("a throw released off the ground spawned at pitch %v, want the throw velocity's own level", got)
	}
}

func TestAThrownEggBreaksOnAMobWithTheHurtItsLandingCarries(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.BowTestConfig(), "Thrower")

	cowID := srv.SpawnMob("minecraft:chicken", 2.5, 64, 0.5)
	chicken := c.ExpectMobSpawn(protocol.EntityTypeChicken)
	if chicken.EntityID != cowID {
		t.Fatalf("spawned chicken's entity ID = %d, want the one SpawnMob reported (%d)", chicken.EntityID, cowID)
	}
	srv.SetMobSoundVariant(cowID, "minecraft:classic")
	srv.GiveSlot("Thrower", 36, protocol.ItemStack{ItemID: servertest.MustItem("minecraft:egg"), Count: 16})

	c.MoveTo(0.5, 64, 0.5, -90, 25)
	srv.MoveMob(cowID, 2.5, 0.5)
	servertest.UseHeld(c, -90, 25)

	traffic := servertest.ReadThrownTraffic(c, srv, 80)
	egg := traffic.SpawnOfType(protocol.EntityTypeEgg)
	if egg == nil {
		t.Fatal("no egg came into the world for the throw")
	}
	events := traffic.EventsOf(egg.EntityID)
	if len(events) != 1 || events[0].Status != protocol.EntityStatusDeath {
		t.Fatalf("the egg's entity events = %#v, want the break's one", events)
	}
	if !traffic.RemovedOnce(egg.EntityID) {
		t.Error("the egg was not taken out of the world exactly once")
	}

	damageEvents := traffic.DamageEventsOf(cowID)
	if len(damageEvents) != 1 {
		t.Fatalf("the chicken was named in %d damage events, want the one the blow's landing sends", len(damageEvents))
	}
	thrownType := registry.MustID("minecraft:damage_type", "minecraft:thrown")
	if damageEvents[0].DamageType != thrownType {
		t.Errorf("the damage event's type = %d, want minecraft:thrown (%d)", damageEvents[0].DamageType, thrownType)
	}
	if anims := traffic.HurtAnimationsOf(cowID); len(anims) != 0 {
		t.Errorf("the chicken was told %d hurt animations, want none a thrown blow sends a mob", len(anims))
	}

	knocked := false
	for _, m := range traffic.Motions {
		if m.Id != cowID || m.Vy <= 0 || knocked {
			continue
		}
		knocked = true
		if m.Vx < 0.3 || m.Vx > 0.5 {
			t.Errorf("the knockback ran east at vx=%v, want the flight's own way near four tenths", m.Vx)
		}
		if m.Vy < 0.3 || m.Vy > 0.5 {
			t.Errorf("the knockback jumped at vy=%v, want the grounded body's four tenths", m.Vy)
		}
		if m.Vz < -0.15 || m.Vz > 0.15 {
			t.Errorf("the knockback shoved sideways at vz=%v, want next to nothing off a straight flight", m.Vz)
		}
	}
	if !knocked {
		t.Error("the chicken was never knocked, want the shove along the flight")
	}

	hurtSound := false
	for _, s := range traffic.Sounds {
		if s.Name == "minecraft:entity.chicken.hurt" &&
			s.X > 2 && s.X < 3 && s.Y > 63.5 && s.Y < 64.5 && s.Z > 0 && s.Z < 1 {
			hurtSound = true
		}
	}
	if !hurtSound {
		t.Errorf("no chicken hurt sound played from the chicken: %+v", traffic.Sounds)
	}

	for _, h := range traffic.HealthsOf(cowID) {
		if h != 4 {
			t.Errorf("the chicken's health was told %v, want the four a no-damage hurt leaves", h)
		}
	}
}

func TestAnEggHatchesAChickWhereItsRollGrantsOne(t *testing.T) {
	t.Parallel()
	srv, c, playerID := servertest.JoinAs(t, servertest.BowTestConfig(), "Thrower")

	seed := int64(-1)
	for candidate := int64(1); candidate < 100000; candidate++ {
		if thrownRolls(candidate) == 1 {
			seed = candidate
			break
		}
	}
	if seed < 0 {
		t.Fatal("no seed under a hundred thousand hatched one chick")
	}

	eggID := srv.ThrowThrown(entity.ThrownEgg, 0.5, 64+1.62-0.1, 0.5, -90, 80, playerID, seed)

	traffic := servertest.ReadThrownTraffic(c, srv, 80)
	egg := traffic.SpawnOfType(protocol.EntityTypeEgg)
	if egg == nil || egg.EntityID != eggID {
		t.Fatalf("the seeded throw's spawn = %#v, want egg %d", egg, eggID)
	}
	if events := traffic.EventsOf(eggID); len(events) != 1 {
		t.Fatalf("the egg's entity events = %#v, want the break's one", events)
	}

	chick := traffic.SpawnOfType(protocol.EntityTypeChicken)
	if chick == nil {
		t.Fatal("the roll that grants a chick hatched none")
	}
	if chick.Y < 63.9 || chick.Y > 64.1 {
		t.Errorf("the chick hatched at y=%v, want the ground's face", chick.Y)
	}
}

func TestAnEggHatchesTheChickVariantItCarries(t *testing.T) {
	t.Parallel()
	srv, c, playerID := servertest.JoinAs(t, servertest.BowTestConfig(), "Hatcher")
	egg := protocol.ItemStack{ItemID: int32(registry.ItemEgg), Count: 1}
	egg.SetEnum(protocol.DataComponentChickenVariant, registry.MustID("minecraft:chicken_variant", "minecraft:cold"))
	srv.ThrowStack(entity.ThrownEgg, 0.5, 64+1.62-0.1, 0.5, -90, 45, playerID, oneChickSeed(t), egg)

	var chickID int32
	variant := int32(-1)
	c.ReadTicks(srv, 60, func(gotID int32, data []byte) bool {
		switch gotID {
		case protocol.IDPlaySpawnEntity:
			if spawn := servertest.ReadThrownSpawn(c, data); spawn.EntityType == protocol.EntityTypeChicken {
				chickID = spawn.EntityID
			}
		case protocol.IDPlayEntityMetadata:
			if m, ok := servertest.MetadataFor(t, data, chickID); ok && chickID != 0 {
				if e := servertest.MetaOf(m, protocol.MetadataIndexChickenVariant); e != nil {
					variant = e.VarintVal
				}
			}
		}
		return false
	})
	if want := registry.MustID("minecraft:chicken_variant", "minecraft:cold"); variant != want {
		t.Errorf("the chick's variant = %d, want the egg's cold %d", variant, want)
	}
}
