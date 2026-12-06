package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const (
	rangedAttackRadiusSq = 15.0 * 15.0
	rangedWalkFactor     = 1.0
	rangedDrawTicks      = 20
	rangedInterval       = 40
	rangedIntervalHard   = 20

	strafeRethinkTicks    = 20
	strafeFlipChance      = 0.3
	strafeBackOffFraction = 0.75
	strafePressFraction   = 0.25

	strafeForwardShare = 0.5
	strafeSideShare    = 0.5

	rangedSeeTicks  = 20
	rangedSeeGiveUp = -60

	rangedArrowPower                   = 1.6
	rangedArrowAimLift                 = 0.20000000298023224
	rangedArrowInaccuracy              = 14.0
	rangedInaccuracyPerDifficultyLevel = 4.0
)

type rangedAttackGoal struct {
	m          *Mob
	walk       float64
	attackTime int
	seeTime    int
	drawn      int

	strafingClockwise bool
	strafingBackwards bool
	strafingTime      int
}

func (g *rangedAttackGoal) CanStart(*tickView) bool {
	return g.m.TargetID != 0 && g.m.holdsBow()
}

func isHeldWeapon(stack protocol.ItemStack, weapon registry.Item) bool {
	return registry.Item(stack.ItemID) == weapon && !stack.Empty()
}

func (m *Mob) weaponHoldingSlot(weapon registry.Item) int {
	if isHeldWeapon(m.MainHand, weapon) {
		return protocol.EquipMainHand
	}
	return protocol.EquipOffHand
}

func (m *Mob) startUsingWeapon(weapon registry.Item) int {
	slot := m.weaponHoldingSlot(weapon)
	m.SetMetadataUseOffHand(slot == protocol.EquipOffHand)
	m.setUsingItem(true)
	return slot
}

func (m *Mob) setUsingItem(using bool) {
	if m.UsingItem == using {
		return
	}
	m.SetMetadataUsingItem(using)
	stack := m.MainHand
	if m.UseOffHand {
		stack = m.OffHand
	}
	if !registry.StackInteractVibrations(stack) {
		return
	}
	kind := MobUseFinished
	if using {
		kind = MobUseStarted
	}
	m.useEvents = append(m.useEvents, kind)
}

func (m *Mob) drainUseEvents(events []MobEvent) []MobEvent {
	for _, kind := range m.useEvents {
		events = append(events, MobEvent{Mob: m, Kind: kind})
	}
	m.useEvents = m.useEvents[:0]
	return events
}

func (m *Mob) holdsBow() bool {
	return isHeldWeapon(m.MainHand, registry.ItemBow) || isHeldWeapon(m.OffHand, registry.ItemBow)
}

func (g *rangedAttackGoal) Start(*tickView) {
	g.m.SetMetadataAggressive(true)
}

func (g *rangedAttackGoal) ShouldContinue(t *tickView) bool {
	return (g.m.TargetID != 0 || len(g.m.navOf().nav.path) > 0) && g.m.holdsBow()
}

func (g *rangedAttackGoal) Stop(*tickView) {
	g.m.SetMetadataAggressive(false)
	g.seeTime = 0
	g.attackTime = -1
	g.m.setUsingItem(false)
	g.m.stopSeeking()
}

func (g *rangedAttackGoal) Tick(t *tickView) {
	p := g.m.targetIn(t)
	if p == nil {
		return
	}
	dx, dy, dz := p.X-g.m.X, p.Y-g.m.Y, p.Z-g.m.Z
	distanceSq := dx*dx + dy*dy + dz*dz
	seen := g.m.seesTarget(t.w, p)

	if (g.seeTime > 0) != seen {
		g.seeTime = 0
	}
	if seen {
		g.seeTime++
	} else {
		g.seeTime--
	}

	if distanceSq <= rangedAttackRadiusSq && g.seeTime >= rangedSeeTicks {
		g.m.stopSeeking()
		g.strafingTime++
	} else {
		walk := g.walk
		if walk == 0 {
			walk = rangedWalkFactor
		}
		g.m.seekTo(t.w, p.X, p.Y, p.Z, walk, navReach)
		g.strafingTime = -1
	}

	if g.strafingTime >= strafeRethinkTicks {
		if g.m.Rand.Float64() < strafeFlipChance {
			g.strafingClockwise = !g.strafingClockwise
		}
		if g.m.Rand.Float64() < strafeFlipChance {
			g.strafingBackwards = !g.strafingBackwards
		}
		g.strafingTime = 0
	}

	gdx, gdz := p.X-g.m.X, p.Z-g.m.Z
	yaw := float32(yawToward(gdx, gdz))
	if gdx != 0 || gdz != 0 {
		g.m.HeadYaw = turnToward(g.m.HeadYaw, yaw, headTurnSpeed)
	}
	g.m.Pitch = turnToward(g.m.Pitch,
		float32(pitchToward(gdx, p.Y+p.eyeHeight()-(g.m.Y+g.m.EyeHeight()), gdz)), headTurnSpeed)

	if g.strafingTime > -1 {
		if distanceSq > rangedAttackRadiusSq*strafeBackOffFraction {
			g.strafingBackwards = false
		} else if distanceSq < rangedAttackRadiusSq*strafePressFraction {
			g.strafingBackwards = true
		}
		g.strafe(t.w, g.strafingBackwards, g.strafingClockwise)

		// Turn the mount before the rider because strafe uses the mount's body yaw.
		bodyYaw := yaw
		if gdx == 0 && gdz == 0 {
			bodyYaw = -90
		}
		if v := g.m.Vehicle; v != nil && v.controllingPassenger() == g.m {
			v.Yaw = turnToward(v.Yaw, bodyYaw, headTurnSpeed)
		}
		g.m.Yaw = turnToward(g.m.Yaw, bodyYaw, headTurnSpeed)
	}

	if g.m.UsingItem {
		if !seen && g.seeTime < rangedSeeGiveUp {
			g.m.setUsingItem(false)
			g.drawn = 0
		} else {
			g.drawn++
			if seen && g.drawn >= rangedDrawTicks {
				g.m.setUsingItem(false)
				g.drawn = 0
				g.shoot(t, p)
				g.attackTime = g.m.rangedIntervalFor(t.w.Difficulty())
			}
		}
	} else {
		g.attackTime--
		if g.attackTime <= 0 && g.seeTime >= rangedSeeGiveUp {
			g.m.startUsingWeapon(registry.ItemBow)
			g.drawn = 0
		}
	}
}

func arrowAim(m *Mob, p *Player, lift, below float64) (ox, oy, oz, ax, ay, az float64) {
	ox, oy, oz = m.X, m.Y+m.EyeHeight()-below, m.Z
	_, h, _ := p.box()
	ax, ay, az = p.X-ox, p.Y+h/3-oy, p.Z-oz
	ay += math.Sqrt(ax*ax+az*az) * lift
	return
}

func (g *rangedAttackGoal) shoot(t *tickView, p *Player) {
	m := g.m
	originX, originY, originZ, aimX, aimY, aimZ := arrowAim(m, p, rangedArrowAimLift, ArrowSpawnBelow)
	inaccuracy := rangedArrowInaccuracy - rangedInaccuracyPerDifficultyLevel*float64(t.w.Difficulty())
	vx, vy, vz := ShootVelocity(aimX, aimY, aimZ, rangedArrowPower, inaccuracy, m.Rand)
	damage := MobArrowDamage(1.0, t.w.Difficulty(), m.Rand)
	pitch := float32(1 / (m.Rand.Float32()*0.4 + 0.8))
	t.events = append(t.events, MobEvent{
		Mob:  m,
		Kind: MobShotArrow,
		X:    originX, Y: originY, Z: originZ,
		VX: vx, VY: vy, VZ: vz,
		Damage: damage,
		Pitch:  pitch,
		Player: *p,
		Effect: m.kind().arrowEffect,
	})
}

func (g *rangedAttackGoal) strafe(w World, backwards, clockwise bool) {
	forwards := strafeForwardShare
	if backwards {
		forwards = -forwards
	}
	side := -strafeSideShare
	if clockwise {
		side = strafeSideShare
	}
	g.m.navOf().strafeInput(w, forwards, side)
}

func (m *Mob) strafeInput(w World, forwards, right float64) {
	yaw := float64(m.Yaw) * math.Pi / 180
	sin, cos := math.Sin(yaw), math.Cos(yaw)
	pace := m.Pace()
	modifiedSpeed := pace * 0.25
	length := math.Hypot(forwards, right)
	if length < 1e-9 {
		return
	}
	dirX, dirZ := (right*cos-forwards*sin)/length, (forwards*cos+right*sin)/length
	speed := pace * length
	scale := modifiedSpeed / max(1, length)
	xa, za := forwards*scale, right*scale
	dx, dz := xa*cos-za*sin, za*cos+xa*sin
	if !m.walkableCell(w, m.X+dx, m.Z+dz) {
		dirX, dirZ, speed = -sin, cos, modifiedSpeed
	}
	m.riderWalk.dirX, m.riderWalk.dirZ = dirX, dirZ
	m.riderWalk.speed = speed
	m.riderWalk.set = true
}

func (m *Mob) rangedIntervalFor(difficulty uint8) int {
	k := m.kind()
	if difficulty == rules.DifficultyHard {
		if k.rangedIntervalHard > 0 {
			return k.rangedIntervalHard
		}
		return rangedIntervalHard
	}
	if k.rangedInterval > 0 {
		return k.rangedInterval
	}
	return rangedInterval
}
