package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const TypeShulker = registry.EntityTypeShulker

func init() {
	kinds[TypeShulker] = &kind{
		maxHeadXRot: 180, maxHeadYRot: 180,
		name: "Shulker", width: 1, height: 1, eyeHeight: 0.5,
		hostile: true, livesInPeaceful: true, fireImmune: true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityShulkerAmbient,
			Hurt:    registry.SoundEntityShulkerHurt,
			Death:   registry.SoundEntityShulkerDeath,
		},
		ambientInterval: 120,
	}
	mobTracking[TypeShulker] = tracking{rangeChunks: 10, updateInterval: 3}
}

const (
	shulkerOpenPeek      = 100
	shulkerIdlePeek      = 30
	shulkerCoveredArmor  = 20.0
	shulkerTeleportTries = 5
	shulkerTeleportSpan  = 8
	shulkerShootRange2   = 400.0
	shulkerSlabReach     = 4.0
	shulkerPeekChance    = 40
	shulkerHurtTeleport  = 4
	shulkerDeflate       = 1e-6
	shulkerCopyReach     = 8.0
	shulkerFirstShot     = 20
	shulkerShotBase      = 20
	shulkerShotSpread    = 10
)

const (
	faceDown uint8 = iota
	faceUp
	faceNorth
	faceSouth
	faceWest
	faceEast
)

var faceStep = [6][3]int32{{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}}

type shulkerState struct {
	face      uint8
	peek      uint8
	covered   bool
	armorSet  bool
	teleport  bool
	split     bool
	splitFrom AABB
	peekNow   float32
	colorOff  uint8
}

func (m *Mob) IsShulker() bool { return m.Type == TypeShulker }

func (m *Mob) CollidesWithAny() bool {
	switch m.Type {
	case TypeShulker:
		return m.Alive()
	case TypeHappyGhast:
		return m.Alive() && !m.IsBaby() && m.StaysStill()
	}
	return false
}

func (m *Mob) ShulkerFace() uint8 { return m.shulker.face }
func (m *Mob) ShulkerPeek() uint8 { return m.shulker.peek }

func (m *Mob) SetShulkerPeek(raw uint8) { m.SetMetadataShulkerPeek(raw) }

func (m *Mob) ShulkerClosed() bool { return m.IsShulker() && m.shulker.peek == 0 }

func (m *Mob) snapShulker() {
	m.SetPos(math.Floor(m.X)+0.5, math.Floor(m.Y+0.5), math.Floor(m.Z)+0.5)
}

func (m *Mob) setPeek(amount uint8, t *tickView) {
	m.shulker.armorSet = true
	m.shulker.covered = amount == 0
	if m.attrs != nil {
		m.syncShulkerArmor(m.attrs)
	}
	m.SetMetadataShulkerPeek(amount)
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobShulkerShell, Status: int32(amount)})
}

func (m *Mob) noteShulkerHurt() {
	if m.IsShulker() && m.Health > 0 && m.Health < m.defaultAttribute(registry.AttributeMaxHealth)*0.5 && m.Rand.Intn(shulkerHurtTeleport) == 0 {
		m.shulker.teleport = true
	}
}

func (m *Mob) HurtByShulkerBullet(amount, flightVX, flightVZ float64, shooter HurtSource, source *HitSource) HurtResult {
	from := m.mobBox()
	hurt := m.HurtByProjectile(amount, rules.DamageTypeMobProjectile, flightVX, flightVZ, shooter, source)
	if hurt.Accepted && m.IsShulker() && !m.shulker.teleport {
		m.shulker.split, m.shulker.splitFrom = true, from
	}
	return hurt
}

func shulkerGoals(m *Mob) []Goal {
	return []Goal{
		&lookAtPlayer{m: m, priority: 1},
		&hurtByGoal{m: m, priority: 1, alertOthers: true, ignore: func(k MobType) bool { return k == TypeShulker }},
		&nearestTargetGoal{m: m, priority: 2, accept: shulkerInSlab(m),
			gate: func(t *tickView) bool { return t.w.Difficulty() != rules.DifficultyPeaceful }},
		&mobTargetGoal{m: m, priority: 3, matches: shulkerDefends(m), area: shulkerInMobSlab(m), gate: func() bool { return m.Team != "" }},
		&shulkerAttackGoal{m: m},
		&shulkerPeekGoal{m: m},
		&randomLookAround{m: m, priority: 8},
	}
}

func shulkerSlabReaches(m *Mob) [3]float64 {
	reach := [3]float64{m.followRange(), m.followRange(), m.followRange()}
	for i, s := range faceStep[m.shulker.face] {
		if s != 0 {
			reach[i] = shulkerSlabReach
		}
	}
	return reach
}

func shulkerInSlab(m *Mob) func(*tickView, *Player) bool {
	return func(_ *tickView, p *Player) bool {
		reach := shulkerSlabReaches(m)
		pw, ph, _ := p.box()
		b, hw := m.mobBox(), pw/2
		return p.X+hw > b.minX-reach[0] && p.X-hw < b.maxX+reach[0] &&
			p.Y+ph > b.minY-reach[1] && p.Y < b.maxY+reach[1] &&
			p.Z+hw > b.minZ-reach[2] && p.Z-hw < b.maxZ+reach[2]
	}
}

func shulkerDefends(m *Mob) func(*Mob) bool {
	return func(o *Mob) bool { return Enemy(o.Type) && (m.Team == "" || o.Team != m.Team) }
}

func shulkerInMobSlab(m *Mob) func(*Mob) bool {
	return func(o *Mob) bool {
		b, mb, reach := o.mobBox(), m.mobBox(), shulkerSlabReaches(m)
		return b.maxX > mb.minX-reach[0] && b.minX < mb.maxX+reach[0] &&
			b.maxY > mb.minY-reach[1] && b.minY < mb.maxY+reach[1] &&
			b.maxZ > mb.minZ-reach[2] && b.minZ < mb.maxZ+reach[2]
	}
}

type shulkerAttackGoal struct {
	m          *Mob
	attackTime int
}

func (g *shulkerAttackGoal) Priority() int    { return 4 }
func (g *shulkerAttackGoal) Flags() GoalFlags { return GoalMove | GoalLook }

func (g *shulkerAttackGoal) CanStart(t *tickView) bool {
	return g.m.targetIn(t) != nil && t.w.Difficulty() != rules.DifficultyPeaceful
}

func (g *shulkerAttackGoal) ShouldContinue(t *tickView) bool { return g.CanStart(t) }
func (g *shulkerAttackGoal) Start(t *tickView) {
	g.attackTime = shulkerFirstShot
	g.m.setPeek(shulkerOpenPeek, t)
}

func (g *shulkerAttackGoal) Stop(t *tickView)        { g.m.setPeek(0, t) }
func (g *shulkerAttackGoal) RequiresEveryTick() bool { return true }

func (g *shulkerAttackGoal) Tick(t *tickView) {
	p := g.m.targetIn(t)
	if p == nil {
		return
	}
	if t.w.Difficulty() == rules.DifficultyPeaceful {
		return
	}
	g.attackTime--
	g.m.lookAtTarget(p)
	if Dist2(g.m.X, g.m.Y, g.m.Z, p.X, p.Y, p.Z) >= shulkerShootRange2 {
		g.m.SetMetadataTargetID(0)
		return
	}
	if g.attackTime > 0 {
		return
	}
	m := g.m
	g.attackTime = shulkerShotBase + m.Rand.Intn(shulkerShotSpread)*20/2
	box := m.mobBox()
	t.events = append(t.events,
		MobEvent{Mob: m, Kind: MobShulkerShot, Player: *p, Status: int32(bulletAxis[m.shulker.face]),
			X: (box.minX + box.maxX) / 2, Y: (box.minY + box.maxY) / 2, Z: (box.minZ + box.maxZ) / 2,
			Seed: m.Rand.Int63()})
	if !m.Silent {
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: registry.SoundEntityShulkerShoot,
			Volume: 2, Pitch: (m.Rand.Float32()-m.Rand.Float32())*0.2 + 1})
	}
}

type shulkerPeekGoal struct {
	m        *Mob
	peekTime int
}

func (g *shulkerPeekGoal) Priority() int    { return 7 }
func (g *shulkerPeekGoal) Flags() GoalFlags { return 0 }

func (g *shulkerPeekGoal) CanStart(t *tickView) bool {
	m := g.m
	return m.targetIn(t) == nil && m.Rand.Intn(reducedTickDelay(shulkerPeekChance)) == 0 &&
		m.canStayAt(m.shulkerWorld(t), m.cell(), m.shulker.face)
}

func (g *shulkerPeekGoal) ShouldContinue(t *tickView) bool {
	return g.m.targetIn(t) == nil && g.peekTime > 0
}

func (g *shulkerPeekGoal) Start(t *tickView) {
	g.peekTime = reducedTickDelay(20 * (1 + g.m.Rand.Intn(3)))
	g.m.setPeek(shulkerIdlePeek, t)
}

func (g *shulkerPeekGoal) Stop(t *tickView) {
	if g.m.targetIn(t) == nil {
		g.m.setPeek(0, t)
	}
}

func (g *shulkerPeekGoal) Tick(*tickView)          { g.peekTime-- }
func (g *shulkerPeekGoal) RequiresEveryTick() bool { return false }

type shulkerWorld struct {
	World
	self   *Mob
	others []*Mob
}

func (s *shulkerWorld) SmallBlocksIn(x0, y0, z0, x1, y1, z1 int32) (world.SmallBlockBuffer, bool) {
	return smallBlocksIn(s.World, x0, y0, z0, x1, y1, z1)
}

func (s *shulkerWorld) BodyBoxes(box AABB) []AABB {
	var out []AABB
	if b, ok := s.World.(BodyWorld); ok {
		out = b.BodyBoxes(box)
	}
	if s.self != nil && s.self.push != nil {
		g := s.self.push
		r := g.shellWide
		g.near = g.gatherBoxInto(g.near[:0], box.inflate(2*r, 2*r, 2*r), r)
		hits := g.near[:0]
		for _, o := range g.near {
			if s.blocks(o, box) {
				hits = append(hits, o)
			}
		}
		// Preserve herd order because the step-up top depends on hull order.
		sortSnapshot(hits)
		for _, o := range hits {
			out = append(out, o.mobBox())
		}
		return out
	}
	for _, o := range s.others {
		if s.blocks(o, box) {
			out = append(out, o.mobBox())
		}
	}
	return out
}

func (s *shulkerWorld) blocks(o *Mob, box AABB) bool {
	if !o.IsShulker() || !o.Alive() || o.RootVehicle() == s.self.RootVehicle() {
		return false
	}
	side, down, up := 1.5, 1.0, 2.0
	if o.attrs != nil {
		size := o.attrScale()
		side, down, up = side*size, down*size, up*size
	}
	if o.X+side < box.minX || o.X-side > box.maxX || o.Z+side < box.minZ || o.Z-side > box.maxZ ||
		o.Y+up < box.minY || o.Y-down > box.maxY {
		return false
	}
	return box.Crosses(o.mobBox())
}

// The returned view is valid until the next call on the same tick view.
func (m *Mob) shulkerWorld(t *tickView) *shulkerWorld {
	t.shulkerView = shulkerWorld{World: t.w, self: m, others: t.others}
	return &t.shulkerView
}

func (m *Mob) shulkerStep(t *tickView) {
	m.VX, m.VY, m.VZ = 0, 0, 0
	w := m.shulkerWorld(t)
	if !m.NoAI {
		if m.shulker.teleport {
			m.shulker.teleport = false
			m.teleportShulker(w, t)
		}
		if m.shulker.split {
			m.shulker.split = false
			m.copyShulker(w, t)
		}
	}
	at := m.cell()
	if !m.RidesVehicle && !m.canStayAt(w, at, m.shulker.face) {
		if face, ok := m.attachableFace(w, at); ok {
			m.SetMetadataShulkerFace(face)
		} else {
			m.teleportShulker(w, t)
		}
	}
	m.stepShulkerPeek(w, t)
}

func (m *Mob) copyShulker(w World, t *tickView) {
	if m.shulker.peek == 0 || !m.teleportShulker(w, t) {
		return
	}
	from := m.shulker.splitFrom
	near := from.inflate(shulkerCopyReach, shulkerCopyReach, shulkerCopyReach)
	count := 1
	if !near.Crosses(m.mobBox()) {
		count = 0
	}
	for _, o := range t.others {
		if o != m && o.IsShulker() && o.Alive() && near.Crosses(o.mobBox()) {
			count++
		}
	}
	if m.Rand.Float32() < float32(count-1)/5 {
		return
	}
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobShulkerCopied, Status: int32(m.dyeColor()),
		X: (from.minX + from.maxX) / 2, Y: from.minY, Z: (from.minZ + from.maxZ) / 2})
}

func (m *Mob) attachableFace(w World, at Waypoint) (uint8, bool) {
	for face := faceDown; face <= faceEast; face++ {
		if m.canStayAt(w, at, face) {
			return face, true
		}
	}
	return 0, false
}

func (m *Mob) canStayAt(w World, at Waypoint, face uint8) bool {
	if state := w.BlockAt(at.X, at.Y, at.Z); !world.IsAirState(state) &&
		(!world.IsMovingPiston(state) || at != m.cell()) {
		return false
	}
	s := faceStep[face]
	if !faceFullFor(w.BlockAt(at.X+s[0], at.Y+s[1], at.Z+s[2]), at.Y+s[1], m.Y, face^1) {
		return false
	}
	open := shulkerDeltaBox(m.attrScale(), face^1, -1, 1, float64(at.X)+0.5, float64(at.Y), float64(at.Z)+0.5)
	open = open.inflate(-shulkerDeflate, -shulkerDeflate, -shulkerDeflate)
	return !overlapsSolid(w, collideCtx{feetY: m.Y, feet: true}, open) && !crossesBorder(w, open)
}

func crossesBorder(w World, b AABB) bool {
	for _, wall := range borderWalls(w, b, 0, 0) {
		if b.minX < wall.maxX && b.maxX > wall.minX && b.minY < wall.maxY && b.maxY > wall.minY &&
			b.minZ < wall.maxZ && b.maxZ > wall.minZ {
			return true
		}
	}
	return false
}

func (m *Mob) teleportShulker(w World, t *tickView) bool {
	if m.NoAI || !m.Alive() {
		return false
	}
	at := m.cell()
	span := 2*shulkerTeleportSpan + 1
	for range shulkerTeleportTries {
		to := Waypoint{
			X: at.X + int32(m.Rand.Intn(span)-shulkerTeleportSpan),
			Y: at.Y + int32(m.Rand.Intn(span)-shulkerTeleportSpan),
			Z: at.Z + int32(m.Rand.Intn(span)-shulkerTeleportSpan),
		}
		if to.Y <= w.MinY() || !world.IsAirState(w.BlockAt(to.X, to.Y, to.Z)) || !w.InBorder(to.X, to.Z) {
			continue
		}
		cell := AABB{float64(to.X), float64(to.Y), float64(to.Z), float64(to.X) + 1, float64(to.Y) + 1, float64(to.Z) + 1}
		if overlapsSolid(w, collideCtx{}, cell.inflate(-shulkerDeflate, -shulkerDeflate, -shulkerDeflate)) {
			continue
		}
		face, ok := m.attachableFace(w, to)
		if !ok {
			continue
		}
		step := faceStep[face]
		if registry.BlockOf(w.BlockAt(to.X+step[0], to.Y+step[1], to.Z+step[2])).InTag(registry.TagIDShulkerDoesNotTeleportTo) {
			continue
		}
		m.getOffMount(t)
		m.RidesVehicle = false
		ev := MobEvent{Mob: m, Kind: MobShulkerTeleported, X: m.X, Y: m.Y, Z: m.Z}
		m.SetMetadataShulkerFace(face)
		m.SetPos(float64(to.X)+0.5, float64(to.Y), float64(to.Z)+0.5)
		ev.VX, ev.VY, ev.VZ = m.X, m.Y, m.Z
		t.events = append(t.events, ev)
		m.SetMetadataShulkerPeek(0)
		m.SetMetadataTargetID(0)
		return true
	}
	return false
}

func faceFull(state uint16, face uint8) bool {
	return registry.CollisionFaceFull(state, int(face))
}
