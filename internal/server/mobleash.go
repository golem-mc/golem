package server

import (
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
)

func mobLeashHolder(m *entity.Mob, riderMovement *player.Velocity) entity.LeashHolder {
	var movement player.Velocity
	if !m.NoAI {
		movement = player.Velocity{X: m.VX, Y: m.VY, Z: m.VZ}
		if riderMovement != nil && m.Steered() {
			movement = *riderMovement
		}
	}
	h := entity.LeashHolder{
		EntityID: m.ID, X: m.X, Y: m.Y, Z: m.Z,
		Width: m.BbWidth(), Height: m.BbHeight(), Yaw: m.Yaw, Movement: movement,
		Quad: m.Type == entity.TypeHappyGhast || m.Type == entity.TypeGhast, Present: m.Alive(),
		Trader: m.Type == entity.TypeWanderingTrader, DespawnDelay: m.DespawnDelay,
	}
	if m.Type == entity.TypeHappyGhast {
		h.QuadLeashSeen = &m.QuadLeashSeen
	}
	return h
}

// Hold mobsMu while changing the leash.
func (ent *mobEntity) tieLeash(id int32, ref leashRef) {
	ent.mob.LeashHolderID = id
	ent.leash, ent.leashOf, ent.leashWait = ref, id, 0
}

// Read the leash under mobsMu.
func (ent *mobEntity) savedLeash() leashRef {
	held := ent.mob.LeashHolderID
	if held == ent.leashOf {
		return ent.leash
	}
	return leashRef{}
}

func (ent *mobEntity) waitingLeash() bool {
	return ent.mob.LeashHolderID == 0 && ent.leashOf == 0 && ent.leash.set()
}

func (ent *mobEntity) readLeash(ref leashRef) {
	if ref == ent.savedLeash() {
		return
	}
	ent.mob.RemoveLeash()
	ent.leash, ent.leashOf, ent.leashWait = ref, 0, 0
}

// Release mobsMu before resolving leash holders.
func (s *Server) restoreMobLeashes() {
	var ents []*mobEntity
	var waits []leashWait
	s.lockTick(&s.mobsMu)
	for _, dim := range s.allDims() {
		h := dim.mobs
		if h == nil || len(h.leashWaits) == 0 {
			continue
		}
		kept := h.leashWaits[:0]
		for _, ent := range h.leashWaits {
			if h.book[ent.mob] != ent || ent.mob.Dead || !ent.waitingLeash() {
				continue
			}
			kept = append(kept, ent)
			wt := leashWait{w: dim.w, ref: ent.leash}
			if !wt.ref.atKnot {
				if m := h.byUUID[wt.ref.holder]; m != nil && m.Alive() {
					wt.holder = m.ID
				}
			}
			ents = append(ents, ent)
			waits = append(waits, wt)
		}
		clear(h.leashWaits[len(kept):])
		h.leashWaits = kept
	}
	s.unlockTick(&s.mobsMu)
	if len(waits) == 0 {
		return
	}

	knots := s.standLeashHolders(waits)
	var tied, dropped []leashTell
	s.lockTick(&s.mobsMu)
	for i, wt := range waits {
		ent := ents[i]
		if ent.mob.Dead || !ent.waitingLeash() || ent.leash != wt.ref {
			continue // untied, re-tied or gone since the look
		}
		knots[i] = nil
		t := leashTell{w: wt.w, id: ent.mob.ID, holder: wt.holder, x: ent.mob.X, y: ent.mob.Y, z: ent.mob.Z}
		if wt.holder != 0 {
			ent.tieLeash(wt.holder, wt.ref)
			tied = append(tied, t)
			continue
		}
		if ent.leashWait++; ent.leashWait > entity.LeashRestoreTicks {
			ent.leash, ent.leashWait = leashRef{}, 0
			dropped = append(dropped, t)
		}
	}
	s.unlockTick(&s.mobsMu)
	s.tellLeashRestores(knots, tied, dropped)
}
