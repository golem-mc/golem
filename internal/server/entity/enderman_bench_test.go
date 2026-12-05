package entity

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/google/uuid"
)

func BenchmarkEndermanProjectileGate(b *testing.B) {
	w := newTestWorld()
	wideFloor(w, b)
	shooter := HurtSource{ID: 5, Living: true}
	player := HurtSource{ID: 5, Living: true, Player: true}
	warm := newEnderman()
	warm.Tick(w, nil)
	warm.HurtVia(6, rules.DamageTypeFireball, shooter, uuid.Nil, -1, 0, nil)

	b.Run("cow/world_nonprojectile", func(b *testing.B) {
		m := NewMob(TypeCow, 1, 0.5, 64, 0.5, 1)
		m.Tick(w, nil)
		maxHP := m.MaxHealth
		b.ReportAllocs()
		for b.Loop() {
			m.Health, m.HurtTime, m.InvulnTicks = maxHP, 0, 0
			m.HurtByWorld(1, rules.DamageTypeOnFire)
		}
	})

	b.Run("cow/projectile_fireball", func(b *testing.B) {
		m := NewMob(TypeCow, 1, 0.5, 64, 0.5, 1)
		m.Tick(w, nil)
		maxHP := m.MaxHealth
		b.ReportAllocs()
		for b.Loop() {
			m.Health, m.HurtTime, m.InvulnTicks = maxHP, 0, 0
			m.VX, m.VY, m.VZ = 0, 0, 0
			m.HurtVia(6, rules.DamageTypeFireball, shooter, uuid.Nil, -1, 0, nil)
		}
	})

	b.Run("enderman/projectile_fireball", func(b *testing.B) {
		m := newEnderman()
		m.Tick(w, nil)
		maxHP := m.MaxHealth
		b.ReportAllocs()
		for b.Loop() {
			m.Health, m.HurtTime, m.InvulnTicks = maxHP, 0, 0
			m.SetPos(0.5, 64, 0.5)
			m.enderman.hurtTeleports = m.enderman.hurtTeleports[:0]
			m.HurtVia(6, rules.DamageTypeFireball, shooter, uuid.Nil, -1, 0, nil)
		}
	})

	b.Run("enderman/projectile_spit", func(b *testing.B) {
		m := newEnderman()
		m.Tick(w, nil)
		maxHP := m.MaxHealth
		b.ReportAllocs()
		for b.Loop() {
			m.Health, m.HurtTime, m.InvulnTicks = maxHP, 0, 0
			m.SetPos(0.5, 64, 0.5)
			m.VX, m.VY, m.VZ = 0, 0, 0
			m.enderman.hurtTeleports = m.enderman.hurtTeleports[:0]
			m.HurtVia(LlamaSpitDamage, rules.DamageTypeSpit, shooter, uuid.Nil, -1, 0, nil)
		}
	})

	b.Run("enderman/arrow", func(b *testing.B) {
		m := newEnderman()
		m.Tick(w, nil)
		maxHP := m.MaxHealth
		b.ReportAllocs()
		for b.Loop() {
			m.Health, m.HurtTime, m.InvulnTicks = maxHP, 0, 0
			m.SetPos(0.5, 64, 0.5)
			m.enderman.hurtTeleports = m.enderman.hurtTeleports[:0]
			m.HurtByShot(6, 1, 0, 0, player, rules.DamageTypeArrow, nil)
		}
	})
}
