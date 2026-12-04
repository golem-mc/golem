package entity

import "github.com/golem-mc/golem/registry"

const TypeGiant = registry.EntityTypeGiant

func init() {
	kinds[TypeGiant] = sized(TypeGiant, &kind{
		hostile: true,
		sounds: MobSounds{
			Hurt:  registry.SoundEntityHostileHurt,
			Death: registry.SoundEntityHostileDeath,
		},
	})
}
