package entity

import (
	"math/rand"
	"testing"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/google/uuid"
)

func BenchmarkMobsTickZombiesAndVillagers(b *testing.B) {
	stone := defaultState(b, "minecraft:stone")
	w := newTestWorld()
	floor(w, -129, -129, 128, 128, 63, stone)
	rng := rand.New(rand.NewSource(7))
	mobs := make(Mobs, 0, 2000)
	for id := int32(1); id <= 2000; id++ {
		kind := TypeVillager
		if id%2 == 1 {
			kind = TypeZombie
		}
		m := NewMob(kind, id, (rng.Float64()-0.5)*200, 64, (rng.Float64()-0.5)*200, int64(id))
		m.Persistence = true
		mobs = append(mobs, m)
	}
	for range 100 {
		mobs.Tick(w, nil, nil)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		mobs.Tick(w, nil, nil)
	}
}

func BenchmarkVillagerWitnessedKill(b *testing.B) {
	w := newTestWorld()
	floor(w, -8, -8, 8, 8, 63, defaultState(b, "minecraft:stone"))
	husk := NewMob(TypeHusk, 1, 0.5, 64, 0.5, 1)
	husk.UUID = uuid.UUID{15: 1}
	victim := NewMob(TypeVillager, 2, 1.5, 64, 0.5, 2)
	witness := NewMob(TypeVillager, 3, 3.5, 64, 0.5, 3)
	herd := Mobs{husk, victim, witness}
	husk.NoAI, witness.NoAI = true, true
	view := tickView{w: w, others: herd}
	b.ReportAllocs()
	for b.Loop() {
		victim.SetMetadataHealth(victim.MaxHealth)
		victim.Dead, victim.deathTold, victim.InvulnTicks = false, false, 0
		clear(victim.vg.gossips)
		clear(witness.vg.gossips)
		for range 20 {
			victim.villagerBrainStep(&view)
		}
		if !victim.HurtByMobWith(3, rules.DamageTypeMobAttack, husk, 0, uuid.Nil, nil).Accepted || victim.Dead {
			b.Fatal("villager did not survive the first hit")
		}
		if !victim.HurtByMobWith(100, rules.DamageTypeMobAttack, husk, 0, uuid.Nil, nil).Accepted || !victim.Dead {
			b.Fatal("second hit did not kill the villager")
		}
		victim.tick(w, nil, herd)
	}
}
