package entity

import "github.com/golem-mc/golem/registry"

const TypePolarBear = registry.EntityTypePolarBear

type polarState struct {
	warn int
}

const (
	polarAttackPace   = 1.25
	polarWarnInterval = 40
	polarStandWindow  = 10
	polarStandMargin  = 3.0
	polarCubReachXZ   = 8.0
	polarCubReachY    = 4.0
	polarScanInterval = 20
	polarFollowShare  = 0.5
)

func polarBearGoals(m *Mob) []goalEntry {
	return []goalEntry{
		newFloatGoal(m),
		{&meleeAttackGoal{m: m, followUnseen: true, pace: polarAttackPace, polar: true}, 1, GoalMove | GoalLook, goalEveryTick},
		{&panicGoal{m: m, causes: panicEnvironmentalCauses, babyCauses: panicCauses}, priorityPanic, GoalMove, goalBrainTicks},
		{&hurtByGoal{m: m, cub: true}, 1, GoalTarget, goalAlternateTicks},
		{&nearestTargetGoal{m: m, interval: polarScanInterval, followShare: polarFollowShare,
			refuse: m.IsBaby,
			accept: func(t *tickView, p *Player) bool {
				return m.distanceToPlayer(p) <= max(m.followRange()*polarFollowShare*visibilityPercent(m, p), minVisibilityDistance)
			},
			gate: m.cubNear}, 2, GoalTarget, goalAlternateTicks},
		{&nearestTargetGoal{m: m, accept: func(t *tickView, p *Player) bool {
			return m.angryAt(t.w, p)
		}}, 3, GoalTarget, goalAlternateTicks},
		{&mobTargetGoal{m: m, victim: TypeFox, interval: 10,
			gate: func() bool { return !m.IsBaby() }}, 4, GoalTarget, goalAlternateTicks},
		{&followParentGoal{m: m}, 4, 0, goalAlternateTicks},
		{&resetAngerGoal{m: m}, 5, 0, goalAlternateTicks},
		{&randomStroll{m: m}, 5, GoalMove, goalAlternateTicks},
		{&lookAtPlayer{m: m, reach: 6}, 6, GoalLook, goalBrainTicks},
		{&randomLookAround{m: m}, 7, GoalMove | GoalLook, goalEveryTick},
	}
}

func (m *Mob) cubNear(t *tickView) bool {
	for _, o := range t.others {
		if o.Type != TypePolarBear || !o.IsBaby() || !o.Alive() {
			continue
		}
		if boxesOverlap(m.X, m.Y-polarCubReachY, m.Z, m.BbWidth()+2*polarCubReachXZ, m.BbHeight()+2*polarCubReachY,
			o.X, o.Y, o.Z, o.BbWidth(), o.BbHeight()) {
			return true
		}
	}
	return false
}

func (g *meleeAttackGoal) polarSwing(t *tickView, p *Player) {
	m := g.m
	pw, _, _ := p.box()
	reach := pw + polarStandMargin
	switch {
	case g.ticksUntilAttack == 0 && m.inMeleeReach(p) && m.seesTarget(t.w, p):
		g.ticksUntilAttack = attackInterval
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobAttackedPlayer, Damage: m.attackDamage(), Player: *p})
		m.SetMetadataStanding(false)
	case Dist2(m.X, m.Y, m.Z, p.X, p.Y, p.Z) < reach*reach:
		if g.ticksUntilAttack == 0 {
			m.SetMetadataStanding(false)
			g.ticksUntilAttack = attackInterval
		}
		if g.ticksUntilAttack <= polarStandWindow {
			m.SetMetadataStanding(true)
			if m.polar.warn <= 0 {
				t.events = append(t.events, MobEvent{Mob: m, Kind: MobWarned})
				m.polar.warn = polarWarnInterval
			}
		}
	default:
		g.ticksUntilAttack = attackInterval
		m.SetMetadataStanding(false)
	}
}
