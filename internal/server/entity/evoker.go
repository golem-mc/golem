package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const TypeEvoker = registry.EntityTypeEvoker

const (
	SpellNone      uint8 = 0
	SpellSummonVex uint8 = 1
	SpellFangs     uint8 = 2
	SpellWololo    uint8 = 3
	SpellDisappear uint8 = 4
	SpellBlindness uint8 = 5
)

const (
	evokerAvoidDist     = 8.0
	evokerAvoidWalk     = 0.6
	evokerAvoidRun      = 1.0
	evokerMemory        = 300
	evokerVexRange      = 16.0
	evokerVexMax        = 8
	evokerVexCount      = 3
	evokerVexSpread     = 5
	evokerVexLifeBase   = 30
	evokerVexLifeSpread = 90
	evokerFangsLine     = 16
	evokerFangsStep     = 1.25
	evokerFangsNearSq   = 9.0
	evokerFangsInner    = 5
	evokerFangsOuter    = 8
	evokerFangsInnerR   = 1.5
	evokerFangsOuterR   = 2.5
	evokerFangsOuterAt  = 3
	evokerWololoRange   = 16.0
	evokerWololoRise    = 4.0
)

func init() {
	kinds[TypeEvoker] = &kind{
		name: "Evoker", width: 0.6, height: 1.95, eyeHeight: 1.6575,
		maxHealth: 24, speed: 0.5, hostile: true, followRange: 12,
		sounds: MobSounds{
			Ambient: registry.SoundEntityEvokerAmbient,
			Hurt:    registry.SoundEntityEvokerHurt,
			Death:   registry.SoundEntityEvokerDeath,
		},
	}
	mobTracking[TypeEvoker] = tracking{rangeChunks: 8, updateInterval: 3}
}

type spellState struct {
	current   uint8
	castTicks int
	wololo    int32
}

func (m *Mob) Spell() uint8 { return m.spell.current }

func (m *Mob) SpellTicks() int { return m.spell.castTicks }

func (m *Mob) SetSpellTicks(ticks int) { m.spell.castTicks = ticks }

func spellCastSound(t MobType) registry.Sound {
	if t == TypeIllusioner {
		return registry.SoundEntityIllusionerCastSpell
	}
	return registry.SoundEntityEvokerCastSpell
}

func (m *Mob) evokerStep() {
	if m.spell.castTicks > 0 {
		m.spell.castTicks--
	}
}

func evokerGoals(m *Mob) []Goal {
	return withRaidGoals(m, []Goal{
		newFloatGoal(m),
		&hurtByGoal{m: m, priority: 1, alertOthers: true, ignore: isRaiderType},
		&castingSpellGoal{m: m},
		newObtainBannerGoal(m),
		&nearestTargetGoal{m: m, priority: 2, memory: evokerMemory},
		&avoidGoal{m: m, priority: 2, active: func() bool { return true },
			maxDist: evokerAvoidDist, walk: evokerAvoidWalk, sprint: evokerAvoidRun},
		newCreakingAvoidGoal(m, 3, evokerAvoidWalk, evokerAvoidRun),
		&mobTargetGoal{m: m, priority: 3, unsighted: true, memory: evokerMemory, kinds: abstractVillagerKinds, matches: illagerVillagerTarget},
		&mobTargetGoal{m: m, priority: 3, unsighted: true, kinds: ironGolemKinds},
		&spellGoal{m: m, priority: 4, spell: summonSpell{}},
		&spellGoal{m: m, priority: 5, spell: fangsSpell{}},
		&spellGoal{m: m, priority: 6, spell: wololoSpell{}},
		&randomStroll{m: m, priority: 8, pace: 0.6},
		&lookAtPlayer{m: m, priority: 9, reach: 3, chance: 1},
		&lookAtMob{m: m, priority: 10},
	})
}

type castingSpellGoal struct{ m *Mob }

func (g *castingSpellGoal) Priority() int    { return 1 }
func (g *castingSpellGoal) Flags() GoalFlags { return GoalMove | GoalLook }

func (g *castingSpellGoal) CanStart(*tickView) bool       { return g.m.spell.castTicks > 0 }
func (g *castingSpellGoal) ShouldContinue(*tickView) bool { return g.m.spell.castTicks > 0 }
func (g *castingSpellGoal) RequiresEveryTick() bool       { return false }

func (g *castingSpellGoal) Start(*tickView) { g.m.stopSeeking() }

func (g *castingSpellGoal) Stop(*tickView) { g.m.SetMetadataSpellCurrent(SpellNone) }

func (g *castingSpellGoal) Tick(t *tickView) {
	m := g.m
	if p := m.targetIn(t); p != nil {
		m.lookAtTarget(p)
	} else if o := t.mobByID(m.spell.wololo); o != nil {
		p := o.asTarget()
		m.lookAtTarget(&p)
	}
}

type spellKind interface {
	id() uint8
	warmup() int
	castingTime() int
	interval() int
	prepareSound() registry.Sound
	canUse(g *spellGoal, t *tickView) bool
	keeps(g *spellGoal, t *tickView) bool
	perform(g *spellGoal, t *tickView)
	stop(g *spellGoal)
}

type spellGoal struct {
	m           *Mob
	priority    int
	spell       spellKind
	warmupDelay int
	nextAttack  int
}

func (g *spellGoal) Priority() int    { return g.priority }
func (g *spellGoal) Flags() GoalFlags { return 0 }

func (g *spellGoal) RequiresEveryTick() bool { return false }

func (g *spellGoal) baseCanUse(t *tickView) bool {
	return g.m.targetIn(t) != nil && g.m.spell.castTicks <= 0 && g.m.Age >= g.nextAttack
}

func (g *spellGoal) CanStart(t *tickView) bool { return g.spell.canUse(g, t) }

func (g *spellGoal) ShouldContinue(t *tickView) bool { return g.spell.keeps(g, t) }

func (g *spellGoal) Start(t *tickView) {
	m := g.m
	g.warmupDelay = reducedTickDelay(g.spell.warmup())
	m.spell.castTicks = g.spell.castingTime()
	g.nextAttack = m.Age + g.spell.interval()
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: g.spell.prepareSound(), Volume: 1, Pitch: 1})
	m.SetMetadataSpellCurrent(g.spell.id())
	if s, ok := g.spell.(interface{ start(*spellGoal) }); ok {
		s.start(g)
	}
}

func (g *spellGoal) Tick(t *tickView) {
	g.warmupDelay--
	if g.warmupDelay == 0 {
		g.spell.perform(g, t)
		t.events = append(t.events, MobEvent{Mob: g.m, Kind: MobSounded, SoundID: spellCastSound(g.m.Type), Volume: 1, Pitch: 1})
	}
}

func (g *spellGoal) Stop(*tickView) { g.spell.stop(g) }

func (g *spellGoal) keepsOnTarget(t *tickView) bool {
	return g.m.targetIn(t) != nil && g.warmupDelay > 0
}

type summonSpell struct{}

func (summonSpell) id() uint8                            { return SpellSummonVex }
func (summonSpell) warmup() int                          { return 20 }
func (summonSpell) castingTime() int                     { return 100 }
func (summonSpell) interval() int                        { return 340 }
func (summonSpell) prepareSound() registry.Sound         { return registry.SoundEntityEvokerPrepareSummon }
func (summonSpell) stop(*spellGoal)                      {}
func (summonSpell) keeps(g *spellGoal, t *tickView) bool { return g.keepsOnTarget(t) }

func (summonSpell) canUse(g *spellGoal, t *tickView) bool {
	if !g.baseCanUse(t) {
		return false
	}
	m := g.m
	vexes := 0
	for _, o := range t.others {
		if o != m && o.Type == TypeVex && o.Alive() && overlapsInflated(m, o, evokerVexRange, evokerVexRange) {
			vexes++
		}
	}
	return m.Rand.Intn(evokerVexMax)+1 > vexes
}

func (summonSpell) perform(g *spellGoal, t *tickView) {
	m := g.m
	at := m.cell()
	for range evokerVexCount {
		x := at.X - 2 + int32(m.Rand.Intn(evokerVexSpread))
		z := at.Z - 2 + int32(m.Rand.Intn(evokerVexSpread))
		life := 20 * (evokerVexLifeBase + m.Rand.Intn(evokerVexLifeSpread))
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobSummonedVex,
			X: float64(x), Y: float64(at.Y + 1), Z: float64(z), Amount: life})
	}
}

type fangsSpell struct{}

func (fangsSpell) id() uint8                             { return SpellFangs }
func (fangsSpell) warmup() int                           { return 20 }
func (fangsSpell) castingTime() int                      { return 40 }
func (fangsSpell) interval() int                         { return 100 }
func (fangsSpell) prepareSound() registry.Sound          { return registry.SoundEntityEvokerPrepareAttack }
func (fangsSpell) stop(*spellGoal)                       {}
func (fangsSpell) canUse(g *spellGoal, t *tickView) bool { return g.baseCanUse(t) }
func (fangsSpell) keeps(g *spellGoal, t *tickView) bool  { return g.keepsOnTarget(t) }

func (fangsSpell) perform(g *spellGoal, t *tickView) {
	m := g.m
	p := m.targetIn(t)
	if p == nil {
		return
	}
	minY := math.Min(p.Y, m.Y)
	maxY := math.Max(p.Y, m.Y) + 1
	toward := float32(math.Atan2(p.Z-m.Z, p.X-m.X))
	if Dist2(m.X, m.Y, m.Z, p.X, p.Y, p.Z) < evokerFangsNearSq {
		for i := range evokerFangsInner {
			a := toward + float32(i)*float32(math.Pi)*0.4
			g.fangs(t, m.X+cosf(a)*evokerFangsInnerR, m.Z+sinf(a)*evokerFangsInnerR, minY, maxY, a, 0)
		}
		for i := range evokerFangsOuter {
			a := toward + float32(i)*float32(math.Pi)*2/8 + 1.2566371
			g.fangs(t, m.X+cosf(a)*evokerFangsOuterR, m.Z+sinf(a)*evokerFangsOuterR, minY, maxY, a, evokerFangsOuterAt)
		}
		return
	}
	for i := range evokerFangsLine {
		reach := evokerFangsStep * float64(i+1)
		g.fangs(t, m.X+cosf(toward)*reach, m.Z+sinf(toward)*reach, minY, maxY, toward, i)
	}
}

func cosf(a float32) float64 { return float64(float32(math.Cos(float64(a)))) }
func sinf(a float32) float64 { return float64(float32(math.Sin(float64(a)))) }

func (g *spellGoal) fangs(t *tickView, x, z, minY, maxY float64, angle float32, delay int) {
	cx, cz := int32(math.Floor(x)), int32(math.Floor(z))
	y := int32(math.Floor(maxY))
	floor := int32(math.Floor(minY)) - 1
	for ; y >= floor; y-- {
		if !registry.FaceSturdy(t.w.BlockAt(cx, y-1, cz), 1, registry.SupportFull) {
			continue
		}
		top := 0.0
		if state := t.w.BlockAt(cx, y, cz); !world.IsAirState(state) {
			top = blockExtent(state)
		}
		t.events = append(t.events, MobEvent{Mob: g.m, Kind: MobCastFangs,
			X: x, Y: float64(y) + top, Z: z, Radius: float64(angle), Amount: delay})
		return
	}
}

type wololoSpell struct{}

func (wololoSpell) id() uint8                    { return SpellWololo }
func (wololoSpell) warmup() int                  { return 40 }
func (wololoSpell) castingTime() int             { return 60 }
func (wololoSpell) interval() int                { return 140 }
func (wololoSpell) prepareSound() registry.Sound { return registry.SoundEntityEvokerPrepareWololo }

func (wololoSpell) stop(g *spellGoal) { g.m.spell.wololo = 0 }

func (wololoSpell) keeps(g *spellGoal, _ *tickView) bool {
	return g.m.spell.wololo != 0 && g.warmupDelay > 0
}

func (wololoSpell) canUse(g *spellGoal, t *tickView) bool {
	m := g.m
	if m.TargetID != 0 || m.spell.castTicks > 0 || m.Age < g.nextAttack || !t.w.MobGriefing() {
		return false
	}
	var sheep []*Mob
	for _, o := range t.others {
		if o.Type == TypeSheep && o.Alive() && o.Colour == "blue" &&
			overlapsInflated(m, o, evokerWololoRange, evokerWololoRise) {
			sheep = append(sheep, o)
		}
	}
	if len(sheep) == 0 {
		return false
	}
	m.spell.wololo = sheep[m.Rand.Intn(len(sheep))].ID
	return true
}

func (wololoSpell) perform(g *spellGoal, t *tickView) {
	if o := t.mobByID(g.m.spell.wololo); o != nil && o.Alive() {
		o.SetMetadataColour("red")
	}
}

func overlapsInflated(m, o *Mob, rx, ry float64) bool {
	reach := (m.width()+o.width())/2 + rx
	return math.Abs(o.X-m.X) < reach && math.Abs(o.Z-m.Z) < reach &&
		o.Y < m.Y+m.height()+ry && o.Y+o.height() > m.Y-ry
}
