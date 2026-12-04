package entity

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const (
	orbGravity        = 0.03
	orbAirDrag        = airDragFloat
	orbBounceFactor   = 0.4
	orbFollowRange    = 8.0
	orbFollowStrength = 0.1
	orbScanPeriod     = 20
	orbMergeDistance  = 0.5
	orbLifeLimit      = 6000
	orbHalfSize       = 0.25
	OrbHalfSize       = orbHalfSize
	orbHeight         = 0.5
	OrbMergeReach     = 2*orbHalfSize + orbMergeDistance

	OrbTracking = 6
	OrbInterval = 20
)

const standingEyeHeight = 1.62

type OrbPlayer struct {
	X, Y, Z   float64
	EntityID  int32
	Spectator bool
	Dead      bool
	TakeReady bool
	Reach     AABB
	EyeHeight float64
}

type OrbEventKind uint8

const (
	OrbTaken OrbEventKind = iota
	OrbExpired
	OrbBurned
	OrbExtinguished
	OrbSnowflake
	OrbSteppedOnRedstoneOre
	OrbDousedCauldron
	OrbMeltedSnow
	OrbMerged
)

type OrbEvent struct {
	Kind      OrbEventKind
	Collector int32
	X, Y, Z   int32
}

type Orb struct {
	waterEntry

	Splash *WaterSplash

	ID int32
	Place
	VX, VY, VZ   float64
	Value        int
	Count        int
	Age          int
	OnGround     bool
	support      rules.Support
	noBlocks     bool
	fallDistance float64
	LandedFall   float64
	stuck        stuckFactor
	Health       int
	Dead         bool
	Invulnerable bool
	Rand         *rand.Rand
	NoGravity    bool

	water, lava fluidTracker

	fireTicks   int
	TicksFrozen int

	syncNeeded bool

	tickCount      int
	followingID    int32
	followingKnown bool
}

func NewOrb(id int32, x, y, z, vx, vy, vz float64, value int, seed int64) *Orb {
	return &Orb{
		ID: id,
		X:  x, Y: y, Z: z,
		VX: vx, VY: vy, VZ: vz,
		Value:  value,
		Count:  1,
		Health: 5,
		Rand:   NewDice(seed),
	}
}

func (o *Orb) dice() *rand.Rand {
	if o.Rand == nil {
		o.Rand = NewDice(int64(o.ID))
	}
	return o.Rand
}

func (o *Orb) gravity() float64 {
	if o.NoGravity {
		return 0
	}
	return orbGravity
}

func (o *Orb) hurt(damage float32, events *[]OrbEvent) {
	if o.Invulnerable {
		return
	}
	o.Health = int(float32(o.Health) - damage)
	if o.Health <= 0 {
		o.Dead = true
		*events = append(*events, OrbEvent{Kind: OrbExpired})
	}
}

func (o *Orb) CapFall() { CapFallAccumulation(o.VY, &o.fallDistance) }

func (o *Orb) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	return o.X - orbHalfSize, o.Y, o.Z - orbHalfSize,
		o.X + orbHalfSize, o.Y + orbHeight, o.Z + orbHalfSize
}

func (o *Orb) EyePosition() (x, y, z float64) {
	return o.X, o.Y + orbEyeHeight, o.Z
}

func (o *Orb) Hurt(damage float64, bypass bool) (landed, dead bool) {
	if o.Invulnerable && !bypass {
		return false, false
	}
	o.Health = int(float32(o.Health) - float32(damage))
	if o.Health <= 0 {
		o.Dead = true
	}
	return true, o.Dead
}

func (o *Orb) Push(vx, vy, vz float64) {
	o.VX += vx
	o.VY += vy
	o.VZ += vz
	o.syncNeeded = true
}

func (o *Orb) TakeSync() bool {
	if o.syncNeeded {
		o.syncNeeded = false
		return true
	}
	return false
}

func (o *Orb) Step(w World, players []OrbPlayer, near func(*Orb) []*Orb) []OrbEvent {
	return o.stepTick(w, players, near, false)
}

func (o *Orb) RideTick(w World, players []OrbPlayer) []OrbEvent {
	o.VX, o.VY, o.VZ = 0, 0, 0
	o.OnGround = false
	o.LandedFall = 0
	return o.stepTick(w, players, nil, true)
}

func (o *Orb) stepTick(w World, players []OrbPlayer, near func(*Orb) []*Orb, riding bool) []OrbEvent {
	o.Splash = nil
	if o.Dead {
		return nil
	}
	var events []OrbEvent
	if o.Y < float64(w.MinY())-64 {
		o.Dead = true
		return []OrbEvent{{Kind: OrbExpired}}
	}
	o.tickCount++

	o.Splash = o.step(w, o.orbBox(), o.VX, o.VY, o.VZ)
	_, inLava := o.updateFluids(w)

	if o.fireTicks > 0 {
		if o.fireTicks%20 == 0 && !inLava {
			o.hurt(onFireDamage, &events)
		}
		o.fireTicks--
	}

	if riding {
		o.VX, o.VY, o.VZ = 0, 0, 0
		return o.ageAndTouch(players, events)
	}

	colliding := o.colliding(w)
	switch {
	case o.water.eyesIn:
		o.setUnderwaterMovement()
	case !colliding:
		o.VY -= o.gravity()
	}

	if o.inLavaCell(w) {
		dice := o.dice()
		o.VX = float64((dice.Float32() - dice.Float32()) * float32(0.2))
		o.VY = float64(float32(0.2))
		o.VZ = float64((dice.Float32() - dice.Float32()) * float32(0.2))
	}

	if o.tickCount%orbScanPeriod == 1 && near != nil {
		for _, other := range near(o) {
			if other == nil || other == o || other.Dead {
				continue
			}
			if other.Value != o.Value || (other.ID-o.ID)%40 != 0 {
				continue
			}
			if !orbBoxesTouch(o, other) {
				continue
			}
			o.Count += other.Count
			if other.Age < o.Age {
				o.Age = other.Age
			}
			other.Dead = true
			events = append(events, OrbEvent{Kind: OrbMerged})
		}
	}

	o.followNearbyPlayer(players)

	if !o.followingKnown && colliding && overlapsSolid(w, noCtx, o.orbBox().moved(o.VX, o.VY, o.VZ)) {
		o.VX, o.VY, o.VZ = moveTowardsClosestSpace(w, o.X, o.Y+orbHeight/2, o.Z, o.VX, o.VY, o.VZ, o.dice())
		o.syncNeeded = true
	}

	beforeY := o.VY
	fx, fy, fz, ax, az := o.X, o.Y, o.Z, o.VX, o.VZ
	var supState uint16
	o.OnGround, supState = o.move(w)
	o.insideEffects(w, bodyMove{fx, fy, fz, o.X, o.Y, o.Z, ax, az, true}, supState, &events)

	drag := float32(orbAirDrag)
	if o.OnGround {
		drag *= float32(itemFrictionBelow(w, o.X, o.Y, o.Z, o.support))
	}
	o.VX *= float64(drag)
	o.VY *= float64(drag)
	o.VZ *= float64(drag)

	if o.OnGround && beforeY < -o.gravity() {
		o.VY = -beforeY * orbBounceFactor
	}

	return o.ageAndTouch(players, events)
}

func (o *Orb) ageAndTouch(players []OrbPlayer, events []OrbEvent) []OrbEvent {
	o.Age++
	if o.Age >= orbLifeLimit {
		o.Dead = true
		events = append(events, OrbEvent{Kind: OrbExpired})
		return events
	}

	return append(events, o.PlayerTouch(players)...)
}

func (o *Orb) PlayerTouch(players []OrbPlayer) []OrbEvent {
	if o.Dead {
		return nil
	}
	for _, p := range players {
		if !p.TakeReady || !o.WithinPickupRangeOf(p) {
			continue
		}
		o.Count--
		if o.Count <= 0 {
			o.Dead = true
		}
		return []OrbEvent{{Kind: OrbTaken, Collector: p.EntityID}}
	}
	return nil
}

func (o *Orb) setUnderwaterMovement() {
	o.VX *= fluidDrag
	o.VY = math.Min(o.VY+fluidRise, fluidRiseCap)
	o.VZ *= fluidDrag
}

func (o *Orb) inLavaCell(w World) bool {
	return fluidCellOf(w.BlockAt(int32(math.Floor(o.X)), int32(math.Floor(o.Y)), int32(math.Floor(o.Z)))).kind == fluidLava
}

func (o *Orb) colliding(w World) bool {
	return overlapsSolid(w, noCtx, o.orbBox())
}

func (o *Orb) insideEffects(w World, move bodyMove, supState uint16, events *[]OrbEvent) {
	if o.OnGround {
		x, y, z, state := rules.OnPosState(w, o.X, o.Y, o.Z, o.support, supState)
		slimeStepOn(state, o.VY, &o.VX, &o.VZ)
		if rules.IsRedstoneOre(state) && !registry.StateLit(state) {
			*events = append(*events, OrbEvent{Kind: OrbSteppedOnRedstoneOre, X: x, Y: y, Z: z})
		}
	}
	var spots []bubbleSpot
	wasOnFire := o.fireTicks > 0
	sideways := o.VX != 0 || o.VZ != 0
	rel := AABB{-orbHalfSize, 0, -orbHalfSize, orbHalfSize, orbHeight, orbHalfSize}
	var steps insideSteps
	steps.start()
	walkInside(w, []bodyMove{move}, rel, func(x, y, z int32, state uint16, step int, from AABB, dx, dy, dz float64) bool {
		steps.begin(step)
		if vy, ok := projectileBubblePush(w, x, y, z, state, from, dx, dy, dz, o.VY, true, &spots); ok {
			o.VY = vy
			spots = spots[:0]
		}
		honeySlideCell(state, x, y, z, o.X, o.Y, o.Z, 2*orbHalfSize, o.OnGround, &o.VX, &o.VY, &o.VZ, &o.fallDistance)
		if insideNonLiving(state, sideways, &o.stuck) {
			*events = append(*events, OrbEvent{Kind: OrbSnowflake, Y: y})
		}
		fluid := sweptFluid(w, x, y, z, state, from, dx, dy, dz)
		switch {
		case rules.IsLayeredCauldron(state):
			steps.addCauldron(x, y, z)
		case rules.IsPowderSnow(state):
			steps.addSnow(x, y, z)
		case fluid == fluidWater:
			steps.addWater()
		case fluid == fluidLava || sweptLavaCauldron(x, y, z, state, from, dx, dy, dz):
			steps.addLava()
		case rules.IsCactus(state):
			o.hurt(cactusDamage, events)
		case rules.IsFire(state):
			damage := fireBlockDamage
			if rules.IsSoulFire(state) {
				damage = soulFireDamage
			}
			steps.addFire(damage)
		}
		return !o.Dead
	})
	for i := range steps.view() {
		if o.Dead {
			break
		}
		st := steps.step(i)
		applyFreeze(&o.TicksFrozen, st.snow, len(st.fires) > 0 || st.lava > 0)
		if len(st.fires) > 0 {
			if o.fireTicks < fireTicksFire {
				o.fireTicks = fireTicksFire
			}
			for _, damage := range st.fires {
				if o.Dead {
					break
				}
				o.hurt(damage, events)
			}
		}
		if o.Dead {
			break
		}
		if st.lava > 0 {
			if o.fireTicks < fireTicksLava {
				o.fireTicks = fireTicksLava
			}
			for range st.lava {
				if o.Dead {
					break
				}
				o.hurt(lavaDamage, events)
				if !o.Invulnerable {
					*events = append(*events, OrbEvent{Kind: OrbBurned})
				}
			}
		}
		if !o.Dead && st.extinguish {
			if o.fireTicks > 0 {
				for _, c := range st.cauldrons {
					*events = append(*events, OrbEvent{Kind: OrbDousedCauldron, X: c[0], Y: c[1], Z: c[2]})
				}
				for _, c := range st.snows {
					*events = append(*events, OrbEvent{Kind: OrbMeltedSnow, X: c[0], Y: c[1], Z: c[2]})
				}
			}
			o.fireTicks = 0
		}
	}
	if rainLandsOn(w, o.X, o.Y, o.Z, orbHeight) {
		o.fireTicks = 0
	}
	if wasOnFire && o.fireTicks <= 0 {
		*events = append(*events, OrbEvent{Kind: OrbExtinguished})
	}
}

func (o *Orb) FireTicks() int { return o.fireTicks }

func (o *Orb) SetFire(ticks int) { o.fireTicks = ticks }

func (o *Orb) followNearbyPlayer(players []OrbPlayer) {
	var followed *OrbPlayer
	if o.followingKnown {
		for i := range players {
			if players[i].EntityID == o.followingID {
				followed = &players[i]
				break
			}
		}
		if followed != nil {
			dx, dy, dz := followed.X-o.X, followed.Y-o.Y, followed.Z-o.Z
			if followed.Spectator || dx*dx+dy*dy+dz*dz > orbFollowRange*orbFollowRange {
				followed = nil
			}
		}
	}
	if followed == nil {
		best := orbFollowRange * orbFollowRange
		for i := range players {
			p := &players[i]
			if p.Spectator {
				continue
			}
			dx, dy, dz := p.X-o.X, p.Y-o.Y, p.Z-o.Z
			dist := dx*dx + dy*dy + dz*dz
			if dist < best {
				best = dist
				followed = p
			}
		}
		if followed != nil && followed.Dead {
			followed = nil
		}
	}
	if followed == nil {
		o.followingKnown = false
		return
	}
	o.followingID = followed.EntityID
	o.followingKnown = true
	eye := followed.EyeHeight
	if eye == 0 {
		eye = standingEyeHeight
	}
	aimX, aimY, aimZ := followed.X-o.X, followed.Y+eye/2-o.Y, followed.Z-o.Z
	length := math.Sqrt(aimX*aimX + aimY*aimY + aimZ*aimZ)
	if length > 0 {
		aimX, aimY, aimZ = aimX/length, aimY/length, aimZ/length
	}
	amount := (1 - length/orbFollowRange) * (1 - length/orbFollowRange) * orbFollowStrength
	o.VX += aimX * amount
	o.VY += aimY * amount
	o.VZ += aimZ * amount
}

func (o *Orb) updateFluids(w World) (inWater, inLava bool) {
	updateFluid(w, o.orbBox(), o.X, o.Y+orbEyeHeight, o.Z, true, &o.water, &o.lava)
	inWater = o.water.height > 0
	inLava = o.lava.height > 0
	if inWater {
		if dx, dy, dz, any := o.water.currentImpulse(waterCurrent, o.VX, o.VZ); any {
			o.VX += dx
			o.VY += dy
			o.VZ += dz
		}
	}
	if inLava {
		scale := lavaCurrent
		if w.FastLava() {
			scale = fastLavaCurrent
		}
		if dx, dy, dz, any := o.lava.currentImpulse(scale, o.VX, o.VZ); any {
			o.VX += dx
			o.VY += dy
			o.VZ += dz
		}
	}
	return inWater, inLava
}

func (o *Orb) move(w World) (bool, uint16) {
	o.OnGround = false
	x, y, z := o.X, o.Y, o.Z
	ctx := fallCtx(o.fallDistance)
	dx, dy, dz, held := o.stuck.scale(o.VX, o.VY, o.VZ)
	if held {
		o.VX, o.VY, o.VZ = 0, 0, 0
	}
	if dy < 0 {
		landY, blocked := clipFall(w, ctx, o.X, o.Z, orbHalfSize, o.Y, dy)
		y = landY
		if blocked {
			o.VY = 0
			o.OnGround = true
		}
	} else if dy > 0 {
		topY, blocked := clipRise(w, ctx, o.X, o.Z, orbHalfSize, o.Y+orbHeight, dy)
		y = topY - orbHeight
		if blocked {
			o.VY = 0
		}
	}
	if dx != 0 || dz != 0 {
		box := o.orbBox()
		box.minY, box.maxY = y, y+orbHeight
		box, _, blockedX, blockedZ := collideHorizontal(w, ctx, box, dx, dz)
		x, z = box.centerXZ()
		if blockedX {
			o.VX = 0
		}
		if blockedZ {
			o.VZ = 0
		}
	}
	startY := o.Y
	movedX, movedZ := x-o.X, z-o.Z
	const moveThresholdSqr = 1e-7
	movedSqr := sq(movedX) + sq(y-startY) + sq(movedZ)
	if movedSqr > moveThresholdSqr || sq(dx)+sq(dy)+sq(dz)-movedSqr < moveThresholdSqr {
		if movedX != 0 || movedZ != 0 {
			o.SetPos(x, y, z)
		} else {
			o.Y = y
		}
	}
	var supState uint16
	if o.OnGround {
		o.support, supState = rules.SupportMoved(w, o.X, o.Y, o.Z, orbHalfSize, movedX, movedZ, o.noBlocks)
		o.noBlocks = !o.support.Found
	} else {
		o.support, o.noBlocks = rules.Support{}, false
	}
	f := blockSpeedFactorSupported(w, o.X, o.Y, o.Z, o.support, supState)
	o.VX *= f
	o.VZ *= f
	o.LandedFall = bankFall(&o.fallDistance, startY, y, o.OnGround)
	return o.OnGround, supState
}

func (o *Orb) WithinPickupRangeOf(p OrbPlayer) bool {
	return p.Reach.Crosses(NewAABB(o.BlastBox()))
}

func (o *Orb) WithinAwardMergeOf(x, y, z float64) bool {
	return o.X+orbHalfSize > x-0.5 && o.X-orbHalfSize < x+0.5 &&
		o.Y+orbHeight > y-0.5 && o.Y < y+0.5 &&
		o.Z+orbHalfSize > z-0.5 && o.Z-orbHalfSize < z+0.5
}

func orbBoxesTouch(a, b *Orb) bool {
	h, g := orbHalfSize, orbMergeDistance
	return a.X+h+g > b.X-h && a.X-h-g < b.X+h &&
		a.Y+orbHeight+g > b.Y && a.Y-g < b.Y+orbHeight &&
		a.Z+h+g > b.Z-h && a.Z-h-g < b.Z+h
}

func (b *Orb) FallDistance() float64 { return b.fallDistance }

func (b *Orb) SetFallDistance(d float64) { b.fallDistance = d }

func (o *Orb) HurtDead(damage float64) bool {
	_, dead := o.Hurt(damage, false)
	return dead
}
