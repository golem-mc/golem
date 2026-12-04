package entity

import (
	"sync"

	"github.com/golem-mc/golem/registry"
)

var resolveKinds = sync.OnceFunc(func() {
	for t, k := range kinds {
		if k == nil {
			continue
		}
		k.typeID, k.typeIDOK = int32(t), true
		k.updateInterval = MobUpdateInterval(MobType(t))
	}
})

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
	if k := m.kind(); k.updateInterval != 0 {
		return k.updateInterval
	}
	return MobUpdateInterval(m.Type)
}

func (m *Mob) goneInPeaceful() bool { return m.kind().goneInPeaceful() }

func (m *Mob) monsterClass() bool { return m.kind().monsterClass(m.Type) }
