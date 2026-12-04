package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	copperStateIdle = iota
	copperStateGettingItem
	copperStateGettingNoItem
	copperStateDroppingItem
	copperStateDroppingNoItem
)

const (
	transportSearchXZ       = 32
	transportSearchY        = 8
	transportInteractTicks  = 60
	transportStackMax       = 16
	transportMemoryTicks    = 6000
	transportVisitedMax     = 10
	transportUnreachableMax = 50
	transportCooldownTicks  = 140
	transportOpenTick       = 1
	transportSoundTick      = 9
)

const priorityTransport = 2

type ChestAccess interface {
	ChestsIn(x0, y0, z0, x1, y1, z1 int32, into [][3]int32) [][3]int32
	ChestBlocked(x, y, z int32) bool
	ChestLocked(x, y, z int32) bool
	ChestInUse(x, y, z int32) bool
	ChestPartner(x, y, z int32) (cell [3]int32, ok bool)
	ChestEmpty(x, y, z int32) (empty, ok bool)
	ChestHolds(x, y, z int32, item protocol.ItemStack) bool
	ChestTake(x, y, z int32) protocol.ItemStack
	ChestPut(x, y, z int32, held protocol.ItemStack) protocol.ItemStack
}

type transportPhase uint8

const (
	transportTravelling transportPhase = iota
	transportQueuing
	transportInteracting
)

type transportAction uint8

const (
	transportNone transportAction = iota
	transportPickup
	transportPickupNothing
	transportPlace
	transportPlaceNothing
)

type copperTransport struct {
	m                              *Mob
	phase                          transportPhase
	action                         transportAction
	target                         Waypoint
	has                            bool
	ticks                          int
	pathed                         bool
	pathEnd                        Waypoint
	visited, unreachable           map[Waypoint]struct{}
	visitedUntil, unreachableUntil int64
}

func (g *copperTransport) Priority() int    { return priorityTransport }
func (g *copperTransport) Flags() GoalFlags { return GoalMove }

func (g *copperTransport) CanStart(*tickView) bool { return g.canRun() }

func (g *copperTransport) ShouldContinue(*tickView) bool { return g.canRun() }

func (g *copperTransport) canRun() bool {
	m := g.m
	return m.copper.cooldown == 0 && m.Chests != nil && !m.panicking() && m.LeashHolderID == 0
}

func (g *copperTransport) Start(*tickView) {}

func (g *copperTransport) Stop(t *tickView) { g.onStartTravelling(t) }

func (g *copperTransport) RequiresEveryTick() bool { return true }

func (g *copperTransport) Tick(t *tickView) {
	updated := g.updateInvalidTarget(t)
	if !g.has {
		g.onStartTravelling(t)
		return
	}
	if updated {
		return
	}
	if g.phase == transportQueuing && !g.otherInteracting(t) {
		g.phase = transportTravelling
		g.walkTowardsTarget(t)
	}
	if g.phase == transportTravelling {
		g.travel(t)
	}
	if g.phase == transportInteracting {
		g.reached(t)
	}
}

func (g *copperTransport) picking() bool { return g.m.MainHand.Empty() }

func (g *copperTransport) wantedBlock(t *tickView, c Waypoint) bool {
	b := registry.BlockOf(t.w.BlockAt(c.X, c.Y, c.Z))
	if g.picking() {
		return b.InTag(registry.TagIDCopperChests)
	}
	return b == registry.BlockChest || b == registry.BlockTrappedChest
}

func (g *copperTransport) updateInvalidTarget(t *tickView) bool {
	if g.hasValidTarget(t) {
		return false
	}
	g.stopTargeting()
	if c, ok := g.findTarget(t); ok {
		g.target, g.has = c, true
		g.onStartTravelling(t)
		g.markVisited(c)
		return true
	}
	g.enterCooldown()
	return true
}

func (g *copperTransport) hasValidTarget(t *tickView) bool {
	if !g.has || !g.wantedBlock(t, g.target) {
		return false
	}
	c := g.target
	if _, exists := g.m.Chests.ChestEmpty(c.X, c.Y, c.Z); !exists || g.m.Chests.ChestBlocked(c.X, c.Y, c.Z) {
		return false
	}
	if g.phase != transportTravelling || g.validTravellingPath(t) {
		return true
	}
	g.markUnreachable(c)
	return false
}

func (g *copperTransport) validTravellingPath(t *tickView) bool {
	m := g.m
	fx, fy, fz := m.X, m.Y, m.Z
	if g.pathed {
		end := g.pathEnd
		fx, fy, fz = float64(end.X)+0.5, float64(end.Y), float64(end.Z)+0.5
	}
	fy += m.height() / 2
	canReach := g.within(t, g.interactionRange(), g.target, fx, fy, fz)
	return (!g.pathed && !canReach) || (canReach && g.seesTargetSide(t, fx, fy, fz))
}

func (g *copperTransport) seesTargetSide(t *tickView, fx, fy, fz float64) bool {
	c := g.target
	for _, d := range [...][3]float64{{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}} {
		tx, ty, tz := float64(c.X)+0.5+d[0]*0.5, float64(c.Y)+0.5+d[1]*0.5, float64(c.Z)+0.5+d[2]*0.5
		if x, y, z, ok := world.ClipCollider(t.w, fx, fy, fz, tx-fx, ty-fy, tz-fz); ok && x == c.X && y == c.Y && z == c.Z {
			return true
		}
	}
	return false
}

func (g *copperTransport) interactionRange() float64 {
	if g.pathed && g.m.navDone() {
		return 1.0
	}
	return 0.5
}

func (g *copperTransport) within(t *tickView, dist float64, c Waypoint, cx, cy, cz float64) bool {
	boxes := world.CollisionBoxes(t.w.BlockAt(c.X, c.Y, c.Z))
	if len(boxes) == 0 {
		return false
	}
	b := boxes[0]
	for _, o := range boxes[1:] {
		b.MinX, b.MinY, b.MinZ = min(b.MinX, o.MinX), min(b.MinY, o.MinY), min(b.MinZ, o.MinZ)
		b.MaxX, b.MaxY, b.MaxZ = max(b.MaxX, o.MaxX), max(b.MaxY, o.MaxY), max(b.MaxZ, o.MaxZ)
	}
	hw, hh := g.m.width()/2, g.m.height()/2
	x, y, z := float64(c.X), float64(c.Y), float64(c.Z)
	return x+b.MinX-dist < cx+hw && x+b.MaxX+dist > cx-hw &&
		y+b.MinY-0.5 < cy+hh && y+b.MaxY+0.5 > cy-hh &&
		z+b.MinZ-dist < cz+hw && z+b.MaxZ+dist > cz-hw
}

func (g *copperTransport) centre() (x, y, z float64) {
	return g.m.X, g.m.Y + g.m.height()/2, g.m.Z
}

func (g *copperTransport) findTarget(t *tickView) (Waypoint, bool) {
	m := g.m
	c := m.cell()
	rx, ry := int32(transportSearchXZ), int32(transportSearchY)
	cells := m.Chests.ChestsIn(c.X-rx, c.Y-ry, c.Z-rx, c.X+rx, c.Y+ry, c.Z+rx, nil)
	best, bestDist := Waypoint{}, math.MaxFloat64
	for _, cell := range cells {
		p := Waypoint{cell[0], cell[1], cell[2]}
		dx, dy, dz := float64(p.X)+0.5-m.X, float64(p.Y)+0.5-m.Y, float64(p.Z)+0.5-m.Z
		d := dx*dx + dy*dy + dz*dz
		if d >= bestDist || !g.wantedBlock(t, p) || g.seen(p) || g.blocked(p) ||
			m.Chests.ChestLocked(p.X, p.Y, p.Z) {
			continue
		}
		best, bestDist = p, d
	}
	return best, bestDist != math.MaxFloat64
}

func (g *copperTransport) blocked(p Waypoint) bool {
	if g.m.Chests.ChestBlocked(p.X, p.Y, p.Z) {
		return true
	}
	other, ok := g.m.Chests.ChestPartner(p.X, p.Y, p.Z)
	return ok && g.m.Chests.ChestBlocked(other[0], other[1], other[2])
}

func (g *copperTransport) seen(p Waypoint) bool {
	if g.listed(p) {
		return true
	}
	if other, ok := g.m.Chests.ChestPartner(p.X, p.Y, p.Z); ok {
		return g.listed(Waypoint{other[0], other[1], other[2]})
	}
	return false
}

func (g *copperTransport) listed(p Waypoint) bool {
	now := g.m.GameTime
	if _, ok := g.visited[p]; ok && now < g.visitedUntil {
		return true
	}
	_, ok := g.unreachable[p]
	return ok && now < g.unreachableUntil
}

func (g *copperTransport) markVisited(p Waypoint) {
	g.expire()
	if len(g.visited) >= transportVisitedMax {
		if _, again := g.visited[p]; !again {
			g.enterCooldown()
			return
		}
	}
	if g.visited == nil {
		g.visited = map[Waypoint]struct{}{}
	}
	g.visited[p] = struct{}{}
	g.visitedUntil = g.m.GameTime + transportMemoryTicks
}

func (g *copperTransport) markUnreachable(p Waypoint) {
	g.expire()
	delete(g.visited, p)
	if len(g.unreachable) >= transportUnreachableMax {
		if _, again := g.unreachable[p]; !again {
			g.enterCooldown()
			return
		}
	}
	if g.unreachable == nil {
		g.unreachable = map[Waypoint]struct{}{}
	}
	g.unreachable[p] = struct{}{}
	g.visitedUntil = g.m.GameTime + transportMemoryTicks
	g.unreachableUntil = g.visitedUntil
}

func (g *copperTransport) expire() {
	if g.m.GameTime >= g.visitedUntil {
		clear(g.visited)
	}
	if g.m.GameTime >= g.unreachableUntil {
		clear(g.unreachable)
	}
}

func (g *copperTransport) clearMemories() {
	clear(g.visited)
	clear(g.unreachable)
}

func (g *copperTransport) stopTargeting() {
	g.ticks = 0
	g.has = false
	g.pathed = false
	g.pathEnd = Waypoint{}
	g.m.stopSeeking()
}

func (g *copperTransport) enterCooldown() {
	g.stopTargeting()
	g.m.copper.cooldown = transportCooldownTicks
	g.clearMemories()
}

func (g *copperTransport) onStartTravelling(t *tickView) {
	g.m.copperCloseChest(t)
	g.m.SetMetadataCopperState(copperStateIdle)
	g.phase = transportTravelling
	g.action = transportNone
	g.ticks = 0
}

func (g *copperTransport) walkTowardsTarget(t *tickView) {
	c := g.target
	if !g.m.seekTo(t.w, float64(c.X)+0.5, float64(c.Y), float64(c.Z)+0.5, 1.0, navReach) {
		return
	}
	g.pathed = true
	if path := g.m.navOf().nav.path; len(path) > 0 {
		g.pathEnd = path[len(path)-1]
	} else {
		g.pathEnd = g.m.cell()
	}
}

func (g *copperTransport) otherInteracting(*tickView) bool {
	c := g.target
	return g.m.Chests.ChestInUse(c.X, c.Y, c.Z)
}

func (g *copperTransport) travel(t *tickView) {
	x, y, z := g.centre()
	switch {
	case g.within(t, 3.0, g.target, x, y, z) && g.otherInteracting(t):
		g.m.stopSeeking()
		g.m.walk.speed = 0
		g.phase = transportQueuing
	case g.within(t, g.interactionRange(), g.target, x, y, z):
		g.startInteraction(t)
	default:
		g.walkTowardsTarget(t)
	}
}

func (g *copperTransport) startInteraction(t *tickView) {
	c := g.target
	empty, _ := g.m.Chests.ChestEmpty(c.X, c.Y, c.Z)
	switch {
	case g.picking() && !empty:
		g.action = transportPickup
	case g.picking():
		g.action = transportPickupNothing
	case empty || g.m.Chests.ChestHolds(c.X, c.Y, c.Z, g.m.MainHand):
		g.action = transportPlace
	default:
		g.action = transportPlaceNothing
	}
	g.phase = transportInteracting
}

func (g *copperTransport) reached(t *tickView) {
	m := g.m
	x, y, z := g.centre()
	if !g.within(t, 2.0, g.target, x, y, z) {
		g.onStartTravelling(t)
		return
	}
	g.ticks++
	c := g.target
	m.stopSeeking()
	m.walk.speed = 0
	m.VX, m.VZ = 0, 0
	m.lookAtPoint(float64(c.X)+0.5, float64(c.Y)+0.5, float64(c.Z)+0.5)
	g.interact(t)
	if g.ticks < transportInteractTicks {
		return
	}
	g.finish(t)
	g.onStartTravelling(t)
}

var copperActions = [...]struct {
	state int
	sound registry.Sound
}{
	transportPickup:        {copperStateGettingItem, registry.SoundEntityCopperGolemNoItemGet},
	transportPickupNothing: {copperStateGettingNoItem, registry.SoundEntityCopperGolemNoItemNoGet},
	transportPlace:         {copperStateDroppingItem, registry.SoundEntityCopperGolemItemDrop},
	transportPlaceNothing:  {copperStateDroppingNoItem, registry.SoundEntityCopperGolemItemNoDrop},
}

func (g *copperTransport) interact(t *tickView) {
	if g.action == transportNone {
		return
	}
	m := g.m
	a := copperActions[g.action]
	switch g.ticks {
	case transportOpenTick:
		m.copperOpenChest(t, g.target)
		m.SetMetadataCopperState(a.state)
	case transportSoundTick:
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: a.sound, Volume: 1, Pitch: 1})
	case transportInteractTicks:
		m.copperCloseChest(t)
	}
}

func (g *copperTransport) finish(t *tickView) {
	m := g.m
	c := g.target
	chests := m.Chests
	empty, _ := chests.ChestEmpty(c.X, c.Y, c.Z)
	if g.picking() {
		if empty {
			g.stopTargeting()
			return
		}
		m.SetEquipment(protocol.EquipMainHand, chests.ChestTake(c.X, c.Y, c.Z))
		if !m.MainHand.Empty() {
			copperChestChanged(t, m, c)
		}
		m.DropChances[0] = 2
		g.stopTargeting()
		g.clearMemories()
		return
	}
	if !empty && !chests.ChestHolds(c.X, c.Y, c.Z, m.MainHand) {
		g.stopTargeting()
		return
	}
	held := m.MainHand
	m.SetEquipment(protocol.EquipMainHand, chests.ChestPut(c.X, c.Y, c.Z, held))
	if m.MainHand.Count != held.Count {
		copperChestChanged(t, m, c)
	}
	g.stopTargeting()
	if m.MainHand.Empty() {
		g.clearMemories()
	}
}

func (m *Mob) copperOpenChest(t *tickView, c Waypoint) {
	m.copper.opened, m.copper.openedAt = true, c
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobChestOpened, X: float64(c.X), Y: float64(c.Y), Z: float64(c.Z)})
}

func copperChestChanged(t *tickView, m *Mob, c Waypoint) {
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobChestChanged, X: float64(c.X), Y: float64(c.Y), Z: float64(c.Z)})
}

func (m *Mob) copperCloseChest(t *tickView) {
	if !m.copper.opened {
		return
	}
	m.copper.opened = false
	c := m.copper.openedAt
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobChestClosed, X: float64(c.X), Y: float64(c.Y), Z: float64(c.Z)})
}

func (m *Mob) CopperState() int { return m.copper.state }
