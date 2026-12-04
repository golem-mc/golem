package entity

import (
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/google/uuid"
)

const (
	angerMinTicks = 20 * 20
	angerMaxTicks = 39 * 20
)

type angerState struct {
	ticks        int
	target       int32
	targetUUID   uuid.UUID
	hasUUID      bool
	playerHits   int
	neverAngered bool
}

func startsNeverAngered(t MobType) bool {
	return t == TypePolarBear || t == TypeIronGolem || t == TypeEnderman || t == TypeZombifiedPiglin
}

func (m *Mob) startAngerTimer() {
	m.SetMetadataAngerTicks(m.angerFor())
	m.anger.neverAngered = false
}

func (m *Mob) angerFor() int {
	return angerMinTicks + m.Rand.Intn(angerMaxTicks-angerMinTicks+1)
}

func (m *Mob) Angry() bool { return m.hasAnger() && m.anger.ticks > 0 }

func (m *Mob) hasAnger() bool {
	return m.Type == TypeEnderman || m.Type == TypeZombifiedPiglin || m.Type == TypePolarBear || m.Type == TypeWolf || m.Type == TypeBee || m.Type == TypeIronGolem
}

func (m *Mob) HasAnger() bool { return m.hasAnger() }

func (m *Mob) Anger() (ticks int, target uuid.UUID, hasTarget bool) {
	a := &m.anger
	return a.ticks, a.targetUUID, a.hasUUID
}

func (m *Mob) SetAnger(ticks int, target uuid.UUID, hasTarget bool) {
	a := &m.anger
	a.neverAngered = false
	m.SetMetadataAngerTicks(max(ticks, 0))
	a.target = 0
	a.targetUUID, a.hasUUID = target, hasTarget
}

func (m *Mob) AngerEndTime() int64 {
	if !m.hasAnger() || m.anger.ticks <= 0 {
		return -1
	}
	return m.GameTime + int64(m.anger.ticks)
}

func (m *Mob) notePlayerHit() { m.anger.playerHits++ }

func validAngerPlayer(w World, p *Player) bool {
	return (p.Huntable || p.Dead) && w.Difficulty() != rules.DifficultyPeaceful
}

func (m *Mob) angryAt(w World, p *Player) bool {
	a := &m.anger
	if a.ticks > 0 && a.target == 0 && validAngerPlayer(w, p) && w.BoolRule(world.RuleUniversalAnger) {
		return true
	}
	return a.target != 0 && a.target == p.EntityID
}

func (m *Mob) PreventsRest(w World, p *Player) bool {
	if m.Type == TypeZombifiedPiglin {
		return m.angryAt(w, p)
	}
	return m.monsterClass()
}

func (m *Mob) stopBeingAngry() {
	a := &m.anger
	m.retaliate = 0
	m.alerted = 0
	m.SetMetadataTargetID(0)
	a.target = 0
	a.hasUUID = false
	m.SetMetadataAngerTicks(0)
	a.neverAngered = false
}

func (m *Mob) angerStep(t *tickView) {
	a := &m.anger
	m.bee.angerStartedNow = false
	if a.ticks > 0 {
		m.SetMetadataAngerTicks(a.ticks - 1)
	}
	if a.target == 0 && a.hasUUID {
		for i := range t.players {
			if t.players[i].UUID == a.targetUUID {
				a.target = t.players[i].EntityID
				break
			}
		}
	}
	held := a.target
	if held != 0 && m.TargetID == held {
		if o := t.mobByID(held); o != nil && !o.Alive() {
			m.stopBeingAngry()
			return
		}
	}
	var targetPlayer *Player
	if m.TargetID != 0 {
		targetPlayer = t.playerByID(m.TargetID)
		if held != m.TargetID {
			a.target = m.TargetID
			a.hasUUID = false
			if targetPlayer != nil {
				a.targetUUID, a.hasUUID = targetPlayer.UUID, true
			}
		}
		if held != m.TargetID || m.Type != TypeBee {
			m.startAngerTimer()
			m.bee.angerStartedNow = true
		}
	}
	targetsValidPlayer := m.Type != TypeBee && targetPlayer != nil && validAngerPlayer(t.w, targetPlayer)
	if held != 0 && a.ticks <= 0 && !targetsValidPlayer {
		m.stopBeingAngry()
		return
	}
	if held == 0 {
		return
	}
	if p := t.playerByID(held); p != nil {
		if !validAngerPlayer(t.w, p) || p.Dead && t.w.BoolRule(world.RuleForgiveDeadPlayers) {
			m.stopBeingAngry()
		}
	}
}

type resetAngerGoal struct {
	m         *Mob
	seen      int
	alertSame bool
	priority  int
}

func (g *resetAngerGoal) Priority() int {
	if g.priority != 0 {
		return g.priority
	}
	return 4
}
func (g *resetAngerGoal) Flags() GoalFlags { return 0 }

func (g *resetAngerGoal) CanStart(t *tickView) bool {
	return t.w.BoolRule(world.RuleUniversalAnger) && g.m.anger.playerHits > g.seen
}

func (g *resetAngerGoal) Start(t *tickView) {
	g.seen = g.m.anger.playerHits
	g.m.stopBeingAngry()
	g.m.startAngerTimer()
	if !g.alertSame {
		return
	}
	for _, o := range t.others {
		if o != g.m && o.Type == g.m.Type && o.Alive() && alertReaches(g.m, o) {
			o.stopBeingAngry()
			o.startAngerTimer()
		}
	}
}

func (g *resetAngerGoal) ShouldContinue(t *tickView) bool { return g.CanStart(t) }
func (g *resetAngerGoal) Tick(*tickView)                  {}
func (g *resetAngerGoal) Stop(*tickView)                  {}
func (g *resetAngerGoal) RequiresEveryTick() bool         { return false }
