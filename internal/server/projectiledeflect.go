package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type breezeDeflect struct {
	w        *world.World
	id       int32
	category int32
	x, y, z  float64
}

func deflectedBy(w *world.World, m *entity.Mob) (breezeDeflect, bool) {
	if m == nil || m.Type != entity.TypeBreeze {
		return breezeDeflect{}, false
	}
	return breezeDeflect{w: w, id: m.ID, category: mobSoundCategory(m.Type), x: m.X, y: m.Y, z: m.Z}, true
}

func (s *Server) playBreezeDeflect(d breezeDeflect) {
	s.broadcastEntitySoundID(d.w, nil, d.id, registry.SoundEntityBreezeDeflect, d.category, d.x, d.y, d.z, 1, 1)
}

func projectilePowerPayload(entityID int32, power float64) []byte {
	var b protocol.Buffer
	b.PutVarInt(entityID)
	b.PutF64(power)
	return b.Bytes()
}

func hurtingMotion(t *entity.Thrown) []outbound {
	return bundle([]outbound{
		{id: protocol.IDPlaySetEntityMotion, data: entityVelocityPayload(t.ID, t.VX, t.VY, t.VZ)},
		{id: protocol.IDPlayProjectilePower, data: projectilePowerPayload(t.ID, t.ProjectilePower())},
	})
}
