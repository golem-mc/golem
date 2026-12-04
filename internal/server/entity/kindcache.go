package entity

import (
	"slices"
	"sync"

	"github.com/golem-mc/golem/registry"
)

// resolveKinds fills the wire type ID of every kinds entry. It runs from
// NewMob, after every init() has filled kinds.
var resolveKinds = sync.OnceFunc(func() {
	for t, k := range kinds {
		if k == nil {
			continue
		}
		k.typeID, k.typeIDOK = int32(t), true
	}
})

// Unlike vanilla, the types not listed keep their decimal size; these keep what the hand tables had.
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

func sized(t MobType, k *kind) *kind {
	k.width, k.height, k.eyeHeight = effectiveSize(t)
	k.fireImmune = t.Size().FireImmune
	return k
}

func sizedAll(table [registry.EntityTypeCount]*kind) [registry.EntityTypeCount]*kind {
	for t, k := range table {
		if k != nil {
			sized(MobType(t), k)
		}
	}
	return table
}

// inTag reports whether the body's type is in the tag; an unknown type is in
// none.
func (m *Mob) inTag(tag registry.EntityTypeTagID) bool {
	id, ok := m.typeIDOK()
	return ok && registry.EntityType(id).InTag(tag)
}

// typeIDOK is the wire entity type ID and whether the registry has the type;
// a kind NewMob has not resolved (a Mob built by hand) is its own Type.
func (m *Mob) typeIDOK() (int32, bool) {
	if k := m.kind(); k.typeIDOK {
		return k.typeID, true
	}
	return int32(m.Type), m.Type != NoMobType
}

// UpdateInterval is the tracker updateInterval of the body's type.
func (m *Mob) UpdateInterval() int {
	return m.Type.Size().UpdateInterval
}

// goneInPeaceful is GoneInPeaceful for the body's own kind.
func (m *Mob) goneInPeaceful() bool { return m.kind().goneInPeaceful() }

// monsterClass is MonsterClassKind for the body's own kind.
func (m *Mob) monsterClass() bool { return m.kind().monsterClass(m.Type) }
