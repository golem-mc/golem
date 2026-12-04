package server

import (
	"github.com/google/uuid"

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

// slideHoney rolls the slide's sound and particle event, each at one in five.
// vanilla: HoneyBlock.maybeDoSlideEffects
func (s *Server) slideHoney(h honeySlide) { s.slideHoneyTo(h, false, nil) }

// mannequinSlide is a mannequin's slide: its sound honours Silent and its
// particle event goes to its trackers.
type mannequinSlide struct {
	honeySlide
	silent   bool
	watchers []uuid.UUID
}

func (s *Server) slideMannequinHoney(m mannequinSlide) {
	s.slideHoneyTo(m.honeySlide, m.silent, m.watchers)
}

// slideHoneyTo is slideHoney with the sound optionally muted and, when
// watchers is not nil, the particle event sent to them alone.
// vanilla: HoneyBlock.maybeDoSlideEffects, Entity.playSound, Level.broadcastEntityEvent
func (s *Server) slideHoneyTo(h honeySlide, silent bool, watchers []uuid.UUID) {
	if s.levelRng.Intn(5) == 0 && !silent {
		s.broadcastSoundID(h.w, registry.SoundBlockHoneyBlockSlide, protocol.SoundCategoryNeutral, h.x, h.y, h.z, 1, 1)
	}
	if s.levelRng.Intn(5) == 0 {
		payload := entityEventPayload(h.id, protocol.EntityEventHoneySlideParticles)
		if watchers != nil {
			s.tellWatchers(h.w, watchers, []outbound{{id: protocol.IDPlayEntityEvent, data: payload}})
		} else {
			s.broadcastWorld(h.w, protocol.IDPlayEntityEvent, payload)
		}
	}
}

// appendSlides adds n slides of one body.
func appendSlides(list []honeySlide, h honeySlide, n int) []honeySlide {
	for range n {
		list = append(list, h)
	}
	return list
}
