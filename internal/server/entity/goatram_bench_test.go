package entity

import (
	"testing"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// BenchmarkGoatRamImpact measures the charge tick that hits a player.
func BenchmarkGoatRamImpact(b *testing.B) {
	m := NewMob(TypeGoat, 1, 0.5, 64, 0.5, 1)
	m.SetAttributes(m.BuildAttributes(nbt.List{}))
	m.Attributes().SetBase(registry.AttributeAttackDamage, 8)
	g := goatRamGoal{m: m}
	charge := goatRam{phase: goatCharging, dirX: -1}
	view := tickView{
		w:       newTestWorld(),
		players: []Player{{EntityID: 2, X: 1, Y: 64, Z: 0.5, Huntable: true}},
		events:  make([]MobEvent, 0, 3),
	}
	m.Goat.ram = charge
	g.chargeTick(&view)
	if len(view.events) == 0 || view.events[0].Kind != MobAttackedPlayer {
		b.Fatal("goat did not ram the player")
	}
	b.ReportAllocs()
	for b.Loop() {
		m.Goat.ram = charge
		view.events = view.events[:0]
		g.chargeTick(&view)
	}
}
