package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

// honeySlide is one body's slide down a honey block's side this tick.
type honeySlide struct {
	w       *world.World
	id      int32
	x, y, z float64
}

// rollHoneySlide rolls the slide's sound and particle event, each at one in five.
// vanilla: HoneyBlock.maybeDoSlideEffects
func (s *Server) rollHoneySlide() (sound, particle bool) {
	sound = s.levelRng.Intn(5) == 0
	particle = s.levelRng.Intn(5) == 0
	return sound, particle
}

func (s *Server) slideHoney(h honeySlide) {
	sound, particle := s.rollHoneySlide()
	if sound {
		s.broadcastSoundID(h.w, registry.SoundBlockHoneyBlockSlide, protocol.SoundCategoryNeutral, h.x, h.y, h.z, 1, 1)
	}
	if particle {
		s.broadcastWorld(h.w, protocol.IDPlayEntityEvent, entityEventPayload(h.id, protocol.EntityEventHoneySlideParticles))
	}
}

// slideMannequinHoney is slideHoney for a mannequin: its sound honours
// Silent and its particle event goes to its trackers alone, read only when the
// roll sends one. Called without the mannequin lock.
// vanilla: HoneyBlock.maybeDoSlideEffects, Entity.playSound, Level.broadcastEntityEvent
func (s *Server) slideMannequinHoney(ent *mannequinEntity, h honeySlide, silent bool) {
	sound, particle := s.rollHoneySlide()
	if sound && !silent {
		s.broadcastSoundID(h.w, registry.SoundBlockHoneyBlockSlide, protocol.SoundCategoryNeutral, h.x, h.y, h.z, 1, 1)
	}
	if !particle {
		return
	}
	s.mannequinsMu.Lock()
	watchers := trackedWatchers(ent.tracked)
	s.mannequinsMu.Unlock()
	s.tellWatchers(h.w, watchers, []outbound{{id: protocol.IDPlayEntityEvent, data: entityEventPayload(h.id, protocol.EntityEventHoneySlideParticles)}})
}

// appendSlides adds n slides of one body.
func appendSlides(list []honeySlide, h honeySlide, n int) []honeySlide {
	for range n {
		list = append(list, h)
	}
	return list
}
