package server

import (
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/google/uuid"
)

func (s *Server) clientByEntityID(id int32) *client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.clients {
		if c.player.EntityID == id {
			return c
		}
	}
	return nil
}

// No lock may be held.
func (s *Server) relatedByID(w *world.World, id int32) command.Entity {
	if id == 0 {
		return nil
	}
	if c := s.clientByEntityID(id); c != nil {
		return c
	}
	s.mobsMu.Lock()
	ent := s.mobByEntityIDLocked(w, id)
	var snap *entitySnapshot
	if ent != nil {
		snap = s.mobSnapshot(ent, s.dimensionOfWorld(w).name, nil)
	}
	s.mobsMu.Unlock()
	if snap != nil {
		return snap
	}
	if k := knotTracker.byID(s, w, id); k != nil {
		s.knotsMu.Lock()
		defer s.knotsMu.Unlock()
		return s.snapshotOf(&knotEntityOps, k, nil)
	}
	return nil
}

// No lock may be held.
func (s *Server) relatedByUUID(identity uuid.UUID) command.Entity {
	if identity == uuid.Nil {
		return nil
	}
	if c := s.clientByUUID(identity); c != nil {
		return c
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		if ent := dim.mobs.book[dim.mobs.byUUID[identity]]; ent != nil {
			return s.mobSnapshot(ent, dim.name, nil)
		}
	}
	return nil
}

func (s *Server) relatedMobAnyDim(id int32) command.Entity {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	ent, dim := s.mobByEntityIDAnyDimLocked(id)
	if ent == nil {
		return nil
	}
	if snap := s.mobSnapshot(ent, dim.name, nil); snap != nil {
		return snap
	}
	return nil
}

func firstRelated(e command.Entity) []command.Entity {
	if e == nil {
		return nil
	}
	return []command.Entity{e}
}

func (c *client) Relation(name string) []command.Entity {
	switch name {
	case "vehicle":
		if v, ok := c.Vehicle(); ok {
			return []command.Entity{v}
		}
	case "attacker":
		id := c.player.Vitals().LastHurtBy
		related := c.srv.relatedByID(c.theWorld(), id)
		if related == nil {
			related = c.srv.relatedMobAnyDim(id)
		}
		return firstRelated(related)
	}
	return nil
}

func (e *entitySnapshot) Relation(name string) []command.Entity {
	out := e.relation(name)
	switch name {
	case "passengers":
		out = append(out, e.srv.seatedPassengers(e)...)
	case "vehicle":
		if out == nil {
			if v, ok := e.srv.seatedOn(e.ref); ok {
				out = []command.Entity{v}
			}
		}
	}
	return out
}

func (e *entitySnapshot) relation(name string) []command.Entity {
	s := e.srv
	if e.ops != nil && e.ops.origin != nil {
		if name != "origin" {
			return nil
		}
		return firstRelated(e.ops.origin(s, e.ref))
	}
	switch ref := e.ref.(type) {
	case *mobEntity:
		return s.mobRelation(ref, e, name)
	case *boatEntity:
		return s.boatRelation(ref, name)
	case *minecartEntity:
		if name != "passengers" {
			return nil
		}
		s.minecartsMu.Lock()
		riders := append([]*client(nil), ref.passengers...)
		seated := append([]*mobEntity(nil), ref.mobs...)
		s.minecartsMu.Unlock()
		var out []command.Entity
		for _, c := range riders {
			out = append(out, c)
		}
		dim := s.dimensionOfWorld(ref.w).name
		for _, m := range seated {
			s.mobsMu.Lock()
			snap := s.mobSnapshot(m, dim, nil)
			s.mobsMu.Unlock()
			out = append(out, snap)
		}
		return out
	case *fixtureEntity:
		return s.fixtureRelation(ref, name)
	}
	return nil
}

func (s *Server) fixtureRelation(f *fixtureEntity, name string) []command.Entity {
	if f.kind != entity.FixtureInteraction {
		return nil
	}
	var key string
	switch name {
	case "attacker":
		key = "attack"
	case "target":
		key = "interaction"
	default:
		return nil
	}
	s.fixturesMu.Lock()
	compound, _ := nbt.CompoundView(f.tag[key])
	who, ok := nbt.UUIDField(compound, "player")
	w := f.w
	s.fixturesMu.Unlock()
	if !ok {
		return nil
	}
	c := s.clientByUUID(who)
	if c == nil || c.theWorld() != w {
		return nil
	}
	return []command.Entity{c}
}

func (s *Server) boatRelation(b *boatEntity, name string) []command.Entity {
	if name == "leasher" {
		s.boatsMu.Lock()
		id, w := b.holder, b.w
		s.boatsMu.Unlock()
		return firstRelated(s.relatedByID(w, id))
	}
	if name != "passengers" && name != "controller" {
		return nil
	}
	s.boatsMu.Lock()
	seats := append([]*boatPassenger(nil), b.passengers...)
	s.boatsMu.Unlock()
	var out []command.Entity
	for _, p := range seats {
		switch {
		case p.c != nil:
			out = append(out, p.c)
		case p.ent != nil:
			s.mobsMu.Lock()
			snap := s.mobSnapshot(p.ent, s.dimensionOfWorld(b.w).name, nil)
			s.mobsMu.Unlock()
			out = append(out, snap)
		}
	}
	if name == "controller" && len(out) > 1 {
		out = out[:1]
	}
	return out
}

// Resolve player and boat ids after releasing the mob lock.
func (s *Server) mobRelation(ent *mobEntity, self *entitySnapshot, name string) []command.Entity {
	if name == "vehicle" {
		if v, ok := self.Vehicle(); ok {
			return []command.Entity{v}
		}
		return nil
	}
	s.mobsMu.Lock()
	m := ent.mob
	var (
		riders   []int32
		minded   []command.Entity
		targetID int32
		ownerID  uuid.UUID
	)
	switch name {
	case "passengers", "controller":
		if m.Horse.RiderID != 0 {
			riders = append(riders, m.Horse.RiderID)
		}
		if name == "passengers" {
			riders = append(riders, m.Horse.ExtraRiderIDs...)
			for _, p := range m.Passengers {
				if mount := s.mobByEntityIDLocked(ent.w, p.ID); mount != nil {
					minded = append(minded, s.mobSnapshot(mount, self.dim, nil))
				}
			}
		}
	case "target":
		targetID = m.TargetID
	case "attacker":
		targetID = m.LastAttackerID()
	case "leasher":
		targetID = m.LeashHolderID
	case "origin":
		targetID = m.Vex.OwnerID
		if targetID == 0 {
			ownerID = m.Vex.OwnerUUID
		}
	case "owner":
		if m.Tamable.Tame {
			ownerID = m.Tamable.Owner
		} else {
			ownerID = m.Horse.Owner
		}
	}
	s.mobsMu.Unlock()

	out := minded
	for _, id := range riders {
		if c := s.clientByEntityID(id); c != nil {
			out = append(out, c)
		}
	}
	if targetID != 0 {
		related := s.relatedByID(ent.w, targetID)
		if related == nil {
			related = s.relatedMobAnyDim(targetID)
		}
		out = append(out, firstRelated(related)...)
	}
	if ownerID != uuid.Nil {
		out = append(out, firstRelated(s.relatedByUUID(ownerID))...)
	}
	return out
}
