package entity

import (
	"cmp"
	"math"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	mobGravity           = 0.08
	verticalDrag         = 0.98
	airDrag              = 0.91
	slipperiness         = 0.6
	flyingSpeed          = 0.02
	defaultWaterSlowDown = 0.8
	waterSpeed           = 0.02
	chickenFlap          = 0.6

	climbSpeed = float64(float32(0.15))
	climbUp    = 0.2

	physicsEpsilon = 1e-7
)

var powderSnowState = registry.MustState("minecraft:powder_snow", nil)

func cellExtent(w World, state uint16, x, y, z int32) float64 {
	if world.IsShulkerBoxShape(state) {
		top := 0.0
		for _, b := range w.ShulkerBoxBoxes(state, x, y, z) {
			top = max(top, b.MaxY)
		}
		return top
	}
	if !world.IsMovingPiston(state) {
		return blockExtent(state)
	}
	top := 0.0
	for _, b := range w.MovingPistonBoxes(x, y, z) {
		top = max(top, b.MaxY)
	}
	return top
}

func blockExtent(state uint16) float64 {
	return world.CollisionTop(state)
}

func (m *Mob) onClimbable(w World) bool {
	climbs, recorded := m.climbable(w, func() uint16 { return feetBlock(w, m.X, m.Y, m.Z) })
	if recorded {
		m.noteClimb(w)
	}
	return climbs
}

func (m *Mob) noteClimb(w World) {
	m.climbedAt = [3]int32{int32(math.Floor(m.X)), int32(math.Floor(m.Y)), int32(math.Floor(m.Z))}
	m.climbedIn, m.climbed = w, true
}

func (m *Mob) climbable(w World, feet func() uint16) (climbs, recorded bool) {
	if IsEquine(m.Type) {
		return false, false
	}
	switch m.family() {
	case TypeHappyGhast, TypeGhast, TypePhantom:
		return false, false
	case TypeSpider:
		return m.Climbing, false
	}
	if !rules.ClimbableFrom(w, feet(), m.X, m.Y, m.Z) {
		return false, false
	}
	return true, true
}

func clampClimb(vx, vy, vz, fall *float64) {
	*fall = 0
	*vx = math.Max(-climbSpeed, math.Min(climbSpeed, *vx))
	*vz = math.Max(-climbSpeed, math.Min(climbSpeed, *vz))
	*vy = math.Max(*vy, -climbSpeed)
}

func (m *Mob) gravity() float64 {
	if m.NoGravity {
		return 0
	}
	return m.attrOr(registry.AttributeGravity, mobGravity)
}

func (m *Mob) effectiveGravity() float64 {
	return effectiveGravity(m.gravity(), m.VY <= 0 && m.HasEffect(registry.MobEffectSlowFalling))
}

func (m *Mob) zeroSmallVelocity() {
	if math.Abs(m.VX) < 0.003 {
		m.VX = 0
	}
	if math.Abs(m.VY) < 0.003 {
		m.VY = 0
	}
	if math.Abs(m.VZ) < 0.003 {
		m.VZ = 0
	}
}

func (m *Mob) jumpStep(w World) {
	if m.noJumpDelay > 0 {
		m.noJumpDelay--
	}
	if m.jump {
		fluidHeight := m.waterFluid.height
		if m.InLava() {
			fluidHeight = m.lavaFluid.height
		}
		inWater := m.InWater() && fluidHeight > 0
		threshold := m.fluidJumpThreshold()
		if inWater && (!m.OnGround || fluidHeight > threshold) {
			m.jumpInLiquid(fluidWater)
		} else if m.InLava() && (!m.OnGround || m.lavaFluid.height > threshold) {
			m.jumpInLiquid(fluidLava)
		} else if (m.OnGround || inWater && fluidHeight <= threshold) && m.noJumpDelay == 0 {
			m.jumpFromGround(blockJumpFactor(w, m.X, m.Y, m.Z))
			m.noJumpDelay = 10
		}
	} else {
		m.noJumpDelay = 0
	}
}

func (m *Mob) walksByStep() bool {
	return !m.is(TypeSquid) && !m.IsFish() && !m.IsShulker() && !m.IsGuardian() &&
		m.Type != TypeVex && m.Type != TypeParrot && !m.kind().flying && m.Type != TypeBat && m.Type != TypePhantom
}

func (m *Mob) seatedTravel() {
	if m.InWater() || m.InLava() || !m.walksByStep() {
		return
	}
	_, drag := m.airDrags()
	if lift, ok := rules.LevitationLift(m.effects.All()); ok {
		m.VY = lift * 0.2 * drag
		return
	}
	m.VY = -m.effectiveGravity() * drag
}

func (m *Mob) step(w World, scan *contactScan, events []MobEvent) []MobEvent {
	if m.Type == TypeTadpole && !m.InWater() {
		events = m.fishFlop(events)
	}
	wasOnGround := m.OnGround
	oldX, oldY, oldZ := m.X, m.Y, m.Z

	m.jumpStep(w)

	blockFriction := 1.0
	if m.OnGround {
		blockFriction = groundFrictionBelow(w, m.X, m.Y, m.Z, m.BbWidth()/2)
		modifier := 1.0
		if m.Type == TypeSulfurCube {
			modifier = m.sulfurProf().friction
		}
		blockFriction = float64(computeModifiedFriction(float32(blockFriction), float32(m.attrOr(registry.AttributeFrictionModifier, modifier))))
	}
	_, lift, levitating := m.travelEffects(&m.FallDistance)

	inFluid := (m.InWater() || m.InLava()) && !m.standsOnFluid(w)
	if inFluid {
		m.travelInFluid(w, scan)
	} else if m.walk.speed > 0 {
		speedArg := flyingSpeed
		if m.OnGround {
			speedArg = m.walk.speed
			if blockFriction > slipperiness {
				speedArg *= 0.21600002 / (blockFriction * blockFriction * blockFriction)
			}
		}
		pull := speedArg
		if m.walk.speed <= 1 {
			pull *= m.walk.speed
		}
		m.VX += m.walk.dirX * pull
		m.VZ += m.walk.dirZ * pull
	}

	var climbedTo bool
	if !inFluid {
		climbing := m.onClimbable(w)
		if climbing {
			clampClimb(&m.VX, &m.VY, &m.VZ, &m.FallDistance)
		}

		feet := m.move(w, scan, m.VX, m.VY, m.VZ)

		if m.horizontalCollision || m.jump {
			var climbs bool
			climbs, climbedTo = m.climbable(w, func() uint16 { return feet })
			if climbs || m.wasInPowderSnow && m.collideCtx().walker {
				m.VY = climbUp
			}
		}

		discard := m.Type == TypeGoat && m.Goat.jump.noFriction || m.Type == TypeFrog && m.frog.jump.noFriction ||
			m.Type == TypeBreeze && m.Breeze.noFriction
		if levitating {
			m.VY += (lift - m.VY) * 0.2
		} else {
			m.VY -= m.effectiveGravity()
		}
		if !discard {
			horizontal, vertical := m.airDrags()
			friction := float64(float32(blockFriction) * float32(horizontal))
			m.VY *= vertical
			m.VX *= friction
			m.VZ *= friction
		}
	}
	if m.OnGround && !m.SteppingCarefully() {
		slimeStep(w, m.X, m.Y, m.Z, m.BbWidth()/2, m.VY, &m.VX, &m.VZ)
	}

	m.bankFall(w, oldX, oldY, oldZ, m.waterAtFeet(w))
	events = m.honeySlide(w, events)
	events = m.finishFall(w, events, wasOnGround)
	if climbedTo {
		m.noteClimb(w)
	}

	if m.Type == TypeChicken && !m.OnGround && m.VY < 0 {
		m.VY *= chickenFlap
	}

	m.jump = false
	return events
}

func (m *Mob) finishFall(w World, events []MobEvent, wasOnGround bool) []MobEvent {
	if m.justLanded || m.bouncedOff {
		events = m.resolveLanding(w, events, wasOnGround)
	}
	if m.OnGround {
		m.climbed = false
	}
	if m.stuck != (stuckFactor{}) {
		m.FallDistance = 0
	}
	return events
}

func (m *Mob) resolveLanding(w World, events []MobEvent, wasOnGround bool) []MobEvent {
	if m.bouncedOff {
		events = append(events, MobEvent{Mob: m, Kind: MobBouncedOff})
	}
	if m.bounced {
		x, y, z, state := rules.OnPosCell(w, m.X, m.Y, m.Z, m.BbWidth()/2)
		if sound := rules.BounceSound(state); sound != registry.SoundNone {
			events = append(events, MobEvent{Mob: m, Kind: MobBounced, SoundID: sound, X: float64(x), Y: float64(y), Z: float64(z)})
		}
	}
	if m.justLanded {
		landed := m.FallDistance
		events = m.locatedLanding(events, landed)
		m.LandedFall = landed
		m.FallDistance = 0
		var ground uint16
		var ox, oz int32
		if landed > 0 {
			ox, _, oz, ground = rules.OnPosCellFall(w, m.X, m.Y, m.Z, m.BbWidth()/2, landed)
		}
		if landed > 0 && registry.BlockOf(ground) == registry.BlockHoneyBlock {
			events = append(events,
				MobEvent{Mob: m, Kind: MobSounded, SoundID: honeySlideSound, Volume: 1, Pitch: 1},
				MobEvent{Mob: m, Kind: MobStatus, Status: protocol.EntityEventHoneySlide})
		}
		if !wasOnGround {
			block := rules.FallOn(ground)
			if m.Type == TypeBreeze && landed > 3 && !block.Powder {
				events = append(events, MobEvent{Mob: m, Kind: MobSounded, SoundID: registry.SoundEntityBreezeLand, Volume: 1, Pitch: 1})
			}
			if safe, _ := m.fallParams(); landed > 0 {
				if count := rules.LandingParticleCount(landed, safe); count > 0 && registry.BlockOf(ground) != registry.BlockAir {
					x, z := rules.LandingParticleXZ(m.X, m.Z, ox, oz)
					events = append(events, MobEvent{Mob: m, Kind: MobLandingDust, BlockState: ground, Count: count, X: x, Y: m.Y, Z: z})
				}
			}
			if block.Powder {
				if sound, ok := rules.PowderFallSound(landed, FallKindOf(m.Type)); ok {
					events = append(events, MobEvent{Mob: m, Kind: MobSounded, SoundID: sound, Volume: 1, Pitch: 1})
				}
			} else {
				d, hurt, soft := m.fallBlow(landed, block)
				if m.Type == TypeCreeper && landed > 0 {
					m.swell = min(m.swell+int(landed*1.5), m.MaxSwell-5)
				}
				if hurt || (IsEquine(m.Type) && landed > 1) {
					events = append(events, MobEvent{
						Mob: m, Kind: MobLanded, Softened: soft,
						Damage: d, DamageType: block.DamageType, Fall: landed,
					})
				}
			}
		}
	}

	return events
}

func (m *Mob) move(w World, scan *contactScan, dx, dy, dz float64) (feet uint16) {
	m.justLanded = false
	m.bounced, m.bouncedOff = false, false
	m.horizontalCollision = false
	fromX, fromY, fromZ := m.X, m.Y, m.Z

	var stuck bool
	if dx, dy, dz, stuck = m.stuck.scale(dx, dy, dz); stuck {
		m.VX, m.VY, m.VZ = 0, 0, 0
	}

	cells := gatherMoveCells(w, m.mobBox(), dx, dy, dz, m.stepHeight())
	defer cells.release()
	ctx := m.collideCtx()
	ctx.moveCells = &cells

	if dy < 0 {
		oldY := m.Y
		landY, blocked := clipFall(w, ctx, m.X, m.Z, m.BbWidth()/2, m.Y, dy)
		if blocked {
			m.Y = landY
			m.VY = m.bounceOnLanding(w, m.Y-oldY)
			if m.VY > 0 {
				m.Impulse = true
				m.bounced = true
			}
			m.bouncedOff = m.VY > 0
			m.OnGround = true
			m.justLanded = true
		} else {
			m.Y = landY
			m.OnGround = false
		}
	} else if dy > 0 {
		topY, blocked := clipRise(w, ctx, m.X, m.Z, m.BbWidth()/2, m.Y+m.BbHeight(), dy)
		moved := topY - m.BbHeight() - m.Y
		m.Y = topY - m.BbHeight()
		if blocked {
			m.VY = m.bounceOffCeiling(moved)
			m.Impulse = m.Impulse || m.VY != 0
			m.bouncedOff = m.bouncedOff || m.VY != 0
		}
		m.OnGround = false
	}

	if dx != 0 || dz != 0 {
		m.moveHorizontal(w, ctx, dx, dz)
	}
	if dy == 0 && (!m.GroundGuess || m.Age > 1) {
		// Keep the old ground flag through the horizontal move so it can step up.
		m.OnGround = false
	}

	feet = feetBlock(w, m.X, m.Y, m.Z)
	f := blockSpeedFactorIn(w, feet, m.X, m.Y, m.Z)
	if m.attrs != nil {
		eff := float32(m.attrs.Value(registry.AttributeMovementEfficiency))
		base := float32(f)
		f = float64(base + eff*(1-base))
	}
	m.VX *= f
	m.VZ *= f
	m.stuck = m.stuckInBlocks(w, scan, contactMove{m.FallDistance + max(0, fromY-m.Y), fromX, fromY, fromZ})
	return feet
}

const honeySlideSound = registry.SoundBlockHoneyBlockSlide

func (m *Mob) honeySlide(w World, events []MobEvent) []MobEvent {
	if !rules.HoneyFalling(m.VY, m.OnGround) {
		return events
	}
	slid := false
	m.mobBox().insideCells(func(x, y, z int32) {
		if slid || registry.BlockOf(w.BlockAt(x, y, z)) != registry.BlockHoneyBlock ||
			!rules.HoneySliding(x, y, z, m.X, m.Y, m.Z, m.VY, m.BbWidth(), m.OnGround) {
			return
		}
		slid = true
		m.VX, m.VY, m.VZ = rules.HoneySlide(m.VX, m.VY, m.VZ)
		m.FallDistance = 0
		if m.Rand.Intn(5) == 0 {
			events = append(events, MobEvent{Mob: m, Kind: MobSounded, SoundID: honeySlideSound, Volume: 1, Pitch: 1})
		}
		if m.Rand.Intn(5) == 0 {
			events = append(events, MobEvent{Mob: m, Kind: MobStatus, Status: protocol.EntityEventHoneySlideParticles})
		}
	})
	return events
}

const typeFox = registry.EntityTypeFox

const effectWeaving = registry.MobEffectWeaving

func (m *Mob) stuckInBlocks(w World, scan *contactScan, mv contactMove) stuckFactor {
	if m.Type == TypeWither {
		return stuckFactor{}
	}
	if scan != nil && !m.touches(w, scan, contactStuck) {
		return stuckFactor{}
	}
	_, weaving := m.effects.Get(effectWeaving)
	fam := m.family()
	return stuckIn(w, m.mobBox(), m.X, m.Y, m.Z, mv, true, weaving,
		fam == TypeSpider || fam == TypeCaveSpider, m.Type == typeFox || m.Type == TypeBee)
}

func (m *Mob) moveHorizontal(w World, ctx collideCtx, dx, dz float64) {
	h, hw := m.BbHeight(), m.BbWidth()/2
	startX, startZ := m.X, m.Z

	box, obstacle, blockedX, blockedZ := collideHorizontal(w, ctx, m.mobBox(), dx, dz)
	nextX, nextZ := box.centerXZ()

	if (blockedX || blockedZ) && m.OnGround {
		if climb := obstacle - m.Y; climb > physicsEpsilon && climb <= m.stepHeight() && boxFits(w, ctx, startX, startZ, obstacle, h, hw) {
			lifted := AABB{startX - hw, obstacle, startZ - hw, startX + hw, obstacle + h, startZ + hw}
			rbox, _, _, _ := collideHorizontal(w, ctx, lifted, dx, dz)
			rx, rz := rbox.centerXZ()
			if math.Hypot(rx-startX, rz-startZ) > math.Hypot(nextX-startX, nextZ-startZ) {
				m.SetPos(rx, obstacle, rz)
				return
			}
		}
	}
	m.SetPos(nextX, m.Y, nextZ)
	m.horizontalCollision = blockedX || blockedZ
	if blockedX {
		m.VX = m.bounceOffWall(m.VX)
		m.bouncedOff = m.bouncedOff || m.VX != 0
	}
	if blockedZ {
		m.VZ = m.bounceOffWall(m.VZ)
		m.bouncedOff = m.bouncedOff || m.VZ != 0
	}
	m.Impulse = m.Impulse || m.bouncedOff || (blockedX || blockedZ) && m.Type == TypeSulfurCube
}

func clipFall(w World, c collideCtx, x, z, hw, feetY, dy float64) (landY float64, blocked bool) {
	y := int32(feetY)
	if dy < 0 && hw > 0 && feetY == float64(y) && (c.moveCells == nil || c.moveCells.scratch == nil) {
		state := w.BlockAt(int32(math.Floor(x)), y-1, int32(math.Floor(z)))
		if boxes, plain := world.PlainCollision(state); plain && len(boxes) == 1 && boxes[0] == (world.CollisionBox{MaxX: 1, MaxY: 1, MaxZ: 1}) {
			return feetY, true
		}
	}
	out, _, blocked := clipMove(w, c, AABB{x - hw, feetY, z - hw, x + hw, feetY, z + hw}, axisY, dy)
	return out.minY, blocked
}

func clipRise(w World, c collideCtx, x, z, hw, headY, dy float64) (topY float64, blocked bool) {
	out, _, blocked := clipMove(w, c, AABB{x - hw, headY, z - hw, x + hw, headY, z + hw}, axisY, dy)
	return out.maxY, blocked
}

func boxFits(w World, c collideCtx, x, z, y, h, hw float64) bool {
	return !overlapsSolid(w, c, AABB{x - hw, y, z - hw, x + hw, y + h, z + hw})
}

const (
	pushThreshold = 0.009999999776482582
	pushStrength  = 0.05000000074505806
)

func (m *Mob) Pushable() bool {
	return !m.Dead && !m.gone && !m.NoPush && !m.Climbing && m.Type != TypeBat && m.dragon == nil && !m.wardenUnderground()
}

func PushApart(fromX, fromZ, toX, toZ float64) (px, pz float64) {
	dx, dz := toX-fromX, toZ-fromZ
	farthest := math.Max(math.Abs(dx), math.Abs(dz))
	if farthest < pushThreshold {
		return 0, 0
	}
	farthest = math.Sqrt(farthest)
	dx /= farthest
	dz /= farthest
	share := 1 / farthest
	if share > 1 {
		share = 1
	}
	return dx * share * pushStrength, dz * share * pushStrength
}

func (m *Mob) pushStep(w World, players []Player, others []*Mob, events []MobEvent) []MobEvent {
	bw, h, pushable := m.BbWidth(), m.BbHeight(), m.Pushable() && !m.isVehicle()
	ghost := m.Type == TypeVex
	total, standing := 0, 0
	for i := range players {
		p := &players[i]
		pw, ph, _ := p.box()
		if !p.Pushable || !boxesOverlap(m.X, m.Y, m.Z, bw, h,
			p.X, p.Y, p.Z, pw, ph) {
			continue
		}
		if !PushableBy(m.Team, m.TeamCollision, p.Team, p.TeamCollision) {
			continue
		}
		total++
		if !p.Passenger {
			standing++
		}
		if ghost {
			continue
		}
		if m.Type == TypeWarden {
			m.wardenTouch(&tickView{w: w, players: players, others: others}, *p, &events)
		}
		if m.Type == TypeSulfurCube {
			events = m.sulfurBurnPlayer(events, *p)
		}
		if p.Passenger && m.RootVehicle().hasPlayerPassenger(p.EntityID) {
			continue
		}
		px, pz := PushApart(m.X, m.Z, p.X, p.Z)
		if pushable {
			m.VX -= px
			m.VZ -= pz
			m.VX -= px
			m.VZ -= pz
			m.Impulse = true
		}
	}
	pack := others
	if g := m.push; g != nil {
		pack = g.candidates(m, 0)
	}
	window := NewSectionWindow(m.X-bw/2, m.X+bw/2, m.Y, m.Y+h, m.Z-bw/2, m.Z+bw/2)
	for _, other := range pack {
		if other == nil || other == m || !other.Pushable() {
			continue
		}
		if !window.holds(other) {
			continue
		}
		if !boxesOverlap(m.X, m.Y, m.Z, bw, h,
			other.X, other.Y, other.Z, other.BbWidth(), other.BbHeight()) {
			continue
		}
		if !PushableBy(m.Team, m.TeamCollision, other.Team, other.TeamCollision) {
			continue
		}
		total++
		if !other.RidesVehicle {
			standing++
		}
		if ghost {
			continue
		}
		if m.Type == TypeWarden {
			m.wardenTouch(&tickView{w: w, players: players, others: others}, other.asTarget(), &events)
		}
		if m.Type == TypeSulfurCube {
			events = m.sulfurBurnMob(events, other)
		}
		if other.Type == TypeIronGolem && !m.NoAI {
			events = m.cubeHitsGolem(w, other, events)
		}
		if m.RootVehicle() == other.RootVehicle() {
			continue
		}
		px, pz := PushApart(m.X, m.Z, other.X, other.Z)
		if pushable {
			m.VX -= px
			m.VZ -= pz
			m.Impulse = true
		}
		if !other.isVehicle() {
			other.VX += px
			other.VZ += pz
			other.Impulse = true
		}
	}
	if g := m.push; g != nil && g.crowd != nil {
		n := g.crowd.count(NewAABB(m.X-bw/2, m.Y, m.Z-bw/2, m.X+bw/2, m.Y+h, m.Z+bw/2), m.Team, m.TeamCollision)
		total += n
		standing += n
	}
	return m.crammed(w, total, standing, events)
}

type PushBody struct {
	Box  AABB
	Team string
	Rule CollisionRule
}

type PushCrowd struct {
	Bodies []PushBody
	Grid   BoxGrid
}

func (c *PushCrowd) Add(b PushBody) {
	c.Grid.Add(int32(len(c.Bodies)), b.Box)
	c.Bodies = append(c.Bodies, b)
}

func (c *PushCrowd) Reset() {
	clear(c.Bodies)
	c.Bodies = c.Bodies[:0]
	c.Grid.Reset()
}

func (c *PushCrowd) count(box AABB, team string, rule CollisionRule) int {
	n := 0
	c.Grid.Query(box, func(i int32) {
		if b := &c.Bodies[i]; box.Crosses(b.Box) && PushableBy(team, rule, b.Team, b.Rule) {
			n++
		}
	})
	return n
}

func (m *Mob) crammed(w World, total, standing int, events []MobEvent) []MobEvent {
	var limit int
	if g := m.push; g != nil {
		if !g.crammingSet {
			g.cramming, g.crammingSet = w.MaxEntityCramming(), true
		}
		limit = int(g.cramming)
	} else {
		limit = int(w.MaxEntityCramming())
	}
	if !rules.CrammingHurt(limit, total, standing, func() int { return m.Rand.Intn(4) }) {
		return events
	}
	if hurt := m.plainHurt(rules.CrammingDamage, rules.DamageTypeCramming, false); hurt.BodyHurt {
		m.noteLastDamage(rules.DamageTypeCramming)
		events = append(events, MobEvent{Mob: m, Kind: MobBurned,
			DamageType: rules.DamageTypeCramming, Softened: hurt.Softened})
	}
	return events
}

const pushCellSide = 4.0

type pushCellKey int64

func cellKey(x, z int) pushCellKey {
	return pushCellKey(int64(x)<<32 | int64(uint32(z)))
}

func keyCoords(k pushCellKey) (x, z int) { return int(int32(int64(k) >> 32)), int(int32(k)) }

func cellCoords(x, z float64) (cx, cz int) {
	return int(math.Floor(x / pushCellSide)), int(math.Floor(z / pushCellSide))
}

func cellOf(x, z float64) pushCellKey {
	return cellKey(cellCoords(x, z))
}

type pushEntry struct {
	m          *Mob
	minX, maxX float64
	minY, maxY float64
	minZ, maxZ float64
}

func (g *pushGrid) entryOf(m *Mob) pushEntry {
	hw := m.BbWidth() / 2
	if hw > g.wide {
		g.wide = hw
	}
	if hw > g.shellWide && m.IsShulker() {
		g.shellWide = hw
	}
	return pushEntry{
		m:    m,
		minX: m.X - hw, maxX: m.X + hw,
		minY: m.Y, maxY: m.Y + m.BbHeight(),
		minZ: m.Z - hw, maxZ: m.Z + hw,
	}
}

type pushGrid struct {
	cramming        int32
	crammingSet     bool
	crowd           *PushCrowd
	cells           map[pushCellKey][]pushEntry
	dense           []pushBucket
	entries         []pushEntry
	rect            denseRect
	present         [registry.EntityTypeCount]bool
	byID            map[int32]*Mob
	mobs            []*Mob
	byIDReady       bool
	wide, shellWide float64
	caravan         []*Mob
	villagers       []*Mob
	keys            []pushCellKey
	near            []*Mob
	shove           []*Mob
	gathered        *int
	spare           [][]pushEntry
}

type pushBucket struct {
	entries []pushEntry
	spare   []pushEntry
	count   int
}

func (g *pushGrid) build(mobs []*Mob) {
	g.present = [registry.EntityTypeCount]bool{}
	if g.byIDReady {
		clear(g.byID)
		g.byIDReady = false
	}
	g.mobs = mobs
	if len(mobs) == 0 {
		return
	}
	m0 := mobs[0]
	g.present[m0.Type] = true
	minX, minZ := cellCoords(m0.X, m0.Z)
	maxX, maxZ := minX, minZ
	m0.pushCell = cellKey(minX, minZ)
	for _, m := range mobs[1:] {
		g.present[m.Type] = true
		x, z := cellCoords(m.X, m.Z)
		m.pushCell = cellKey(x, z)
		minX, minZ = min(minX, x), min(minZ, z)
		maxX, maxZ = max(maxX, x), max(maxZ, z)
	}
	if total, ok := g.rect.set(minX, maxX, minZ, maxZ, 4*len(mobs)); ok {
		g.dense = slices.Grow(g.dense, total)[:total]
		for _, m := range mobs {
			x, z := keyCoords(m.pushCell)
			g.dense[g.rect.row(x)+z-g.rect.minZ].count++
		}
		g.entries = slices.Grow(g.entries, len(mobs))[:len(mobs)]
		offset := 0
		for i := range g.dense {
			c := &g.dense[i]
			end := offset + c.count
			c.entries = g.entries[offset:offset:end]
			if cap(c.spare) >= c.count && cap(c.spare) > 0 {
				c.entries = c.spare[:0]
			}
			offset = end
		}
	}
	for i, m := range mobs {
		g.addFiled(m, i)
	}
}

func (g *pushGrid) denseIndex(cell pushCellKey) int {
	return g.rect.index(int(int32(int64(cell)>>32)), int(int32(cell)))
}

func (g *pushGrid) cell(cell pushCellKey) []pushEntry {
	if i := g.denseIndex(cell); i >= 0 {
		return g.dense[i].entries
	}
	return g.cells[cell]
}

func (g *pushGrid) setCell(cell pushCellKey, entries []pushEntry) {
	if i := g.denseIndex(cell); i >= 0 {
		g.dense[i].entries = entries
	} else {
		g.cells[cell] = entries
	}
}

var pushGrids sync.Pool

func takePushGrid(n int, gathered *int) *pushGrid {
	g, _ := pushGrids.Get().(*pushGrid)
	if g == nil {
		g = &pushGrid{cells: make(map[pushCellKey][]pushEntry, n)}
	}
	g.gathered = gathered
	return g
}

func (g *pushGrid) release() {
	g.reset()
	pushGrids.Put(g)
}

func (g *pushGrid) reset() {
	for _, c := range g.cells {
		clear(c)
		g.spare = append(g.spare, c[:0])
	}
	clear(g.cells)
	for i := range g.dense {
		c := &g.dense[i]
		clear(c.entries)
		clear(c.spare[:cap(c.spare)])
		c.entries, c.count = nil, 0
	}
	g.dense = g.dense[:0]
	clear(g.entries)
	g.entries = g.entries[:0]
	g.rect.reset()
	if g.byIDReady {
		clear(g.byID)
		g.byIDReady = false
	}
	g.mobs = nil
	clear(g.near[:cap(g.near)])
	g.near = g.near[:0]
	clear(g.shove[:cap(g.shove)])
	g.shove = g.shove[:0]
	clear(g.caravan)
	g.caravan = g.caravan[:0]
	clear(g.villagers)
	g.villagers = g.villagers[:0]
	g.wide, g.shellWide, g.gathered, g.crammingSet, g.crowd = 0, 0, nil, false, nil
}

func (g *pushGrid) file(cell pushCellKey, e pushEntry) int {
	if i := g.denseIndex(cell); i >= 0 {
		c := &g.dense[i]
		slot := len(c.entries)
		if slot == cap(c.entries) {
			c.spare = append(c.spare[:0], c.entries...)
			c.spare = append(c.spare, e)
			c.entries = c.spare
		} else {
			c.entries = append(c.entries, e)
		}
		return slot
	}
	c, ok := g.cells[cell]
	if !ok && len(g.spare) > 0 {
		c = g.spare[len(g.spare)-1]
		g.spare = g.spare[:len(g.spare)-1]
	}
	g.cells[cell] = append(c, e)
	return len(c)
}

func (g *pushGrid) addFiled(m *Mob, idx int) {
	m.pushIdx = idx
	m.pushSlot = g.file(m.pushCell, g.entryOf(m))
	if IsLlama(m.Type) && (m.inCaravan() || m.leashed()) {
		g.caravan = append(g.caravan, m)
	}
}

func (g *pushGrid) lookupByID(id int32) *Mob {
	if !g.byIDReady {
		if g.byID == nil {
			g.byID = make(map[int32]*Mob, len(g.mobs))
		}
		for _, m := range g.mobs {
			if _, ok := g.byID[m.ID]; !ok {
				g.byID[m.ID] = m
			}
		}
		g.byIDReady = true
	}
	return g.byID[id]
}

func (g *pushGrid) moved(m *Mob) {
	cell := cellOf(m.X, m.Z)
	if cell == m.pushCell {
		g.refresh(m)
		return
	}
	if c := g.cell(m.pushCell); m.pushSlot < len(c) && c[m.pushSlot].m == m {
		last := len(c) - 1
		c[m.pushSlot] = c[last]
		c[m.pushSlot].m.pushSlot = m.pushSlot
		g.setCell(m.pushCell, c[:last])
	}
	m.pushCell = cell
	m.pushSlot = g.file(cell, g.entryOf(m))
}

func (g *pushGrid) refresh(m *Mob) {
	if c := g.cell(m.pushCell); m.pushSlot < len(c) && c[m.pushSlot].m == m {
		c[m.pushSlot] = g.entryOf(m)
	}
}

// Keep snapshot order because sequential pushes can change later velocities.
func (g *pushGrid) candidates(m *Mob, inflate float64) []*Mob {
	g.gather(m, inflate)
	sortSnapshot(g.near)
	return g.near
}

// The returned slice is valid until the next grid query.
func (g *pushGrid) gather(m *Mob, inflate float64) []*Mob {
	hw := m.BbWidth() / 2
	qw, qh := hw+inflate, m.BbHeight()+inflate
	box := AABB{m.X - qw, m.Y - inflate, m.Z - qw, m.X + qw, m.Y + qh, m.Z + qw}
	return g.gatherBox(box)
}

func (g *pushGrid) collectInto(dst []*Mob, x0, x1, z0, z1 int, box AABB) []*Mob {
	seen := 0
	if g.rect.active() && len(g.cells) == 0 {
		loX, hiX, loZ, hiZ := g.rect.clip(x0, x1, z0, z1)
		for x := loX; x <= hiX; x++ {
			row := g.rect.row(x)
			for z := loZ; z <= hiZ; z++ {
				dst = overlapping(dst, g.dense[row+z-g.rect.minZ].entries, box, &seen)
			}
		}
	} else if w, h := x1-x0+1, z1-z0+1; w*h > len(g.cells)+len(g.dense) {
		g.keys = g.keys[:0]
		for k := range g.cells {
			if x, z := keyCoords(k); x >= x0 && x <= x1 && z >= z0 && z <= z1 {
				g.keys = append(g.keys, k)
			}
		}
		loX, hiX, loZ, hiZ := g.rect.clip(x0, x1, z0, z1)
		for x := loX; x <= hiX; x++ {
			row := g.rect.row(x)
			for z := loZ; z <= hiZ; z++ {
				if len(g.dense[row+z-g.rect.minZ].entries) > 0 {
					g.keys = append(g.keys, cellKey(x, z))
				}
			}
		}
		slices.SortFunc(g.keys, func(a, b pushCellKey) int {
			ax, az := keyCoords(a)
			bx, bz := keyCoords(b)
			return cmp.Or(cmp.Compare(ax, bx), cmp.Compare(az, bz))
		})
		for _, k := range g.keys {
			dst = overlapping(dst, g.cell(k), box, &seen)
		}
	} else {
		// Visit dense and overflow cells in one cell order to preserve ties.
		for x := x0; x <= x1; x++ {
			for z := z0; z <= z1; z++ {
				dst = overlapping(dst, g.cell(cellKey(x, z)), box, &seen)
			}
		}
	}
	if g.gathered != nil {
		*g.gathered += seen
	}
	return dst
}

func overlapping(dst []*Mob, c []pushEntry, box AABB, seen *int) []*Mob {
	*seen += len(c)
	for i := range c {
		o := &c[i]
		if o.crosses(box) {
			dst = append(dst, o.m)
		}
	}
	return dst
}

func (o *pushEntry) crosses(box AABB) bool {
	return box.maxX > o.minX && box.minX < o.maxX &&
		box.maxY > o.minY && box.minY < o.maxY &&
		box.maxZ > o.minZ && box.minZ < o.maxZ
}

func (g *pushGrid) anyInBox(box AABB, window SectionWindow, matches func(*Mob) bool) bool {
	const cellsPerSection = 16 / int(pushCellSide)
	x0, z0 := cellCoords(box.minX-g.wide, box.minZ-g.wide)
	x1, z1 := cellCoords(box.maxX+g.wide, box.maxZ+g.wide)
	x0, x1 = max(x0, window.loX*cellsPerSection), min(x1, (window.hiX+1)*cellsPerSection-1)
	z0, z1 = max(z0, window.loZ*cellsPerSection), min(z1, (window.hiZ+1)*cellsPerSection-1)
	for x := x0; x <= x1; x++ {
		for z := z0; z <= z1; z++ {
			entries := g.cell(cellKey(x, z))
			for i := range entries {
				o := &entries[i]
				if o.crosses(box) && matches(o.m) {
					return true
				}
			}
		}
	}
	return false
}

// The returned slice is valid until the next grid query.
func (g *pushGrid) gatherBox(box AABB) []*Mob {
	g.near = g.gatherBoxInto(g.near[:0], box, g.wide)
	return g.near
}

func (g *pushGrid) gatherBoxInto(dst []*Mob, box AABB, reach float64) []*Mob {
	x0, z0 := cellCoords(box.minX-reach, box.minZ-reach)
	x1, z1 := cellCoords(box.maxX+reach, box.maxZ+reach)
	return g.collectInto(dst, x0, x1, z0, z1, box)
}

func (g *pushGrid) huntersNear(m *Mob, follow float64, all []*Mob) []*Mob {
	side := int(2*follow/pushCellSide) + 1
	if side*side >= len(all) {
		return all
	}
	near := g.gatherBox(m.mobBox().Inflate(follow))
	sortSnapshot(near)
	return near
}

func sortSnapshot(mobs []*Mob) {
	slices.SortFunc(mobs, func(a, b *Mob) int { return cmp.Compare(a.pushIdx, b.pushIdx) })
}

func boxesOverlap(ax, ay, az, aw, ah, bx, by, bz, bw, bh float64) bool {
	hwA, hwB := aw/2, bw/2
	return ax+hwA > bx-hwB && ax-hwA < bx+hwB &&
		ay+ah > by && ay < by+bh &&
		az+hwA > bz-hwB && az-hwA < bz+hwB
}

func (m *Mob) waterAtFeet(w World) bool {
	feet := m.cell()
	return rules.IsWater(w.BlockAt(feet.X, feet.Y, feet.Z))
}

func (m *Mob) bankFall(w World, oldX, oldY, oldZ float64, inWater bool) {
	if inWater {
		m.FallDistance = 0
		return
	}
	if rules.FallResetSweep(w, m.FallDistance, player.Position{X: oldX, Y: oldY, Z: oldZ},
		player.Position{X: m.X, Y: m.Y, Z: m.Z}, false, false) {
		m.FallDistance = 0
	}
	if dy := m.Y - oldY; dy < -physicsEpsilon {
		m.FallDistance += -dy
	}
}

func (m *Mob) fallParams() (safe, multiplier float64) {
	if m.attrs != nil {
		return m.attrOr(registry.AttributeSafeFallDistance, 3), m.attrOr(registry.AttributeFallDamageMultiplier, 1)
	}
	safe = m.defaultAttribute(registry.AttributeSafeFallDistance)
	multiplier = m.defaultAttribute(registry.AttributeFallDamageMultiplier)
	return safe + rules.SafeFallDistance(m.effects.All()) - 3, multiplier
}

func (m *Mob) fallBlow(landed float64, block rules.FallEffect) (damage float64, hurt, soft bool) {
	if m.fallDamageImmune() {
		return 0, false, false
	}
	return m.fallHurt(landed, block)
}

func (m *Mob) fallHurt(landed float64, block rules.FallEffect) (damage float64, hurt, soft bool) {
	safe, multiplier := m.fallParams()
	d := 0.0
	if landed > 0 {
		d = rules.FallDamage(landed*block.Scale+block.Offset, safe, multiplier*block.Modifier)
	}
	if m.Type == TypeFrog {
		d -= 5
	}
	if m.Type == TypeGoat && d > 0 {
		d -= goatFallReduction
	}
	if d <= 0 {
		return 0, false, false
	}
	result := m.plainHurt(d, block.DamageType, false)
	if result.BodyHurt {
		m.noteFallHurt(block.DamageType, landed)
	}
	return d, result.BodyHurt, result.Softened
}

func (m *Mob) LandOnCart(landed float64, block rules.FallEffect) (damage float64, hurt, soft bool) {
	return m.fallBlow(landed, block)
}

type CollisionRule int32

const (
	CollideAlways CollisionRule = iota
	CollideNever
	PushOtherTeams
	PushOwnTeam
)

func PushableBy(ownTeam string, ownRule CollisionRule, theirTeam string, theirRule CollisionRule) bool {
	if ownRule == CollideNever || theirRule == CollideNever {
		return false
	}
	sameTeam := ownTeam != "" && ownTeam == theirTeam
	if (ownRule == PushOwnTeam || theirRule == PushOwnTeam) && sameTeam {
		return false
	}
	return (ownRule != PushOtherTeams && theirRule != PushOtherTeams) || sameTeam
}

func computeModifiedFriction(friction, modifier float32) float32 {
	return max(0, min(1, 1-(1-friction)*modifier))
}

func (m *Mob) airDrags() (horizontal, vertical float64) {
	modifier := 1.0
	if m.Type == TypeSulfurCube {
		modifier = m.sulfurProf().drag
	}
	mod := float32(m.attrOr(registry.AttributeAirDragModifier, modifier))
	horizontal = float64(computeModifiedFriction(0.91, mod))
	if m.SulfurCubeFilled() {
		return horizontal, horizontal
	}
	return horizontal, float64(computeModifiedFriction(0.98, mod))
}

func (m *Mob) bounciness() float64 {
	base := 0.0
	if m.Type == TypeSulfurCube {
		base = m.sulfurProf().bounciness
	}
	return m.attrOr(registry.AttributeBounciness, base)
}

func (m *Mob) bounceOnLanding(w World, moved float64) float64 {
	gravity := m.effectiveGravity()
	if -m.VY <= gravity {
		return 0
	}
	state := rules.OnPos(w, m.X, m.Y, m.Z, m.BbWidth()/2)
	rest := 0.0
	if !registry.BlockOf(state).InTag(registry.TagIDSuppressesBounce) {
		rest = math.Max(m.bounciness(), rules.BlockBounceRestitution(state, true))
	}
	_, drag := m.airDrags()
	return rules.BouncedFall(m.VY, moved, gravity, drag, rest)
}

func (m *Mob) bounceOffCeiling(moved float64) float64 {
	rest := m.bounciness()
	if rest <= 0 || m.VY == 0 {
		return 0
	}
	_, drag := m.airDrags()
	return rules.RestitutedMovement(m.VY, moved, m.effectiveGravity(), drag, rest)
}

func (m *Mob) bounceOffWall(v float64) float64 {
	return -v * m.bounciness()
}
