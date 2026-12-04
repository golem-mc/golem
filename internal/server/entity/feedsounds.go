package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

type FeedSound struct {
	Event         registry.Sound
	Volume, Pitch float32
}

func (m *Mob) FeedSounds(remaining protocol.ItemStack) []FeedSound {
	if m.Silent {
		return nil
	}
	switch m.Type {
	case TypeFox:
		return []FeedSound{{registry.SoundEntityFoxEat, 1, 1}}
	case TypeCat:
		return []FeedSound{{m.Sounds().Eat, 1, 1}}
	case TypeFrog:
		return []FeedSound{{registry.SoundEntityFrogEat, 2, 1}}
	case TypeGoat, TypeSniffer:
		event := m.Sounds().Eat
		sounds := []FeedSound{{event, 1, 0.8 + m.Rand.Float32()*0.4}}
		if m.Type == TypeSniffer || m.FedBy(remaining) {
			sounds = append(sounds, FeedSound{event, 1, 0.8 + m.Rand.Float32()*0.4})
		}
		return sounds
	case TypeStrider:
		return []FeedSound{{registry.SoundEntityStriderEat, 1, 1 + (m.Rand.Float32()-m.Rand.Float32())*0.2}}
	case TypePig, TypeArmadillo, TypeNautilus, TypeZombieNautilus, TypeSulfurCube:
		return []FeedSound{{m.Sounds().Eat, m.SoundVolume(), m.VoicePitch()}}
	default:
		return nil
	}
}
