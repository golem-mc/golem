package server

import (
	"sync"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

var fangsTracker = trackedKind[*fangsEntity, struct{}]{
	twinAt:           (*Server).fangsTwinAt,
	setDead:          func(it *fangsEntity) { it.fangs.Dead = true },
	unlistOnKill:     true,
	invalidatePiston: func(dim *dimension) { dim.pistons.fangs.built = false },
	pistonBit:        pistonFangs,
	admitsType:       func(typ string) bool { return typ == fangsEntityID },
	rangeChunks:      registry.EntityTypeEvokerFangs.Size().TrackingRange,
	lock:             func(s *Server) *sync.Mutex { return &s.fangs.mu },
	list:             func(s *Server) *[]*fangsEntity { return &s.fangs.list },
	chunks:           func(s *Server) *entity.ChunkIndex[*fangsEntity] { return &s.fangs.chunks },
	filing:           func(it *fangsEntity) *entity.Filing { return &it.fangs.Filing },
	uuid:             func(it *fangsEntity) uuid.UUID { return it.uuid },
	track:            func(it *fangsEntity) *bodyTrack[struct{}] { return &it.bodyTrack },
	world:            func(it *fangsEntity) *world.World { return it.w },
	id:               func(it *fangsEntity) int32 { return it.fangs.ID },
	dead:             func(it *fangsEntity) bool { return it.fangs.Dead },
	box:              func(it *fangsEntity) [6]float64 { return corners(it.fangs.BlastBox()) },
	pose: func(it *fangsEntity) bodyPose {
		return it.pose(it.fangs.X, it.fangs.Y, it.fangs.Z)
	},
	pairing: func(it *fangsEntity) []outbound {
		return it.seatPairing(spawnAndMetadata(fangsSpawnPayload(it), effectMetadata(it.fangs.ID, it.effectData)))
	},
	seat: (*fangsEntity).riderSeat,
}

var boltTracker = trackedKind[*boltEntity, struct{}]{
	twinAt:       (*Server).boltTwinAt,
	unlistOnKill: true,
	admitsType:   func(typ string) bool { return typ == boltEntityID },
	rangeChunks:  registry.EntityTypeLightningBolt.Size().TrackingRange,
	lock:         func(s *Server) *sync.Mutex { return &s.boltMu },
	list:         func(s *Server) *[]*boltEntity { return &s.bolts },
	chunks:       func(s *Server) *entity.ChunkIndex[*boltEntity] { return &s.boltChunks },
	filing:       func(it *boltEntity) *entity.Filing { return &it.bolt.Filing },
	uuid:         func(it *boltEntity) uuid.UUID { return it.uuid },
	track:        func(it *boltEntity) *bodyTrack[struct{}] { return &it.bodyTrack },
	world:        func(it *boltEntity) *world.World { return it.w },
	id:           func(it *boltEntity) int32 { return it.bolt.ID },
	box:          boltBoxOf,
	dead:         func(it *boltEntity) bool { return false },
	pose: func(it *boltEntity) bodyPose {
		return it.pose(it.bolt.X, it.bolt.Y, it.bolt.Z)
	},
	pairing: func(it *boltEntity) []outbound {
		return spawnAndMetadata(boltSpawnPayload(it), effectMetadata(it.bolt.ID, it.effectData))
	},
}

func (s *Server) teleportFangs(it *fangsEntity, move command.Move) {
	to := move.Pos
	fangsTracker.teleport(s, it, func() {
		it.fangs.SetPos(to.X, to.Y, to.Z)
		it.teleport(move)
		it.fangs.Yaw = it.yaw
	})
}

func (s *Server) teleportEye(it *eyeEntity, move command.Move) {
	to := move.Pos
	var motion []byte
	var watchers []uuid.UUID
	eyeTracker.teleport(s, it, func() {
		it.eye.SetPos(to.X, to.Y, to.Z)
		vx, vy, vz := it.eye.VX, it.eye.VY, it.eye.VZ
		it.vx, it.vy, it.vz = vx, vy, vz
		it.teleport(move)
		it.eye.VX, it.eye.VY, it.eye.VZ = it.vx, it.vy, it.vz
		if vx != it.vx || vy != it.vy || vz != it.vz {
			motion = entityVelocityPayload(it.eye.ID, it.vx, it.vy, it.vz)
			watchers = trackedWatchers(it.tracked)
		}
	})
	if motion != nil {
		s.tellWatchers(it.w, watchers, []outbound{{id: protocol.IDPlaySetEntityMotion, data: motion}})
	}
}

func (s *Server) teleportBolt(it *boltEntity, move command.Move) {
	to := move.Pos
	boltTracker.teleport(s, it, func() {
		it.bolt.SetPos(to.X, to.Y, to.Z)
		it.teleport(move)
	})
}

func (d *effectData) teleport(move command.Move) {
	d.transition(move)
	d.vy = 0 // vanilla: TeleportCommand.performTeleport
	d.onGround = true
}

func (d *effectData) transition(move command.Move) {
	if !move.DeltaX {
		d.vx = 0
	}
	if !move.DeltaY {
		d.vy = 0
	}
	if !move.DeltaZ {
		d.vz = 0
	}
	d.yaw, d.pitch = move.Pos.Yaw, move.Pos.Pitch
}

func applyFangsTag(it *fangsEntity, tag nbt.Compound, owner int32) {
	if x, y, z, ok := entityPositionOfTag(tag); ok {
		it.fangs.SetPos(x, y, z)
	}
	it.load(tag)
	it.fangs.Yaw = it.yaw
	it.fangs.Warmup = intFieldOf(tag, "Warmup")
	it.ownerUUID = entityUUIDFieldOf(tag, "Owner")
	it.fangs.OwnerID = owner
	it.tags.Reset(tagsOfTag(tag))
}

func applyEyeTag(it *eyeEntity, tag nbt.Compound) {
	if x, y, z, ok := entityPositionOfTag(tag); ok {
		it.eye.SetPos(x, y, z)
	}
	it.load(tag)
	it.eye.VX, it.eye.VY, it.eye.VZ = it.vx, it.vy, it.vz
	it.stack = protocol.ItemStack{ItemID: int32(registry.ItemEnderEye), Count: 1}
	if stack, ok := storedItemStackOf(tag); ok && !stack.Empty() {
		it.stack = stack
		it.stack.Count = 1
	}
	it.tags.Reset(tagsOfTag(tag))
}

func applyBoltTag(it *boltEntity, tag nbt.Compound) {
	if x, y, z, ok := entityPositionOfTag(tag); ok {
		it.bolt.SetPos(x, y, z)
	}
	it.load(tag)
	it.fire = int(shortFieldOf(tag, "Fire"))
	it.tags.Reset(tagsOfTag(tag))
}

func eyeFields(it *eyeEntity) metaFields {
	fields := it.fields()
	fields.add(protocol.MetadataIndexItemSlot, protocol.MetadataSlot, func(b *protocol.Buffer) { b.PutSlot(it.stack) })
	return fields
}

func (s *Server) tickEffectTracking() {
	s.fangs.mu.Lock()
	fangs := len(s.fangs.list) > 0
	s.fangs.mu.Unlock()
	s.boltMu.Lock()
	bolts := len(s.bolts) > 0
	s.boltMu.Unlock()
	if !fangs && !bolts {
		return
	}
	watchers := s.trackingWatchers()
	if fangs {
		fangsTracker.frozenPass(s, watchers)
	}
	if bolts {
		boltTracker.frozenPass(s, watchers)
	}
}
