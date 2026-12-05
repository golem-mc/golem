package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
)

const (
	levelEventZombieAttackDoor = 1019
	levelEventZombieBreakDoor  = 1021
	levelEventDestroyBlock     = 2001
)

type mobDoorOp struct {
	w  *world.World
	op entity.DoorOp
}

func (s *Server) mobDoorWork(d mobDoorOp) {
	w, op := d.w, d.op
	switch op.Kind {
	case entity.DoorOpOpen, entity.DoorOpClose:
		state := w.BlockAt(op.X, op.Y, op.Z)
		if !entity.DoorIsWooden(state) || entity.DoorIsOpen(state) == (op.Kind == entity.DoorOpOpen) {
			return
		}
		_, changes, effects, _ := s.physicsFor(w).UseBlock(op.X, op.Y, op.Z, "")
		for _, e := range effects {
			s.tellEffect(w, e)
		}
		s.tellBlockChanges(w, changes)
	case entity.DoorOpCrack:
		s.broadcastLevelEvent(w, levelEventZombieAttackDoor, op.X, op.Y, op.Z, 0)
		if op.Swing {
			s.broadcastNear(w, float64(op.X), float64(op.Y), float64(op.Z), levelEventRange,
				protocol.IDPlaySwingAnimation, mobSwingArm(op.Mob.ID))
		}
	case entity.DoorOpProgress:
		var b protocol.Buffer
		b.PutVarInt(op.Mob.ID)
		b.PutPosition(op.X, op.Y, op.Z)
		b.PutU8(uint8(op.Stage))
		s.broadcastNear(w, float64(op.X), float64(op.Y), float64(op.Z),
			rules.DestroyStageRange, protocol.IDPlayBlockDestruction, b.Bytes())
	case entity.DoorOpBreak:
		old := w.BlockAt(op.X, op.Y, op.Z)
		if !entity.DoorIsWooden(old) {
			return
		}
		if !s.mobMayBreakDoor(w, op) {
			return
		}
		s.setBlockAndTell(w, op.X, op.Y, op.Z, 0)
		s.broadcastLevelEvent(w, levelEventZombieBreakDoor, op.X, op.Y, op.Z, 0)
		s.broadcastLevelEvent(w, levelEventDestroyBlock, op.X, op.Y, op.Z, 0)
	}
}

type mobBedOp struct {
	w  *world.World
	op entity.BedOp
}

func (s *Server) mobBedWork(b mobBedOp) {
	s.setBedOccupied(b.w, b.op.X, b.op.Y, b.op.Z, b.op.Occupied)
}

func (s *Server) mobMayBreakDoor(w *world.World, op entity.DoorOp) bool {
	if s.plugins == nil || !s.plugins.Has(pluginruntime.EntityBreakDoor) {
		return true
	}
	ent := s.mobEntityOf(op.Mob)
	if ent == nil {
		return true
	}
	e := &plugin.EntityBreakDoorEvent{
		Entity: pluginMobHandle(ent.uuid),
		Block:  plugin.Block{World: pluginWorld{srv: s, dim: s.dimensionOfWorld(w), host: s.pluginAdapter}, Pos: plugin.BlockPos{X: int(op.X), Y: int(op.Y), Z: int(op.Z)}},
	}
	s.firePluginEvent(e)
	return !e.Cancelled()
}
