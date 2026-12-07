package entity

import (
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type endermanState struct {
	staredAt        bool
	w               World
	hurtTeleports   []MobEvent
	dodged          bool
	lastTarget      int32
	targetChangeAge int
	carried         uint16
}

const (
	stareCone               = 0.025
	stareFreezeRange2       = 256.0
	stareBlinkRange2        = 16.0
	stareApproachDelay      = 30
	stareAggroDelay         = 5
	endermanDaylightDelay   = 600
	projectileTeleportTries = 64
	sneakingEyeHeight       = 1.27
)

func (m *Mob) Creepy() bool { return m.Type == TypeEnderman && m.TargetID != 0 }

func (m *Mob) StaredAt() bool { return m.Type == TypeEnderman && m.enderman.staredAt }

func endermanGoals(m *Mob) []goalEntry {
	return []goalEntry{
		newFloatGoal(m),
		{&freezeWhenLookedAtGoal{m: m}, 1, GoalMove | GoalJump | GoalLook, goalAlternateTicks},
		{&endermanLookGoal{m: m}, 1, GoalTarget, goalAlternateTicks},
		{&meleeAttackGoal{m: m}, 2, GoalMove | GoalLook, goalEveryTick},
		{&hurtByGoal{m: m}, 2, GoalTarget, goalAlternateTicks},
		{&mobTargetGoal{m: m, victim: TypeEndermite}, 3, GoalTarget, goalAlternateTicks},
		{&resetAngerGoal{m: m}, 4, 0, goalAlternateTicks},
		{&randomStroll{m: m}, hostileStroll, GoalMove, goalAlternateTicks},
		{&lookAtPlayer{m: m}, hostileLookAt, GoalLook, goalBrainTicks},
		{&randomLookAround{m: m}, hostileLookAround, GoalMove | GoalLook, goalEveryTick},
		{&endermanLeaveBlockGoal{m: m}, 10, 0, goalAlternateTicks},
		{&endermanTakeBlockGoal{m: m}, 11, 0, goalAlternateTicks},
	}
}

func playerEye(p *Player) float64 {
	if p.Sneaking && p.Width == 0 {
		return p.Y + sneakingEyeHeight
	}
	return p.Y + p.eyeHeight()
}

func (m *Mob) beingStaredBy(w World, p *Player) bool {
	if m.gazeDisguised(p) {
		return false
	}
	gazeY := m.Y + m.EyeHeight()
	eyeY := playerEye(p)
	dx, dy, dz := m.X-p.X, gazeY-eyeY, m.Z-p.Z
	dist := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if dist == 0 {
		return false
	}
	yaw, pitch := p.Yaw*math.Pi/180, p.Pitch*math.Pi/180
	lx := -math.Sin(yaw) * math.Cos(pitch)
	ly := -math.Sin(pitch)
	lz := math.Cos(yaw) * math.Cos(pitch)
	dot := (lx*dx + ly*dy + lz*dz) / dist
	if !(dot > 1-stareCone/dist) {
		return false
	}
	return rayClear(w, p.X, eyeY, p.Z, m.X, gazeY, m.Z)
}

func (m *Mob) gazeDisguised(p *Player) bool {
	head := p.Worn[wornHead]
	return !head.Empty() && registry.Item(head.ItemID).InTag(registry.ItemTagIDGazeDisguiseEquipment)
}

func rayClear(w World, ox, oy, oz, tx, ty, tz float64) bool {
	return rayClearSkipping(w, ox, oy, oz, tx, ty, tz, nil)
}

func rayClearVisual(w World, ox, oy, oz, tx, ty, tz float64) bool {
	return rayClearSkipping(w, ox, oy, oz, tx, ty, tz, visuallyEmptyBlocks)
}

func rayClearSkipping(w World, ox, oy, oz, tx, ty, tz float64, skip *[registry.BlockCount]bool) bool {
	return !clipBlockShapes(w, ox, oy, oz, tx-ox, ty-oy, tz-oz, skip).ok
}

func (t *tickView) playerByID(id int32) *Player {
	for i := range t.players {
		if t.players[i].EntityID == id {
			return &t.players[i]
		}
	}
	return nil
}

type freezeWhenLookedAtGoal struct {
	m *Mob
}

func (g *freezeWhenLookedAtGoal) CanStart(t *tickView) bool {
	if g.m.TargetID == 0 {
		return false
	}
	p := t.playerByID(g.m.TargetID)
	if p == nil || !p.Huntable {
		return false
	}
	if Dist2(g.m.X, g.m.Y, g.m.Z, p.X, p.Y, p.Z) > stareFreezeRange2 {
		return false
	}
	return g.m.beingStaredBy(t.w, p)
}

func (g *freezeWhenLookedAtGoal) Start(*tickView) { g.m.stopSeeking() }

func (g *freezeWhenLookedAtGoal) ShouldContinue(t *tickView) bool { return g.CanStart(t) }

func (g *freezeWhenLookedAtGoal) Tick(t *tickView) {
	if p := t.playerByID(g.m.TargetID); p != nil {
		g.m.lookAtPoint(p.X, playerEye(p), p.Z)
	}
}

func (g *freezeWhenLookedAtGoal) Stop(*tickView) {}

func (m *Mob) lookAtPoint(x, y, z float64) {
	dx, dz := x-m.X, z-m.Z
	m.HeadYaw = turnToward(m.HeadYaw, float32(yawToward(dx, dz)), headTurnSpeed)
	m.Pitch = turnToward(m.Pitch, float32(pitchToward(dx, y-(m.Y+m.EyeHeight()), dz)), headTurnSpeed)
}

func (m *Mob) angerInducing(t *tickView, p *Player) bool {
	return m.beingStaredBy(t.w, p) || m.angryAt(t.w, p)
}

type endermanLookGoal struct {
	m            *Mob
	pendingID    int32
	aggroTime    int
	teleportTime int
}

func (g *endermanLookGoal) CanStart(t *tickView) bool {
	p := g.m.nearestHuntable(t, g.m.angerInducing, true)
	if p == nil {
		g.pendingID = 0
		return false
	}
	g.pendingID = p.EntityID
	return true
}

func (g *endermanLookGoal) Start(*tickView) {
	g.aggroTime = reducedTickDelay(stareAggroDelay)
	g.teleportTime = 0
	g.m.SetMetadataEndermanStaredAt(true)
}

func (g *endermanLookGoal) ShouldContinue(t *tickView) bool {
	if g.pendingID != 0 {
		p := t.playerByID(g.pendingID)
		if p == nil || !p.Huntable || !g.m.angerInducing(t, p) {
			return false
		}
		g.m.lookAtPoint(p.X, playerEye(p), p.Z)
		return true
	}
	return g.m.targetIn(t) != nil
}

func (g *endermanLookGoal) Tick(t *tickView) {
	if g.pendingID != 0 {
		g.aggroTime--
		if g.aggroTime <= 0 {
			g.m.SetMetadataTargetID(g.pendingID)
			g.pendingID = 0
		}
		return
	}
	p := t.playerByID(g.m.TargetID)
	if p == nil || g.m.isPassenger() {
		return
	}
	d2 := Dist2(g.m.X, g.m.Y, g.m.Z, p.X, p.Y, p.Z)
	if g.m.beingStaredBy(t.w, p) {
		if d2 < stareBlinkRange2 {
			t.events = g.m.teleportRandom(t.w, t.events)
		}
		g.teleportTime = 0
		return
	}
	if d2 > stareFreezeRange2 {
		g.teleportTime++
		if g.teleportTime > reducedTickDelay(stareApproachDelay) {
			var ok bool
			if t.events, ok = g.m.teleportTowards(t.w, p, t.events); ok {
				g.teleportTime = 0
			}
		}
	}
}

func (g *endermanLookGoal) Stop(*tickView) {
	g.pendingID = 0
	g.m.SetMetadataEndermanStaredAt(false)
	g.m.SetMetadataTargetID(0)
}

func (m *Mob) endermanStep(w World, events []MobEvent) []MobEvent {
	e := &m.enderman
	if b, ok := w.(*Bodies); ok {
		own := *b
		own.Skip = slices.Clone(b.Skip)
		w = &own
	}
	e.w = w
	events = append(events, e.hurtTeleports...)
	e.hurtTeleports = e.hurtTeleports[:0]
	if m.TargetID != e.lastTarget {
		if m.TargetID == 0 {
			m.SetMetadataEndermanStaredAt(false)
			e.targetChangeAge = 0
		} else {
			e.targetChangeAge = m.Age
		}
		e.lastTarget = m.TargetID
	}
	if m.Dead {
		return events
	}
	if !m.NoAI && w.BrightOutside() && m.Age >= e.targetChangeAge+endermanDaylightDelay {
		c := m.cell()
		brightness := lightMagicValue(w.MaxLocalRawLightAt(c.X, int32(math.Floor(m.Y+m.EyeHeight())), c.Z))
		if brightness > 0.5 && canSeeSkyAt(w, c.X, c.Y, c.Z) && float32(m.Rand.Float64())*30 < (brightness-0.4)*2 {
			m.SetMetadataTargetID(0)
			events = m.teleportRandom(w, events)
		}
	}
	return events
}

func (m *Mob) endermanHurtRoll(damageType registry.DamageType, creative bool) {
	if m.Type != TypeEnderman || m.Dead || m.isPassenger() || m.InvulnerableTo(damageType, creative) {
		return
	}
	if m.Rand.Intn(10) != 0 {
		m.hurtTeleport()
	}
}

func (m *Mob) hurtTeleport() bool {
	e := &m.enderman
	if e.w == nil {
		return false
	}
	before := len(e.hurtTeleports)
	e.hurtTeleports = m.teleportRandom(e.w, e.hurtTeleports)
	return len(e.hurtTeleports) > before
}

func (m *Mob) repeatedlyTryToTeleport() bool {
	if m.Type != TypeEnderman || m.Dead || m.isPassenger() {
		return false
	}
	for range projectileTeleportTries {
		if m.hurtTeleport() {
			return true
		}
	}
	return false
}

func (m *Mob) dodgesProjectile(damageType registry.DamageType, creative bool) bool {
	if m.Type != TypeEnderman {
		return false
	}
	m.enderman.dodged = false
	if m.Dead || m.isPassenger() ||
		!damageType.InTag(registry.DamageTypeTagIDIsProjectile) ||
		m.InvulnerableTo(damageType, creative) {
		return false
	}
	if m.repeatedlyTryToTeleport() {
		m.enderman.dodged = true
	}
	return true
}

func (m *Mob) TookDodge() bool {
	d := m.enderman.dodged
	m.enderman.dodged = false
	return d
}

func (m *Mob) teleportRandom(w World, events []MobEvent) []MobEvent {
	if m.Dead || m.isPassenger() {
		return events
	}
	x := m.X + (m.Rand.Float64()-0.5)*64
	y := m.Y + float64(m.Rand.Intn(64)-32)
	z := m.Z + (m.Rand.Float64()-0.5)*64
	return m.teleportTo(w, x, y, z, registry.TagIDEndermanDoesNotTeleportTo, events)
}

func (m *Mob) teleportTowards(w World, p *Player, events []MobEvent) ([]MobEvent, bool) {
	if m.isPassenger() {
		return events, false
	}
	dx, dy, dz := m.X-p.X, m.Y+m.BbHeight()/2-playerEye(p), m.Z-p.Z
	n := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if n > 0 {
		dx, dy, dz = dx/n, dy/n, dz/n
	}
	x := m.X + (m.Rand.Float64()-0.5)*8 - dx*16
	y := m.Y + float64(m.Rand.Intn(16)-8) - dy*16
	z := m.Z + (m.Rand.Float64()-0.5)*8 - dz*16
	before := len(events)
	events = m.teleportTo(w, x, y, z, registry.TagIDEndermanDoesNotTeleportTo, events)
	return events, len(events) > before
}

type borderClamper interface {
	ClampToBorder(x, z float64) (float64, float64)
}

func (m *Mob) teleportTo(w World, x, y, z float64, avoidTag registry.BlockTagID, events []MobEvent) []MobEvent {
	if b, ok := w.(borderClamper); ok {
		x, z = b.ClampToBorder(x, z)
	}
	oldX, oldY, oldZ := m.X, m.Y, m.Z
	if !m.LandTeleport(w, x, y, z, avoidTag) {
		return events
	}
	return append(events, MobEvent{Mob: m, Kind: MobTeleported, X: oldX, Y: oldY, Z: oldZ, VX: m.X, VY: m.Y, VZ: m.Z})
}

func (m *Mob) LandTeleport(w World, x, y, z float64, avoidTag registry.BlockTagID) bool {
	bx, by, bz := int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))
	minY := w.MinY()
	landed := false
	for !landed && by > minY {
		if rules.CanTeleportTo(w.BlockAt(bx, by-1, bz)) {
			landed = true
			continue
		}
		y--
		by--
	}
	if !landed {
		return false
	}
	floor := w.BlockAt(bx, by-1, bz)
	avoid := func(state uint16) bool {
		return registry.BlockOf(state).InTag(avoidTag)
	}
	if avoid(floor) || m.Type == TypeEnderman && rules.IsWater(floor) {
		return false
	}
	oldX, oldY, oldZ := m.X, m.Y, m.Z
	m.SetPos(x, y, z)
	b := m.mobBox()
	if m.BoxBlocked(w) || rules.AnyBlockIn(w, b.minX, b.minY, b.minZ, b.maxX, b.maxY, b.maxZ,
		func(s uint16) bool { return world.HoldsFluid(s) || avoid(s) }) {
		m.SetPos(oldX, oldY, oldZ)
		return false
	}
	m.stopSeeking()
	return true
}
