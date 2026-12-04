package server

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkReadMobTickInputsShortLived(b *testing.B) {
	for _, count := range []int{1, 200, 2000} {
		b.Run(fmt.Sprintf("%d_each", count), func(b *testing.B) {
			s, w := newTrackerBenchServer(b)
			s.mu.Lock()
			clear(s.clients)
			s.mu.Unlock()
			for i := range count {
				x, z := trackerBenchSpot(i % trackerBenchBodies)
				s.spawnFangs(fangsCast{w: w, x: x, y: -60, z: z})
				s.spawnBolt(w, x, -60, z, true, plugin.LightningWeather)
			}
			s.readMobTickInputs(s.resetMobTickInputs())
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				s.readMobTickInputs(s.resetMobTickInputs())
			}
			b.StopTimer()
			if len(s.fangs.list) != count || len(s.bolts) != count {
				b.Fatalf("live fangs/bolts = %d/%d, want %d each", len(s.fangs.list), len(s.bolts), count)
			}
		})
	}
}

func BenchmarkWholeTickShortLivedFrozen(b *testing.B) {
	for _, count := range []int{0, 200} {
		b.Run(fmt.Sprintf("%d_each", count), func(b *testing.B) {
			s, _ := newIdlePlayersBenchServer(b, trackerBenchWatchers)
			s.tickRate.SetFrozen(true)
			for i := range count {
				x, z := trackerBenchSpot(i)
				s.spawnFangs(fangsCast{w: s.world, x: x, y: -60, z: z})
				s.spawnBolt(s.world, x, -60, z, true, plugin.LightningWeather)
			}
			for range 20 {
				s.tick()
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				s.tick()
			}
			b.StopTimer()
			if len(s.fangs.list) != count || len(s.bolts) != count {
				b.Fatalf("live fangs/bolts = %d/%d, want %d each", len(s.fangs.list), len(s.bolts), count)
			}
		})
	}
}

func BenchmarkTickBoltsVisualOnly(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for len(s.bolts) < trackerBenchBodies {
			x, z := trackerBenchSpot(len(s.bolts))
			s.spawnBolt(w, x, -60, z, true, plugin.LightningWeather)
		}
		s.tickBolts()
	}
}

func BenchmarkTickFangsBite(b *testing.B) {
	for _, scaled := range []bool{false, true} {
		name := "watchers_away"
		if scaled {
			name = "scaled_players_in_grid"
		}
		b.Run(name, func(b *testing.B) {
			s, w := newTrackerBenchServer(b)
			if scaled {
				i := 0
				s.mu.RLock()
				for _, c := range s.clients {
					x, z := trackerBenchSpot(i * 27)
					i++
					c.player.SetPosition(player.Position{X: x, Y: -60, Z: z})
					c.player.UpdateVitals(func(v *player.Vitals) { v.GameMode = protocol.GameModeSurvival })
					c.player.Attributes(func(a *player.Attributes) { a.SetBase(registry.AttributeScale, 16) })
				}
				s.mu.RUnlock()
			}
			for i := range trackerBenchBodies {
				x, z := trackerBenchSpot(i)
				s.spawnFangs(fangsCast{w: w, x: x, y: -60, z: z})
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				for _, it := range s.fangs.list {
					f := it.fangs
					it.fangs = entity.NewEvokerFangs(f.ID, f.X, f.Y, f.Z, 0, -7, 0)
				}
				s.mu.RLock()
				for _, c := range s.clients {
					c.player.UpdateVitals(func(v *player.Vitals) {
						v.Health, v.Dead, v.InvulnerableTicks = 20, false, 0
					})
				}
				s.mu.RUnlock()
				s.tickFangs()
			}
			if scaled {
				hurt := false
				s.mu.RLock()
				for _, c := range s.clients {
					hurt = hurt || c.player.Vitals().Health < 20
				}
				s.mu.RUnlock()
				if !hurt {
					b.Fatal("no scaled player was bitten")
				}
			}
		})
	}
}

func BenchmarkTickOwnedFangsBite(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	owner := s.SpawnMob("minecraft:evoker", 17.5, -60, 0.5)
	for i := range trackerBenchBodies {
		x, z := trackerBenchSpot(i)
		if i%2 == 0 {
			s.SpawnMob("minecraft:vindicator", x, -60, z)
		} else {
			vex := s.SpawnMob("minecraft:vex", x, -60, z)
			s.SetMobVexOwner(vex, owner)
		}
		s.spawnFangs(fangsCast{w: w, owner: owner, x: x, y: -60, z: z})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, it := range s.fangs.list {
			f := it.fangs
			it.fangs = entity.NewEvokerFangs(f.ID, f.X, f.Y, f.Z, 0, -7, owner)
		}
		s.tickFangs()
	}
}

func BenchmarkTickPlayerOwnedFangsBite(b *testing.B) {
	s, w := newTrackerBenchServer(b)
	var owner *client
	s.mu.RLock()
	for _, c := range s.clients {
		owner = c
		break
	}
	s.mu.RUnlock()
	s.mobsMu.Lock()
	s.mobInputs.clientByEntityID = map[int32]*client{owner.player.EntityID: owner}
	s.mobInputs.playerTeams = map[uuid.UUID]string{owner.player.UUID: "t"}
	s.mobsMu.Unlock()
	for i := range trackerBenchBodies {
		x, z := trackerBenchSpot(i)
		id := s.SpawnMob("minecraft:vindicator", x, -60, z)
		s.mobsMu.Lock()
		s.herdOf(w).byID[id].mob.Team = "t"
		s.mobsMu.Unlock()
		s.spawnFangs(fangsCast{w: w, owner: owner.player.EntityID, x: x, y: -60, z: z})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, it := range s.fangs.list {
			f := it.fangs
			it.fangs = entity.NewEvokerFangs(f.ID, f.X, f.Y, f.Z, 0, -7, owner.player.EntityID)
		}
		s.tickFangs()
	}
}

func BenchmarkTickFangsBiteOwned(b *testing.B) {
	const count = 100
	listener := plugin.Registration{Name: "bench", Plugin: benchDamagePlugin{}}
	for _, tc := range []struct {
		name    string
		plugins []plugin.Registration
	}{{"no-listener", nil}, {"damage-listener", []plugin.Registration{listener}}} {
		b.Run(tc.name, func(b *testing.B) {
			s, w := newTrackerBenchServer(b, tc.plugins...)
			if s.plugins != nil {
				s.plugins.BindTick() // a listener's call runs inline on the tick goroutine
			}
			owner := s.SpawnMob("minecraft:evoker", 14.5, -60, 14.5)
			var pigs []*entity.Mob
			for i := range count {
				x, z := trackerBenchSpot(i)
				id := s.SpawnMob("minecraft:pig", x, -60, z)
				for _, m := range s.herdOf(w).herd {
					if m.ID == id {
						pigs = append(pigs, m)
					}
				}
				s.spawnFangs(fangsCast{w: w, owner: owner, x: x, y: -60, z: z})
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				for _, it := range s.fangs.list {
					f := it.fangs
					it.fangs = entity.NewEvokerFangs(f.ID, f.X, f.Y, f.Z, 0, -7, owner)
				}
				for _, m := range pigs {
					m.Health, m.InvulnTicks, m.Dead = m.MaxHealth, 0, false
				}
				s.tickFangs()
			}
		})
	}
}

type benchDamagePlugin struct{}

func (benchDamagePlugin) Enable(s plugin.Server) error {
	plugin.Listen(s, func(*plugin.EntityDamageEvent) {})
	return nil
}

func (benchDamagePlugin) Disable() {}

func BenchmarkTickPlayerOwnedFangsBiteLanded(b *testing.B) {
	const count = 100
	s, w := newTrackerBenchServer(b)
	var owner *client
	s.mu.RLock()
	for _, c := range s.clients {
		owner = c
		break
	}
	s.mu.RUnlock()
	s.mobsMu.Lock()
	s.mobInputs.clientByEntityID = map[int32]*client{owner.player.EntityID: owner}
	s.mobsMu.Unlock()
	var pigs []*entity.Mob
	for i := range count {
		x, z := trackerBenchSpot(i)
		id := s.SpawnMob("minecraft:pig", x, -60, z)
		for _, m := range s.herdOf(w).herd {
			if m.ID == id {
				pigs = append(pigs, m)
			}
		}
		s.spawnFangs(fangsCast{w: w, owner: owner.player.EntityID, x: x, y: -60, z: z})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, it := range s.fangs.list {
			f := it.fangs
			it.fangs = entity.NewEvokerFangs(f.ID, f.X, f.Y, f.Z, 0, -7, owner.player.EntityID)
		}
		for _, m := range pigs {
			m.Health, m.InvulnTicks, m.Dead = m.MaxHealth, 0, false
		}
		s.tickFangs()
	}
}
