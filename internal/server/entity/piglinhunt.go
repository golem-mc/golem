package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	piglinSenseInterval     = 20
	piglinHuntRestMin       = 600
	piglinHuntRestMax       = 2400
	piglinRetreatMin        = 100
	piglinRetreatMax        = 400
	piglinRetreatSoundRange = 12.0
	piglinBruteGrowl        = 0.0125
	priorityRetreat         = 1
	piglinBabyFlee          = 100
)

type piglinActivity uint8

const (
	activityIdle piglinActivity = iota
	activityRide
	activityCelebrate
	activityAvoid
	activityFight
	activityAdmire
)

type huntState struct {
	huntRest      int
	retreat       int
	from          int32
	activity      piglinActivity
	activityKnown bool
	ambient       registry.Sound
	provoker      int32
	needSight     bool
	repellent     Waypoint
	repelSeen     bool
	celebrateState
	rideState
	spearState
}

const piglinProvokeReach = 16.0

func (m *Mob) Provoke(id int32, x, y, z, width, height float64, needSight bool) {
	if m.Type != TypePiglin || !m.Alive() || !boxesOverlap(
		x, y-piglinProvokeReach, z, width+2*piglinProvokeReach, height+2*piglinProvokeReach,
		m.X, m.Y, m.Z, m.width(), m.height()) {
		return
	}
	m.barter.provoker, m.barter.needSight = id, needSight
}

func (m *Mob) takeProvocation(t *tickView) {
	h := &m.barter
	id, needSight := h.provoker, h.needSight
	h.provoker = 0
	p := m.targetByID(t, id)
	if p == nil || m.TargetID != 0 || h.admiring > 0 || h.retreat > 0 ||
		needSight && !m.seesTarget(t.w, p) {
		return
	}
	if t.w.BoolRule(world.RuleUniversalAnger) {
		if near := m.nearestSeenPlayer(t); near != nil {
			p = near
		}
	}
	if p.Huntable {
		m.setAnger(p.EntityID)
	}
}

func (m *Mob) nearestSeenPlayer(t *tickView) *Player {
	best, near := m.followRange()*m.followRange(), (*Player)(nil)
	for i := range t.players {
		q := &t.players[i]
		if d := Dist2(m.X, m.Y, m.Z, q.X, q.Y, q.Z); q.Huntable && (d < best || near == nil && d <= best) &&
			m.seesTarget(t.w, q) {
			best, near = d, q
		}
	}
	return near
}

func (m *Mob) canHunt() bool { return m.Type == TypePiglin && !m.IsBaby() && !m.barter.CannotHunt }

func adultHoglin(o *Mob) bool { return o.Type == TypeHoglin && o.Alive() && !o.IsBaby() }

func huntableHoglin(o *Mob) bool { return adultHoglin(o) && !o.hoglin.CannotBeHunted }

func (m *Mob) sees(t *tickView, o *Mob) bool {
	r := m.followRange()
	return Dist2(m.X, m.Y, m.Z, o.X, o.Y, o.Z) <= r*r &&
		rayClear(t.w, m.X, m.Y+m.eyeHeight(), m.Z, o.X, o.Y+o.eyeHeight(), o.Z)
}

func (m *Mob) nearestSeen(t *tickView, distSq float64, accept func(*Mob) bool) *Mob {
	var best *Mob
	for _, o := range t.others {
		if o == m || !o.Alive() || accept != nil && !accept(o) {
			continue
		}
		if d := Dist2(m.X, m.Y, m.Z, o.X, o.Y, o.Z); d <= distSq && m.sees(t, o) {
			best, distSq = o, d
		}
	}
	return best
}

func (m *Mob) visibleCounts(t *tickView, piglin func(*Mob) bool) (hoglins, piglins int) {
	for _, o := range t.others {
		if o == m || !o.Alive() || o.Type == TypePiglin && o.IsBaby() ||
			!adultHoglin(o) && !piglin(o) || !m.sees(t, o) {
			continue
		}
		if piglin(o) {
			piglins++
		} else {
			hoglins++
		}
	}
	return hoglins, piglins
}

func (m *Mob) hoglinsOutnumber(t *tickView) bool {
	hoglins, piglins := m.visibleCounts(t, (*Mob).isPiglin)
	return hoglins > piglins+1
}

type huntNemesisGoal struct {
	m        *Mob
	priority int
}

func (g *huntNemesisGoal) Priority() int           { return g.priority }
func (g *huntNemesisGoal) Flags() GoalFlags        { return GoalTarget }
func (g *huntNemesisGoal) Start(*tickView)         {}
func (g *huntNemesisGoal) Tick(*tickView)          {}
func (g *huntNemesisGoal) Stop(*tickView)          { g.m.SetMetadataTargetID(0) }
func (g *huntNemesisGoal) RequiresEveryTick() bool { return false }

func (g *huntNemesisGoal) CanStart(t *tickView) bool {
	m := g.m
	if m.IsBaby() || m.TargetID != 0 || m.barter.retreat > 0 || m.barter.admiring > 0 ||
		(m.Age+int(m.ID))%piglinSenseInterval != 0 || m.nearZombified(t) {
		return false
	}
	var prey *Mob
	best := math.MaxFloat64
	for _, o := range t.others {
		if o.Type != TypeWitherSkeleton || !o.Alive() || !m.sees(t, o) {
			continue
		}
		if d := Dist2(m.X, m.Y, m.Z, o.X, o.Y, o.Z); d < best {
			best, prey = d, o
		}
	}
	if prey == nil {
		return false
	}
	m.SetMetadataTargetID(prey.ID)
	return true
}

func (g *huntNemesisGoal) ShouldContinue(t *tickView) bool {
	o := t.mobByID(g.m.TargetID)
	return o != nil && o.Type == TypeWitherSkeleton && o.Alive() && g.m.inFollowRange(&Player{X: o.X, Y: o.Y, Z: o.Z})
}

type huntHoglinGoal struct {
	m        *Mob
	priority int
}

func (g *huntHoglinGoal) Priority() int           { return g.priority }
func (g *huntHoglinGoal) Flags() GoalFlags        { return GoalTarget }
func (g *huntHoglinGoal) Start(*tickView)         {}
func (g *huntHoglinGoal) Tick(*tickView)          {}
func (g *huntHoglinGoal) Stop(*tickView)          { g.m.SetMetadataTargetID(0) }
func (g *huntHoglinGoal) RequiresEveryTick() bool { return false }

func (g *huntHoglinGoal) CanStart(t *tickView) bool {
	m := g.m
	if !m.canHunt() || m.TargetID != 0 || m.barter.huntRest > 0 || m.barter.retreat > 0 || m.barter.admiring > 0 ||
		(m.Age+int(m.ID))%piglinSenseInterval != 0 || m.nearZombified(t) {
		return false
	}
	var prey *Mob
	best := math.MaxFloat64
	for _, o := range t.others {
		if o == m || !o.Alive() || !m.sees(t, o) {
			continue
		}
		if o.isPiglin() && o.barter.huntRest > 0 {
			return false
		}
		if d := Dist2(m.X, m.Y, m.Z, o.X, o.Y, o.Z); huntableHoglin(o) && d < best {
			best, prey = d, o
		}
	}
	if prey == nil {
		return false
	}
	m.SetMetadataTargetID(prey.ID)
	m.barter.huntRest = m.huntRestTicks()
	m.broadcastAnger(t, prey.ID)
	return true
}

func (m *Mob) broadcastAnger(t *tickView, id int32) {
	target := m.targetByID(t, id)
	if target == nil {
		return
	}
	hoglin := t.mobByID(id)
	if hoglin != nil && hoglin.Type != TypeHoglin {
		hoglin = nil
	}
	for _, o := range t.others {
		if o == m || !o.Alive() || !o.isPiglin() || o.IsBaby() || !m.nearbyBox(o) {
			continue
		}
		if hoglin != nil && (!o.canHunt() || !huntableHoglin(hoglin)) {
			continue
		}
		o.angerIfCloser(t, id, target, hoglin != nil)
	}
}

func (m *Mob) nearbyBox(o *Mob) bool {
	return m.boxNear(o, m.followRange())
}

func (m *Mob) angerIfCloser(t *tickView, id int32, target *Player, hoglin bool) {
	if m.TargetID == id {
		return
	}
	if cur := m.targetByID(t, m.TargetID); cur != nil &&
		Dist2(m.X, m.Y, m.Z, cur.X, cur.Y, cur.Z) < Dist2(m.X, m.Y, m.Z, target.X, target.Y, target.Z) {
		return
	}
	m.setAnger(id)
	if hoglin {
		m.barter.huntRest = m.huntRestTicks()
	}
}

func (m *Mob) setAnger(id int32) {
	m.SetMetadataTargetID(id)
	m.alerted = id
}

func (m *Mob) huntRestTicks() int {
	return piglinHuntRestMin + m.Rand.Intn(piglinHuntRestMax-piglinHuntRestMin+1)
}

func (g *huntHoglinGoal) ShouldContinue(t *tickView) bool {
	o := t.mobByID(g.m.TargetID)
	return o != nil && o.Type == TypeHoglin && o.Alive() && g.m.inFollowRange(&Player{X: o.X, Y: o.Y, Z: o.Z})
}

type piglinHurtByGoal struct{ *hurtByGoal }

func (g *piglinHurtByGoal) CanStart(t *tickView) bool {
	g.endCelebrationIfHurt(t)
	if g.babyFlees(t) || g.retreatIfOutnumbered(t) {
		return false
	}
	return g.hurtByGoal.CanStart(t)
}

func (g *piglinHurtByGoal) babyFlees(t *tickView) bool {
	m := g.m
	if !m.IsBaby() || m.retaliate == 0 || !g.canHunt(t, m.retaliate) {
		return false
	}
	id := m.retaliate
	m.retaliate = 0
	m.alerted = 0
	m.SetMetadataTargetID(0)
	m.stopSeeking()
	m.barter.from, m.barter.retreat = id, piglinBabyFlee
	m.broadcastAnger(t, id)
	return true
}

func (g *piglinHurtByGoal) endCelebrationIfHurt(t *tickView) {
	if g.m.retaliate == 0 {
		return
	}
	if o := t.mobByID(g.m.retaliate); o != nil && g.ignore != nil && g.ignore(o.Type) {
		return
	}
	g.m.endCelebration()
}

func (g *piglinHurtByGoal) Start(t *tickView) {
	m := g.m
	if attacker := t.playerByID(m.retaliate); attacker != nil && t.w.BoolRule(world.RuleUniversalAnger) {
		for _, o := range t.others {
			if o != m && o.Alive() && o.isPiglin() && !o.IsBaby() && m.nearbyBox(o) {
				if p := o.nearestSeenPlayer(t); p != nil {
					o.setAnger(p.EntityID)
				}
			}
		}
		if p := m.nearestSeenPlayer(t); p != nil {
			attacker = p
		}
		m.SetMetadataTargetID(attacker.EntityID)
		m.retaliate = 0
		m.alerted = 0
		return
	}
	if m.retaliate != 0 {
		m.broadcastAnger(t, m.retaliate)
	}
	g.hurtByGoal.Start(t)
}

func (g *piglinHurtByGoal) ShouldContinue(t *tickView) bool {
	if g.retreatIfOutnumbered(t) {
		return false
	}
	return g.hurtByGoal.ShouldContinue(t)
}

func (g *piglinHurtByGoal) retreatIfOutnumbered(t *tickView) bool {
	m := g.m
	if m.retaliate == 0 {
		return false
	}
	o := t.mobByID(m.retaliate)
	if o == nil || o.Type != TypeHoglin || m.Type != TypePiglin || m.IsBaby() || !m.hoglinsOutnumber(t) {
		return false
	}
	m.retaliate, m.alerted = 0, 0
	m.retreatFrom(t, o)
	for _, p := range t.others {
		if p != m && p.Type == TypePiglin && p.Alive() && m.sees(t, p) {
			p.retreatFrom(t, o)
		}
	}
	return true
}

func (m *Mob) retreatFrom(t *tickView, from *Mob) {
	nearest := from
	for _, id := range [2]int32{m.retreatTarget(), m.TargetID} {
		o := t.mobByID(id)
		if o != nil && o.Type == TypeHoglin && o.Alive() &&
			Dist2(m.X, m.Y, m.Z, o.X, o.Y, o.Z) < Dist2(m.X, m.Y, m.Z, nearest.X, nearest.Y, nearest.Z) {
			nearest = o
		}
	}
	m.SetMetadataTargetID(0)
	m.stopSeeking()
	m.barter.huntRest = m.huntRestTicks()
	m.barter.from = nearest.ID
	m.barter.retreat = piglinRetreatMin + m.Rand.Intn(piglinRetreatMax-piglinRetreatMin+1)
}

func (m *Mob) retreatTarget() int32 {
	if m.barter.retreat > 0 {
		return m.barter.from
	}
	return 0
}

type retreatGoal struct{ m *Mob }

func (g *retreatGoal) Priority() int           { return priorityRetreat }
func (g *retreatGoal) Flags() GoalFlags        { return GoalMove }
func (g *retreatGoal) RequiresEveryTick() bool { return false }
func (g *retreatGoal) Tick(t *tickView)        { g.flee(t) }

func (g *retreatGoal) CanStart(t *tickView) bool {
	m := g.m
	m.babyAvoidNemesis(t)
	m.avoidZombified(t)
	m.dropTargetNearZombified(t)
	return m.barter.retreat > 0 && m.targetByID(t, m.barter.from) != nil
}

func (g *retreatGoal) ShouldContinue(t *tickView) bool {
	m := g.m
	m.avoidZombified(t)
	m.dropTargetNearZombified(t)
	if m.barter.retreat <= 0 || m.targetByID(t, m.barter.from) == nil {
		return false
	}
	if o := t.mobByID(m.barter.from); o != nil {
		switch {
		case o.Type == TypeHoglin:
			return m.hoglinsOutnumber(t)
		case isZombifiedMob(o):
			return m.nearestZombified(t, math.MaxFloat64) == o
		}
	}
	return true
}

func isZombifiedMob(o *Mob) bool {
	return o.Type == TypeZombifiedPiglin || o.Type == TypeZoglin
}

func (m *Mob) nearestZombified(t *tickView, distSq float64) *Mob {
	return m.nearestSeen(t, distSq, isZombifiedMob)
}

var zombifiedNear = math.Nextafter(36, 0)

func (m *Mob) nearZombified(t *tickView) bool {
	return m.Type == TypePiglin && m.nearestZombified(t, zombifiedNear) != nil
}

func (m *Mob) dropTargetNearZombified(t *tickView) {
	if m.Type == TypePiglin && m.TargetID != 0 && m.nearZombified(t) {
		m.SetMetadataTargetID(0)
		m.stopSeeking()
	}
}

func (m *Mob) avoidZombified(t *tickView) {
	if m.Type != TypePiglin || (m.Age+int(m.ID))%piglinSenseInterval != 0 {
		return
	}
	if z := m.nearestZombified(t, zombifiedNear); z != nil {
		m.barter.from, m.barter.retreat = z.ID, 100+m.Rand.Intn(41)
	}
}

func (m *Mob) babyAvoidNemesis(t *tickView) {
	if !m.IsBaby() || (m.Age+int(m.ID))%piglinSenseInterval != 0 {
		return
	}
	var prey *Mob
	best := math.MaxFloat64
	for _, o := range t.others {
		if o.Type != TypeWitherSkeleton || !o.Alive() || !m.sees(t, o) {
			continue
		}
		if d := Dist2(m.X, m.Y, m.Z, o.X, o.Y, o.Z); d < best {
			best, prey = d, o
		}
	}
	if prey != nil {
		m.barter.from, m.barter.retreat = prey.ID, 100+m.Rand.Intn(41)
	}
}

func (g *retreatGoal) Start(t *tickView) {
	m := g.m
	if o := m.targetByID(t, m.barter.from); o != nil &&
		Dist2(m.X, m.Y, m.Z, o.X, o.Y, o.Z) < piglinRetreatSoundRange*piglinRetreatSoundRange {
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: registry.SoundEntityPiglinRetreat, Volume: 1, Pitch: m.VoicePitch()})
	}
	g.flee(t)
}

func (g *retreatGoal) Stop(*tickView) {
	g.m.barter.retreat = 0
	g.m.stopSeeking()
}

func (g *retreatGoal) flee(t *tickView) {
	m := g.m
	if o := m.targetByID(t, m.barter.from); o != nil && len(m.navOf().nav.path) == 0 {
		m.walkAwayFrom(t, o.X, o.Z, 1.0)
	}
}

func (m *Mob) piglinSounds(t *tickView) {
	h := &m.barter
	if h.huntRest > 0 {
		h.huntRest--
	}
	if h.retreat > 0 {
		h.retreat--
	}
	m.rideStep(t)
	angry := m.TargetID != 0
	act := m.piglinActivity()
	if act != h.activity || !h.activityKnown {
		h.activity, h.activityKnown = act, true
		if sound := m.piglinActivitySound(t, act); sound != registry.SoundNone {
			t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: sound, Volume: 1, Pitch: m.VoicePitch()})
		}
	}
	h.ambient = m.piglinActivitySound(t, act)
	if angry && m.Type == TypePiglinBrute && m.Rand.Float64() < piglinBruteGrowl {
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: registry.SoundEntityPiglinBruteAngry, Volume: 1, Pitch: m.VoicePitch()})
	}
}

func (m *Mob) piglinActivity() piglinActivity {
	b := &m.barter
	switch {
	case b.admiring > 0:
		return activityAdmire
	case m.TargetID != 0:
		return activityFight
	case b.retreat > 0:
		return activityAvoid
	case m.celebrating():
		return activityCelebrate
	case b.ride != 0:
		return activityRide
	}
	return activityIdle
}

func (m *Mob) piglinActivitySound(t *tickView, act piglinActivity) registry.Sound {
	if m.Type != TypePiglin {
		if m.Type == TypePiglinBrute && act == activityFight {
			return registry.SoundEntityPiglinBruteAngry
		}
		return registry.SoundNone
	}
	h := &m.barter
	switch {
	case act == activityFight:
		return registry.SoundEntityPiglinAngry
	case h.inOverworld > 0:
		return registry.SoundEntityPiglinRetreat
	case act == activityAvoid && m.nearAvoided(t):
		return registry.SoundEntityPiglinRetreat
	case act == activityAdmire:
		return registry.SoundEntityPiglinAdmiringItem
	case act == activityCelebrate:
		return registry.SoundEntityPiglinCelebrate
	case m.seesPlayerHoldingLoved(t):
		return registry.SoundEntityPiglinJealous
	case h.repelSeen:
		return registry.SoundEntityPiglinRetreat
	}
	return registry.SoundEntityPiglinAmbient
}

func (m *Mob) nearAvoided(t *tickView) bool {
	o := t.mobByID(m.barter.from)
	return o != nil && Dist2(m.X, m.Y, m.Z, o.X, o.Y, o.Z) < piglinRetreatSoundRange*piglinRetreatSoundRange
}

func (m *Mob) seesPlayerHoldingLoved(t *tickView) bool {
	r := m.followRange()
	for i := range t.players {
		p := &t.players[i]
		if !p.Spectator && isPlayerHoldingLovedItem(p) &&
			Dist2(m.X, m.Y, m.Z, p.X, p.Y, p.Z) <= r*r && m.seesTarget(t.w, p) {
			return true
		}
	}
	return false
}

func isPlayerHoldingLovedItem(p *Player) bool {
	return isLoved(p.HeldItem) || isLoved(p.OffHandItem)
}
