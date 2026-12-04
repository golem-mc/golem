package server

import (
	"math"

	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
)

type boatPusher struct {
	x, minY, z float64
	team       string
	rule       entity.CollisionRule

	pushes, takes bool
}

const boatHullCell = 4

// The shove reach bound can miss pushes when more than nineteen hulls push one.
const boatStepSlack = 1.0

// The caller holds the boat lock.
func (wb *boatWorldBodies) fileHulls(w *world.World) {
	for i, it := range wb.hulls {
		b := it.boat
		if b.Dead || it.w != w {
			continue
		}
		wb.hullGrid.Add(int32(i), entity.NewAABB(b.X, b.Y, b.Z, b.X, b.Y, b.Z))
		wb.hullSlack = max(wb.hullSlack, math.Abs(b.VX), math.Abs(b.VZ))
	}
}

func (it *boatEntity) holds(m *mobEntity, c *client) bool {
	for _, p := range it.passengers {
		if m != nil && p.ent == m || c != nil && p.c == c {
			return true
		}
	}
	return false
}

func (fx *boatEffects) push(it *boatEntity, wb *boatWorldBodies, teams pushTeams) {
	if wb == nil {
		return
	}
	b := it.boat
	team, rule := teams.of(it.uuid)
	free := len(it.passengers) == 0
	box := entity.NewAABB(b.Box())
	const grow = float64(float32(0.2))
	sweep := entity.NewAABB(b.X-entity.BoatHalfWidth-grow, b.Y+0.01, b.Z-entity.BoatHalfWidth-grow,
		b.X+entity.BoatHalfWidth+grow, b.Y+entity.BoatHeight-0.01, b.Z+entity.BoatHalfWidth+grow)
	if len(wb.boxes) > 0 {
		fx.pushBodies(it, wb, team, rule, free, box, sweep)
	}
	top := b.Y + entity.BoatHeight - 0.01
	wb.hullGrid.QueryPoints(sweep.Inflate(entity.BoatHalfWidth+wb.hullSlack+boatStepSlack), func(i int32) {
		const reach = 2*entity.BoatHalfWidth + grow
		o := wb.hulls[i]
		ob := o.boat
		if o == it || ob.Dead || ob.Y >= top || ob.Y+entity.BoatHeight <= b.Y+0.01 ||
			math.Abs(ob.X-b.X) >= reach || math.Abs(ob.Z-b.Z) >= reach {
			return
		}
		if oTeam, oRule := teams.of(o.uuid); !entity.PushableBy(team, rule, oTeam, oRule) {
			return
		}
		px, pz := entity.PushApart(b.X, b.Z, ob.X, ob.Z)
		if free {
			b.Push(-px, 0, -pz)
		}
		if len(o.passengers) == 0 {
			ob.Push(px, 0, pz)
		}
	})
}

func (fx *boatEffects) pushBodies(it *boatEntity, wb *boatWorldBodies, team string, rule entity.CollisionRule, free bool, box, sweep entity.AABB) {
	b := it.boat
	wb.grid.Query(sweep, func(i int32) {
		body, p := wb.boxes[i], &wb.pushers[i]
		if p.minY > b.Y || it.holds(wb.mobs[i], wb.clients[i]) {
			return
		}
		n := 0.0
		if body.Crosses(sweep) && entity.PushableBy(team, rule, p.team, p.rule) {
			n++
		}
		if p.pushes && body.Crosses(box) && entity.PushableBy(p.team, p.rule, team, rule) {
			n++
		}
		if n == 0 {
			return
		}
		px, pz := entity.PushApart(b.X, b.Z, p.x, p.z)
		if free {
			b.Push(-px*n, 0, -pz*n)
		}
		if m := wb.mobs[i]; m != nil && p.takes {
			fx.mobShares = append(fx.mobShares, mobPushShare{w: it.w, ent: m, dx: px * n, dz: pz * n})
		}
	})
}
