package entity

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/google/uuid"
)

type squidHurtGate struct {
	asking bool
	inner  HurtResult
}

func (g *squidHurtGate) Listening() bool { return !g.asking }

func (g *squidHurtGate) Ask(probe *HurtProbe) {
	g.asking = true
	defer func() { g.asking = false }()
	g.inner = probe.Mob.HurtByWorld(1, rules.DamageTypeGeneric)
	probe.Cancel = true
}

func TestSquidHurtResultSurvivesReentrantGate(t *testing.T) {
	m := NewMob(TypeSquid, 1, 0, 64, 0, 1)
	gate := &squidHurtGate{}
	m.Gate = gate

	if hurt := m.HurtByWorld(2, rules.DamageTypeGeneric); hurt != (HurtResult{}) {
		t.Errorf("cancelled outer hurt = %+v, want an empty result", hurt)
	}
	if gate.inner != (HurtResult{BodyHurt: true}) || m.Health != 9 {
		t.Errorf("inner hurt = %+v with health %v, want a refused body hit and 9 health", gate.inner, m.Health)
	}
}

func TestSquidRemembersOnlyLivingCausesThatDrawAnger(t *testing.T) {
	squid := NewMob(TypeGlowSquid, 1, 0, 64, 0, 1)
	cow := NewMob(TypeCow, 2, 1, 64, 0, 2)

	if hurt := squid.HurtByShot(1, 1, 0, 0, HurtSource{ID: 3}, rules.DamageTypeArrow, nil); hurt != (HurtResult{BodyHurt: true}) {
		t.Errorf("arrow with nonliving owner = %+v, want a refused body hit", hurt)
	}
	squid.InvulnTicks = 0
	if hurt := squid.HurtByMobWith(1, rules.DamageTypeMobAttackNoAggro, cow, 0, uuid.Nil, nil); hurt != (HurtResult{BodyHurt: true}) {
		t.Errorf("no-anger mob hit = %+v, want a refused body hit", hurt)
	}
	squid.InvulnTicks = 0
	squid.HurtByCausedBlast(1, 0, 0, 0, rules.DamageTypePlayerExplosion, HurtSource{ID: 4, Living: true, Player: true})
	if squid.Health != 7 || squid.DarkTicks != 100 || squid.LastAttackerID() != 4 {
		t.Errorf("living-owned blast left health %v, dark ticks %d and attacker %d, want 7, 100 and 4",
			squid.Health, squid.DarkTicks, squid.LastAttackerID())
	}
}
