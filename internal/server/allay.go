package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

const allayInteractVolume = 2

func (c *client) useOnAllay(ent *mobEntity, hand int32, held protocol.ItemStack) (bool, error) {
	s := c.srv
	s.mobsMu.Lock()
	m := ent.mob
	if !m.Alive() {
		s.mobsMu.Unlock()
		return true, nil
	}
	x, y, z := m.X, m.Y, m.Z
	use := m.UseAllay(held, hand, c.player.UUID, c.player.EntityID)
	s.mobsMu.Unlock()
	if !use.Duplicate && !use.Give && !use.Take {
		return false, nil
	}
	if use.Duplicate {
		s.broadcastWorld(ent.w, protocol.IDPlayEntityEvent, entityEventPayload(m.ID, protocol.EntityStatusLoveHearts))
		tag := nbt.Compound{"PersistenceRequired": nbt.Byte(1), "DuplicationCooldown": nbt.Long(use.DuplicateCooldown)}
		_, _ = s.spawnSummonedMobFacing(s.dimensionOfWorld(ent.w), entity.TypeAllay, x, y, z, tag, nil)
	}
	s.broadcastSoundIDExcept(ent.w, c, use.Sound, protocol.SoundCategoryNeutral, x, y, z, allayInteractVolume, 1)
	if use.Take {
		s.broadcastWorld(ent.w, protocol.IDPlaySwingAnimation, mobSwingArm(m.ID))
		for _, ev := range use.Thrown {
			s.throwPiglinItem(piglinThrow{w: ent.w, event: ev, thrower: ent.uuid})
		}
		if c.addToInventory(use.Given) > 0 {
			c.dropLeftover(use.Given)
		}
		return true, nil
	}
	c.spendHeld(hand)
	return true, nil
}

func (s *Server) allaysHearJukebox(w *world.World, x, y, z int32, playing bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	h := s.herdOf(w)
	if h.allays == 0 {
		return
	}
	h.mobsNearBoxes(listenerBox(float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, entity.AllayJukeboxRadius), func(m *entity.Mob) bool {
		if m.Type == entity.TypeAllay && m.AllayHearsJukebox(x, y, z) {
			m.SetJukeboxPlaying(x, y, z, playing)
		}
		return true
	})
}

func (s *Server) allaysHearNote(w *world.World, x, y, z int32) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	h := s.herdOf(w)
	if h.allays == 0 {
		return
	}
	dim := s.dimensionOfWorld(w).name
	h.mobsNearBoxes(listenerBox(float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, entity.AllayNoteRadius), func(m *entity.Mob) bool {
		if m.Type == entity.TypeAllay {
			m.AllayHearsNote(w, dim, x, y, z)
		}
		return true
	})
}

func listenerBox(x, y, z, radius float64) []entity.AABB {
	const eyeReach = 4
	r := radius + eyeReach
	return []entity.AABB{entity.NewAABB(x-r, y-r, z-r, x+r, y+r, z+r)}
}
