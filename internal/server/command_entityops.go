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

	view   func(*Server, any) snapView
	origin func(*Server, any) command.Entity
}

func withView[E any](ops entityOps, view func(*Server, E) snapView) entityOps {
	ops.view = func(s *Server, ref any) snapView { return view(s, ref.(E)) }
	return ops
}

func withOwner[E any](ops entityOps, owner func(E) (int32, uuid.UUID)) entityOps {
	view := ops.view
	ops.origin = func(s *Server, ref any) command.Entity {
		v := view(s, ref)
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
func withRot[E any](ops entityOps, rot func(E) (yaw, pitch float32)) entityOps {
	ops.rot = func(ref any) (float32, float32) { return rot(ref.(E)) }
	return ops
}

func withPos[E any](ops entityOps, pos func(E) (x, y, z float64)) entityOps {
	ops.pos = func(ref any) (float64, float64, float64) { return pos(ref.(E)) }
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
	mobEntityOps        entityOps
	itemEntityOps       = withOwner(withView(withRot(withPos(entityOpsFor(entityDataWriter(itemTagAs), (*Server).killItem), func(it *itemEntity) (x, y, z float64) { return it.item.X, it.item.Y - entity.ItemHalfSize, it.item.Z }), func(it *itemEntity) (yaw, pitch float32) { return it.look.yaw, it.look.pitch }), itemView), func(it *itemEntity) (int32, uuid.UUID) { return 0, it.thrower })
	orbEntityOps        = withView(entityOpsFor(entityDataWriter(orbTagAs), (*Server).killOrb), orbView)
	arrowEntityOps      = withOwner(withView(entityOpsFor(entityDataWriter(arrowTagAs), (*Server).killArrow), arrowView), func(it *arrowEntity) (int32, uuid.UUID) { return it.arrow.OwnerID, uuid.Nil })
	thrownEntityOps     = withOwner(withView(entityOpsFor(entityDataWriter(thrownTagAs), (*Server).killThrown), thrownView), func(it *thrownEntity) (int32, uuid.UUID) { return it.throwable.OwnerID, uuid.Nil })
	tntEntityOps        = withOwner(withView(entityOpsFor(entityDataWriter(tntTagAs), (*Server).killTNT), tntView), func(it *tntEntity) (int32, uuid.UUID) { return it.tnt.OwnerID, uuid.Nil })
	boatEntityOps       = withView(entityOpsFor(boatDataTag, (*Server).killBoat), boatView)
	minecartEntityOps   = withView(entityOpsFor(minecartDataTag, (*Server).killMinecart), minecartView)
	fallingEntityOps    = withView(entityOpsFor(entityDataWriter(fallingTagAs), (*Server).killFallingBlock), fallingView)
	armorStandEntityOps = withView(withRot(withPos(entityOpsFor(armorStandDataTag, (*Server).killArmorStand), func(a *armorStandEntity) (x, y, z float64) { return a.stand.X, a.stand.Y, a.stand.Z }), func(a *armorStandEntity) (yaw, pitch float32) { return a.stand.Yaw, a.look.pitch }), armorStandView)
	mannequinEntityOps  = withView(withRot(withPos(entityOpsFor(entityDataWriter(mannequinTagAs), (*Server).killMannequin), func(m *mannequinEntity) (x, y, z float64) { return m.mannequin.X, m.mannequin.Y, m.mannequin.Z }), func(m *mannequinEntity) (yaw, pitch float32) { return m.mannequin.Yaw, m.mannequin.Pitch }), mannequinView)
	cloudEntityOps      = withOwner(withView(entityOpsFor(entityDataWriter(cloudTagAs), (*Server).killCloud), cloudView), func(it *cloudEntity) (int32, uuid.UUID) { return 0, it.ownerUUID })
	fangsEntityOps      = withView(entityOpsFor(entityDataWriter(fangsTagAs), (*Server).killFangs), fangsView)
	eyeEntityOps        = withView(entityOpsFor(entityDataWriter(eyeTagAs), (*Server).killEye), eyeView)
	boltEntityOps       = withView(entityOpsFor(entityDataWriter(boltTagAs), (*Server).killBolt), boltView)
	fireworkEntityOps   = withOwner(withView(entityOpsFor(entityDataWriter(fireworkTagAs), (*Server).killFirework), fireworkView), func(it *fireworkEntity) (int32, uuid.UUID) { return 0, it.ownerUUID })
	bobberEntityOps     = withOwner(withView(entityOpsFor(entityDataWriter(bobberTagAs), (*Server).killBobber), bobberView), func(it *bobberEntity) (int32, uuid.UUID) { return 0, it.owner })
	knotEntityOps       = withView(entityOpsFor(entityDataWriter(knotTagAs), (*Server).killKnot), knotView)
	paintingEntityOps   = withView(entityOpsFor(entityDataWriter(paintingTagAs), (*Server).killPainting), paintingView)
	frameEntityOps      = withView(entityOpsFor(entityDataWriter(frameTagAs), (*Server).killFrame), frameView)
	endCrystalEntityOps = withView(withRot(withPos(entityOpsFor(entityDataWriter(endCrystalTagAs), (*Server).killEndCrystal), func(c *endCrystalEntity) (x, y, z float64) { return c.crystal.X, c.crystal.Y, c.crystal.Z }), func(c *endCrystalEntity) (yaw, pitch float32) { return c.look.yaw, c.look.pitch }), endCrystalView)
	fixtureEntityOps    = withView(withRot(withPos(entityOpsFor(entityDataWriter(fixtureTagAs), (*Server).killFixture), func(f *fixtureEntity) (x, y, z float64) { return f.x, f.y, f.z }), func(f *fixtureEntity) (yaw, pitch float32) { return f.yaw, f.pitch }), fixtureView)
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
