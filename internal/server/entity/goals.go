package entity

import (
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

type GoalFlags uint8

const (
	GoalMove GoalFlags = 1 << iota
	GoalLook
	GoalJump
)

const (
	priorityFloat           = 0
	priorityPanic           = 1
	priorityBreed           = 2
	priorityTempt           = 3
	priorityFollowParent    = 4
	priorityPigBreed        = 3
	priorityPigTempt        = 4
	priorityPigFollowParent = 5
	priorityEat             = 5
	priorityStroll          = 6
	priorityLookAt          = 7
	priorityLookAround      = 8
)

type tickView struct {
	w              World
	players        []Player
	others         []*Mob
	push           *pushGrid
	byID           map[int32]*Mob
	prey           []*Mob
	preyKnown      bool
	villagers      []*Mob
	villagersKnown bool
	stands         []StandTarget
	events         []MobEvent
	contacts       contactScan
	corpses        []*Mob
	shulkerView    shulkerWorld
}

func (t *tickView) villagerMobs() []*Mob {
	if t.villagersKnown {
		return t.villagers
	}
	var out []*Mob
	for _, o := range t.others {
		if o.Type == TypeVillager {
			out = append(out, o)
		}
	}
	return out
}

func (t *tickView) containsMob(m *Mob) bool {
	if m.Type == TypeVillager {
		return slices.Contains(t.villagerMobs(), m)
	}
	return slices.Contains(t.others, m)
}

type Goal interface {
	Priority() int
	Flags() GoalFlags
	CanStart(*tickView) bool
	Start(*tickView)
	ShouldContinue(*tickView) bool
	Tick(*tickView)
	Stop(*tickView)
	RequiresEveryTick() bool
}

type gatedGoal struct {
	Goal
	enabled  func() bool
	controls GoalFlags
}

func (g *gatedGoal) CanStart(t *tickView) bool       { return g.enabled() && g.Goal.CanStart(t) }
func (g *gatedGoal) ShouldContinue(t *tickView) bool { return g.enabled() && g.Goal.ShouldContinue(t) }
func (g *gatedGoal) Flags() GoalFlags                { return g.Goal.Flags() | g.controls }

type runOneGoal struct {
	m        *Mob
	choices  []Goal
	chosen   Goal
	priority int
	weights  []int
	flags    GoalFlags
}

func (g *runOneGoal) Priority() int { return g.priority }
func (g *runOneGoal) Flags() GoalFlags {
	if g.flags != 0 {
		return g.flags
	}
	return GoalMove | GoalLook
}
func (g *runOneGoal) CanStart(t *tickView) bool {
	if g.weights != nil {
		return g.canStartWeighted(t)
	}
	start := g.m.Rand.Intn(len(g.choices))
	for i := range g.choices {
		c := g.choices[(start+i)%len(g.choices)]
		if c.CanStart(t) {
			g.chosen = c
			return true
		}
	}
	return false
}
func (g *runOneGoal) Start(t *tickView)               { g.chosen.Start(t) }
func (g *runOneGoal) ShouldContinue(t *tickView) bool { return g.chosen.ShouldContinue(t) }
func (g *runOneGoal) Tick(t *tickView)                { g.chosen.Tick(t) }
func (g *runOneGoal) Stop(t *tickView)                { g.chosen.Stop(t); g.chosen = nil }
func (g *runOneGoal) RequiresEveryTick() bool         { return true }

const maxRunOneWeighted = 4

func (g *runOneGoal) canStartWeighted(t *tickView) bool {
	var keys [maxRunOneWeighted]float64
	var order [maxRunOneWeighted]int
	n := len(g.choices)
	for i := range n {
		keys[i] = -math.Pow(float64(g.m.Rand.Float32()), float64(1/float32(g.weights[i])))
		j := i
		for ; j > 0 && keys[order[j-1]] > keys[i]; j-- {
			order[j] = order[j-1]
		}
		order[j] = i
	}
	for _, i := range order[:n] {
		if g.choices[i].CanStart(t) {
			g.chosen = g.choices[i]
			return true
		}
	}
	return false
}

func newBrainIdle(m *Mob, priority int, pace float64, look func(*tickView) *Player) *runOneGoal {
	stroll := &randomStroll{m: m, interval: 1, pace: pace, ignoreIdle: true, emptyPick: true,
		pick: func(t *tickView) (Waypoint, bool) { return landRandomPos(t.w, m, strollSpreadXZ, strollSpreadY) }}
	g := &runOneGoal{m: m, priority: priority, flags: GoalMove,
		choices: []Goal{newWalkPause(m, stroll)}, weights: []int{2}}
	if look != nil {
		g.choices = append(g.choices, newWalkPause(m, &lookWalkChoice{m: m, pace: pace, look: look}))
		g.weights = append(g.weights, 2)
	}
	g.choices = append(g.choices, &doNothingGoal{m: m, min: 30, max: 60})
	g.weights = append(g.weights, 1)
	return g
}

type walkPause struct {
	Goal
	pause   doNothingGoal
	fresh   bool
	pausing bool
}

func newWalkPause(m *Mob, walk Goal) *walkPause {
	return &walkPause{Goal: walk, pause: doNothingGoal{m: m, min: 30, max: 60}}
}

func (g *walkPause) Start(t *tickView) {
	g.Goal.Start(t)
	g.fresh, g.pausing = true, false
}

func (g *walkPause) ShouldContinue(t *tickView) bool {
	return g.pausing && g.pause.ShouldContinue(t) || g.Goal.ShouldContinue(t)
}

func (g *walkPause) Tick(t *tickView) {
	g.Goal.Tick(t)
	if g.fresh {
		g.fresh = false
		return
	}
	if (!g.pausing || !g.pause.ShouldContinue(t)) && g.Goal.ShouldContinue(t) {
		g.pause.Start(t)
		g.pausing = true
	}
	if g.pausing {
		g.pause.Tick(t)
	}
}

func (g *walkPause) RequiresEveryTick() bool { return true }

type lookWalkChoice struct {
	m    *Mob
	pace float64
	look func(*tickView) *Player
}

func (g *lookWalkChoice) Priority() int           { return priorityStroll }
func (g *lookWalkChoice) Flags() GoalFlags        { return GoalMove }
func (g *lookWalkChoice) RequiresEveryTick() bool { return true }
func (g *lookWalkChoice) CanStart(t *tickView) bool {
	return len(g.m.navOf().nav.path) == 0 && g.look(t) != nil
}
func (g *lookWalkChoice) Start(t *tickView) {
	if p := g.look(t); p != nil {
		g.m.seekTo(t.w, p.X, p.Y, p.Z, g.pace, 3)
	}
}
func (g *lookWalkChoice) ShouldContinue(*tickView) bool { return len(g.m.navOf().nav.path) > 0 }
func (g *lookWalkChoice) Tick(*tickView)                {}
func (g *lookWalkChoice) Stop(*tickView)                { g.m.stopSeeking() }

type doNothingGoal struct {
	m         *Mob
	min, max  int
	ran, span int
}

func (g *doNothingGoal) Priority() int           { return priorityStroll }
func (g *doNothingGoal) Flags() GoalFlags        { return GoalMove }
func (g *doNothingGoal) CanStart(*tickView) bool { return true }
func (g *doNothingGoal) Start(*tickView)         { g.ran, g.span = 0, g.min+g.m.Rand.Intn(g.max-g.min+1) }
func (g *doNothingGoal) Tick(*tickView)          { g.ran++ }
func (g *doNothingGoal) Stop(*tickView)          {}
func (g *doNothingGoal) RequiresEveryTick() bool { return true }

func (g *doNothingGoal) ShouldContinue(*tickView) bool { return g.ran <= g.span }

type uninterruptible interface{ Uninterruptible() bool }

func isUninterruptible(g Goal) bool {
	u, ok := g.(uninterruptible)
	return ok && u.Uninterruptible()
}

type goalSelector struct {
	goals     []Goal
	running   []Goal
	everyTick bool
}

func (sel *goalSelector) wire(goals ...Goal) {
	for i, g := range goals {
		if i > 0 && g.Priority() < goals[i-1].Priority() {
			panic("entity: goals wired out of priority order")
		}
	}
	sel.goals = append(sel.goals, goals...)
}

func (sel *goalSelector) clear() {
	for _, r := range sel.running {
		r.Stop(nil)
	}
	sel.goals = nil
	sel.running = nil
}

func (sel *goalSelector) isRunning(g Goal) bool {
	return slices.Contains(sel.running, g)
}

func (sel *goalSelector) retire(g Goal) {
	for i, r := range sel.running {
		if r == g {
			sel.running = append(sel.running[:i], sel.running[i+1:]...)
			return
		}
	}
}

func (sel *goalSelector) run(m *Mob, t *tickView) (lookHeld bool) {
	disabled := GoalFlags(0)
	if p := m.controllingPassenger(); p != nil &&
		(m.Type != TypeRavager || !p.inTag(registry.EntityTypeTagIDRaiders)) {
		disabled = GoalMove | GoalJump | GoalLook
	}
	if !sel.everyTick && (m.Age+int(m.ID))%2 != 0 && m.Age > 1 {
		return sel.tickRunningGoals(t, disabled)
	}
	return sel.tick(t, disabled)
}

func (sel *goalSelector) holdsLook() bool {
	for _, g := range sel.running {
		if g.Flags()&GoalLook != 0 {
			return true
		}
	}
	return false
}

func (sel *goalSelector) tick(t *tickView, disabled GoalFlags) bool {
	for _, g := range sel.goals {
		if sel.isRunning(g) && (!g.ShouldContinue(t) || g.Flags()&disabled != 0) {
			g.Stop(t)
			sel.retire(g)
		}
	}
	for _, g := range sel.goals {
		if sel.isRunning(g) || g.Flags()&disabled != 0 {
			continue
		}
		blocked := false
		for _, r := range sel.running {
			if (r.Priority() <= g.Priority() || isUninterruptible(r)) && r.Flags()&g.Flags() != 0 {
				blocked = true
				break
			}
		}
		if blocked || !g.CanStart(t) {
			continue
		}
		for _, r := range append([]Goal(nil), sel.running...) {
			if r.Priority() > g.Priority() && r.Flags()&g.Flags() != 0 {
				r.Stop(t)
				sel.retire(r)
			}
		}
		g.Start(t)
		sel.running = append(sel.running, g)
	}
	for _, g := range sel.goals {
		if !sel.isRunning(g) {
			continue
		}
		g.Tick(t)
	}
	return sel.holdsLook()
}

func (sel *goalSelector) tickRunningGoals(t *tickView, disabled GoalFlags) bool {
	for _, g := range sel.goals {
		if sel.isRunning(g) && g.RequiresEveryTick() && g.Flags()&disabled == 0 {
			g.Tick(t)
		}
	}
	return sel.holdsLook()
}

func reducedTickDelay(ticks int) int {
	return (ticks + 1) / 2
}

const (
	lookChance      = 0.02
	lookForTicks    = 40
	lookForVaries   = 40
	lookAroundFor   = 20
	lookAroundAlike = 20
	headTurnSpeed   = 30
)

func passiveGoals(m *Mob) []Goal {
	goals := []Goal{
		newFloatGoal(m),
		&panicGoal{m: m},
		&breedGoal{m: m, priority: pigPriority(m, priorityPigBreed)},
		&temptGoal{m: m, priority: pigPriority(m, priorityPigTempt)},
		&followParentGoal{m: m, priority: pigPriority(m, priorityPigFollowParent)},
	}
	if m.Type == TypeSheep {
		goals = append(goals, &eatBlockGoal{m: m})
	}
	return append(goals,
		&randomStroll{m: m},
		&lookAtPlayer{m: m, reach: 6},
		&randomLookAround{m: m},
	)
}

func pigPriority(m *Mob, pig int) int {
	if m.Type == TypePig {
		return pig
	}
	return 0
}

func flyingGoals(m *Mob) []Goal {
	return []Goal{
		newFloatGoal(m),
		&temptGoal{m: m, reach: temptFlyReach, stopAt: temptFlyStop, nonPathfinding: true},
		&flyingWander{m: m},
	}
}

func flyingBabyGoals(m *Mob) []Goal {
	return []Goal{
		newFloatGoal(m),
		&panicGoal{m: m},
		&temptGoal{m: m, reach: temptFlyReach, stopAt: babyTemptStop, speedFactor: babyTemptPace, nonPathfinding: true},
		&babyFollowGoal{m: m},
		&ghastlingStroll{m: m},
		&lookAtPlayer{m: m},
		&randomLookAround{m: m},
	}
}

const (
	babyTemptPace    = 1.25
	babyTemptStop    = 3.0
	babyFollowPace   = 1.1
	babyFollowNear   = 3.0
	babyFollowLeash  = 16.0
	babyFollowReplan = 10
)

type babyFollowGoal struct {
	m      *Mob
	recalc int
}

func (g *babyFollowGoal) Priority() int    { return priorityFollowParent }
func (g *babyFollowGoal) Flags() GoalFlags { return GoalMove }

func babyFollowInWindow(d float64) bool {
	return d >= babyFollowNear*babyFollowNear && d <= babyFollowLeash*babyFollowLeash
}

func (g *babyFollowGoal) nearestTarget(t *tickView) (x, y, z float64, ok bool) {
	best := math.MaxFloat64
	for _, p := range t.players {
		if dd := Dist2(g.m.X, g.m.Y, g.m.Z, p.X, p.Y, p.Z); dd < best {
			best, x, y, z = dd, p.X, p.Y, p.Z
		}
	}
	if babyFollowInWindow(best) {
		return x, y, z, true
	}
	best = math.MaxFloat64
	for _, o := range t.others {
		if o == g.m || !o.Alive() || o.IsBaby() || !o.inTag(registry.EntityTypeTagIDFollowableFriendlyMobs) {
			continue
		}
		if dd := Dist2(g.m.X, g.m.Y, g.m.Z, o.X, o.Y, o.Z); dd < best {
			best, x, y, z = dd, o.X, o.Y, o.Z
		}
	}
	return x, y, z, babyFollowInWindow(best)
}

func (g *babyFollowGoal) CanStart(t *tickView) bool {
	if !g.m.IsBaby() {
		return false
	}
	_, _, _, ok := g.nearestTarget(t)
	return ok
}

func (g *babyFollowGoal) Start(*tickView) { g.recalc = 0 }

func (g *babyFollowGoal) ShouldContinue(t *tickView) bool {
	_, _, _, ok := g.nearestTarget(t)
	return ok
}

func (g *babyFollowGoal) Tick(t *tickView) {
	if g.recalc--; g.recalc > 0 {
		return
	}
	g.recalc = reducedTickDelay(babyFollowReplan)
	x, y, z, ok := g.nearestTarget(t)
	if !ok {
		return
	}
	g.m.seekToFly(x, y, z, babyFollowPace)
}

func (g *babyFollowGoal) Stop(*tickView)          { g.m.stopSeeking() }
func (g *babyFollowGoal) RequiresEveryTick() bool { return false }

func golemGoals(m *Mob) []Goal {
	if m.Type == TypeIronGolem {
		return ironGolemGoals(m)
	}
	goals := []Goal{}
	if m.Type == TypeSnowGolem {
		goals = append(goals,
			&rangedGoal{m: m, speed: snowballSpeed, interval: snowballInterval, radius: snowballRadius, fire: m.throwSnowball},
			&mobTargetGoal{m: m, priority: priorityPanic, interval: snowballScanInterval,
				matches: func(o *Mob) bool { return Enemy(o.Type) }},
			&randomStroll{m: m})
	}
	return append(goals,
		&lookAtPlayer{m: m, reach: 6},
		&randomLookAround{m: m},
	)
}

func golemKind(t MobType) bool {
	return t == TypeSnowGolem || t == TypeIronGolem
}

type floatGoal struct{ m *Mob }

func newFloatGoal(m *Mob) *floatGoal {
	m.canFloat = true
	return &floatGoal{m: m}
}

func (g *floatGoal) Priority() int { return priorityFloat }
func (g *floatGoal) Flags() GoalFlags {
	return GoalJump
}

func (g *floatGoal) CanStart(*tickView) bool {
	return (g.m.InWater() && g.m.waterFluid.height > g.m.fluidJumpThreshold()) || g.m.InLava()
}

func (g *floatGoal) Start(*tickView) {}

func (g *floatGoal) ShouldContinue(*tickView) bool {
	return (g.m.InWater() && g.m.waterFluid.height > g.m.fluidJumpThreshold()) || g.m.InLava()
}

func (g *floatGoal) Tick(*tickView) {
	if g.m.Rand.Float64() < 0.8 {
		g.m.jump = true
	}
}

func (g *floatGoal) Stop(*tickView) {}

func (g *floatGoal) RequiresEveryTick() bool { return true }

const panicCauses = registry.DamageTypeTagIDPanicCauses

const panicEnvironmentalCauses = registry.DamageTypeTagIDPanicEnvironmentalCauses

const (
	panicWaterRange   = 5
	panicWaterRise    = 1
	panicFleeSpreadXZ = 5
	panicFleeSpreadY  = 4
)

const defaultRandomTries = 10

type panicGoal struct {
	m                  *Mob
	brain              bool
	remaining          int
	turtle             bool
	pace               float64
	priority           int
	causes, babyCauses registry.DamageTypeTagID
	tame               bool
	refuse             func() bool
	onStart            func()
	fleeX              float64
	fleeY              float64
	fleeZ              float64
}

func (g *panicGoal) Priority() int {
	if g.turtle {
		return 0
	}
	if g.priority != 0 {
		return g.priority
	}
	return priorityPanic
}
func (g *panicGoal) Flags() GoalFlags { return GoalMove }

func (g *panicGoal) CanStart(t *tickView) bool {
	if g.refuse != nil && g.refuse() {
		return false
	}
	causes := panicCauses
	if g.causes != 0 {
		causes = g.causes
	}
	if g.babyCauses != 0 && g.m.IsBaby() {
		causes = g.babyCauses
	}
	if src := g.m.lastDamageSource(); src == 0 || !src.InTag(causes) {
		return false
	}
	if g.brain {
		return true
	}
	if g.turtle {
		if cell, ok := lookForWater(t.w, g.m, turtlePanicWater); ok {
			g.setFleeTarget(cell)
			return true
		}
	} else if g.m.OnFire() {
		if cell, ok := lookForWater(t.w, g.m, panicWaterRange); ok {
			g.setFleeTarget(cell)
			return true
		}
	}
	cell, ok := defaultRandomPos(t.w, g.m, panicFleeSpreadXZ, panicFleeSpreadY)
	if !ok {
		return false
	}
	g.setFleeTarget(cell)
	return true
}

func (g *panicGoal) setFleeTarget(cell Waypoint) {
	g.fleeX, g.fleeY, g.fleeZ = float64(cell.X)+0.5, float64(cell.Y), float64(cell.Z)+0.5
}

func (g *panicGoal) Start(t *tickView) {
	if g.onStart != nil {
		g.onStart()
	}
	if g.brain {
		g.remaining = 100 + g.m.Rand.Intn(21)
		g.m.stopSeeking()
		return
	}
	pace := panicPace
	if p := g.m.kind().panicPace; p != 0 {
		pace = p
	}
	if g.turtle {
		pace = 1.2
	}
	if g.pace != 0 {
		pace = g.pace
	}
	g.m.seekTo(t.w, g.fleeX, g.fleeY, g.fleeZ, pace, navReach)
}

func (g *panicGoal) ShouldContinue(*tickView) bool {
	if g.brain {
		return g.remaining > 0
	}
	if g.m.kind().flying {
		return g.m.navOf().nav.flyActive
	}
	return len(g.m.navOf().nav.path) > 0
}

func (g *panicGoal) Tick(t *tickView) {
	if g.tame {
		if owner := g.m.ownerIn(t); owner != nil && !g.m.unableToMoveToOwner(owner) &&
			Dist2(g.m.X, g.m.Y, g.m.Z, owner.X, owner.Y, owner.Z) >= teleportOwnerDistSq {
			g.m.teleportAround(t.w, owner)
		}
	}
	if !g.brain {
		return
	}
	g.remaining--
	if len(g.m.nav.path) > 0 {
		return
	}
	var cell Waypoint
	var ok bool
	if g.m.OnFire() {
		cell, ok = animalPanicWater(t.w, g.m)
	}
	if !ok {
		cell, ok = landRandomPos(t.w, g.m, panicFleeSpreadXZ, panicFleeSpreadY)
	}
	if ok {
		g.m.seekTo(t.w, float64(cell.X)+0.5, float64(cell.Y), float64(cell.Z)+0.5, g.pace, 0)
	}
}

func (g *panicGoal) Stop(*tickView) {
	if g.brain {
		return
	}
	g.m.stopSeeking()
}

func (g *panicGoal) RequiresEveryTick() bool { return g.brain }

func (m *Mob) panicking() bool {
	for _, g := range m.ai.running {
		if _, ok := g.(*panicGoal); ok {
			return true
		}
	}
	return false
}

func lookForWater(w World, m *Mob, within int32) (Waypoint, bool) {
	feet := m.cell()
	if blockExtent(w.BlockAt(feet.X, feet.Y, feet.Z)) != 0 {
		return Waypoint{}, false
	}
	return closestWater(w, feet, within, panicWaterRise, false)
}

func animalPanicWater(w World, m *Mob) (Waypoint, bool) {
	feet := m.cell()
	if blockExtent(w.BlockAt(feet.X, feet.Y, feet.Z)) != 0 {
		return Waypoint{}, false
	}
	return closestWater(w, feet, panicWaterRange, panicWaterRise, math.Ceil(m.width()) == 2)
}

func closestWater(w World, from Waypoint, xz, upOrDown int32, pool bool) (Waypoint, bool) {
	var best Waypoint
	nearest := int32(-1)
	for dx := -xz; dx <= xz; dx++ {
		for dy := -upOrDown; dy <= upOrDown; dy++ {
			for dz := xz; dz >= -xz; dz-- {
				d := max(dx, -dx) + max(dy, -dy) + max(dz, -dz)
				if nearest >= 0 && d >= nearest {
					continue
				}
				cell := Waypoint{from.X + dx, from.Y + dy, from.Z + dz}
				if rules.IsWater(w.BlockAt(cell.X, cell.Y, cell.Z)) && (!pool ||
					rules.IsWater(w.BlockAt(cell.X, cell.Y, cell.Z+1)) &&
						rules.IsWater(w.BlockAt(cell.X+1, cell.Y, cell.Z)) &&
						rules.IsWater(w.BlockAt(cell.X+1, cell.Y, cell.Z+1))) {
					best, nearest = cell, d
				}
			}
		}
	}
	return best, nearest >= 0
}

func randomPosTries(w World, m *Mob, pick func() (Waypoint, bool), resolve func(Waypoint) (Waypoint, bool)) (Waypoint, bool) {
	return randomPosScored(m.walkTargetValue, w, m, pick, resolve)
}

func randomPosScored(score func(World, Waypoint) float64, w World, m *Mob, pick func() (Waypoint, bool), resolve func(Waypoint) (Waypoint, bool)) (Waypoint, bool) {
	best := math.Inf(-1)
	var target Waypoint
	found := false
	for range defaultRandomTries {
		spot, ok := pick()
		if !ok {
			continue
		}
		value := score(w, spot)
		if value <= best {
			continue
		}
		if cell, ok := resolve(spot); ok {
			best, target, found = value, cell, true
		}
	}
	return target, found
}

func randomDirection(m *Mob, xzSpread, ySpread int) Waypoint {
	from := m.cell()
	dx, dy, dz := randomOffset(m, xzSpread, ySpread)
	return Waypoint{from.X + int32(dx), from.Y + int32(dy), from.Z + int32(dz)}
}

func randomOffset(m *Mob, xzSpread, ySpread int) (dx, dy, dz int) {
	dx = m.Rand.Intn(2*xzSpread+1) - xzSpread
	dy = m.Rand.Intn(2*ySpread+1) - ySpread
	dz = m.Rand.Intn(2*xzSpread+1) - xzSpread
	return dx, dy, dz
}

func defaultRandomPos(w World, m *Mob, xzSpread, ySpread int) (Waypoint, bool) {
	return randomNavigablePos(w, m, xzSpread, ySpread, false)
}

func randomNavigablePos(w World, m *Mob, xzSpread, ySpread int, swimming bool) (Waypoint, bool) {
	foot := footprintOf(m.width(), m.height())
	m.setFireMaluses(&foot)
	return randomPosTries(w, m, func() (Waypoint, bool) {
		spot := randomDirection(m, xzSpread, ySpread)
		if swimming {
			return spot, guardianCellOK(w, m, spot, m.homeRestricted(xzSpread))
		}
		return spot, walkableAt(w, foot, spot.X, spot.Y, spot.Z) && !hasMalus(w, m, spot)
	}, func(spot Waypoint) (Waypoint, bool) { return spot, true })
}

func strollPos(w World, m *Mob) (Waypoint, bool) {
	if m.IsStrider() {
		return plainStrollPos(w, m)
	}
	if m.InWater() {
		if cell, ok := landRandomPos(w, m, strollWaterSpreadXZ, strollSpreadY); ok {
			return cell, true
		}
		return plainStrollPos(w, m)
	}
	if m.Rand.Float32() >= strollPlainChance {
		return landRandomPos(w, m, strollSpreadXZ, strollSpreadY)
	}
	return plainStrollPos(w, m)
}

func plainStrollPos(w World, m *Mob) (Waypoint, bool) {
	return randomPosTries(w, m, func() (Waypoint, bool) {
		spot := randomDirection(m, strollSpreadXZ, strollSpreadY)
		return spot, isStableDestination(w, m, spot) && !hasMalus(w, m, spot)
	}, func(spot Waypoint) (Waypoint, bool) { return resolveStrollSpot(w, m, spot) })
}

func landRandomPos(w World, m *Mob, xzSpread, ySpread int) (Waypoint, bool) {
	return landRandomPosScored(m.walkTargetValue, w, m, xzSpread, ySpread)
}

func landRandomPosScored(score func(World, Waypoint) float64, w World, m *Mob, xzSpread, ySpread int) (Waypoint, bool) {
	return randomPosScored(score, w, m, func() (Waypoint, bool) {
		return landSpot(w, m, randomDirection(m, xzSpread, ySpread))
	}, func(spot Waypoint) (Waypoint, bool) { return resolveStrollSpot(w, m, spot) })
}

func landSpot(w World, m *Mob, spot Waypoint) (Waypoint, bool) {
	if spot.Y < w.MinY() || spot.Y >= w.MaxY() || !isStableDestination(w, m, spot) {
		return spot, false
	}
	for spot.Y < w.MaxY() && registry.IsSolid(w.BlockAt(spot.X, spot.Y, spot.Z)) {
		spot.Y++
	}
	return spot, !rules.IsWater(w.BlockAt(spot.X, spot.Y, spot.Z)) && !hasMalus(w, m, spot)
}

func isStableDestination(w World, m *Mob, spot Waypoint) bool {
	if m.Type == TypeDolphin {
		return !registry.IsSolidRender(w.BlockAt(spot.X, spot.Y, spot.Z))
	}
	if m.IsStrider() && rules.IsLava(w.BlockAt(spot.X, spot.Y, spot.Z)) {
		return true
	}
	return registry.IsSolidRender(w.BlockAt(spot.X, spot.Y-1, spot.Z))
}

func resolveStrollSpot(w World, m *Mob, spot Waypoint) (Waypoint, bool) {
	foot := footprintOf(m.width(), m.height())
	foot.amphibious = m.Type == TypeDrowned
	m.setFireMaluses(&foot)
	return walkableNear(w, foot, float64(spot.X)+0.5, float64(spot.Y), float64(spot.Z)+0.5)
}

func hasMalus(w World, m *Mob, spot Waypoint) bool {
	t := positionPathType(w, spot.X, spot.Y, spot.Z)
	switch t {
	case pathBlockedType, pathLeaves, pathFence, pathDoorWoodClosed, pathDoorIronClosed:
		return true
	case pathRail:
		return false
	}
	if m.Type == TypeTurtle && t == pathDoorOpen {
		return true
	}
	foot := footprintOf(m.width(), m.height())
	m.setFireMaluses(&foot)
	return foot.malusOfType(t) != 0
}

func (m *Mob) walkTargetValue(w World, cell Waypoint) float64 {
	if m.IsGuardian() {
		return guardianWalkTargetValue(w, cell)
	}
	if m.hoglinKind() {
		return m.hoglinWalkTargetValue(w, cell)
	}
	if m.Type == TypeStrider {
		return m.striderWalkTargetValue(w, cell)
	}
	if m.Type == TypeSilverfish && rules.IsInfestableHost(w.BlockAt(cell.X, cell.Y-1, cell.Z)) {
		return 10
	}
	switch m.Type {
	case TypeEnderman, TypePillager, TypeCreaking, TypeWarden, TypeGhast, TypeShulker:
		return 0
	case TypeGiant:
		return -monsterWalkTargetValue(w, cell.X, cell.Y, cell.Z)
	}
	if m.monsterClass() {
		return monsterWalkTargetValue(w, cell.X, cell.Y, cell.Z)
	}
	if !ageableAnimal(m.Type) && m.Type != TypeParrot {
		return 0
	}
	switch m.Type {
	case TypeAxolotl, TypeSquid, TypeGlowSquid, TypeDolphin, TypeNautilus, TypeZombieNautilus:
		return 0
	}
	if m.Type == TypeTurtle {
		if (!m.goingHome && rules.IsWater(w.BlockAt(cell.X, cell.Y, cell.Z))) || isSandAt(w, cell.X, cell.Y-1, cell.Z) {
			return 10
		}
		return -monsterWalkTargetValue(w, cell.X, cell.Y, cell.Z)
	}
	below := registry.BlockOf(w.BlockAt(cell.X, cell.Y-1, cell.Z))
	if m.Type == TypeMooshroom {
		if below == registry.BlockMycelium {
			return 10
		}
	} else if below == registry.BlockGrassBlock {
		return 10
	}
	return -monsterWalkTargetValue(w, cell.X, cell.Y, cell.Z)
}

const (
	breedScanRange = 8.0
	breedDistance  = 3.0
	breedGiveUp    = 60
	breedHeadTurn  = 10
	breedPitchTurn = 40
	breedWait      = 60
	breedPace      = 1.0
	breedXpDie     = 7

	rabbitBreedPace = 0.8
)

type breedGoal struct {
	m         *Mob
	priority  int
	turtle    bool
	partner   *Mob
	loveTime  int
	brainWait int
	onStart   func()
}

func (g *breedGoal) Priority() int {
	if g.priority != 0 {
		return g.priority
	}
	return priorityBreed
}
func (g *breedGoal) Flags() GoalFlags { return GoalMove | GoalLook }

func (g *breedGoal) CanStart(t *tickView) bool {
	if !g.m.IsInLove() || (g.turtle && g.m.HasEgg) || (g.m.Type == TypeFrog && (g.m.pregnant || g.m.InWater())) {
		return false
	}
	g.partner = g.freePartner(t)
	return g.partner != nil && (g.m.Type != TypePanda || g.m.pandaMayBreed(t))
}

func (g *breedGoal) pace() float64 {
	if g.m.Type == TypeNautilus {
		return 0.4
	}
	if g.m.Type == TypeAxolotl {
		return 0.2
	}
	if g.m.Type == TypeRabbit || g.m.Type == TypeCat || g.m.Type == TypeOcelot {
		return rabbitBreedPace
	}
	return breedPace
}

func (g *breedGoal) freePartner(t *tickView) *Mob {
	var nearest *Mob
	best := math.MaxFloat64
	for _, o := range t.others {
		if IsEquine(g.m.Type) {
			if !o.Alive() || o.panicking() || !g.m.horseCanMate(o) {
				continue
			}
		} else if o == g.m || o.Type != g.m.Type || !o.Alive() || !o.IsInLove() || o.panicking() {
			continue
		}
		if g.m.Type == TypeWolf && !g.m.wolfCanMate(o) {
			continue
		}
		if g.m.Type == TypeSniffer && (!g.m.snifferCanMate() || !o.snifferCanMate()) {
			continue
		}
		if g.m.Type == TypeCat && (!g.m.Tamable.Tame || !o.Tamable.Tame) {
			continue
		}
		d := Dist2(g.m.X, g.m.Y, g.m.Z, o.X, o.Y, o.Z)
		if d > breedScanRange*breedScanRange || d >= best {
			continue
		}
		nearest, best = o, d
	}
	return nearest
}

func (g *breedGoal) Start(*tickView) {
	if g.onStart != nil {
		g.onStart()
	}
	if g.m.ai.everyTick {
		g.brainWait = 60 + g.m.Rand.Intn(50)
	}
}

func (g *breedGoal) timing() (wait, giveUp int) {
	if g.m.ai.everyTick {
		// loveTime counts the start tick, before AnimalMakeLove's duration elapses.
		return g.brainWait + 1, g.brainWait + 1
	}
	return reducedTickDelay(breedWait), breedGiveUp
}

func (g *breedGoal) ShouldContinue(t *tickView) bool {
	if g.partner == nil || !slices.Contains(t.others, g.partner) {
		return false
	}
	_, giveUp := g.timing()
	return g.partner.Alive() && g.partner.IsInLove() && !g.partner.panicking() && g.loveTime < giveUp
}

func (g *breedGoal) Tick(t *tickView) {
	p := g.partner
	dx, dz := p.X-g.m.X, p.Z-g.m.Z
	g.m.HeadYaw = turnToward(g.m.HeadYaw, float32(yawToward(dx, dz)), breedHeadTurn)
	g.m.Pitch = turnToward(g.m.Pitch,
		float32(pitchToward(dx, (p.Y+p.eyeHeight())-(g.m.Y+g.m.eyeHeight()), dz)), breedPitchTurn)
	g.m.seekTo(t.w, p.X, p.Y, p.Z, g.pace(), navReach)
	g.loveTime++
	wait, _ := g.timing()
	if g.loveTime < wait ||
		Dist2(g.m.X, g.m.Y, g.m.Z, p.X, p.Y, p.Z) >= breedDistance*breedDistance {
		return
	}
	g.m.BredWith(p)
	if g.m.Type == TypeFrog {
		g.m.pregnant = true
	}
	if g.turtle {
		g.m.SetMetadataHasEgg(true)
	}
	t.events = append(t.events, MobEvent{
		Mob:     g.m,
		Kind:    MobBred,
		Partner: p,
		Amount:  g.m.Rand.Intn(breedXpDie) + 1,
	})
}

func (g *breedGoal) Stop(*tickView) {
	g.partner = nil
	g.loveTime = 0
}

func (g *breedGoal) RequiresEveryTick() bool { return false }

const (
	followScanRange = 8.0
	followScanRise  = 4.0
	followNear      = 3.0
	followLeash     = 16.0
	followReplan    = 10
)

type followParentGoal struct {
	m            *Mob
	parent       *Mob
	recalc       int
	priority     int
	ranged       *followRange
	sensedParent **Mob
	oneShot      bool
}

type followRange struct{ min, max, scan float64 }

func (g *followParentGoal) near() float64 {
	if g.ranged != nil {
		return g.ranged.min
	}
	return followNear
}

func (g *followParentGoal) Priority() int {
	if g.priority != 0 {
		return g.priority
	}
	return priorityFollowParent
}
func (g *followParentGoal) Flags() GoalFlags { return 0 }

func (g *followParentGoal) CanStart(t *tickView) bool {
	if g.oneShot && len(g.m.nav.path) > 0 {
		return false
	}
	if !g.m.IsBaby() {
		return false
	}
	var nearest *Mob
	best := math.MaxFloat64
	scan := followScanRange
	if g.ranged != nil {
		scan = g.ranged.scan
	}
	var cands []*Mob
	if g.sensedParent == nil {
		cands = g.m.herdNear(t, max(scan, followScanRise))
	}
	var corpses []*Mob
	if g.sensedParent == nil && g.ranged == nil {
		corpses = t.corpses
	}
	for _, list := range [2][]*Mob{cands, corpses} {
		for _, o := range list {
			if o == g.m || o.Type != g.m.Type || o.gone || o.IsBaby() || (g.ranged != nil && !o.Alive()) {
				continue
			}
			if !boxesOverlap(
				g.m.X, g.m.Y-followScanRise, g.m.Z,
				g.m.width()+2*scan, g.m.height()+2*followScanRise,
				o.X, o.Y, o.Z, o.width(), o.height()) {
				continue
			}
			if d := Dist2(g.m.X, g.m.Y, g.m.Z, o.X, o.Y, o.Z); d <= best {
				best, nearest = d, o
			}
		}
	}
	if g.sensedParent != nil {
		nearest = *g.sensedParent
		if nearest != nil {
			best = Dist2(g.m.X, g.m.Y, g.m.Z, nearest.X, nearest.Y, nearest.Z)
		}
	}
	if nearest == nil || best < g.near()*g.near() {
		return false
	}
	if g.ranged != nil && best >= (g.ranged.max+1)*(g.ranged.max+1) {
		return false
	}
	g.parent = nearest
	return true
}

func (g *followParentGoal) Start(*tickView) {
	g.recalc = 0
}

func (g *followParentGoal) ShouldContinue(t *tickView) bool {
	if g.oneShot {
		return false
	}
	if !g.m.IsBaby() || g.parent == nil || t.mobByID(g.parent.ID) != g.parent || !g.parent.Alive() {
		return false
	}
	d := Dist2(g.m.X, g.m.Y, g.m.Z, g.parent.X, g.parent.Y, g.parent.Z)
	if g.ranged != nil {
		reached := float64(manhattan(g.m.cell(), g.parent.cell())) <= g.ranged.min-1
		far := g.ranged.max + 1
		return !reached && d <= far*far
	}
	return d >= followNear*followNear && d <= followLeash*followLeash
}

func (g *followParentGoal) Tick(t *tickView) {
	if g.recalc--; g.recalc > 0 {
		return
	}
	g.recalc = reducedTickDelay(followReplan)
	if g.ranged == nil {
		walker := g.m.navOf()
		if !walker.kind().flying && !walker.RidesVehicle && !walker.canUpdatePath() {
			return
		}
	}
	pace := g.m.kind().followPace
	if g.m.Type == TypeAxolotl && !g.m.InWater() {
		pace = 0.15
	}
	g.m.seekTo(t.w, g.parent.X, g.parent.Y, g.parent.Z, pace, navReach)
}

func (g *followParentGoal) Stop(*tickView) {
	if g.ranged != nil && !g.oneShot {
		g.m.stopSeeking()
	}
	g.parent = nil
}

func (g *followParentGoal) RequiresEveryTick() bool { return false }

type temptGoal struct {
	m              *Mob
	priority       int
	calmDown       int
	reach          float64
	stopAt         float64
	nonPathfinding bool
	speedFactor    float64
	untamed        bool
	canScare       bool
	scareOff       func() bool
	px, py, pz     float64
	pRotX, pRotY   float64
	catSelected    bool
	cooldownTicks  *int
	sensedPlayer   *int32
	onStart        func()
}

func (g *temptGoal) pace() float64 {
	if g.m.Type == TypeAxolotl && !g.m.InWater() {
		return 0.15
	}
	if g.speedFactor > 0 {
		return g.speedFactor
	}
	if g.nonPathfinding {
		return temptFlyPace
	}
	if p := g.m.kind().temptPace; p != 0 {
		return p
	}
	return temptPace
}

func (g *temptGoal) Priority() int {
	if g.priority != 0 {
		return g.priority
	}
	return priorityTempt
}
func (g *temptGoal) Flags() GoalFlags {
	if g.m.isCube() {
		return GoalLook
	}
	return GoalMove | GoalLook
}

const (
	temptRange        = 10.0
	temptStopDistance = 2.5
	temptCalmDown     = 100
	temptFlyReach     = 16.0
	temptFlyStop      = 7.0
	temptFlyPace      = 1.0
)

func (g *temptGoal) within() float64 {
	fallback := temptRange
	if g.reach > 0 {
		fallback = g.reach
	}
	return g.m.temptRangeOr(fallback)
}

func (g *temptGoal) stopDistance() float64 {
	if g.m.Type == TypeArmadillo {
		if g.m.IsBaby() {
			return 1
		}
		return 2
	}
	if g.m.Type == TypeNautilus && g.m.IsBaby() {
		return 2.5
	}
	if g.m.Type == TypeSniffer {
		if g.m.IsBaby() {
			return 2.5
		}
		return 3.5
	}
	if g.stopAt > 0 {
		return g.stopAt
	}
	return temptStopDistance
}

func (g *temptGoal) player(t *tickView) *Player {
	if g.sensedPlayer != nil {
		for i := range t.players {
			if t.players[i].EntityID == *g.sensedPlayer {
				return &t.players[i]
			}
		}
		return nil
	}
	return g.m.nearestTemptingPlayerWithin(t, g.within())
}

func (g *temptGoal) CanStart(t *tickView) bool {
	if g.cooldownTicks != nil && *g.cooldownTicks > 0 {
		return false
	}
	if g.untamed && g.m.Tamable.Tame {
		return false
	}
	if g.calmDown > 0 {
		g.calmDown--
		return false
	}
	return g.player(t) != nil
}

func (g *temptGoal) Start(t *tickView) {
	if p := g.player(t); p != nil {
		g.px, g.py, g.pz = p.X, p.Y, p.Z
	}
	if g.onStart != nil {
		g.onStart()
	}
}

func (g *temptGoal) ShouldContinue(t *tickView) bool {
	p := g.player(t)
	if p != nil && g.scares() {
		if Dist2(g.m.X, g.m.Y, g.m.Z, p.X, p.Y, p.Z) < 36 {
			if Dist2(p.X, p.Y, p.Z, g.px, g.py, g.pz) > 0.010000000000000002 {
				return false
			}
			if math.Abs(p.Pitch-g.pRotX) > 5 || math.Abs(p.Yaw-g.pRotY) > 5 {
				return false
			}
		} else {
			g.px, g.py, g.pz = p.X, p.Y, p.Z
		}
		g.pRotX, g.pRotY = p.Pitch, p.Yaw
	}
	return p != nil
}

func (g *temptGoal) scares() bool {
	return g.canScare && !g.catSelected && (g.scareOff == nil || !g.scareOff())
}

func (g *temptGoal) Tick(t *tickView) {
	p := g.player(t)
	if p == nil {
		return
	}
	dx, dz := p.X-g.m.X, p.Z-g.m.Z
	if g.canScare && g.m.Type == TypeCat {
		if !g.catSelected && g.m.Rand.Intn(reducedTickDelay(600)) == 0 {
			g.catSelected = true
		} else if g.m.Rand.Intn(reducedTickDelay(500)) == 0 {
			g.catSelected = false
		}
	}
	g.m.HeadYaw = float32(yawToward(dx, dz))
	g.m.Pitch = float32(pitchToward(dx, p.Y+p.eyeHeight()-(g.m.Y+g.m.height()*0.85), dz))
	stop := g.stopDistance()
	if Dist2(g.m.X, g.m.Y, g.m.Z, p.X, p.Y, p.Z) < stop*stop {
		g.m.stopSeeking()
		if g.m.isCube() {
			g.m.cube.wanted, g.m.cube.speedMod = true, 0
		}
		return
	}
	if g.m.isCube() {
		g.m.Yaw = turnToward(g.m.Yaw, float32(yawToward(dx, dz)), 10)
		g.m.cube.yRot, g.m.cube.aggressive = g.m.Yaw, true
		g.m.cube.wanted, g.m.cube.speedMod = true, 1
		return
	}
	if g.nonPathfinding {
		eyeX, eyeY, eyeZ := p.X, p.Y+p.eyeHeight(), p.Z
		r := g.m.Rand.Float64()
		g.m.seekToFly(g.m.X+(eyeX-g.m.X)*r, g.m.Y+(eyeY-g.m.Y)*r, g.m.Z+(eyeZ-g.m.Z)*r, g.pace())
		return
	}
	g.m.seekTo(t.w, p.X, p.Y, p.Z, g.pace(), navReach)
}

func (g *temptGoal) Stop(*tickView) {
	g.m.stopSeeking()
	if g.cooldownTicks != nil {
		*g.cooldownTicks = temptCalmDown
	} else {
		g.calmDown = reducedTickDelay(temptCalmDown)
	}
}

func (g *temptGoal) RequiresEveryTick() bool { return false }

type eatBlockGoal struct {
	m       *Mob
	remains int
}

const (
	eatDieGrown = 1000
	eatDieBaby  = 50
	eatFor      = 40
	eatBiteAt   = 4
)

func (g *eatBlockGoal) Priority() int { return priorityEat }

func (g *eatBlockGoal) Flags() GoalFlags { return GoalMove | GoalLook | GoalJump }

func (g *eatBlockGoal) CanStart(t *tickView) bool {
	die := reducedTickDelay(eatDieGrown)
	if g.m.IsBaby() {
		die = reducedTickDelay(eatDieBaby)
	}
	if g.m.Rand.Intn(die) != 0 {
		return false
	}
	return grazingAt(t.w, g.m.cell())
}

func (g *eatBlockGoal) ShouldContinue(*tickView) bool { return g.remains > 0 }

func (g *eatBlockGoal) Start(t *tickView) {
	g.remains = reducedTickDelay(eatFor)
	g.m.stopSeeking()
	t.events = append(t.events, MobEvent{Mob: g.m, Kind: MobBeganEating})
}

func (g *eatBlockGoal) Tick(t *tickView) {
	g.remains = max(0, g.remains-1)
	if g.remains != reducedTickDelay(eatBiteAt) {
		return
	}
	cell := g.m.cell()
	if !edibleForSheep(t.w, cell.X, cell.Y, cell.Z) {
		cell = Waypoint{cell.X, cell.Y - 1, cell.Z}
		if registry.BlockOf(t.w.BlockAt(cell.X, cell.Y, cell.Z)) != registry.BlockGrassBlock {
			return
		}
	}
	g.m.ate(t.w)
	t.events = append(t.events, MobEvent{
		Mob: g.m, Kind: MobAte,
		X: float64(cell.X), Y: float64(cell.Y), Z: float64(cell.Z),
	})
}

func (g *eatBlockGoal) Stop(*tickView) {
	g.remains = 0
}

func (g *eatBlockGoal) RequiresEveryTick() bool { return false }

var edibleForSheepBlocks = registry.BlockTagOf("minecraft:edible_for_sheep")

func edibleForSheep(w World, x, y, z int32) bool {
	return registry.BlockOf(w.BlockAt(x, y, z)).InTag(edibleForSheepBlocks)
}

func grazingAt(w World, cell Waypoint) bool {
	if edibleForSheep(w, cell.X, cell.Y, cell.Z) {
		return true
	}
	return registry.BlockOf(w.BlockAt(cell.X, cell.Y-1, cell.Z)) == registry.BlockGrassBlock
}

func (m *Mob) ate(w World) {
	m.SetMetadataSheared(false)
	if m.IsBaby() && !m.AgeLocked {
		m.ageUp(w, eatAgesBy)
	}
}

func (m *Mob) ageUp(w World, ticks int) {
	oldWidth, oldHeight := m.width(), m.height()
	m.SetMetadataBabyAge(min(0, m.BabyAge+ticks))
	if m.BabyAge == 0 {
		m.SetMetadataBabyAge(m.forcedAge)
		m.refreshDimensions(w, oldWidth, oldHeight)
	}
}

const eatAgesBy = 60 * 20

const (
	strollEvery         = 120
	strollIdleLimit     = 100
	strollSpreadXZ      = 10
	strollSpreadY       = 7
	strollWaterSpreadXZ = 15
	strollPlainChance   = 0.001
	strollPace          = 1.0
	temptPace           = 1.1
	panicPace           = 1.4
)

type randomStroll struct {
	m          *Mob
	priority   int
	interval   int
	ignoreIdle bool
	blocked    func() bool
	emptyPick  bool
	none       bool
	pick       func(*tickView) (Waypoint, bool)
	pace       float64
	target     Waypoint
}

func (g *randomStroll) Priority() int {
	if g.priority != 0 {
		return g.priority
	}
	return priorityStroll
}
func (g *randomStroll) Flags() GoalFlags { return GoalMove }

func (g *randomStroll) CanStart(t *tickView) bool {
	if !g.ignoreIdle && g.m.NoActionTicks >= strollIdleLimit {
		return false
	}
	if g.blocked != nil && g.blocked() {
		return false
	}
	every := strollEvery
	if g.interval != 0 {
		every = g.interval
	}
	if g.m.Rand.Intn(reducedTickDelay(every)) != 0 {
		return false
	}
	var ok bool
	if g.pick != nil {
		g.target, ok = g.pick(t)
	} else {
		g.target, ok = strollPos(t.w, g.m)
	}
	g.none = !ok
	return ok || g.emptyPick
}

func (g *randomStroll) Start(t *tickView) {
	if g.none {
		return
	}
	pace := strollPace
	if p := g.m.kind().strollPace; p != 0 {
		pace = p
	}
	if g.pace != 0 {
		pace = g.pace
	}
	g.m.seekTo(t.w, float64(g.target.X)+0.5, float64(g.target.Y), float64(g.target.Z)+0.5, pace, navReach)
}

func (g *randomStroll) ShouldContinue(*tickView) bool {
	return len(g.m.navOf().nav.path) > 0
}

func (g *randomStroll) Tick(*tickView) {}

func (g *randomStroll) Stop(*tickView) {
	g.m.stopSeeking()
}

func (g *randomStroll) RequiresEveryTick() bool { return false }

type lookAtPlayer struct {
	m        *Mob
	remains  int
	target   int32
	priority int
	reach    float64
	chance   float64
	accept   func(*Player) bool
	brain    bool
}

func (g *lookAtPlayer) Priority() int {
	if g.priority != 0 {
		return g.priority
	}
	return priorityLookAt
}
func (g *lookAtPlayer) Flags() GoalFlags { return GoalLook }

const lookRange = 8.0

func (g *lookAtPlayer) lookRange() float64 {
	if g.reach != 0 {
		return g.reach
	}
	return lookRange
}

func (g *lookAtPlayer) CanStart(t *tickView) bool {
	chance := lookChance
	if g.chance != 0 {
		chance = g.chance
	}
	if g.m.Rand.Float64() >= chance {
		return false
	}
	p := g.m.nearestPlayerMatching(t, g.lookRange(), true, g.accept)
	if p == nil {
		return false
	}
	g.target = p.EntityID
	return true
}

func (g *lookAtPlayer) Start(*tickView) {
	if g.brain {
		g.remains = 45 + g.m.Rand.Intn(46)
		return
	}
	g.remains = reducedTickDelay(lookForTicks + g.m.Rand.Intn(lookForVaries))
}

func (g *lookAtPlayer) targetPlayer(t *tickView) *Player {
	for i := range t.players {
		if p := &t.players[i]; p.EntityID == g.target {
			if g.brain {
				if !g.m.noticesPlayer(t, p, g.m.followRange(), true) {
					return nil
				}
				return p
			}
			if g.m.distanceToPlayer(p) > g.lookRange() {
				return nil
			}
			return p
		}
	}
	return nil
}

func (g *lookAtPlayer) ShouldContinue(t *tickView) bool {
	return g.remains > 0 && g.targetPlayer(t) != nil
}

func (g *lookAtPlayer) Tick(t *tickView) {
	g.remains--
	if p := g.targetPlayer(t); p != nil {
		g.m.lookAtDefault(p.X, p.Y+p.eyeHeight(), p.Z)
	}
}

func (g *lookAtPlayer) Stop(*tickView) { g.remains = 0 }

func (g *lookAtPlayer) player(t *tickView) *Player {
	if g.remains <= 0 {
		return nil
	}
	return g.targetPlayer(t)
}

func (g *lookAtPlayer) RequiresEveryTick() bool { return g.brain }

type randomLookAround struct {
	m          *Mob
	relX, relZ float64
	remains    int
	priority   int
}

func (g *randomLookAround) Priority() int {
	if g.priority != 0 {
		return g.priority
	}
	return priorityLookAround
}
func (g *randomLookAround) Flags() GoalFlags { return GoalMove | GoalLook }

func (g *randomLookAround) CanStart(*tickView) bool {
	return g.m.Rand.Float64() < lookChance
}

func (g *randomLookAround) Start(*tickView) {
	rnd := 2 * math.Pi * g.m.Rand.Float64()
	g.relX, g.relZ = math.Cos(rnd), math.Sin(rnd)
	g.remains = lookAroundFor + g.m.Rand.Intn(lookAroundAlike)
}

func (g *randomLookAround) ShouldContinue(*tickView) bool {
	return g.remains > 0
}

func (g *randomLookAround) Tick(*tickView) {
	g.remains--
	g.m.lookAtDefault(g.m.X+g.relX, g.m.Y+g.m.eyeHeight(), g.m.Z+g.relZ)
}

func (g *randomLookAround) Stop(*tickView) {}

func (g *randomLookAround) RequiresEveryTick() bool { return true }

// brainStep updates sensor memories before the goal selector runs.
func (m *Mob) brainStep(t *tickView) {
	switch m.Type {
	case TypeTadpole:
		m.tadpoleBrainStep(t)
	case TypeAxolotl:
		m.axolotlBrainStep()
		m.axolotlSense(t)
	case TypeFrog:
		m.frogBrainStep(t)
	case TypeGoat:
		m.goatBrainStep(t)
	case TypeVillager:
		m.villagerBrainStep(t)
	}
}
