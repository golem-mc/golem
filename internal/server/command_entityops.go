package server

import (
	"sync"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/nbt"
)

type entityOps struct {
	tag  func(any) nbt.CompoundTag
	kill func(*Server, any)

	pos func(any) (x, y, z float64)

	rot func(any) (yaw, pitch float32)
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

func (e *entitySnapshot) bind(mu *sync.Mutex, tags *nbt.StringSet, ops *entityOps) {
	e.mu, e.liveTags, e.ops = mu, tags, ops
	e.tags = tags.Values()
}

var (
	mobEntityOps        entityOps
	itemEntityOps       = withRot(withPos(entityOpsFor(entityDataWriter(itemTagAs), itemTracker.kill), func(it *itemEntity) (x, y, z float64) { return it.item.X, it.item.Y - entity.ItemHalfSize, it.item.Z }), func(it *itemEntity) (yaw, pitch float32) { return it.look.yaw, it.look.pitch })
	orbEntityOps        = entityOpsFor(entityDataWriter(orbTagAs), orbTracker.kill)
	arrowEntityOps      = entityOpsFor(entityDataWriter(arrowTagAs), arrowTracker.kill)
	thrownEntityOps     = entityOpsFor(entityDataWriter(thrownTagAs), thrownTracker.kill)
	tntEntityOps        = entityOpsFor(entityDataWriter(tntTagAs), tntTracker.kill)
	boatEntityOps       = entityOpsFor(boatDataTag, (*Server).killBoat)
	minecartEntityOps   = entityOpsFor(minecartDataTag, (*Server).killMinecart)
	fallingEntityOps    = entityOpsFor(entityDataWriter(fallingTagAs), fallingTracker.kill)
	armorStandEntityOps = withRot(withPos(entityOpsFor(armorStandDataTag, standTracker.kill), func(a *armorStandEntity) (x, y, z float64) { return a.stand.X, a.stand.Y, a.stand.Z }), func(a *armorStandEntity) (yaw, pitch float32) { return a.stand.Yaw, a.look.pitch })
	mannequinEntityOps  = withRot(withPos(entityOpsFor(entityDataWriter(mannequinTagAs), (*Server).killMannequin), func(m *mannequinEntity) (x, y, z float64) { return m.mannequin.X, m.mannequin.Y, m.mannequin.Z }), func(m *mannequinEntity) (yaw, pitch float32) { return m.mannequin.Yaw, m.mannequin.Pitch })
	cloudEntityOps      = entityOpsFor(entityDataWriter(cloudTagAs), cloudTracker.kill)
	fangsEntityOps      = entityOpsFor(entityDataWriter(fangsTagAs), fangsTracker.kill)
	eyeEntityOps        = entityOpsFor(entityDataWriter(eyeTagAs), eyeTracker.kill)
	boltEntityOps       = entityOpsFor(entityDataWriter(boltTagAs), boltTracker.kill)
	fireworkEntityOps   = entityOpsFor(entityDataWriter(fireworkTagAs), fireworkTracker.kill)
	bobberEntityOps     = entityOpsFor(entityDataWriter(bobberTagAs), bobberTracker.kill)
	knotEntityOps       = entityOpsFor(entityDataWriter(knotTagAs), knotTracker.kill)
	paintingEntityOps   = entityOpsFor(entityDataWriter(paintingTagAs), paintingTracker.kill)
	frameEntityOps      = entityOpsFor(entityDataWriter(frameTagAs), frameTracker.kill)
	endCrystalEntityOps = withRot(withPos(entityOpsFor(entityDataWriter(endCrystalTagAs), (*Server).killEndCrystal), func(c *endCrystalEntity) (x, y, z float64) { return c.crystal.X, c.crystal.Y, c.crystal.Z }), func(c *endCrystalEntity) (yaw, pitch float32) { return c.look.yaw, c.look.pitch })
	fixtureEntityOps    = withRot(withPos(entityOpsFor(entityDataWriter(fixtureTagAs), fixtureTracker.kill), func(f *fixtureEntity) (x, y, z float64) { return f.x, f.y, f.z }), func(f *fixtureEntity) (yaw, pitch float32) { return f.yaw, f.pitch })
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
