package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const (
	TypeHoglin = registry.EntityTypeHoglin
	TypeZoglin = registry.EntityTypeZoglin
)

func init() {
	kinds[TypeHoglin] = &kind{
		fireAverse: true,
		name:       "Hoglin", width: 1.3964844, height: 1.4, eyeHeight: 1.4 * 0.85,
		babyWidth: 0.75, babyHeight: 0.85, babyEye: 0.625,
		maxHealth: 40, speed: float64(float32(0.3)), hostile: true, attackDamage: hoglinAttack, attackKnockback: 1, knockbackResist: float64(float32(0.6)),
		temptTag: &registry.ItemTagIDHoglinFood, followPace: 0.6,
		sounds: MobSounds{
			Ambient: registry.SoundEntityHoglinAmbient,
			Hurt:    registry.SoundEntityHoglinHurt,
			Death:   registry.SoundEntityHoglinDeath,
			Step:    registry.SoundEntityHoglinStep,
		},
		ambientInterval: 120,
	}
	kinds[TypeZoglin] = &kind{
		name: "Zoglin", width: 1.3964844, height: 1.4, eyeHeight: 1.4 * 0.85,
		babyWidth: 0.75, babyHeight: 0.85, babyEye: 0.625,
		maxHealth: 40, speed: float64(float32(0.3)), hostile: true, attackDamage: hoglinAttack, attackKnockback: 1, knockbackResist: float64(float32(0.6)),
		fireImmune: true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityZoglinAmbient,
			Hurt:    registry.SoundEntityZoglinHurt,
			Death:   registry.SoundEntityZoglinDeath,
			Step:    registry.SoundEntityZoglinStep,
		},
	}
	mobTracking[TypeHoglin] = tracking{rangeChunks: 8, updateInterval: 3}
	mobTracking[TypeZoglin] = tracking{rangeChunks: 8, updateInterval: 3}
}

const (
	hoglinAttack         = 6.0
	hoglinBabyAttack     = 0.5
	hoglinAdultInterval  = 40
	hoglinBabyInterval   = 15
	hoglinGrudgeTicks    = 200
	hoglinPacifyTicks    = 200
	hoglinRepelReachXZ   = 8
	hoglinRepelReachY    = 4
	hoglinRetreatMin     = 100
	hoglinRetreatMax     = 400
	hoglinRetreatPace    = 1.3
	hoglinRetreatReach   = 15
	hoglinSensorInterval = 20
	hoglinConvertTicks   = 300
	hoglinStrollPace     = 0.4
	hoglinPiglinReach    = 8
	hoglinBabyOdds       = 0.2
	hoglinNylium         = 10.0
)

type hoglinState struct {
	sensorIn       int
	repellent      Waypoint
	seen           bool
	pacified       int
	inOverworld    int
	CannotBeHunted bool
	retreat        int
	retreatFrom    int32
	wasAngry       bool
}

type HoglinBlow struct {
	Throw       bool
	Angle, H, V float64
	Knockback   float64
	Zoglin      bool
}

func IsHoglinKind(t MobType) bool { return t == TypeHoglin || t == TypeZoglin }

func (m *Mob) hoglinKind() bool { return IsHoglinKind(m.Type) }

var hoglinRepellents = registry.BlockTagOf("minecraft:hoglin_repellents")

var piglinRepellents = registry.BlockTagOf("minecraft:piglin_repellents")

func isHoglinRepellent(state uint16) bool {
	return registry.BlockOf(state).InTag(hoglinRepellents)
}

func isPiglinRepellent(state uint16) bool {
	b := registry.BlockOf(state)
	return b.InTag(piglinRepellents) && (b != registry.BlockSoulCampfire || registry.StateBool(state, registry.PropLit))
}

func hoglinGoals(m *Mob) []Goal {
	look := &lookAtPlayer{m: m, priority: hostileLookAt}
	return []Goal{
		&hoglinRetreatGoal{m: m},
		&hoglinHurtGoal{grudgeGoal{m: m, priority: 1, brain: true, ignore: func(t MobType) bool {
			return t == TypeHoglin || t == TypePiglin && m.hoglin.retreat > 0
		}}},
		&hoglinRepelGoal{m: m, priority: 2, pace: meleePace,
			source: func() (Waypoint, bool) { return m.hoglin.repellent, m.hoglin.seen }},
		&hoglinTargetGoal{m: m, priority: 2, interval: hoglinSensorInterval,
			refuse: func() bool { return m.hoglin.pacified > 0 || m.IsInLove() }},
		&meleeAttackGoal{m: m, priority: 3, brain: true},
		&hoglinAvoidPiglinGoal{m: m},
		&breedGoal{m: m, priority: 4},
		&gatedGoal{Goal: &followParentGoal{m: m, ranged: &followRange{min: 5, max: 16, scan: 16}},
			controls: GoalMove, enabled: func() bool { return m.TargetID == 0 && m.hoglin.retreat == 0 }},
		newBrainIdle(m, hostileStroll, hoglinStrollPace, look.player),
		look,
		&randomLookAround{m: m, priority: hostileLookAround},
	}
}

func zoglinGoals(m *Mob) []Goal {
	look := &lookAtPlayer{m: m, priority: hostileLookAt}
	return []Goal{
		&grudgeGoal{m: m, priority: 1, brain: true},
		&zoglinTargetGoal{m: m, priority: 2},
		&meleeAttackGoal{m: m, priority: 3, brain: true},
		newBrainIdle(m, hostileStroll, hoglinStrollPace, look.player),
		look,
		&randomLookAround{m: m, priority: hostileLookAround},
	}
}

type hoglinHurtGoal struct{ grudgeGoal }

func (g *hoglinHurtGoal) CanStart(t *tickView) bool {
	m := g.m
	if m.retaliate != 0 && m.IsBaby() && g.canHunt(t, m.retaliate) {
		m.hoglin.pacified = 0
		m.hoglinRetreat(t, m.retaliate)
		m.retaliate = 0
		return false
	}
	return g.grudgeGoal.CanStart(t)
}

func (g *hoglinHurtGoal) Start(t *tickView) {
	g.m.hoglin.pacified = 0
	if g.m.retaliate != 0 {
		g.m.hoglinBroadcast(t, g.m.retaliate)
	}
	g.grudgeGoal.Start(t)
}

func (g *hoglinHurtGoal) Tick(t *tickView) {
	if id := g.m.retaliate; id != 0 && g.canHunt(t, id) {
		g.m.hoglin.pacified = 0
		g.m.hoglinBroadcast(t, id)
	}
	g.grudgeGoal.Tick(t)
}

func (m *Mob) hoglinBroadcast(t *tickView, id int32) {
	target := m.targetByID(t, id)
	if target == nil || m.IsBaby() || m.Type != TypeHoglin {
		return
	}
	for _, o := range t.others {
		if o == m || o.Type != TypeHoglin || o.IsBaby() || !o.Alive() || o.hoglin.pacified > 0 || o.TargetID == id || !m.sees(t, o) {
			continue
		}
		if cur := o.targetByID(t, o.TargetID); cur != nil &&
			Dist2(o.X, o.Y, o.Z, cur.X, cur.Y, cur.Z) < Dist2(o.X, o.Y, o.Z, target.X, target.Y, target.Z) {
			continue
		}
		o.SetMetadataTargetID(id)
		o.alerted = id
	}
}

func (m *Mob) hoglinOnHit(t *tickView, id int32) {
	if m.Type != TypeHoglin || m.IsBaby() {
		return
	}
	if o := t.mobByID(id); o != nil && o.Type == TypePiglin && m.hoglinPiglinsOutnumber(t) {
		m.hoglinAvoid(t, id)
		for _, h := range t.others {
			if h != m && adultHoglin(h) && m.sees(t, h) {
				h.hoglinRetreat(t, id)
			}
		}
		return
	}
	m.hoglinBroadcast(t, id)
}

func (m *Mob) hoglinPiglinsOutnumber(t *tickView) bool {
	if m.IsBaby() {
		return false
	}
	hoglins, piglins := m.visibleCounts(t, func(o *Mob) bool { return o.Type == TypePiglin && !o.IsBaby() })
	return piglins > hoglins+1
}

func (m *Mob) hoglinRetreat(t *tickView, attacker int32) {
	h := &m.hoglin
	best, from := math.MaxFloat64, int32(0)
	for _, id := range [...]int32{attacker, h.retreatFrom, m.TargetID} {
		if id == h.retreatFrom && h.retreat <= 0 {
			continue
		}
		if p := m.targetByID(t, id); p != nil {
			if d := Dist2(m.X, m.Y, m.Z, p.X, p.Y, p.Z); d < best {
				best, from = d, id
			}
		}
	}
	m.hoglinAvoid(t, from)
}

func (m *Mob) hoglinAvoid(t *tickView, from int32) {
	h := &m.hoglin
	if h.retreat <= 0 {
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: registry.SoundEntityHoglinRetreat, Volume: 1, Pitch: m.VoicePitch()})
	}
	m.SetMetadataTargetID(0)
	m.stopSeeking()
	h.retreatFrom = from
	h.retreat = hoglinRetreatMin + m.Rand.Intn(hoglinRetreatMax-hoglinRetreatMin+1)
}

type hoglinRetreatGoal struct{ m *Mob }

func (g *hoglinRetreatGoal) Priority() int           { return 0 }
func (g *hoglinRetreatGoal) Flags() GoalFlags        { return GoalMove | GoalTarget }
func (g *hoglinRetreatGoal) RequiresEveryTick() bool { return false }
func (g *hoglinRetreatGoal) Tick(t *tickView)        { g.flee(t) }
func (g *hoglinRetreatGoal) Start(t *tickView)       { g.flee(t) }

func (g *hoglinRetreatGoal) CanStart(t *tickView) bool { return g.ShouldContinue(t) }

func (g *hoglinRetreatGoal) ShouldContinue(t *tickView) bool {
	h := &g.m.hoglin
	return h.retreat > 0 && g.m.targetByID(t, h.retreatFrom) != nil &&
		(g.m.IsBaby() || g.m.hoglinPiglinsOutnumber(t))
}

func (g *hoglinRetreatGoal) Stop(*tickView) {
	g.m.hoglin.retreat = 0
	g.m.stopSeeking()
}

func (g *hoglinRetreatGoal) flee(t *tickView) {
	m := g.m
	o := m.targetByID(t, m.hoglin.retreatFrom)
	if o == nil || len(m.navOf().nav.path) > 0 ||
		Dist2(m.X, m.Y, m.Z, o.X, o.Y, o.Z) >= hoglinRetreatReach*hoglinRetreatReach {
		return
	}
	m.walkAwayFrom(t, o.X, o.Z, hoglinRetreatPace)
}

type hoglinAvoidPiglinGoal struct{ m *Mob }

var hoglinPiglinNear = math.Nextafter(hoglinPiglinReach*hoglinPiglinReach, 0)

func (g *hoglinAvoidPiglinGoal) Priority() int           { return 3 }
func (g *hoglinAvoidPiglinGoal) Flags() GoalFlags        { return GoalMove }
func (g *hoglinAvoidPiglinGoal) RequiresEveryTick() bool { return false }
func (g *hoglinAvoidPiglinGoal) Start(*tickView)         {}
func (g *hoglinAvoidPiglinGoal) Tick(*tickView)          {}
func (g *hoglinAvoidPiglinGoal) Stop(*tickView)          { g.m.stopSeeking() }

func (g *hoglinAvoidPiglinGoal) ShouldContinue(*tickView) bool {
	return g.m.TargetID == 0 && len(g.m.navOf().nav.path) > 0
}

func (g *hoglinAvoidPiglinGoal) CanStart(t *tickView) bool {
	m := g.m
	if m.IsBaby() || m.TargetID != 0 || len(m.navOf().nav.path) > 0 {
		return false
	}
	p := m.nearestSeen(t, hoglinPiglinNear, func(o *Mob) bool { return o.Type == TypePiglin && !o.IsBaby() })
	return p != nil && m.walkAwayFrom(t, p.X, p.Z, hoglinStrollPace)
}

type grudgeGoal struct {
	hurtByGoal
	since int
}

func (g *grudgeGoal) Start(t *tickView) {
	g.since = g.m.Age
	g.hurtByGoal.Start(t)
}

func (g *grudgeGoal) Tick(t *tickView) {
	if g.m.retaliate != 0 && g.canHunt(t, g.m.retaliate) {
		g.Start(t)
	}
}

func (g *grudgeGoal) ShouldContinue(t *tickView) bool {
	return g.m.Age-g.since <= hoglinGrudgeTicks && g.hurtByGoal.ShouldContinue(t)
}

type hoglinTargetGoal struct{ nearestTargetGoal }

func (g *hoglinTargetGoal) ShouldContinue(t *tickView) bool {
	return g.m.hoglin.pacified == 0 && !g.m.IsInLove() && g.nearestTargetGoal.ShouldContinue(t)
}

type zoglinTargetGoal struct {
	m        *Mob
	priority int
}

func (g *zoglinTargetGoal) Priority() int    { return g.priority }
func (g *zoglinTargetGoal) Flags() GoalFlags { return GoalTarget }

func (g *zoglinTargetGoal) CanStart(t *tickView) bool {
	m := g.m
	if m.TargetID != 0 || (m.Age+int(m.ID))%hoglinSensorInterval != 0 {
		return false
	}
	follow := m.followRange()
	best, id := math.MaxFloat64, int32(0)
	for i := range t.players {
		p := &t.players[i]
		if d := Dist2(m.X, m.Y, m.Z, p.X, p.Y, p.Z); p.Huntable && d <= follow*follow && d < best &&
			m.seesTarget(t.w, p) {
			best, id = d, p.EntityID
		}
	}
	for _, o := range t.others {
		if o == m || !o.Alive() || o.Invulnerable || o.Type == TypeZoglin || o.Type == TypeCreeper {
			continue
		}
		if d := Dist2(m.X, m.Y, m.Z, o.X, o.Y, o.Z); d <= follow*follow && d < best &&
			rayClear(t.w, m.X, m.Y+m.eyeHeight(), m.Z, o.X, o.Y+o.eyeHeight(), o.Z) {
			best, id = d, o.ID
		}
	}
	if id == 0 {
		return false
	}
	m.SetMetadataTargetID(id)
	return true
}

func (g *zoglinTargetGoal) Start(*tickView) {}

func (g *zoglinTargetGoal) ShouldContinue(t *tickView) bool { return g.m.targetIn(t) != nil }

func (g *zoglinTargetGoal) Tick(*tickView)               {}
func (g *zoglinTargetGoal) Stop(*tickView)               { g.m.SetMetadataTargetID(0) }
func (g *zoglinTargetGoal) RequiresEveryTick() bool      { return false }
func (g *hoglinTargetGoal) RequiresEveryTick() bool      { return false }
func (g *hoglinRepelGoal) RequiresEveryTick() bool       { return false }
func (g *hoglinRepelGoal) Priority() int                 { return g.priority }
func (g *hoglinRepelGoal) Flags() GoalFlags              { return GoalMove }
func (g *hoglinRepelGoal) Start(*tickView)               {}
func (g *hoglinRepelGoal) Stop(*tickView)                { g.m.stopSeeking() }
func (g *hoglinRepelGoal) Tick(*tickView)                {}
func (g *hoglinRepelGoal) ShouldContinue(*tickView) bool { return len(g.m.navOf().nav.path) > 0 }

type hoglinRepelGoal struct {
	m        *Mob
	priority int
	pace     float64
	source   func() (Waypoint, bool)
	idle     func() bool
}

func (g *hoglinRepelGoal) CanStart(t *tickView) bool {
	m := g.m
	rep, seen := g.source()
	if !seen || g.idle != nil && !g.idle() {
		return false
	}
	rx, rz := float64(rep.X)+0.5, float64(rep.Z)+0.5
	if Dist2(m.X, m.Y, m.Z, rx, float64(rep.Y), rz) >= hoglinRepelReachXZ*hoglinRepelReachXZ {
		return false
	}
	return m.walkAwayFrom(t, rx, rz, g.pace)
}

func (m *Mob) hoglinStep(t *tickView) {
	h := &m.hoglin
	if h.pacified > 0 {
		h.pacified--
	}
	if h.retreat > 0 {
		h.retreat--
	}
	if angry := m.TargetID != 0; angry && !h.wasAngry {
		sound := registry.SoundEntityHoglinAngry
		if m.Type == TypeZoglin {
			sound = registry.SoundEntityZoglinAngry
		}
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: sound, Volume: m.SoundVolume(), Pitch: m.VoicePitch()})
		h.wasAngry = true
	} else if !angry {
		h.wasAngry = false
	}
	if h.sensorIn--; h.sensorIn <= 0 {
		h.sensorIn = hoglinSensorInterval
		h.repellent, h.seen = nearestRepellent(t.w, m.cell(), isHoglinRepellent)
	}
	if h.seen {
		h.pacified = hoglinPacifyTicks
		m.SetMetadataTargetID(0)
	}
}

func nearestRepellent(w World, at Waypoint, match func(state uint16) bool) (Waypoint, bool) {
	best, found := math.MaxInt32, false
	var out Waypoint
	for dy := -hoglinRepelReachY; dy <= hoglinRepelReachY; dy++ {
		for dx := -hoglinRepelReachXZ; dx <= hoglinRepelReachXZ; dx++ {
			for dz := -hoglinRepelReachXZ; dz <= hoglinRepelReachXZ; dz++ {
				d := abs(dx) + abs(dy) + abs(dz)
				if d >= best {
					continue
				}
				c := Waypoint{at.X + int32(dx), at.Y + int32(dy), at.Z + int32(dz)}
				if match(w.BlockAt(c.X, c.Y, c.Z)) {
					best, out, found = d, c, true
				}
			}
		}
	}
	return out, found
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func (m *Mob) hoglinWalkTargetValue(w World, cell Waypoint) float64 {
	if m.Type != TypeHoglin {
		return monsterWalkTargetValue(w, cell.X, cell.Y, cell.Z)
	}
	if r := m.hoglin.repellent; m.hoglin.seen {
		dx, dy, dz := float64(r.X-cell.X), float64(r.Y-cell.Y), float64(r.Z-cell.Z)
		if dx*dx+dy*dy+dz*dz < hoglinRepelReachXZ*hoglinRepelReachXZ {
			return -1
		}
	}
	if registry.BlockOf(w.BlockAt(cell.X, cell.Y-1, cell.Z)) == registry.BlockCrimsonNylium {
		return hoglinNylium
	}
	return 0
}

func (m *Mob) hoglinConversionStep(w World) MobType {
	h := &m.hoglin
	if m.Type != TypeHoglin || m.ZombificationImmune || !w.PiglinsZombify(m.X, m.Y, m.Z) {
		h.inOverworld = 0
		return NoMobType
	}
	if h.inOverworld++; h.inOverworld > hoglinConvertTicks {
		return TypeZoglin
	}
	return NoMobType
}

func (m *Mob) hoglinBlow(ev *MobEvent) {
	b := &HoglinBlow{Zoglin: m.Type == TypeZoglin}
	ev.Hoglin = b
	if m.IsBaby() {
		return
	}
	if rolls := int(ev.Damage); rolls > 0 {
		ev.Damage = rules.HoglinBlowDamage(ev.Damage, m.Rand.Intn(rolls))
	}
	b.Throw = true
	b.Knockback = m.kind().attackKnockback
	if m.attrs != nil {
		b.Knockback = m.attrs.Value(registry.AttributeAttackKnockback)
	}
	b.Angle = float64(m.Rand.Intn(21) - 10)
	b.H = float64(m.Rand.Float32()*0.5 + 0.2)
	b.V = float64(m.Rand.Float32()) * 0.5
}

func (m *Mob) hoglinInterval() int {
	if m.IsBaby() {
		return hoglinBabyInterval
	}
	return hoglinAdultInterval
}
