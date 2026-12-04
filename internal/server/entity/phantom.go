package entity

import (
	"math"
	"sort"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const (
	phantomStartSpeed  = 0.1
	phantomMaxSpeed    = 1.8
	phantomSlowSpeed   = 0.2
	phantomTurnStep    = 4.0
	phantomTargetRange = 64.0
	phantomScanEvery   = 60
	phantomFirstScan   = 20
	phantomFirstSweep  = 10
	phantomAnchorLift  = 5
	phantomWaterDrag   = 0.8
	phantomLavaDrag    = 0.5
	phantomAirDrag     = 0.91
	phantomHitInflate  = 0.2
)

type phantomPhase uint8

const (
	phantomCircle phantomPhase = iota
	phantomSwoop
)

type phantomState struct {
	size    int
	started bool
	phase   phantomPhase
	speed   float64

	moveX, moveY, moveZ float64

	hasAnchor bool
	anchor    Waypoint

	scanning, strategy, sweeping, circling bool
	nextScan                               int
	nextSweep                              int
	catSearch                              int
	scaredOfCat                            bool
	angle, distance, height, clockwise     float64
}

func goalDelay(ticks int) int { return (ticks + 1) / 2 }

func (m *Mob) AnchorPos() (x, y, z int32, ok bool) {
	a := m.phantom.anchor
	return a.X, a.Y, a.Z, m.phantom.hasAnchor
}

func (m *Mob) PhantomSize() int { return m.phantom.size }

func (m *Mob) SetPhantomSize(n int) {
	n = min(max(n, 0), 64)
	if n == m.phantom.size {
		return
	}
	m.SetMetadataPhantomSize(n)
	m.SyncPhantomSize()
}

func (m *Mob) SyncPhantomSize() {
	if m.attrs == nil {
		m.SetAttributes(m.BuildAttributes(nbt.List{}))
	}
	m.attrs.SetBase(registry.AttributeAttackDamage, 6+float64(m.phantom.size))
}

func (m *Mob) phantomScale() float64 {
	return float64(1.0 + float32(0.15)*float32(m.phantom.size))
}

func (m *Mob) SetAnchorPos(x, y, z int32) {
	m.phantom.hasAnchor = true
	m.phantom.anchor = Waypoint{X: x, Y: y, Z: z}
}

func (m *Mob) finalizePhantom() {
	c := m.cell()
	m.SetAnchorPos(c.X, c.Y+phantomAnchorLift, c.Z)
}

func (m *Mob) phantomTarget(t *tickView) *Player {
	if m.TargetID == 0 {
		return nil
	}
	for i := range t.players {
		if p := &t.players[i]; p.EntityID == m.TargetID {
			return p
		}
	}
	return nil
}

func (m *Mob) phantomCanAttack(t *tickView, p *Player) bool {
	return p.Huntable && !m.alliedTo(p) && m.seesTarget(t.w, p)
}

func (m *Mob) phantomMoveStep(t *tickView) []MobEvent {
	ph := &m.phantom
	if !ph.started {
		ph.started = true
		ph.speed = phantomStartSpeed
		ph.nextScan = goalDelay(phantomFirstScan)
		ph.clockwise = 1
		ph.moveX, ph.moveY, ph.moveZ = m.X, m.Y, m.Z
	}
	var events []MobEvent
	if (m.Age+int(m.ID))%2 == 0 || m.Age <= 1 {
		events = m.phantomGoals(t, events)
	}
	m.phantomControl()
	m.phantomTravel(t)
	return events
}

func (m *Mob) phantomGoals(t *tickView, events []MobEvent) []MobEvent {
	ph := &m.phantom

	if ph.scanning {
		p := m.phantomTarget(t)
		if p == nil || !m.phantomCanAttack(t, p) {
			ph.scanning = false
		}
	}
	if !ph.scanning {
		if ph.nextScan > 0 {
			ph.nextScan--
		} else {
			ph.nextScan = goalDelay(phantomScanEvery)
			if p := m.phantomScan(t); p != nil {
				m.SetMetadataTargetID(p.EntityID)
				ph.scanning = true
			}
		}
	}

	target := m.phantomTarget(t)
	attackable := target != nil && m.phantomCanAttack(t, target)

	if ph.strategy && !attackable {
		ph.strategy = false
		m.phantomStrategyStop(t.w)
	}
	if ph.sweeping && !m.phantomSweepContinues(t, target) {
		ph.sweeping = false
		m.SetMetadataTargetID(0)
		ph.phase = phantomCircle
		target, attackable = nil, false
	}
	if ph.circling && m.TargetID != 0 && ph.phase != phantomCircle {
		ph.circling = false
	}

	if !ph.strategy && attackable {
		ph.strategy = true
		ph.nextSweep = goalDelay(phantomFirstSweep)
		ph.phase = phantomCircle
		m.phantomAnchorAboveTarget(t.w, target)
	}
	if !ph.sweeping && m.TargetID != 0 && ph.phase == phantomSwoop {
		ph.sweeping = true
		ph.circling = false
	}
	if !ph.circling && !ph.sweeping && (m.TargetID == 0 || ph.phase == phantomCircle) {
		ph.circling = true
		ph.distance = 5 + m.Rand.Float64()*10
		ph.height = -4 + m.Rand.Float64()*9
		ph.clockwise = -1
		if m.Rand.Intn(2) == 0 {
			ph.clockwise = 1
		}
		m.phantomSelectNext()
	}

	if ph.strategy && ph.phase == phantomCircle {
		ph.nextSweep--
		if ph.nextSweep <= 0 {
			ph.phase = phantomSwoop
			if p := m.phantomTarget(t); p != nil {
				m.phantomAnchorAboveTarget(t.w, p)
			}
			ph.nextSweep = goalDelay((8 + m.Rand.Intn(4)) * 20)
			events = append(events, MobEvent{Mob: m, Kind: MobPhantomSwooped,
				Pitch: 0.95 + m.Rand.Float32()*0.1})
		}
	}
	if ph.sweeping {
		events = m.phantomSweepTick(t, events)
	}
	if ph.circling {
		m.phantomCircleTick(t.w)
	}
	return events
}

func (m *Mob) phantomScan(t *tickView) *Player {
	var found []*Player
	for i := range t.players {
		p := &t.players[i]
		if !p.Huntable || m.alliedTo(p) {
			continue
		}
		pw, ph, _ := p.box()
		if math.Abs(p.X-m.X) > 16+m.BbWidth()/2+pw/2 ||
			math.Abs(p.Y-m.Y) > 64+ph ||
			math.Abs(p.Z-m.Z) > 16+m.BbWidth()/2+pw/2 {
			continue
		}
		reach := max(phantomTargetRange*visibilityPercent(m, p), minVisibilityDistance)
		if Dist2(m.X, m.Y, m.Z, p.X, p.Y, p.Z) > reach*reach {
			continue
		}
		if !m.seesTarget(t.w, p) {
			continue
		}
		found = append(found, p)
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].Y > found[j].Y })
	for _, p := range found {
		if m.phantomCanAttack(t, p) {
			return p
		}
	}
	return nil
}

func (m *Mob) phantomSweepContinues(t *tickView, target *Player) bool {
	ph := &m.phantom
	if target == nil || !target.Huntable || ph.phase != phantomSwoop {
		return false
	}
	if m.Age > ph.catSearch {
		ph.catSearch = m.Age + 20
		ph.scaredOfCat = false
		for _, o := range t.others {
			if o.Type == TypeCat && o.Alive() && m.boxNear(o, 16) {
				ph.scaredOfCat = true
				t.events = append(t.events, MobEvent{Mob: o, Kind: MobSounded, SoundID: o.variantSounds().Hiss, Volume: o.SoundVolume(), Pitch: o.VoicePitch()})
			}
		}
	}
	return !ph.scaredOfCat
}

func (m *Mob) boxNear(o *Mob, r float64) bool {
	return boxesOverlap(
		m.X, m.Y-r, m.Z, m.BbWidth()+2*r, m.BbHeight()+2*r,
		o.X, o.Y, o.Z, o.BbWidth(), o.BbHeight())
}

func (m *Mob) phantomStrategyStop(w World) {
	ph := &m.phantom
	if !ph.hasAnchor {
		return
	}
	ph.anchor.Y = w.MotionBlockingHeight(ph.anchor.X, ph.anchor.Z) + 1 + int32(10+m.Rand.Intn(20))
}

func (m *Mob) phantomAnchorAboveTarget(w World, p *Player) {
	ph := &m.phantom
	if !ph.hasAnchor {
		return
	}
	ph.anchor = Waypoint{
		X: int32(math.Floor(p.X)),
		Y: int32(math.Floor(p.Y)) + int32(20+m.Rand.Intn(20)),
		Z: int32(math.Floor(p.Z)),
	}
	if sea := w.SeaLevel(); ph.anchor.Y < sea {
		ph.anchor.Y = sea + 1
	}
}

func (m *Mob) phantomSweepTick(t *tickView, events []MobEvent) []MobEvent {
	ph := &m.phantom
	p := m.phantomTarget(t)
	if p == nil {
		return events
	}
	pw, pbh, _ := p.box()
	ph.moveX, ph.moveY, ph.moveZ = p.X, p.Y+pbh*0.5, p.Z
	hw, h := m.BbWidth()/2+phantomHitInflate, m.BbHeight()+2*phantomHitInflate
	hit := m.X+hw > p.X-pw/2 && m.X-hw < p.X+pw/2 &&
		m.Y-phantomHitInflate < p.Y+pbh && m.Y-phantomHitInflate+h > p.Y &&
		m.Z+hw > p.Z-pw/2 && m.Z-hw < p.Z+pw/2
	switch {
	case hit:
		events = append(events, MobEvent{Mob: m, Kind: MobAttackedPlayer, Damage: m.attackDamage(), Player: *p})
		ph.phase = phantomCircle
		if !m.Silent {
			events = append(events, MobEvent{Mob: m, Kind: MobPhantomBit})
		}
	case m.horizontalCollision || m.InvulnTicks > hurtCooldown:
		ph.phase = phantomCircle
	}
	return events
}

func (m *Mob) phantomSelectNext() {
	ph := &m.phantom
	if !ph.hasAnchor {
		c := m.cell()
		ph.anchor, ph.hasAnchor = c, true
	}
	ph.angle += ph.clockwise * 15 * math.Pi / 180
	ph.moveX = float64(ph.anchor.X) + ph.distance*math.Cos(ph.angle)
	ph.moveY = float64(ph.anchor.Y) - 4 + ph.height
	ph.moveZ = float64(ph.anchor.Z) + ph.distance*math.Sin(ph.angle)
}

func (m *Mob) phantomCircleTick(w World) {
	ph := &m.phantom
	if m.Rand.Intn(goalDelay(350)) == 0 {
		ph.height = -4 + m.Rand.Float64()*9
	}
	if m.Rand.Intn(goalDelay(250)) == 0 {
		ph.distance++
		if ph.distance > 15 {
			ph.distance = 5
			ph.clockwise = -ph.clockwise
		}
	}
	if m.Rand.Intn(goalDelay(450)) == 0 {
		ph.angle = m.Rand.Float64() * 2 * math.Pi
		m.phantomSelectNext()
	}
	if Dist2(ph.moveX, ph.moveY, ph.moveZ, m.X, m.Y, m.Z) < 4 {
		m.phantomSelectNext()
	}
	c := m.cell()
	if ph.moveY < m.Y && !phantomAir(w, c.X, c.Y-1, c.Z) {
		ph.height = math.Max(1, ph.height)
		m.phantomSelectNext()
	}
	if ph.moveY > m.Y && !phantomAir(w, c.X, c.Y+1, c.Z) {
		ph.height = math.Min(-1, ph.height)
		m.phantomSelectNext()
	}
}

func phantomAir(w World, x, y, z int32) bool {
	return world.IsAirState(w.BlockAt(x, y, z))
}

func (m *Mob) phantomControl() {
	ph := &m.phantom
	if m.horizontalCollision {
		m.Yaw += 180
		ph.speed = phantomStartSpeed
	}
	tdx, tdy, tdz := ph.moveX-m.X, ph.moveY-m.Y, ph.moveZ-m.Z
	sd := math.Hypot(tdx, tdz)
	if math.Abs(sd) <= 1.0e-5 {
		return
	}
	scale := 1 - math.Abs(tdy*0.7)/sd
	tdx *= scale
	tdz *= scale
	sd = math.Hypot(tdx, tdz)
	sd2 := math.Sqrt(tdx*tdx + tdz*tdz + tdy*tdy)
	prev := m.Yaw
	angle := math.Atan2(tdz, tdx)
	a := wrapDegrees(float64(m.Yaw) + 90)
	b := wrapDegrees(angle * 180 / math.Pi)
	m.Yaw = turnToward(float32(a), float32(b), phantomTurnStep) - 90
	m.HeadYaw = m.Yaw
	if math.Abs(wrapDegrees(float64(m.Yaw-prev))) < 3 {
		ph.speed = approachFloat(ph.speed, phantomMaxSpeed, 0.005*(phantomMaxSpeed/ph.speed))
	} else {
		ph.speed = approachFloat(ph.speed, phantomSlowSpeed, 0.025)
	}
	xRot := -(math.Atan2(-tdy, sd) * 180 / math.Pi)
	m.Pitch = float32(xRot)
	moveAngle := (float64(m.Yaw) + 90) * math.Pi / 180
	txd := ph.speed * math.Cos(moveAngle) * math.Abs(tdx/sd2)
	tzd := ph.speed * math.Sin(moveAngle) * math.Abs(tdz/sd2)
	tyd := ph.speed * math.Sin(xRot*math.Pi/180) * math.Abs(tdy/sd2)
	m.VX += (txd - m.VX) * 0.2
	m.VY += (tyd - m.VY) * 0.2
	m.VZ += (tzd - m.VZ) * 0.2
}

func (m *Mob) phantomTravel(t *tickView) {
	m.move(t.w, &t.contacts, m.VX, m.VY, m.VZ)
	drag := phantomAirDrag
	if m.InWater() {
		drag = phantomWaterDrag
	} else if m.InLava() {
		drag = phantomLavaDrag
	}
	m.VX, m.VY, m.VZ = m.VX*drag, m.VY*drag, m.VZ*drag
}

func wrapDegrees(d float64) float64 {
	d = math.Mod(d, 360)
	if d >= 180 {
		d -= 360
	}
	if d < -180 {
		d += 360
	}
	return d
}

func approachFloat(value, target, inc float64) float64 {
	if value < target {
		return math.Min(value+inc, target)
	}
	return math.Max(value-inc, target)
}
