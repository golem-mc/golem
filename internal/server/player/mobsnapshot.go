package player

import "github.com/golem-mc/golem/registry"

type MobSnapshot struct {
	Position      Position
	Velocity      Velocity
	KnownMovement Velocity
	Vitals        Vitals
	Appearance    Appearance
	Sleep         Sleep
	Equipment     Equipment

	Invisible, Slowed, Poisoned, Weakened, Hero bool
}

func (p *Player) MobSnapshot() MobSnapshot {
	p.mu.RLock()
	defer p.mu.RUnlock()
	_, invisible := p.effects.Amplifier(registry.MobEffectInvisibility)
	_, slowed := p.effects.Amplifier(registry.MobEffectSlowness)
	_, poisoned := p.effects.Amplifier(registry.MobEffectPoison)
	_, weakened := p.effects.Amplifier(registry.MobEffectWeakness)
	_, hero := p.effects.Amplifier(registry.MobEffectHeroOfTheVillage)
	return MobSnapshot{
		Position:      p.position,
		Velocity:      p.velocity,
		KnownMovement: p.knownMovement,
		Vitals:        p.vitals,
		Appearance:    p.appearance,
		Sleep:         p.sleep,
		Equipment:     p.inventory.Equipment(),
		Invisible:     invisible,
		Slowed:        slowed,
		Poisoned:      poisoned,
		Weakened:      weakened,
		Hero:          hero,
	}
}
