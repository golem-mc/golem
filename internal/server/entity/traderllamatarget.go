package entity

var traderLlamaZombieKinds = []MobType{TypeZombie, TypeHusk, TypeDrowned, TypeZombieVillager}

func withTraderLlamaTargets(m *Mob, goals []Goal) []Goal {
	extra := []Goal{
		&panicGoal{m: m, priority: 1, pace: 2},
		&traderDefendGoal{m: m},
		&mobTargetGoal{m: m, priority: priorityBreed, kinds: traderLlamaZombieKinds},
		&mobTargetGoal{m: m, priority: priorityBreed, kinds: illagerKinds},
	}
	for _, g := range extra {
		i := 0
		for i < len(goals) && goals[i].Priority() <= g.Priority() {
			i++
		}
		goals = append(goals[:i], append([]Goal{g}, goals[i:]...)...)
	}
	return goals
}

const traderGrudgeTicks = 100

type traderDefendGoal struct {
	m         *Mob
	stamp     int
	taken     bool
	attacker  int32
	nextStamp int
}

func (g *traderDefendGoal) Priority() int    { return priorityHurtBy }
func (g *traderDefendGoal) Flags() GoalFlags { return GoalTarget }

func (g *traderDefendGoal) CanStart(t *tickView) bool {
	if g.m.LeashHolderID == 0 {
		return false
	}
	trader := t.mobByID(g.m.LeashHolderID)
	if trader == nil || trader.Type != TypeWanderingTrader || trader.retaliate == 0 ||
		trader.Age-trader.lastDamageStamp > traderGrudgeTicks || g.taken && trader.lastDamageStamp == g.stamp {
		return false
	}
	p := g.m.targetByID(t, trader.retaliate)
	if p == nil || !p.Huntable || t.playerByID(trader.retaliate) != nil && !t.canAttackPlayer(p) {
		return false
	}
	g.attacker, g.nextStamp = trader.retaliate, trader.lastDamageStamp
	return true
}

func (g *traderDefendGoal) Start(*tickView) {
	g.m.SetMetadataTargetID(g.attacker)
	g.stamp, g.taken = g.nextStamp, true
}

func (g *traderDefendGoal) ShouldContinue(t *tickView) bool {
	p := g.m.targetIn(t)
	return p != nil && g.m.inFollowRange(p)
}

func (g *traderDefendGoal) Tick(*tickView) {}

func (g *traderDefendGoal) Stop(*tickView) { g.m.SetMetadataTargetID(0) }

func (g *traderDefendGoal) RequiresEveryTick() bool { return false }
