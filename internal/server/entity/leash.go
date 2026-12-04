package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
)

type LeashHolder struct {
	EntityID      int32
	X, Y, Z       float64
	Width, Height float64
	Yaw           float32
	Movement      player.Velocity
	Quad          bool
	Present       bool
	// A present holder in another dimension keeps the lead without pulling.
	SameLevel    bool
	Knot         bool
	Trader       bool
	DespawnDelay int32
}

// LeashSnapDistance is the box-centre distance at which a lead snaps;
// LeashElasticDistance the elastic reach, shortened by both widths before
// the pull.
// vanilla: Leashable.LEASH_TOO_FAR_DIST, Leashable.LEASH_ELASTIC_DIST
const (
	LeashSnapDistance    = 12.0
	LeashElasticDistance = 6.0
)

// LeashDistances is the kind's elastic reach and snap distance.
// vanilla: HappyGhast.leashElasticDistance, HappyGhast.leashSnapDistance
func LeashDistances(t MobType) (elastic, snap float64) {
	if t == TypeHappyGhast {
		return 10, 16
	}
	return LeashElasticDistance, LeashSnapDistance
}

// LeashRestoreTicks is how long a lead carried across dimensions or read
// from a save waits for its holder before dropping.
// vanilla: Leashable.restoreLeashFromSave
const LeashRestoreTicks = 100

func (m *Mob) CarryLeashAcross(holderID int32) {
	m.LeashHolderID = holderID
	m.leashMomentum = 0
	m.leashDelayed = true
	m.leashDelayedTicks = 0
}

func (m *Mob) RemoveLeash() int32 {
	holder := m.LeashHolderID
	if holder == 0 {
		return 0
	}
	m.LeashHolderID = 0
	m.leashMomentum = 0
	m.home = homeState{}
	return holder
}

// Leashable is Mob.canBeLeashed: false for Enemy kinds, the fish, the tadpole,
// the bat, the turtle, the panda, the villager and the wandering trader.
// vanilla: AbstractVillager.canBeLeashed, Panda.canBeLeashed, WaterAnimal.canBeLeashed, AmbientCreature.canBeLeashed
func Leashable(t MobType) bool {
	return (!Enemy(t) || IsHoglinKind(t)) && !FishKind(t) && t != TypeTadpole && t != TypeBat && t != TypeTurtle && t != TypePanda && t != TypeVillager && t != TypeWanderingTrader
}

// CanBeLeashed is the per-mob Mob.canBeLeashed: the kind is leashable and
// neither an angry wolf, a mob-controlled camel husk nor an angry, targeting or
// ridden nautilus.
// vanilla: Mob.canBeLeashed, CamelHusk.canBeLeashed, Wolf.canBeLeashed
func CanBeLeashed(m *Mob) bool {
	if !Leashable(m.Type) || m.MobControlled() || m.Type == TypeWolf && m.Angry() {
		return false
	}
	return !IsNautilus(m.Type) || m.nautilus.angerUntil <= m.Age && m.TargetID == 0 &&
		(m.Type != TypeZombieNautilus || len(m.Passengers) == 0)
}

// LeashableBy reports whether the holder may hold this mob's lead: the mob can
// be leashed and the holder is present and within reach, measured between box
// centres.
// vanilla: Leashable.canHaveALeashAttachedTo
func LeashableBy(m *Mob, holder *LeashHolder) bool {
	_, snap := LeashDistances(m.Type)
	return CanBeLeashed(m) && LeashReaches(m.X, m.Y, m.Z, m.BbHeight(), snap, holder)
}

// LeashReaches reports whether the holder is within a lead's reach of a body
// standing at (x, y, z) whose lead snaps past snap, measured between box
// centres.
// vanilla: Leashable.canHaveALeashAttachedTo
func LeashReaches(x, y, z, height, snap float64, holder *LeashHolder) bool {
	dy := holder.Y + 0.5*holder.Height - (y + 0.5*height)
	return math.Hypot(math.Hypot(holder.X-x, holder.Z-z), dy) <= snap
}

type leashBody struct {
	x, y, z, width, height float64
	yaw                    *float32
	vx, vy, vz, momentum   *float64
	movement               player.Velocity
	quad, noAI             bool
	onGround, inLiquid     bool
}

func (b leashBody) step(w World, elastic, snap float64, h LeashHolder) (drop, broke, pulled bool) {
	if !h.Present {
		return true, false, false
	}
	if !h.SameLevel {
		return false, false, false
	}
	dx, dy, dz := h.X-b.x, h.Y+0.5*h.Height-(b.y+0.5*b.height), h.Z-b.z
	d := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if d <= snap && d > elastic-h.Width-b.width {
		pulled = b.pull(elastic, h)
	}
	if *b.momentum != 0 {
		*b.yaw = float32(float64(*b.yaw) - *b.momentum)
		friction := float32(0.91)
		if b.onGround {
			state := rules.BlockBelowForMovement(w, b.x, b.y, b.z, b.width/2)
			friction *= float32(rules.BlockFriction(state))
		} else if b.inLiquid {
			friction = 0.8
		}
		*b.momentum *= float64(friction)
	}
	if d > snap {
		return true, true, false
	}
	return false, false, pulled
}

func (m *Mob) leashStep(w World, players []Player, events []MobEvent) []MobEvent {
	h := m.leash
	m.Horse.knotHeld = h != nil && h.Knot
	m.Horse.traderLead, m.Horse.traderDelay = h != nil && h.Trader, 0
	if m.Horse.traderLead {
		m.Horse.traderDelay = h.DespawnDelay
	}
	if m.LeashHolderID == 0 {
		return events
	}
	// A dead body holds no lead (canInteractWithLevel), including one that
	// died earlier this tick.
	if m.Dead {
		return append(events, m.leashDropEvent(m.RemoveLeash()))
	}
	// A lead carried through dimension travel waits for a holder here, and
	// drops once the grace passes.
	// vanilla: Leashable.restoreLeashFromSave
	if m.leashDelayed {
		if h != nil && h.SameLevel {
			m.leashDelayed, m.leashDelayedTicks = false, 0
		} else {
			m.leashDelayedTicks++
			if m.leashDelayedTicks <= LeashRestoreTicks {
				return events
			}
			m.leashDelayed, m.leashDelayedTicks = false, 0
			holderID := m.LeashHolderID
			m.LeashHolderID = 0
			// The grace's end clears the leash data without onLeashRemoved,
			// so the home the crossing carried with the body stands. The
			// lead it drops is this crossing's own: vanilla removes a
			// crossed mob's leash with no item
			// (Entity.removeAfterChangingDimensions).
			// vanilla: Leashable.restoreLeashFromSave
			return append(events, m.leashDropEvent(holderID))
		}
	}
	var holder LeashHolder
	if h != nil {
		holder = *h
	}
	elastic, snap := LeashDistances(m.Type)
	movement := player.Velocity{X: m.VX, Y: m.VY, Z: m.VZ}
	if p := m.controllingPlayer(players); p != nil {
		movement = player.Velocity{X: p.KnownVX, Y: p.KnownVY, Z: p.KnownVZ}
	}
	body := leashBody{x: m.X, y: m.Y, z: m.Z, width: m.BbWidth(), height: m.BbHeight(),
		yaw: &m.Yaw, vx: &m.VX, vy: &m.VY, vz: &m.VZ, momentum: &m.leashMomentum,
		movement: movement, quad: IsEquine(m.Type) || m.Type == TypeSniffer, noAI: m.NoAI,
		onGround: m.OnGround, inLiquid: m.InWater() || m.InLava()}
	drop, broke, pulled := body.step(w, elastic, snap, holder)
	if drop {
		holderID := m.RemoveLeash()
		if broke {
			ev := m.leashDropEvent(holderID)
			ev.Broke = true
			ev.X, ev.Y, ev.Z = holder.X, holder.Y, holder.Z
			return append(events, ev)
		}
		return append(events, m.leashDropEvent(holderID))
	}
	if h != nil && h.SameLevel {
		// vanilla: PathfinderMob.whenLeashedTo
		m.RestrictTo(int32(math.Floor(h.X)), int32(math.Floor(h.Y)), int32(math.Floor(h.Z)),
			int32(elastic)-1)
		if !pulled && m.Type != TypeAllay && m.Type != TypeHappyGhast && !m.panicking() {
			m.walkToLeashHolder(w, h)
		}
	}
	// A body pulled up banks no fall: onElasticLeashPull caps it.
	// vanilla: Entity.checkFallDistanceAccumulation
	if pulled {
		CapFallAccumulation(m.VY, &m.FallDistance)
	}
	// vanilla: AbstractHorse.onElasticLeashPull
	if pulled && IsEquine(m.Type) {
		m.SetMetadataHorseEating(false)
	}
	return events
}

// walkToLeashHolder orders a walk to two blocks short of the holder, or ends
// the walk when already that close.
// vanilla: PathfinderMob.closeRangeLeashBehaviour
func (m *Mob) walkToLeashHolder(w World, h *LeashHolder) {
	dx, dy, dz := h.X-m.X, h.Y-m.Y, h.Z-m.Z
	dist := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if dist <= 2 {
		m.stopSeeking()
		return
	}
	k := (dist - 2) / dist
	pace := 1.0
	if IsLlama(m.Type) {
		pace = 2.0 // vanilla: Llama.followLeashSpeed
	}
	m.seekTo(w, m.X+dx*k, m.Y+dy*k, m.Z+dz*k, pace, navReach)
}

// leashDropEvent is the MobLeashDropped for a lead coming off now, with the
// mob's current position, since the tick moves the body before the server
// reports it.
func (m *Mob) leashDropEvent(holderID int32) MobEvent {
	return MobEvent{Mob: m, Kind: MobLeashDropped, HolderID: holderID,
		MobX: m.X, MobY: m.Y, MobZ: m.Z}
}

// deathLeashDrop drops the lead of a mob that died after its leash step:
// vanilla's tickLeash would catch it next tick, which this tick's early
// return would skip.
func (m *Mob) deathLeashDrop(events []MobEvent) []MobEvent {
	if m.LeashHolderID == 0 {
		return events
	}
	return append(events, m.leashDropEvent(m.RemoveLeash()))
}

var quadLeashPoints = [...]struct{ x, z float64 }{{-0.5, 0.5}, {-0.5, -0.5}, {0.5, -0.5}, {0.5, 0.5}}

func (b leashBody) pull(elastic float64, h LeashHolder) bool {
	angle := float64(-*b.yaw * float32(math.Pi/180))
	cos, sin := float64(world.MthCos(angle)), float64(world.MthSin(angle))
	points := 1
	var holderCos, holderSin float64
	if b.quad && h.Quad {
		angle = float64(-h.Yaw * float32(math.Pi/180))
		holderCos, holderSin = float64(world.MthCos(angle)), float64(world.MthSin(angle))
		points = len(quadLeashPoints)
	}
	move := b.movement
	if b.noAI {
		move = player.Velocity{}
	}
	var fx, fy, fz, torque float64
	var pulled bool
	for i := range points {
		ax, az := 0.0, 0.5*b.width
		hx, hz := h.X, h.Z
		if points > 1 {
			p := quadLeashPoints[i]
			ax, az = p.x*b.width, p.z*b.width
			hx += (p.x*holderCos + p.z*holderSin) * h.Width
			hz += (p.z*holderCos - p.x*holderSin) * h.Width
		}
		ax, az = ax*cos+az*sin, az*cos-ax*sin
		dx, dy, dz := hx-(b.x+ax), h.Y+0.5*h.Height-(b.y+0.5*b.height), hz-(b.z+az)
		d := math.Sqrt(dx*dx + dy*dy + dz*dz)
		if d < elastic {
			continue
		}
		pulled = true
		dx, dy, dz = dx/d*(d-elastic), dy/d*(d-elastic), dz/d*(d-elastic)
		torque += az*dx - ax*dz
		if move.X*dx+move.Y*dy+move.Z*dz >= 0 {
			const damp = float64(float32(0.3))
			dx, dy, dz = dx*damp, dy*damp, dz*damp
		}
		fx, fy, fz = fx+dx, fy+dy, fz+dz
	}
	if !pulled {
		return false
	}
	scale := 1 / float64(points)
	*b.momentum += 10 * (torque * scale)
	*b.vx += fx*scale*0.8 + (h.Movement.X-b.movement.X)*0.11
	*b.vy += fy*scale*0.2 + (h.Movement.Y-b.movement.Y)*0.11
	*b.vz += fz*scale*0.8 + (h.Movement.Z-b.movement.Z)*0.11
	return true
}
