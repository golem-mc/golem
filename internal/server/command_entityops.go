package server

import (
	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/nbt"
)

type entityOps struct {
	tag  func(any) nbt.CompoundTag
	kill func(*Server, any)

	pos func(any) (x, y, z float64)

	rot func(any) (yaw, pitch float32)

	data func(any) (nbt.Tag, bool)

	view  func(*Server, any, *snapView)
	names func(*Server, any, *snapView)
	box   func(any) [6]float64
	cross func(*Server, any, *dimension, command.Move) crossing

	teleport func(*Server, any, command.Move, string)
	origin   func(*Server, any) command.Entity
}

func withView[E any](ops entityOps, view, names func(*Server, E, *snapView)) entityOps {
	ops.view = func(s *Server, ref any, v *snapView) { view(s, ref.(E), v) }
	ops.names = func(s *Server, ref any, v *snapView) { names(s, ref.(E), v) }
	return ops
}

func withOwner[E any](ops entityOps, owner func(E) (int32, uuid.UUID)) entityOps {
	view := ops.view
	ops.origin = func(s *Server, ref any) command.Entity {
		var v snapView
		view(s, ref, &v)
		v.mu.Lock()
		id, who := owner(ref.(E))
		v.mu.Unlock()
		if id != 0 {
			return s.relatedByID(v.w, id)
		}
		return s.relatedByUUID(who)
	}
	return ops
}
func withCross[E any](ops entityOps, cross func(*Server, E, *dimension, command.Move) crossing) entityOps {
	ops.cross = func(s *Server, ref any, to *dimension, m command.Move) crossing { return cross(s, ref.(E), to, m) }
	return ops
}

func withTeleport[E any](ops entityOps, teleport func(*Server, E, command.Move, string)) entityOps {
	ops.teleport = func(s *Server, ref any, m command.Move, by string) { teleport(s, ref.(E), m, by) }
	return ops
}

func teleportTo[B, S any](k *trackedKind[B, S]) func(*Server, B, command.Move, string) {
	return func(s *Server, b B, m command.Move, by string) { k.teleportMove(s, b, m, by) }
}

func withRot[E any](ops entityOps, rot func(E) (yaw, pitch float32)) entityOps {
	ops.rot = func(ref any) (float32, float32) { return rot(ref.(E)) }
	return ops
}

func withBox[E any](ops entityOps, box func(E) [6]float64) entityOps {
	ops.box = func(ref any) [6]float64 { return box(ref.(E)) }
	return ops
}

func withPos[E any](ops entityOps, pos func(E) (x, y, z float64)) entityOps {
	ops.pos = func(ref any) (float64, float64, float64) { return pos(ref.(E)) }
	return ops
}

func withData[E any](ops entityOps, data func(E) (nbt.Tag, bool)) entityOps {
	ops.data = func(ref any) (nbt.Tag, bool) { return data(ref.(E)) }
	return ops
}

func entityOpsFor[E any, T nbt.CompoundTag](tag func(E) T, kill func(*Server, E)) entityOps {
	return entityOps{
		tag:  func(ref any) nbt.CompoundTag { return tag(ref.(E)) },
		kill: func(s *Server, ref any) { kill(s, ref.(E)) },
	}
}

func entityDataWriter[E any](write func(E, string) *nbt.OrderedCompound) func(E) *nbt.OrderedCompound {
	return func(ent E) *nbt.OrderedCompound { return write(ent, "") }
}

var (
	mobEntityOps      entityOps
	itemEntityOps     = withBox(withTeleport(withCross(withOwner(withView(withRot(withPos(entityOpsFor(entityDataWriter(itemTagAs), itemTracker.kill), func(it *itemEntity) (x, y, z float64) { return it.item.X, it.item.Y - entity.ItemHalfSize, it.item.Z }), func(it *itemEntity) (yaw, pitch float32) { return it.look.yaw, it.look.pitch }), itemView, itemNames), func(it *itemEntity) (int32, uuid.UUID) { return 0, it.thrower }), itemTracker.cross), teleportTo(&itemTracker)), itemTracker.box)
	orbEntityOps      = withBox(withTeleport(withCross(withView(entityOpsFor(entityDataWriter(orbTagAs), orbTracker.kill), orbView, orbNames), orbTracker.cross), teleportTo(&orbTracker)), orbTracker.box)
	arrowEntityOps    = withBox(withTeleport(withCross(withOwner(withView(entityOpsFor(entityDataWriter(arrowTagAs), arrowTracker.kill), arrowView, arrowNames), func(it *arrowEntity) (int32, uuid.UUID) { return it.arrow.OwnerID, uuid.Nil }), arrowTracker.cross), teleportTo(&arrowTracker)), arrowTracker.box)
	thrownEntityOps   = withBox(withTeleport(withCross(withOwner(withView(entityOpsFor(entityDataWriter(thrownTagAs), thrownTracker.kill), thrownView, thrownNames), func(it *thrownEntity) (int32, uuid.UUID) { return it.throwable.OwnerID, uuid.Nil }), thrownTracker.cross), teleportTo(&thrownTracker)), thrownTracker.box)
	tntEntityOps      = withBox(withTeleport(withCross(withOwner(withView(entityOpsFor(entityDataWriter(tntTagAs), tntTracker.kill), tntView, tntNames), func(it *tntEntity) (int32, uuid.UUID) { return it.tnt.OwnerID, uuid.Nil }), tntTracker.cross), teleportTo(&tntTracker)), tntTracker.box)
	boatEntityOps     = withBox(withTeleport(withCross(withView(entityOpsFor(boatDataTag, (*Server).killBoat), boatView, boatNames), (*Server).crossBoat), func(s *Server, b *boatEntity, m command.Move, by string) { s.teleportBoat(b, m.Pos, m.Pos.Yaw, by, m) }), boatTracker.box)
	minecartEntityOps = withBox(withTeleport(withCross(withView(entityOpsFor(minecartDataTag, (*Server).killMinecart), minecartView, minecartNames), (*Server).crossMinecart), func(s *Server, b *minecartEntity, m command.Move, by string) {
		s.teleportMinecart(b, m.Pos, m.Pos.Yaw, by, m)
	}), minecartTracker.box)
	fallingEntityOps    = withBox(withTeleport(withCross(withView(entityOpsFor(entityDataWriter(fallingTagAs), fallingTracker.kill), fallingView, fallingNames), fallingTracker.cross), teleportTo(&fallingTracker)), fallingTracker.box)
	armorStandEntityOps = withBox(withTeleport(withCross(withView(withRot(withPos(entityOpsFor(armorStandDataTag, standTracker.kill), func(a *armorStandEntity) (x, y, z float64) { return a.stand.X, a.stand.Y, a.stand.Z }), func(a *armorStandEntity) (yaw, pitch float32) { return a.stand.Yaw, a.look.pitch }), armorStandView, armorStandNames), standTracker.cross), func(s *Server, b *armorStandEntity, m command.Move, by string) {
		s.teleportArmorStand(b, m.Pos, by, m)
	}), standTracker.box)
	mannequinEntityOps  = withBox(withTeleport(withCross(withView(withRot(withPos(entityOpsFor(entityDataWriter(mannequinTagAs), (*Server).killMannequin), func(m *mannequinEntity) (x, y, z float64) { return m.mannequin.X, m.mannequin.Y, m.mannequin.Z }), func(m *mannequinEntity) (yaw, pitch float32) { return m.mannequin.Yaw, m.mannequin.Pitch }), mannequinView, mannequinNames), mannequinTracker.cross), (*Server).teleportMannequin), mannequinTracker.box)
	cloudEntityOps      = withBox(withTeleport(withCross(withOwner(withView(entityOpsFor(entityDataWriter(cloudTagAs), cloudTracker.kill), cloudView, cloudNames), func(it *cloudEntity) (int32, uuid.UUID) { return 0, it.ownerUUID }), cloudTracker.cross), teleportTo(&cloudTracker)), cloudTracker.box)
	fangsEntityOps      = withBox(withTeleport(withCross(withOwner(withView(entityOpsFor(entityDataWriter(fangsTagAs), fangsTracker.kill), fangsView, fangsNames), func(it *fangsEntity) (int32, uuid.UUID) { return it.fangs.OwnerID, it.ownerUUID }), fangsTracker.cross), func(s *Server, b *fangsEntity, m command.Move, _ string) { s.teleportFangs(b, m) }), fangsBoxOf)
	eyeEntityOps        = withBox(withTeleport(withCross(withView(entityOpsFor(entityDataWriter(eyeTagAs), eyeTracker.kill), eyeView, eyeNames), eyeTracker.cross), func(s *Server, b *eyeEntity, m command.Move, _ string) { s.teleportEye(b, m) }), eyeTracker.box)
	boltEntityOps       = withBox(withTeleport(withCross(withView(entityOpsFor(entityDataWriter(boltTagAs), boltTracker.kill), boltView, boltNames), boltTracker.cross), func(s *Server, b *boltEntity, m command.Move, _ string) { s.teleportBolt(b, m) }), boltBoxOf)
	fireworkEntityOps   = withBox(withTeleport(withCross(withOwner(withView(entityOpsFor(entityDataWriter(fireworkTagAs), fireworkTracker.kill), fireworkView, fireworkNames), func(it *fireworkEntity) (int32, uuid.UUID) { return 0, it.ownerUUID }), fireworkTracker.cross), teleportTo(&fireworkTracker)), fireworkTracker.box)
	bobberEntityOps     = withBox(withTeleport(withCross(withOwner(withView(entityOpsFor(entityDataWriter(bobberTagAs), bobberTracker.kill), bobberView, bobberNames), func(it *bobberEntity) (int32, uuid.UUID) { return 0, it.owner }), bobberTracker.cross), teleportTo(&bobberTracker)), bobberTracker.box)
	knotEntityOps       = withBox(withTeleport(withCross(withView(entityOpsFor(entityDataWriter(knotTagAs), knotTracker.kill), knotView, knotNames), knotTracker.cross), teleportTo(&knotTracker)), knotBoxOf)
	paintingEntityOps   = withBox(withTeleport(withCross(withView(entityOpsFor(entityDataWriter(paintingTagAs), paintingTracker.kill), paintingView, paintingNames), paintingTracker.cross), teleportTo(&paintingTracker)), paintingBoxOf)
	frameEntityOps      = withBox(withTeleport(withCross(withView(entityOpsFor(entityDataWriter(frameTagAs), frameTracker.kill), frameView, frameNames), frameTracker.cross), teleportTo(&frameTracker)), frameBoxOf)
	endCrystalEntityOps = withBox(withTeleport(withCross(withView(withRot(withPos(entityOpsFor(entityDataWriter(endCrystalTagAs), (*Server).killEndCrystal), func(c *endCrystalEntity) (x, y, z float64) { return c.crystal.X, c.crystal.Y, c.crystal.Z }), func(c *endCrystalEntity) (yaw, pitch float32) { return c.look.yaw, c.look.pitch }), endCrystalView, endCrystalNames), endCrystalTracker.cross), teleportTo(&endCrystalTracker)), endCrystalTracker.box)
	fixtureEntityOps    = withBox(withTeleport(withCross(withView(withData(withRot(withPos(entityOpsFor(entityDataWriter(fixtureTagAs), fixtureTracker.kill), func(f *fixtureEntity) (x, y, z float64) { return f.x, f.y, f.z }), func(f *fixtureEntity) (yaw, pitch float32) { return f.yaw, f.pitch }), func(f *fixtureEntity) (nbt.Tag, bool) {
		data, ok := f.tag["data"]
		return data, ok
	}), fixtureView, fixtureNames), (*Server).crossFixture), func(s *Server, b *fixtureEntity, m command.Move, _ string) { s.teleportFixture(b, m.Pos) }), fixtureBoxOf)
)

func init() {
	mobEntityOps = withPos(entityOpsFor(mobDataTag, (*Server).killMob), func(ent *mobEntity) (x, y, z float64) {
		m := ent.mob
		x, z = m.X, m.Z
		if v := m.Vehicle; v != nil {
			x, z = v.X, v.Z
		}
		return x, m.Y, z
	})
	mobEntityOps = withRot(mobEntityOps, func(ent *mobEntity) (yaw, pitch float32) { return ent.mob.Yaw, ent.mob.Pitch })
}
