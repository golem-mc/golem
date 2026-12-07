package server

import (
	"github.com/golem-mc/golem/registry"
	"math"
	"slices"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
)

// Cap the cart's reach per tick. Vanilla bases its reach on actual movement.
const cartReachHalf = entity.MinecartHalfWidth + 0.2 + 1.0

const cartPushCell = 4

const standPushRange = 0.2

type cartPushBody struct {
	box   entity.AABB
	x, z  float64
	c     *client
	ent   *mobEntity
	team  string
	rule  entity.CollisionRule
	golem bool

	seated bool

	pushes, pushable bool
	collides         bool

	stand *armorStandEntity
	y     float64

	rootCart *minecartEntity
}

type cartPushWorld struct {
	bodies   []cartPushBody
	grid     entity.BoxGrid
	carts    []*minecartEntity
	reach    []entity.AABB
	gather   []entity.AABB
	cartGrid entity.BoxGrid
	all      entity.AABB
}

type cartPushes struct {
	worlds map[*world.World]*cartPushWorld
	teams  pushTeams
	mobs   []mobPushShare
	stands []standPushShare
	move   cartBodyWorld
}

type pushTeams struct {
	names map[string]string
	rules map[string]entity.CollisionRule
}

func (s *Server) pushTeams() pushTeams {
	var t pushTeams
	if t.names = s.scoreboard.MemberTeams(); t.names != nil {
		t.rules = s.teamCollisionRules()
	}
	return t
}

func (t pushTeams) of(id uuid.UUID) (string, entity.CollisionRule) {
	if t.names == nil {
		return "", entity.CollideAlways
	}
	team := t.names[id.String()]
	return team, t.rules[team]
}

func (t pushTeams) pushable(a, b uuid.UUID) bool {
	aTeam, aRule := t.of(a)
	bTeam, bRule := t.of(b)
	return entity.PushableBy(aTeam, aRule, bTeam, bRule)
}

type mobPushShare struct {
	w      *world.World
	ent    *mobEntity
	dx, dz float64
}

type standPushShare struct {
	ent    *armorStandEntity
	dx, dz float64
}

func (wp *cartPushWorld) near(box entity.AABB, yield func(i int32)) {
	if !box.Crosses(wp.all) {
		return
	}
	wp.cartGrid.QueryPoints(box.Inflate(cartReachHalf), func(i int32) {
		if box.Crosses(wp.reach[i]) {
			yield(i)
		}
	})
}

func (wp *cartPushWorld) inReach(box entity.AABB) bool {
	found := false
	wp.near(box, func(int32) { found = true })
	return found
}

// Snapshot each kind independently before stepping the carts.
func (s *Server) minecartPushInputs(clients []*client, gate entityGate) *cartPushes {
	p := s.cartPushScratch
	if p == nil {
		p = &cartPushes{worlds: make(map[*world.World]*cartPushWorld)}
		s.cartPushScratch = p
	}
	for _, wp := range p.worlds {
		wp.bodies, wp.reach, wp.gather, wp.carts = wp.bodies[:0], wp.reach[:0], wp.gather[:0], wp.carts[:0]
		wp.grid.Reset()
		wp.cartGrid.Reset()
	}
	clear(p.mobs)
	p.mobs = p.mobs[:0]
	clear(p.stands)
	p.stands = p.stands[:0]
	p.teams = pushTeams{}

	add := func(wp *cartPushWorld, b cartPushBody) {
		wp.grid.Add(int32(len(wp.bodies)), b.box)
		wp.bodies = append(wp.bodies, b)
	}
	var live []*world.World
	heldWorlds := make(map[*world.World]bool, 3)
	s.lockTick(&s.minecartsMu)
	for _, it := range s.minecarts {
		m := it.cart
		held, seen := heldWorlds[it.w]
		if !seen {
			held = it.w.AnyEntityTicketed() || len(it.w.ForcedChunks()) > 0
			heldWorlds[it.w] = held
		}
		if m.Dead || !gate.ticksNear(it.w, held, m.X, m.Z) {
			continue
		}
		wp := p.worlds[it.w]
		if wp == nil {
			wp = &cartPushWorld{grid: entity.BoxGrid{Cell: cartPushCell}, cartGrid: entity.BoxGrid{Cell: cartPushCell}}
			p.worlds[it.w] = wp
		}
		ry := 2 + math.Abs(m.VY)
		box := entity.NewAABB(m.X-cartReachHalf, m.Y-ry, m.Z-cartReachHalf, m.X+cartReachHalf, m.Y+entity.MinecartHeight+ry, m.Z+cartReachHalf)
		if len(wp.carts) == 0 {
			live = append(live, it.w)
			wp.all = box
		}
		wp.cartGrid.Add(int32(len(wp.carts)), entity.NewAABB(m.X, m.Y, m.Z, m.X, m.Y, m.Z))
		wp.carts = append(wp.carts, it)
		wp.reach = append(wp.reach, box)
		if gate.ticks(it.w, m.X, m.Z) {
			wp.gather = append(wp.gather, box)
		}
		wp.all = wp.all.Union(box)
		add(wp, cartPushBody{box: entity.NewAABB(m.Box()), collides: true, rootCart: it})
	}
	s.unlockTick(&s.minecartsMu)
	if len(live) == 0 {
		return p
	}
	p.teams = s.pushTeams()
	s.lockTick(&s.boatsMu)
	for _, it := range s.boats {
		wp := p.worlds[it.w]
		if wp == nil || len(wp.carts) == 0 || it.boat.Dead {
			continue
		}
		box := entity.NewAABB(it.boat.Box())
		if wp.inReach(box) {
			add(wp, cartPushBody{box: box, collides: true})
		}
	}
	s.unlockTick(&s.boatsMu)
	s.lockTick(&s.armorStandsMu)
	for _, ent := range s.armorStands {
		wp := p.worlds[ent.w]
		if wp == nil || len(wp.carts) == 0 || ent.stand.Dead {
			continue
		}
		if box := ent.stand.Box(); wp.inReach(box) {
			add(wp, cartPushBody{box: box, x: ent.stand.X, y: ent.stand.Y, z: ent.stand.Z, stand: ent})
		}
	}
	s.unlockTick(&s.armorStandsMu)
	for _, c := range clients {
		if c.player == nil || c.player.GameMode() == protocol.GameModeSpectator || c.player.Vitals().Dead {
			continue
		}
		wp := p.worlds[c.theWorld()]
		if wp == nil || len(wp.carts) == 0 {
			continue
		}
		pos := c.player.Position()
		dims := c.dims(c.player.Appearance().Pose)
		half := dims.Width / 2
		box := entity.NewAABB(pos.X-half, pos.Y, pos.Z-half, pos.X+half, pos.Y+dims.Height, pos.Z+half)
		if !wp.inReach(box) {
			continue
		}
		team := p.teams.names[c.player.Name]
		add(wp, cartPushBody{box: box, x: pos.X, z: pos.Z, c: c, team: team, rule: p.teams.rules[team],
			pushes: true, pushable: true, collides: true, rootCart: c.minecart.Load()})
	}
	s.lockTick(&s.mobsMu)
	for _, w := range live {
		wp := p.worlds[w]
		h := s.herdOf(w)
		for i := range wp.bodies {
			b := &wp.bodies[i]
			if b.c != nil {
				if mount := b.c.mount.Load(); mount != nil {
					if root := h.book[mount.mob.RootVehicle()]; root != nil {
						b.rootCart = root.cart
					}
				}
			}
		}
		h.mobsNearBoxes(wp.gather, func(m *entity.Mob) bool {
			if m.Dead {
				return true
			}
			box := entity.NewAABB(m.BlastBox())
			if !wp.inReach(box) {
				return true
			}
			ent := h.record(m)
			if ent == nil {
				return true
			}
			var rootCart *minecartEntity
			if root := h.book[m.RootVehicle()]; root != nil {
				rootCart = root.cart
			}
			pushable := m.Pushable()
			add(wp, cartPushBody{box: box, x: m.X, z: m.Z, ent: ent, team: m.Team, rule: m.TeamCollision,
				golem: m.Type == entity.TypeIronGolem, seated: ent.seated(), pushes: m.PushesCarts(), pushable: pushable,
				collides: pushable || m.CollidesWithAny(), rootCart: rootCart})
			return true
		})
	}
	s.unlockTick(&s.mobsMu)
	return p
}

// Supply colliders without taking another entity lock.
type cartBodyWorld struct {
	*world.World
	bodies *cartPushWorld
	cart   *minecartEntity
}

func (w cartBodyWorld) BodyBoxes(box entity.AABB) []entity.AABB {
	var boxes []entity.AABB
	w.bodies.grid.Query(box, func(i int32) {
		b := &w.bodies.bodies[i]
		if b.collides && b.rootCart != w.cart && !w.cart.carries(b) && box.Crosses(b.box) {
			boxes = append(boxes, b.box)
		}
	})
	return boxes
}

func (p *cartPushes) bodyWorld(it *minecartEntity) entity.World {
	if wp := p.worlds[it.w]; wp != nil && len(wp.bodies) > 1 {
		p.move = cartBodyWorld{World: it.w, bodies: wp, cart: it}
		return &p.move
	}
	return it.w
}

func (it *minecartEntity) carries(b *cartPushBody) bool {
	if b.c != nil {
		return slices.Contains(it.passengers, b.c)
	}
	return slices.Contains(it.mobs, b.ent)
}

func (p *cartPushes) pushedByBodies(it *minecartEntity) {
	wp := p.worlds[it.w]
	if wp == nil || len(wp.bodies) == 0 {
		return
	}
	cart := it.cart
	team, rule := p.teams.of(it.uuid)
	box := entity.NewAABB(cart.Box())
	wp.grid.Query(box, func(i int32) {
		b := &wp.bodies[i]
		if b.stand != nil {
			dx, dy, dz := b.x-cart.X, b.y-cart.Y, b.z-cart.Z
			if it.kind == registry.EntityTypeMinecart && box.Crosses(b.box) && dx*dx+dy*dy+dz*dz <= standPushRange {
				bx, bz := cart.PushFrom(b.x, b.z, nil)
				p.stands = append(p.stands, standPushShare{ent: b.stand, dx: bx, dz: bz})
			}
			return
		}
		if !b.pushes || !box.Crosses(b.box) || it.carries(b) || !entity.PushableBy(b.team, b.rule, team, rule) {
			return
		}
		if bx, bz := cart.PushFrom(b.x, b.z, nil); b.ent != nil {
			p.mobs = append(p.mobs, mobPushShare{w: it.w, ent: b.ent, dx: bx, dz: bz})
		}
	})
}

func (p *cartPushes) pushOut(it *minecartEntity) {
	wp := p.worlds[it.w]
	if wp == nil {
		return
	}
	cart := it.cart
	team, rule := p.teams.of(it.uuid)
	sweep := cart.CartPushBox()
	shoves := it.kind == registry.EntityTypeMinecart && cart.Moving()
	if shoves && len(wp.bodies) > 0 {
		ridden := len(it.passengers) > 0 || len(it.mobs) > 0
		wp.grid.Query(sweep, func(i int32) {
			b := &wp.bodies[i]
			if !b.pushable || !sweep.Crosses(b.box) || it.carries(b) || !entity.PushableBy(team, rule, b.team, b.rule) {
				return
			}
			if b.ent != nil && !b.golem && !ridden && !b.seated {
				return
			}
			if bx, bz := cart.ShovedBy(b.x, b.z, !ridden); b.ent != nil {
				p.mobs = append(p.mobs, mobPushShare{w: it.w, ent: b.ent, dx: bx, dz: bz})
			}
		})
	}
	if len(wp.carts) < 2 {
		return
	}
	wp.near(sweep, func(i int32) {
		o := wp.carts[i]
		if o == it || o.w != it.w || o.cart.Dead || !sweep.Crosses(entity.NewAABB(o.cart.Box())) {
			return
		}
		if shoves {
			if oTeam, oRule := p.teams.of(o.uuid); !entity.PushableBy(team, rule, oTeam, oRule) {
				return
			}
		}
		o.cart.PushFrom(cart.X, cart.Z, cart)
	})
}

func (s *Server) applyMobShares(shares []mobPushShare) {
	if len(shares) == 0 {
		return
	}
	s.lockTick(&s.mobsMu)
	for _, sh := range shares {
		if s.herdOf(sh.w).book[sh.ent.mob] != sh.ent || sh.ent.mob.Dead {
			continue
		}
		sh.ent.mob.VX += sh.dx
		sh.ent.mob.VZ += sh.dz
	}
	s.unlockTick(&s.mobsMu)
}

func (s *Server) applyStandShares(shares []standPushShare) {
	if len(shares) == 0 {
		return
	}
	s.lockTick(&s.armorStandsMu)
	for _, sh := range shares {
		if sh.ent.stand.Dead {
			continue
		}
		sh.ent.stand.VX += sh.dx
		sh.ent.stand.VZ += sh.dz
	}
	s.unlockTick(&s.armorStandsMu)
}
