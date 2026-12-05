package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/scoreboard"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func BenchmarkPlayerDisplayName(b *testing.B) {
	c := &client{srv: &Server{scoreboard: scoreboard.New(nil)}, player: &player.Player{UUID: uuid.New(), Name: "Player"}}
	b.ReportAllocs()
	for b.Loop() {
		if c.DisplayName().Plain() != "Player" {
			b.Fatal("display name")
		}
	}
}

func BenchmarkPlayerSnapshot(b *testing.B) {
	s, _ := newTrackerBenchServer(b)
	c := s.playerClients()[0]
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := c.snapshotPlayerData(nil, nil); !ok {
			b.Fatal("missing player snapshot")
		}
	}
}

func BenchmarkPluginPlayerInventory(b *testing.B) {
	s, _ := newTrackerBenchServer(b)
	inv := pluginPlayer{c: s.playerClients()[0]}.Inventory()
	b.Run("Count", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			inv.Count(registry.ItemStone)
		}
	})
	b.Run("Contents", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			inv.Contents()
		}
	})
}

func BenchmarkPluginPlayerHealth(b *testing.B) {
	s, _ := newTrackerBenchServer(b)
	c := s.playerClients()[0]
	c.profile.UUID = c.player.UUID
	c.pluginReady.Store(true)
	c.player.UpdateVitals(func(v *player.Vitals) { v.Health = 17 })
	p := pluginPlayer{c: c}
	const want = 17
	if !p.IsValid() {
		b.Fatal("invalid player")
	}
	b.ReportAllocs()
	for b.Loop() {
		if p.Health() != want {
			b.Fatal("health")
		}
	}
}
