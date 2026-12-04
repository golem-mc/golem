package entity

import "github.com/golem-mc/golem/registry"

const TypeGiant = registry.EntityTypeGiant

func init() {
	kinds[TypeGiant] = sized(TypeGiant, &kind{
		hostile: true, maxHealth: 100, speed: 0.5, followRange: 16, attackDamage: 50, cameraDistance: 16,
		sounds: MobSounds{
			Hurt:  registry.SoundEntityHostileHurt,
			Death: registry.SoundEntityHostileDeath,
		},
	})
}
