package combat_test

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestACloudReachesOnlyTheBodiesItsPassWalks(t *testing.T) {
	t.Parallel()
	type pos struct{ x, z float64 }
	tests := []struct {
		name      string
		effect    string
		duration  int32
		cloud     pos
		cows      [2]pos
		oneHealth bool
		radius    float32
		life      int
		growth    float32
		wantHit   [2]bool
	}{
		{"the lower chunk first", "minecraft:instant_damage", 1, pos{16, 0.5}, [2]pos{{17, 0.5}, {15, 0.5}}, true, 1.6, 600, -1.6, [2]bool{false, true}},
		{"a growing cloud stops at its starting box", "minecraft:poison", 100, pos{8.5, 8.5}, [2]pos{{8.5, 8.5}, {11.5, 8.5}}, false, 1, 6, 3, [2]bool{true, false}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.MobTestConfig()
			cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
			srv, c, _ := servertest.JoinAs(t, cfg, "Bystander")
			srv.StopTick()
			var cows [2]int32
			for i, p := range tt.cows {
				cows[i] = srv.SpawnMob("minecraft:cow", p.x, 64, p.z)
			}
			c.Settle()
			if tt.oneHealth {
				srv.SetMobHealth(cows[0], 1)
				srv.SetMobHealth(cows[1], 1)
			}

			cloud := srv.SpawnOwnerlessCloud(tt.cloud.x, 64, tt.cloud.z, []protocol.PotionEffectSpec{
				{ID: registry.MustMobEffect(tt.effect), Duration: tt.duration, ShowParticles: true, ShowIcon: true},
			})
			srv.SetCloudRadius(cloud.UUID, tt.radius)
			srv.TuneCloud(cloud.UUID, tt.life, 0, 20, 0, tt.growth, nil)
			hit := func(id int32) bool {
				if tt.oneHealth {
					h, ok := srv.MobHealth(id)
					return !ok || h < 1
				}
				_, _, ok := srv.MobEffectOf(id, tt.effect)
				return ok
			}
			for range 20 {
				srv.TickClouds(1)
				if hit(cows[0]) || hit(cows[1]) {
					break
				}
			}
			if got := [2]bool{hit(cows[0]), hit(cows[1])}; got != tt.wantHit {
				t.Errorf("hit %v, want %v", got, tt.wantHit)
			}
		})
	}
}
