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

func polarBearGoals(m *Mob) []Goal {
	return []Goal{
		newFloatGoal(m),
		&meleeAttackGoal{m: m, priority: 1, followUnseen: true, pace: polarAttackPace, polar: true},
		&panicGoal{m: m, causes: panicEnvironmentalCauses, babyCauses: panicCauses},
		&hurtByGoal{m: m, priority: 1, cub: true},
		&nearestTargetGoal{m: m, priority: 2, interval: polarScanInterval, followShare: polarFollowShare,
			refuse: m.IsBaby,
			accept: func(t *tickView, p *Player) bool {
				return m.distanceToPlayer(p) <= max(m.followRange()*polarFollowShare*visibilityPercent(m, p), minVisibilityDistance)
			},
			gate: m.cubNear},
		&nearestTargetGoal{m: m, priority: 3, accept: func(t *tickView, p *Player) bool {
			return m.angryAt(t.w, p)
		}},
		&mobTargetGoal{m: m, priority: 4, victim: TypeFox, interval: 10,
			gate: func() bool { return !m.IsBaby() }},
		&followParentGoal{m: m, priority: 4},
		&resetAngerGoal{m: m, priority: 5},
		&randomStroll{m: m, priority: 5},
		&lookAtPlayer{m: m, priority: 6, reach: 6},
		&randomLookAround{m: m, priority: 7},
	}
}

func (m *Mob) cubNear(t *tickView) bool {
	for _, o := range t.others {
		if o.Type != TypePolarBear || !o.IsBaby() || !o.Alive() {
			continue
		}
		if boxesOverlap(m.X, m.Y-polarCubReachY, m.Z, m.width()+2*polarCubReachXZ, m.height()+2*polarCubReachY,
			o.X, o.Y, o.Z, o.width(), o.height()) {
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
