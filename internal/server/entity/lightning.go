package entity

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/server/rules"
)

const LightningTrackingRange = 16

const boltStartLife = 2

type Bolt struct {
	ID int32
	Place
	VisualOnly bool

	life    int
	flashes int
	rng     *rand.Rand
}

func NewBolt(id int32, x, y, z float64, visualOnly bool, rng *rand.Rand) *Bolt {
	return &Bolt{ID: id, X: x, Y: y, Z: z, VisualOnly: visualOnly,
		life: boltStartLife, flashes: rng.Intn(3) + 1, rng: rng}
}

type BoltStep struct {
	Strike bool
	Flash  bool
	Harm   bool
	Done   bool
}

func (b *Bolt) Step() BoltStep {
	var out BoltStep
	if b.life == boltStartLife {
		out.Strike = true
	}
	b.life--
	if b.life < 0 {
		if b.flashes == 0 {
			out.Done = true
			return out
		}
		if b.life < -b.rng.Intn(10) {
			b.flashes--
			b.life = 1
			out.Flash = true
		}
	}
	out.Harm = b.life >= 0 && !b.VisualOnly
	return out
}

func (it *Item) ThunderHit() bool {
	var ignite bool
	it.FireTicks, ignite = rules.LightningThunderHitFire(it.FireTicks)
	if ignite {
		it.FireTicks = max(it.FireTicks, rules.LightningIgniteTicks)
	}
	var events []ItemEvent
	it.hurt(rules.LightningDamage, rules.DamageTypeLightningBolt, &events)
	return it.Dead
}

func (m *Mob) ThunderHit(holdCharge bool, by CombustSource) HurtResult {
	if m.Type == TypeTurtle {
		return m.HurtByWorld(math.MaxFloat32, rules.DamageTypeLightningBolt)
	}
	fire, ignite := rules.LightningThunderHitFire(m.FireTicks)
	m.SetMetadataFireTicks(fire)
	if ignite {
		m.IgniteForTicksBy(rules.LightningIgniteTicks, by)
	}
	hurt := m.HurtByWorld(rules.LightningDamage, rules.DamageTypeLightningBolt)
	if Family(m.Type) == TypeCreeper && !holdCharge {
		m.SetMetadataPowered(true)
	}
	return hurt
}
