package entity

import (
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

func AllowedAt(t MobType, difficulty uint8) bool {
	return !GoneInPeaceful(t) || difficulty != rules.DifficultyPeaceful
}

func (m *Mob) TakesBabyEgg() bool {
	return m.kind().babyable && m.Type != TypeWanderingTrader
}

func (m *Mob) InheritInto(baby *Mob) {
	if IsNautilus(m.Type) && m.Tamable.Tame {
		baby.SetMetadataTamableTame(true)
		baby.SetMetadataTamableOwner(m.Tamable.Owner)
	}
	if m.Type == TypeAxolotl {
		m.breedAxolotl(baby, m)
	}
	if m.Type == TypeGoat {
		m.breedGoat(baby, m)
	}
	if m.Type == TypeSheep {
		baby.SetMetadataColour(m.Colour)
	}
	if m.Type == TypeMooshroom {
		baby.SetMetadataMushroom(m.Mushroom)
	}
	if m.Type == TypeRabbit {
		baby.SetMetadataRabbitType(m.RabbitType)
	}
	if m.Type == TypePanda {
		m.breedPanda(baby, m)
	}
	if _, _, ok := VariantRegistries(m.Type); ok {
		baby.Variant = m.Variant
	}
}

func (m *Mob) BreedInto(baby *Mob, partner *Mob) {
	if IsNautilus(m.Type) && m.Tamable.Tame {
		baby.SetMetadataTamableTame(true)
		baby.SetMetadataTamableOwner(m.Tamable.Owner)
	}
	if m.Type == TypeAxolotl {
		m.breedAxolotl(baby, partner)
	}
	if m.Type == TypeGoat {
		m.breedGoat(baby, partner)
	}
	if m.Type == TypeSheep {
		baby.SetMetadataColour(rules.MixedWoolColour(m.Colour, partner.Colour, m.Rand))
	}
	if m.Type == TypeMooshroom {
		baby.SetMetadataMushroom(mooshroomOffspringVariant(m, partner))
	}
	if _, _, ok := VariantRegistries(m.Type); ok && m.Type != TypeCat {
		winner := partner
		if m.Rand.Intn(2) == 1 {
			winner = m
		}
		baby.Variant = winner.Variant
	}
	if m.Type == TypeWolf {
		m.breedWolf(baby, partner)
	}
	if IsEquine(m.Type) {
		m.breedHorse(baby, partner)
	}
	if m.Type == TypePanda {
		m.breedPanda(baby, partner)
	}
	if m.Type == TypeHoglin {
		baby.Persistence = true
	}
	if m.Type == TypeFox {
		baby.SetMetadataFoxVariant(partner.Fox.Variant)
		if m.Rand.Intn(2) == 0 {
			baby.SetMetadataFoxVariant(m.Fox.Variant)
		}
	}
}

func (m *Mob) BreedRabbit(baby, partner *Mob, biome registry.Biome) {
	variant := rabbitTypeFor(biome, GoDice{m.Rand})
	if m.Rand.Intn(20) != 0 {
		variant = m.RabbitType
		if partner.Type == TypeRabbit && m.Rand.Intn(2) == 1 {
			variant = partner.RabbitType
		}
	}
	baby.SetMetadataRabbitType(variant)
}

func mooshroomOffspringVariant(mother, mate *Mob) string {
	if mother.Mushroom == mate.Mushroom {
		if mother.Rand.Intn(1024) == 0 {
			if mother.Mushroom == "brown" {
				return "red"
			}
			return "brown"
		}
		return mother.Mushroom
	}
	if mother.Rand.Intn(2) == 1 {
		return mother.Mushroom
	}
	return mate.Mushroom
}
