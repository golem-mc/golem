package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	MinecartHalfWidth = float64(float32(0.98) / 2)
	MinecartHeight    = float64(float32(0.7))
	MinecartSeatY     = 0.1875

	MinecartTrackingRange  = 8
	MinecartUpdateInterval = 3

	MinecartMaxRailSpeed  = 0.4
	MinecartMaxWaterSpeed = 0.2
	MinecartRiderSlow     = 0.75

	minecartGravity     = 0.04
	minecartWaterFactor = 0.005

	minecartRiddenSlowdown = 0.997
	minecartEmptySlowdown  = 0.96

	minecartSlideSpeed = 0.0078125

	minecartBoost = 0.06
	minecartStart = 0.02

	minecartHaltSpeed = 0.03

	MinecartHurtTicks      = 10
	MinecartBreakDamage    = 40.0
	MinecartShakeDamage    = 50.0
	MinecartBlowFactor     = 10.0
	MinecartHurtDirDefault = 1

	minecartGroundFriction = 0.5
	minecartAirDrag        = 0.95
	minecartAirDragFloat   = float64(float32(0.95))

	minecartWaterSlowdown = 0.95
)

var railExits = map[string][2][3]int32{
	"north_south":     {{0, 0, -1}, {0, 0, 1}},
	"east_west":       {{-1, 0, 0}, {1, 0, 0}},
	"ascending_east":  {{-1, -1, 0}, {1, 0, 0}},
	"ascending_west":  {{-1, 0, 0}, {1, -1, 0}},
	"ascending_north": {{0, 0, -1}, {0, -1, 1}},
	"ascending_south": {{0, -1, -1}, {0, 0, 1}},
	"south_east":      {{0, 0, 1}, {1, 0, 0}},
	"south_west":      {{0, 0, 1}, {-1, 0, 0}},
	"north_west":      {{0, 0, -1}, {-1, 0, 0}},
	"north_east":      {{0, 0, -1}, {1, 0, 0}},
}

type Minecart struct {
	stride   stepState
	Movement MovementEvent
	waterEntry

	Splash   *WaterSplash
	bounced  bool
	bounceFx bool

	ID int32
	Place
	VX, VY, VZ              float64
	Yaw                     float32
	OnGround                bool
	fallDistance            float64
	LandedFall              float64
	HorizontalCollision     bool
	FireTicks               int
	TicksFrozen             int
	LavaHurts, Extinguishes int
	DousedCauldrons         [][3]int32
	MeltedSnow              [][3]int32
	burnHurt                func(float64, registry.DamageType, bool) bool
	Slides                  int

	NoGravity    bool
	Invulnerable bool

	HurtTime   int32
	HurtDir    int32
	HurtDamage float64
	Flipped    bool
	FirstTick  bool

	ShakesOnActivator bool
	Activated         bool
	OnActivator       bool
	ActivatorPowered  bool
	NoLoot            bool
	Dead              bool

	Slowdown float64

	IntentX, IntentZ float64

	Furnace    *FurnaceCart
	Snowflakes []int32

	water, lava fluidTracker
	stuck       stuckFactor
}

func NewMinecart(id int32, x, y, z float64) *Minecart {
	return &Minecart{ID: id, X: x, Y: y, Z: z, HurtDir: MinecartHurtDirDefault, FirstTick: true}
}

func (m *Minecart) maxSpeed(inWater bool) float64 {
	speed := MinecartMaxRailSpeed
	if inWater {
		speed = MinecartMaxWaterSpeed
	}
	if m.Furnace != nil {
		if inWater {
			return speed * furnaceWaterSpeed
		}
		return speed * furnaceLandSpeed
	}
	return speed
}

func (m *Minecart) gravity(inWater bool) float64 {
	if m.NoGravity {
		return 0
	}
	if inWater {
		return minecartWaterFactor
	}
	return minecartGravity
}

func (m *Minecart) Box() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	return m.X - MinecartHalfWidth, m.Y, m.Z - MinecartHalfWidth,
		m.X + MinecartHalfWidth, m.Y + MinecartHeight, m.Z + MinecartHalfWidth
}

func (m *Minecart) EyePosition() (x, y, z float64) {
	return m.X, m.Y + MinecartHeight*0.85, m.Z
}

func (m *Minecart) Push(vx, vy, vz float64) {
	m.VX += vx
	m.VY += vy
	m.VZ += vz
}

func MinecartTarget(id, entityType int32, m *Minecart) ArrowTarget {
	minX, minY, minZ, maxX, maxY, maxZ := m.Box()
	return ArrowTarget{
		EntityID: id,
		Type:     entityType,
		MinX:     minX, MinY: minY, MinZ: minZ,
		MaxX: maxX, MaxY: maxY, MaxZ: maxZ,
		RootVehicle: id,
	}
}

func (m *Minecart) CapFall() { CapFallAccumulation(m.VY, &m.fallDistance) }

func (m *Minecart) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	return m.Box()
}

func (m *Minecart) TakeDamage(amount float64, creative bool) bool {
	return m.Hurt(amount, rules.DamageTypeGeneric, creative)
}

func (m *Minecart) Hurt(amount float64, damageType registry.DamageType, creative bool) bool {
	if m.Dead || (m.Invulnerable && !creative && !rules.InvulnerabilityBypassed(damageType)) {
		return false
	}
	m.HurtDir = -m.HurtDir
	m.HurtTime = MinecartHurtTicks
	m.HurtDamage += amount * MinecartBlowFactor
	if creative {
		m.Dead = true
		m.NoLoot = true
	} else if m.HurtDamage > MinecartBreakDamage {
		m.Dead = true
	}
	return true
}

func (m *Minecart) StepWithHurt(w World, ridden bool, hurt func(float64, registry.DamageType, bool) bool) {
	m.burnHurt = hurt
	defer func() { m.burnHurt = nil }()
	m.Step(w, ridden)
}

func (m *Minecart) contactHurt(amount float64, damageType registry.DamageType, creative bool) bool {
	if m.burnHurt != nil {
		return m.burnHurt(amount, damageType, creative)
	}
	return m.Hurt(amount, damageType, creative)
}

func (m *Minecart) Step(w World, ridden bool) {
	m.LavaHurts, m.Extinguishes, m.Slides = 0, 0, 0
	m.DousedCauldrons, m.MeltedSnow = m.DousedCauldrons[:0], m.MeltedSnow[:0]
	m.Snowflakes = m.Snowflakes[:0]
	m.Splash = nil
	m.Movement = MovementEvent{}
	if m.Dead {
		return
	}
	m.FirstTick = false
	if m.HurtTime > 0 {
		m.HurtTime--
	}
	if m.HurtDamage > 0 {
		m.HurtDamage--
	}
	if m.Y < float64(w.MinY())-64 {
		m.Dead = true
		m.NoLoot = true
		return
	}
	inWater := m.water.height > 0

	oldYaw := m.Yaw
	oldX, oldY, oldZ := m.X, m.Y, m.Z
	m.VY -= m.gravity(inWater)

	posX, posY, posZ, state := m.railCell(w)
	if shape := railShapeOf(state); shape != "" {
		m.moveAlongTrack(w, posX, posY, posZ, state, shape, inWater, ridden)
		if registry.BlockOf(state) == registry.BlockActivatorRail {
			m.OnActivator = true
			m.ActivatorPowered = registry.StatePowered(state)
		}
		if m.ShakesOnActivator && m.OnActivator && m.ActivatorPowered {
			m.Activated = true
			if m.HurtTime == 0 {
				m.HurtDir = -m.HurtDir
				m.HurtTime = MinecartHurtTicks
				m.HurtDamage = MinecartShakeDamage
			}
		}
	} else {
		m.comeOffTrack(w, inWater)
	}

	m.bubbleColumns(w, bodyMove{oldX, oldY, oldZ, m.X, m.Y, m.Z, m.X - oldX, m.Z - oldZ, true})
	m.blockEffects(w)
	m.Splash = m.step(w, m.cartBox(), m.VX, m.VY, m.VZ)
	updateFluid(w, m.cartBox(), m.X, m.Y+MinecartHeight, m.Z, true, &m.water, &m.lava)
	m.VX, m.VY, m.VZ = applyCurrents(w, &m.water, &m.lava, m.VX, m.VY, m.VZ)
	if BoxInLava(w, m.X, m.Y, m.Z, MinecartHalfWidth*2, MinecartHeight) {
		m.FireTicks = max(m.FireTicks, fireTicksLava)
		if m.Dead || m.contactHurt(float64(lavaDamage), rules.DamageTypeLava, false) {
			m.LavaHurts++
		}
		m.fallDistance *= 0.5
	}

	xDiff, zDiff := oldX-m.X, oldZ-m.Z
	if xDiff*xDiff+zDiff*zDiff > 0.001 {
		m.Yaw = float32(math.Atan2(zDiff, xDiff) * 180 / math.Pi)
		if m.Flipped {
			m.Yaw += 180
		}
	}
	if rotDiff := math.Mod(float64(m.Yaw-oldYaw)+540, 360) - 180; rotDiff < -170 || rotDiff >= 170 {
		m.Yaw += 180
		m.Flipped = !m.Flipped
	}
	m.Yaw = float32(math.Mod(float64(m.Yaw), 360))
}

func (m *Minecart) blockEffects(w World) {
	if m.OnGround {
		slimeStep(w, m.X, m.Y, m.Z, MinecartHalfWidth, m.VY, &m.VX, &m.VZ)
	}
	sideways := m.VX != 0 || m.VZ != 0
	move := bodyMove{fx: m.X, fy: m.Y, fz: m.Z, tx: m.X, ty: m.Y, tz: m.Z}
	rel := AABB{-MinecartHalfWidth, 0, -MinecartHalfWidth, MinecartHalfWidth, MinecartHeight, MinecartHalfWidth}
	burns, fizzles := vehicleBurnPass(w, move, rel, &m.FireTicks, &m.TicksFrozen, &m.Dead, m.contactHurt, func(x, y, z int32, state uint16, _ int, _ AABB, _, _, _ float64) bool {
		if honeySlideCell(state, x, y, z, m.X, m.Y, m.Z, 2*MinecartHalfWidth, m.OnGround, &m.VX, &m.VY, &m.VZ, &m.fallDistance) {
			m.Slides++
		}
		if insideNonLiving(state, sideways, &m.stuck) {
			m.Snowflakes = append(m.Snowflakes, y)
		}
		return true
	}, &m.DousedCauldrons, &m.MeltedSnow)
	m.LavaHurts += burns
	m.Extinguishes += fizzles
}

func (m *Minecart) bubbleColumns(w World, move bodyMove) {
	var spots []bubbleSpot
	rel := AABB{-MinecartHalfWidth, 0, -MinecartHalfWidth, MinecartHalfWidth, MinecartHeight, MinecartHalfWidth}
	walkInside(w, []bodyMove{move}, rel, func(x, y, z int32, state uint16, _ int, from AABB, dx, dy, dz float64) bool {
		m.VY, _ = projectileBubblePush(w, x, y, z, state, from, dx, dy, dz, m.VY, true, &spots)
		return true
	})
}

func (m *Minecart) cartBox() AABB {
	return AABB{m.X - MinecartHalfWidth, m.Y, m.Z - MinecartHalfWidth,
		m.X + MinecartHalfWidth, m.Y + MinecartHeight, m.Z + MinecartHalfWidth}
}

func (m *Minecart) railCell(w World) (x, y, z int32, state uint16) {
	x, y, z = int32(math.Floor(m.X)), int32(math.Floor(m.Y)), int32(math.Floor(m.Z))
	if below := w.BlockAt(x, y-1, z); railShapeOf(below) != "" {
		return x, y - 1, z, below
	}
	return x, y, z, w.BlockAt(x, y, z)
}

func railShapeOf(state uint16) string {
	if !registry.BlockOf(state).InTag(railBlocks) {
		return ""
	}
	return registry.StateValue(state, registry.PropShape)
}

func (m *Minecart) moveAlongTrack(w World, posX, posY, posZ int32, state uint16, shape string, inWater, ridden bool) {
	m.fallDistance = 0
	x, y, z := m.X, m.Y, m.Z
	oldPos, oldOK := m.railPoint(w, x, y, z)
	y = float64(posY)

	powerTrack, haltTrack := false, false
	poweredRail := registry.BlockOf(state) == registry.BlockPoweredRail
	if poweredRail && registry.StatePowered(state) {
		powerTrack = true
	} else if poweredRail {
		haltTrack = true
	}

	slide := minecartSlideSpeed
	if inWater {
		slide *= 0.2
	}
	switch shape {
	case "ascending_east":
		m.VX -= slide
		y++
	case "ascending_west":
		m.VX += slide
		y++
	case "ascending_north":
		m.VZ += slide
		y++
	case "ascending_south":
		m.VZ -= slide
		y++
	}

	exits := railExits[shape]
	xD := float64(exits[1][0] - exits[0][0])
	zD := float64(exits[1][2] - exits[0][2])
	length := math.Sqrt(xD*xD + zD*zD)
	if m.VX*xD+m.VZ*zD < 0 {
		xD, zD = -xD, -zD
	}
	pow := math.Min(2, math.Hypot(m.VX, m.VZ))
	m.VX, m.VZ = pow*xD/length, pow*zD/length

	if (m.IntentX != 0 || m.IntentZ != 0) && m.VX*m.VX+m.VZ*m.VZ < 0.01 {
		m.VX += m.IntentX * 0.001
		m.VZ += m.IntentZ * 0.001
		haltTrack = false
	}
	if haltTrack {
		if speed := math.Hypot(m.VX, m.VZ); speed < minecartHaltSpeed {
			m.VX, m.VZ = 0, 0
		} else {
			m.VX *= 0.5
			m.VZ *= 0.5
		}
	}

	x0 := float64(posX) + 0.5 + float64(exits[0][0])*0.5
	z0 := float64(posZ) + 0.5 + float64(exits[0][2])*0.5
	x1 := float64(posX) + 0.5 + float64(exits[1][0])*0.5
	z1 := float64(posZ) + 0.5 + float64(exits[1][2])*0.5
	spanX, spanZ := x1-x0, z1-z0
	progress := 0.0
	switch {
	case spanX == 0:
		progress = z - float64(posZ)
	case spanZ == 0:
		progress = x - float64(posX)
	default:
		progress = ((x-x0)*spanX + (z-z0)*spanZ) * 2
	}
	m.SetPos(x0+spanX*progress, y, z0+spanZ*progress)

	scale := 1.0
	if ridden {
		scale = MinecartRiderSlow
	}
	maxSpeed := m.maxSpeed(inWater)
	dx, _, dz, held := m.stuck.scale(clampStep(m.VX*scale, maxSpeed), 0, clampStep(m.VZ*scale, maxSpeed))
	if held {
		m.VX, m.VY, m.VZ = 0, 0, 0
	}
	fromX, fromZ := m.X, m.Z
	box, _, xBlocked, zBlocked := collideHorizontal(w, fallCtx(m.fallDistance), m.cartBox(), dx, dz)
	m.SetPos((box.minX+box.maxX)/2, m.Y, (box.minZ+box.maxZ)/2)
	// Emit before the lane projection changes Y and the supporting block.
	m.Movement = m.stride.vehicleEvent(w, bodyMove{fx: fromX, fy: m.Y, fz: fromZ, tx: m.X, ty: m.Y, tz: m.Z}, MinecartHalfWidth, false, true, inWater)
	m.HorizontalCollision = xBlocked || zBlocked
	if xBlocked {
		m.VX = 0
	}
	if zBlocked {
		m.VZ = 0
	}
	m.blockEffects(w)
	floorX := int32(math.Floor(m.X)) - posX
	floorZ := int32(math.Floor(m.Z)) - posZ
	m.OnGround = false
	if exits[0][1] != 0 && floorX == exits[0][0] && floorZ == exits[0][2] {
		m.Y += float64(exits[0][1])
	} else if exits[1][1] != 0 && floorX == exits[1][0] && floorZ == exits[1][2] {
		m.Y += float64(exits[1][1])
	}

	slowdown := minecartEmptySlowdown
	if ridden {
		slowdown = minecartRiddenSlowdown
	}
	if m.Slowdown != 0 {
		slowdown = m.Slowdown
	}
	if inWater {
		slowdown *= minecartWaterSlowdown
	}
	if m.Furnace != nil {
		m.VX, m.VZ = m.Furnace.Slowdown(m.VX, -m.gravity(inWater), m.VZ, inWater)
	}
	m.VX *= slowdown
	m.VY = 0
	m.VZ *= slowdown

	newPos, newOK := m.railPoint(w, m.X, m.Y, m.Z)
	if newOK && oldOK {
		speed := (oldPos[1] - newPos[1]) * 0.05
		if horizontal := math.Hypot(m.VX, m.VZ); horizontal > 0 {
			m.VX *= (horizontal + speed) / horizontal
			m.VZ *= (horizontal + speed) / horizontal
		}
		m.Y = newPos[1]
	}

	floorX, floorZ = int32(math.Floor(m.X))-posX, int32(math.Floor(m.Z))-posZ
	if floorX != 0 || floorZ != 0 {
		speed := math.Hypot(m.VX, m.VZ)
		m.VX = speed * float64(floorX)
		m.VZ = speed * float64(floorZ)
	}

	if powerTrack {
		if speed := math.Hypot(m.VX, m.VZ); speed > 0.01 {
			m.VX += m.VX / speed * minecartBoost
			m.VZ += m.VZ / speed * minecartBoost
		} else {
			dx, dz := m.VX, m.VZ
			toWest := conductorAt(w, posX-1, posY, posZ)
			toEast := conductorAt(w, posX+1, posY, posZ)
			toNorth := conductorAt(w, posX, posY, posZ-1)
			toSouth := conductorAt(w, posX, posY, posZ+1)
			switch shape {
			case "east_west":
				if toWest {
					dx = minecartStart
				} else if toEast {
					dx = -minecartStart
				}
			case "north_south":
				if toNorth {
					dz = minecartStart
				} else if toSouth {
					dz = -minecartStart
				}
			default:
				return
			}
			m.VX, m.VZ = dx, dz
		}
	}
}

func conductorAt(w World, x, y, z int32) bool {
	if c, ok := w.(interface{ ConductorAt(x, y, z int32) bool }); ok {
		return c.ConductorAt(x, y, z)
	}
	return registry.IsRedstoneConductorState(w.BlockAt(x, y, z))
}

func clampStep(v, max float64) float64 {
	return math.Max(-max, math.Min(max, v))
}

func (m *Minecart) comeOffTrack(w World, inWater bool) {
	maxSpeed := m.maxSpeed(inWater)
	m.VX = clampStep(m.VX, maxSpeed)
	m.VZ = clampStep(m.VZ, maxSpeed)
	if m.OnGround {
		m.VX *= minecartGroundFriction
		m.VY *= minecartGroundFriction
		m.VZ *= minecartGroundFriction
	}
	ctx, startY := fallCtx(m.fallDistance), m.Y
	fromX, fromZ := m.X, m.Z
	dx, dy, dz, held := m.stuck.scale(m.VX, m.VY, m.VZ)
	if held {
		m.VX, m.VY, m.VZ = 0, 0, 0
	}
	box, _, yBlocked := clipMove(w, ctx, m.cartBox(), axisY, dy)
	box, _, xBlocked, zBlocked := collideHorizontal(w, ctx, box, dx, dz)
	m.SetPos((box.minX+box.maxX)/2, box.minY, (box.minZ+box.maxZ)/2)
	m.OnGround = yBlocked && dy < 0
	m.Movement = m.stride.vehicleEvent(w, bodyMove{fx: fromX, fy: startY, fz: fromZ, tx: m.X, ty: m.Y, tz: m.Z}, MinecartHalfWidth, m.OnGround, false, inWater)
	m.HorizontalCollision = xBlocked || zBlocked
	if m.OnGround && m.water.height <= 0 {
		if fall := m.fallDistance + math.Max(startY-m.Y, 0); fall > 0 {
			m.LandedFall = fall
		}
	}
	bankFall(&m.fallDistance, startY, m.Y, m.OnGround)
	if yBlocked {
		if dy < 0 {
			m.VY = bounceOffGround(w, m.X, m.Y, m.Z, MinecartHalfWidth, m.VY, m.Y-startY, m.gravity(inWater), minecartAirDragFloat, false)
			if m.VY > 0 {
				m.bounced, m.bounceFx = true, true
			}
		} else {
			m.VY = 0
		}
	}
	if xBlocked {
		m.VX = 0
	}
	if zBlocked {
		m.VZ = 0
	}
	f := blockSpeedFactor(w, m.X, m.Y, m.Z)
	m.VX *= f
	m.VZ *= f
	m.bubbleColumns(w, bodyMove{fromX, startY, fromZ, m.X, m.Y, m.Z, dx, dz, !held})
	m.blockEffects(w)
	if !m.OnGround {
		m.VX *= minecartAirDrag
		m.VY *= minecartAirDrag
		m.VZ *= minecartAirDrag
	}
}

func (m *Minecart) railPoint(w World, x, y, z float64) ([3]float64, bool) {
	xt, yt, zt := int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))
	state := w.BlockAt(xt, yt-1, zt)
	shape := railShapeOf(state)
	if shape != "" {
		yt--
	} else {
		state = w.BlockAt(xt, yt, zt)
		shape = railShapeOf(state)
		if shape == "" {
			return [3]float64{}, false
		}
	}
	exits := railExits[shape]
	x0 := float64(xt) + 0.5 + float64(exits[0][0])*0.5
	y0 := float64(yt) + 0.0625 + float64(exits[0][1])*0.5
	z0 := float64(zt) + 0.5 + float64(exits[0][2])*0.5
	x1 := float64(xt) + 0.5 + float64(exits[1][0])*0.5
	y1 := float64(yt) + 0.0625 + float64(exits[1][1])*0.5
	z1 := float64(zt) + 0.5 + float64(exits[1][2])*0.5
	spanX, spanZ := x1-x0, z1-z0
	spanY := (y1 - y0) * 2
	progress := 0.0
	switch {
	case spanX == 0:
		progress = z - float64(zt)
	case spanZ == 0:
		progress = x - float64(xt)
	default:
		progress = ((x-x0)*spanX + (z-z0)*spanZ) * 2
	}
	x = x0 + spanX*progress
	y = y0 + spanY*progress
	z = z0 + spanZ*progress
	if spanY < 0 {
		y++
	} else if spanY > 0 {
		y += 0.5
	}
	return [3]float64{x, y, z}, true
}

func (m *Minecart) directionIndex() int32 {
	return int32(math.Floor(float64(m.Yaw)*4/360+0.5)) & 3
}

func (m *Minecart) MotionDir() (dx, dz int32) {
	steps := [4][2]int32{{0, 1}, {-1, 0}, {0, -1}, {1, 0}}
	d := m.directionIndex()
	if m.Flipped {
		d = (d + 2) & 3
	}
	d = (d + 1) & 3
	return steps[d][0], steps[d][1]
}

func (m *Minecart) Crosses(box AABB) bool {
	return NewAABB(m.Box()).Crosses(box)
}

func (m *Minecart) PickupBox() (AABB, bool) {
	if !m.Moving() {
		return AABB{}, false
	}
	return m.CartPushBox(), true
}

func (m *Minecart) Moving() bool {
	return m.VX*m.VX+m.VZ*m.VZ >= 0.01
}

func MinecartBoardable(m *Mob) bool {
	return m.Pushable() && m.Type != TypeIronGolem && m.Type != TypeWither && m.CanRide() && m.BoardingCooldown <= 0
}

const (
	cartPushDeadband = float64(float32(1e-4))
	cartPushScale    = float64(float32(0.1))
	cartFacingDot    = float64(float32(0.8))
	vecNormalizeMin  = float64(float32(1e-5))
)

func (m *Minecart) PushFrom(x, z float64, other *Minecart) (bx, bz float64) {
	xa, za := x-m.X, z-m.Z
	dd := xa*xa + za*za
	if dd < cartPushDeadband {
		return 0, 0
	}
	dd = math.Sqrt(dd)
	xa /= dd
	za /= dd
	pow := min(1/dd, 1)
	xa *= pow
	za *= pow
	xa *= cartPushScale
	za *= cartPushScale
	xa *= 0.5
	za *= 0.5
	if other != nil {
		m.pushOtherMinecart(other, xa, za)
		return 0, 0
	}
	m.VX += -xa
	m.VZ += -za
	return xa / 4, za / 4
}

func (m *Minecart) pushOtherMinecart(other *Minecart, xa, za float64) {
	dirX, dirZ := normalizeXZ(other.X-m.X, other.Z-m.Z)
	rad := float64(m.Yaw * (float32(math.Pi) / 180))
	faceX, faceZ := normalizeXZ(float64(world.MthCos(rad)), float64(world.MthSin(rad)))
	if math.Abs(dirX*faceX+dirZ*faceZ) < cartFacingDot {
		return
	}
	mx, mz := m.VX, m.VZ
	ox, oz := other.VX, other.VZ
	switch {
	case other.Furnace != nil && m.Furnace == nil:
		m.VX, m.VZ = mx*0.2+(ox-xa), mz*0.2+(oz-za)
		other.VX, other.VZ = ox*0.95, oz*0.95
	case other.Furnace == nil && m.Furnace != nil:
		other.VX, other.VZ = ox*0.2+(mx+xa), oz*0.2+(mz+za)
		m.VX, m.VZ = mx*0.95, mz*0.95
	default:
		xdd, zdd := (ox+mx)/2, (oz+mz)/2
		m.VX, m.VZ = mx*0.2+(xdd-xa), mz*0.2+(zdd-za)
		other.VX, other.VZ = ox*0.2+(xdd+xa), oz*0.2+(zdd+za)
	}
}

func normalizeXZ(x, z float64) (float64, float64) {
	d := math.Sqrt(x*x + z*z)
	if d < vecNormalizeMin {
		return 0, 0
	}
	return x / d, z / d
}

func (m *Minecart) ShovedBy(x, z float64, free bool) (bx, bz float64) {
	bx, bz = PushApart(m.X, m.Z, x, z)
	if free {
		m.VX -= bx
		m.VZ -= bz
	}
	return bx, bz
}

func (m *Minecart) CartPushBox() AABB {
	const grow = float64(float32(0.2))
	return NewAABB(m.Box()).inflate(grow, 0, grow)
}

func (m *Mob) PushesCarts() bool {
	return !m.Dead && !m.gone && !m.RidesVehicle && m.Type != TypeVex
}

func (m *Minecart) TakeBounce() bool {
	n := m.bounced
	m.bounced = false
	return n
}

func (b *Minecart) FallDistance() float64 { return b.fallDistance }

func (b *Minecart) SetFallDistance(d float64) { b.fallDistance = d }

func (m *Minecart) TakeBounceEffect() bool {
	n := m.bounceFx
	m.bounceFx = false
	return n
}
