package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

// BenchmarkOwnMovement measures an accepted own step through move and
// trackMovement: walking on the ground, a bounce landing cycle on slime, and
// six-block falls landing on stone and in powder snow.
func BenchmarkOwnMovement(b *testing.B) {
	benchmarkOwnMovement(b, false)
}

func BenchmarkOwnMovementEffects(b *testing.B) {
	benchmarkOwnMovement(b, true)
}

func benchmarkOwnMovement(b *testing.B, buffed bool) {
	cases := []struct {
		name  string
		block string
		steps []player.Position
	}{
		{"walk", "minecraft:stone", []player.Position{
			{X: 0.5, Y: 64, Z: 0.5, OnGround: true}, {X: 0.7, Y: 64, Z: 0.5, OnGround: true}}},
		{"bounce", "minecraft:slime_block", []player.Position{
			{X: 0.5, Y: 65.5, Z: 0.5}, {X: 0.5, Y: 64.890, Z: 0.5}, {X: 0.5, Y: 64, Z: 0.5, OnGround: true},
			{X: 0.5, Y: 65.091, Z: 0.5}, {X: 0.5, Y: 65.4, Z: 0.5}}},
		{"land", "minecraft:stone", []player.Position{
			{X: 0.5, Y: 70, Z: 0.5}, {X: 0.5, Y: 67, Z: 0.5}, {X: 0.5, Y: 64, Z: 0.5, OnGround: true}}},
		{"powder", "minecraft:powder_snow", []player.Position{
			{X: 0.5, Y: 70, Z: 0.5}, {X: 0.5, Y: 67, Z: 0.5}, {X: 0.5, Y: 63 + float64(float32(0.9)), Z: 0.5, OnGround: true}}},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			s, clients := newIdlePlayersBenchServer(b, 1)
			c := clients[0]
			c.player.UpdateBody(func(v *player.Vitals, effects *effect.Set, a *player.Attributes) {
				v.GameMode = protocol.GameModeSurvival
				a.SetBase(registry.AttributeFallDamageMultiplier, 0)
				if buffed {
					for _, id := range [...]int32{
						registry.MobEffectSpeed, registry.MobEffectHaste,
						registry.MobEffectResistance, registry.MobEffectNightVision,
					} {
						effects.Add(effect.Instance{ID: id, Duration: effect.Infinite})
					}
					rules.UpdateEffectAttributes(a, effects.All())
				}
			})
			s.SetBlock(0, 62, 0, registry.MustState("minecraft:stone", nil))
			s.SetBlock(0, 63, 0, registry.MustState(tc.block, nil))
			c.player.SetPosition(tc.steps[0])
			b.ReportAllocs()
			b.ResetTimer()
			for i := range b.N {
				c.move(tc.steps[i%len(tc.steps)], true)
			}
		})
	}
}
