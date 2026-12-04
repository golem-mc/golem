package entity

import "github.com/golem-mc/golem/registry"

const typeBat = registry.EntityTypeBat

func BreaksTurtleEggsStepping(t MobType) bool {
	return t != TypeTurtle && t != typeBat
}

func BreaksTurtleEggsLanding(t MobType) bool {
	switch t {
	case TypeZombie, TypeHusk, TypeDrowned, TypeZombieVillager, TypeZombifiedPiglin:
		return false
	}
	return BreaksTurtleEggsStepping(t)
}
