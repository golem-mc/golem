package entity

import (
	"slices"
	"sync"

	"github.com/golem-mc/golem/registry"
)

var resolveKinds = sync.OnceFunc(func() {
	for t, k := range kinds {
		if k == nil {
			continue
		}
		k.typeID, k.typeIDOK = int32(t), true
	}
})

var (
	widenedBox = []MobType{TypeAllay, TypeArmadillo, TypeAxolotl, TypeCamel, TypeCamelHusk, TypeCopperGolem, TypeDolphin,
		TypeGiant, TypeNautilus, TypePanda, TypeSniffer, TypeTadpole, TypeWarden, TypeZombieNautilus}
	widenedEye = []MobType{TypeAllay, TypeArmadillo, TypeAxolotl, TypeCamel, TypeCamelHusk, TypeDolphin, TypeFrog,
		TypeGiant, TypeNautilus, TypeParrot, TypeSniffer, TypeTadpole, TypeZombieNautilus}
	derivedEye = []MobType{TypeCreeper, TypeRavager, TypeStrider, TypeWarden, TypeWither}
)

func effectiveSize(t MobType) (width, height, eye float64) {
	s := t.Size()
	width, height, eye = s.Width, s.Height, s.EyeHeight
	if slices.Contains(widenedBox, t) {
		width, height = float64(float32(width)), float64(float32(height))
	}
	if slices.Contains(widenedEye, t) {
		eye = float64(float32(eye))
	}
	if slices.Contains(derivedEye, t) {
		eye = height * 0.85
	}
	return
}

func initKinds(table [registry.EntityTypeCount]*kind) [registry.EntityTypeCount]*kind {
	for id, k := range table {
		if k == nil {
			continue
		}
		t := MobType(id)
		k.width, k.height, k.eyeHeight = effectiveSize(t)
		k.fireImmune = t.Size().FireImmune
		if t != TypeFrog && t != TypeZombieNautilus {
			k.babyable = k.babyable || t == TypeZombie || k.family == TypeZombie ||
				ageableAnimal(t) || t == TypeVillager || t == TypeWanderingTrader || t == TypeZoglin
		}
	}
	return table
}

func (m *Mob) inTag(tag registry.EntityTypeTagID) bool {
	id, ok := m.typeIDOK()
	return ok && registry.EntityType(id).InTag(tag)
}

func (m *Mob) typeIDOK() (int32, bool) {
	if k := m.kind(); k.typeIDOK {
		return k.typeID, true
	}
	return int32(m.Type), m.Type != NoMobType
}

func (m *Mob) UpdateInterval() int {
	return m.Type.Size().UpdateInterval
}

func (m *Mob) goneInPeaceful() bool { return m.kind().goneInPeaceful() }

func (m *Mob) monsterClass() bool { return m.kind().monsterClass(m.Type) }
