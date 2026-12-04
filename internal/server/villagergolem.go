package server

import (
	"math/rand"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/registry"
)

const golemAgreeBox = 10

type mobGolemRequest struct {
	mobAct
	mob *entity.Mob
}

func (s *Server) spawnVillageGolem(at mobGolemRequest) {
	s.mobsMu.Lock()
	wants := at.mob.WantsGolem()
	s.mobsMu.Unlock()
	if !wants {
		return
	}
	w := at.w
	x, y, z, ok := entity.FindVillageGolemSpot(w, at.x, at.y, at.z, rand.Intn)
	if !ok {
		return
	}
	var voice registry.Sound
	var volume, pitch float32
	dim := s.dimensionOfWorld(w)
	s.spawnMobArriving(dim, entity.TypeIronGolem, float64(x)+0.5, float64(y), float64(z)+0.5, 0, nil, false, "", false,
		func(ent *mobEntity) { voice, volume, pitch = ent.mob.AmbientVoice() })
	s.broadcastVoiceID(w, entity.TypeIronGolem, false, float64(x)+0.5, float64(y), float64(z)+0.5, voice, volume, pitch)
	s.golemSeenAround(dim, at)
}

func (s *Server) golemSeenAround(dim *dimension, at mobGolemRequest) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, m := range dim.mobs.herd {
		if m.Type == entity.TypeVillager && m.NearBox(at.mob, golemAgreeBox) {
			m.GolemDetected(m.GameTime)
		}
	}
}
