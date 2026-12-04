package server

import (
	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

type leashRef struct {
	holder uuid.UUID
	knot   [3]int32
	atKnot bool
}

func (r leashRef) set() bool { return r.atKnot || r.holder != uuid.Nil }

const leashKey = "leash"

func putLeash(tag nbt.CompoundTag, r leashRef) {
	switch {
	case r.atKnot:
		tag.Set(leashKey, nbt.IntArray{r.knot[0], r.knot[1], r.knot[2]})
	case r.holder != uuid.Nil:
		tag.Set(leashKey, nbt.Compound{"UUID": nbt.UUIDToIntArray(r.holder)})
	}
}

func leashOfTag(compound nbt.Compound) leashRef {
	switch v := compound[leashKey].(type) {
	case nbt.IntArray:
		if len(v) == 3 {
			return leashRef{knot: [3]int32{v[0], v[1], v[2]}, atKnot: true}
		}
	case nbt.CompoundTag:
		if id, ok := nbt.UUIDField(v.Entries(), "UUID"); ok {
			return leashRef{holder: id}
		}
	}
	return leashRef{}
}

type leashWait struct {
	w      *world.World
	ref    leashRef
	holder int32
}

func (s *Server) standLeashHolders(waits []leashWait) []*knotEntity {
	knots := make([]*knotEntity, len(waits))
	for i := range waits {
		wt := &waits[i]
		switch {
		case wt.ref.atKnot:
			k, _, created := s.tieKnot(wt.w, wt.ref.knot[0], wt.ref.knot[1], wt.ref.knot[2])
			wt.holder = k.id
			if created {
				knots[i] = k
			}
		case wt.holder == 0:
			if c := s.clientByUUID(wt.ref.holder); c != nil && c.player != nil && c.theWorld() == wt.w {
				wt.holder = c.player.EntityID
			} else {
				s.mobsMu.Lock()
				if m := s.herdOf(wt.w).byUUID[wt.ref.holder]; m != nil && m.Alive() {
					wt.holder = m.ID
				}
				s.mobsMu.Unlock()
				if wt.holder == 0 {
					wt.holder = s.vehicleIDByUUID(wt.w, wt.ref.holder)
				}
			}
		}
	}
	return knots
}

func (s *Server) vehicleIDByUUID(w *world.World, id uuid.UUID) int32 {
	s.boatsMu.Lock()
	for _, it := range s.boats {
		if it.w == w && it.uuid == id && !it.boat.Dead {
			s.boatsMu.Unlock()
			return it.boat.ID
		}
	}
	s.boatsMu.Unlock()
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.w == w && it.uuid == id && !it.cart.Dead {
			return it.cart.ID
		}
	}
	return 0
}

type leashTell struct {
	w       *world.World
	id      int32
	holder  int32
	x, y, z float64
}

func (s *Server) tellLeashRestores(knots []*knotEntity, tied, dropped []leashTell) {
	for _, k := range knots {
		if k != nil {
			s.discardEmptiedKnot(k)
		}
	}
	for _, t := range tied {
		s.broadcastWorld(t.w, protocol.IDPlaySetEntityLink, leashLinkPayload(t.id, t.holder))
	}
	for _, t := range dropped {
		s.dropLeadItem(t.w, t.x, t.y, t.z)
	}
}
