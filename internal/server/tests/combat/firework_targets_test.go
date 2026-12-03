package combat

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: FireworkRocketEntity.dealExplosionDamage
func TestAFireworkBurstClipsTheShapeOfABottomSlab(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BowTestConfig(), "Launcher", func(s *server.Server) {
		servertest.FreezeUntilHeld(t, s)
	})
	servertest.HoldTicks(t, srv)
	slab := registry.BlockStoneSlab.DefaultState()
	fireworksType := registry.MustID("minecraft:damage_type", "minecraft:fireworks")
	for _, tc := range []struct {
		name    string
		y       float64
		z       int32
		wantHit bool
	}{
		{"above the slab", 65.75, 2, true},
		{"through the slab", 65.25, 13, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !srv.SetBlock(1, 65, tc.z, slab) {
				t.Fatal("could not place the slab")
			}
			z := float64(tc.z) + 0.5
			cow := srv.SpawnMob("minecraft:cow", 4.5, tc.y, z)
			if !srv.SetMobNoAI(cow) {
				t.Fatal("could not freeze the cow")
			}
			// The slab starts close enough to the rocket to intercept the
			// lower burst's rays to both the cow's feet and its midpoint.
			rocket := srv.SpawnFireworkStackAtAngle(servertest.FireworkStack(0, 1), 0.5, tc.y, z, 0, 0, 0, 0)
			traffic := readFireworkTraffic(c, srv, 1)
			if events := traffic.eventsOf(rocket.ID); len(events) != 1 || events[0].Status != protocol.EntityStatusFireworkBurst {
				t.Fatalf("rocket events = %v, want a burst", events)
			}
			gotHit := false
			for _, event := range traffic.damageEvents {
				if event.Id == cow && event.DamageType == fireworksType {
					gotHit = true
				}
			}
			if gotHit != tc.wantHit {
				t.Errorf("cow took firework damage = %v, want %v", gotHit, tc.wantHit)
			}
		})
	}
}

// vanilla: ProjectileUtil.getEntityHitResult
func TestACrossbowRocketHitsTheNearestBodyAcrossAChunkBorder(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BowTestConfig(), "Launcher", func(s *server.Server) {
		servertest.FreezeUntilHeld(t, s)
	})
	servertest.HoldTicks(t, srv)
	srv.SetMobNoAI(srv.SpawnMob("minecraft:breeze", 18.5, 64, 3.5))
	srv.SetMobNoAI(srv.SpawnMob("minecraft:cow", 16.25, 64, 3.5))
	rocket := srv.SpawnFireworkStackAtAngle(servertest.FireworkStack(0, 1), 14.5, 65, 3.5, 5, 0, 0, 100)
	traffic := readFireworkTraffic(c, srv, 1)
	if events := traffic.eventsOf(rocket.ID); len(events) != 1 || events[0].Status != protocol.EntityStatusFireworkBurst {
		t.Fatalf("rocket events after reaching the cow: %v, want event 17", events)
	}
	if !traffic.removedOnce(rocket.ID) {
		t.Error("the cow did not stop the rocket before it could reach the breeze")
	}
}

// vanilla: FireworkRocketEntity.tick, onHitEntity
func TestACrossbowRocketBurstsOnAnArmorStandInItsPath(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BowTestConfig(), "Launcher", func(s *server.Server) {
		servertest.FreezeUntilHeld(t, s)
	})
	servertest.HoldTicks(t, srv)
	stand := srv.SpawnArmorStand(3.5, 64, 3.5)
	rocket := srv.SpawnFireworkStackAtAngle(servertest.FireworkStack(0, 1), 0.5, 65, 3.5, 1, 0, 0, 100)
	// At one block per tick the third tick ends at the stand's x = 3.5.
	if events := readFireworkTraffic(c, srv, 2).eventsOf(rocket.ID); len(events) != 0 {
		t.Fatalf("rocket burst before reaching the stand: %v", events)
	}
	traffic := readFireworkTraffic(c, srv, 1)
	if events := traffic.eventsOf(rocket.ID); len(events) != 1 || events[0].Status != protocol.EntityStatusFireworkBurst {
		t.Errorf("rocket events at x = 3.5: %v, want event 17", events)
	}
	if !traffic.removedOnce(stand) || srv.ArmorStandCount() != 0 {
		t.Error("the stand was not broken by the rocket's burst")
	}
}

// vanilla: Projectile.canHitEntity, EnderDragonPart.isPickable
func TestACrossbowRocketHitsTheEnderDragon(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BowTestConfig(), "Launcher", servertest.OpsListing(t, "Launcher"), func(s *server.Server) {
		servertest.FreezeUntilHeld(t, s)
	})
	servertest.HoldTicks(t, srv)
	c.MoveTo(0.5, 128, 0.5, 0, 0)
	c.ChatCommand(`summon minecraft:ender_dragon 8.0 128.0 8.0 {DragonPhase:6,Rotation:[0f,0f]}`)
	c.Settle()
	if ids := srv.MobIDsOfKind("minecraft:ender_dragon"); len(ids) != 1 {
		t.Fatalf("dragons = %v, want one", ids)
	}
	rocket := srv.SpawnFireworkAtAngle(0.5, 129, 7.5, 1, 0, 0, 100)
	if events := readFireworkTraffic(c, srv, 3).eventsOf(rocket.ID); len(events) != 0 {
		t.Fatalf("rocket burst before reaching the dragon: %v", events)
	}
	// The body spans x = 5.5..10.5; six ticks reach x = 6.5, inside it.
	traffic := readFireworkTraffic(c, srv, 3)
	if events := traffic.eventsOf(rocket.ID); len(events) != 1 || events[0].Status != protocol.EntityStatusFireworkBurst {
		t.Errorf("rocket events before passing the dragon: %v, want event 17", events)
	}
	if !traffic.removedOnce(rocket.ID) {
		t.Error("the rocket flew through the dragon's body")
	}
}
