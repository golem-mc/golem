package entity

var traderLlamaZombieKinds = []MobType{TypeZombie, TypeHusk, TypeDrowned, TypeZombieVillager}

func withTraderLlamaTargets(m *Mob, goals []goalEntry) []goalEntry {
	extra := []goalEntry{
		{&panicGoal{m: m, pace: 2}, 1, GoalMove, goalBrainTicks},
		{&traderDefendGoal{m: m}, priorityHurtBy, GoalTarget, goalAlternateTicks},
		{&mobTargetGoal{m: m, kinds: traderLlamaZombieKinds}, priorityBreed, GoalTarget, goalAlternateTicks},
		{&mobTargetGoal{m: m, kinds: illagerKinds}, priorityBreed, GoalTarget, goalAlternateTicks},
	}
	for _, g := range extra {
		i := 0
		for i < len(goals) && goals[i].rank() <= g.rank() {
			i++
		}
		goals = append(goals[:i], append([]goalEntry{g}, goals[i:]...)...)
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

func (g *traderDefendGoal) CanStart(t *tickView) bool {
	if g.m.LeashHolderID == 0 {
		return false
	}
	trader := t.mobByID(g.m.LeashHolderID)
	if trader == nil || trader.Type != TypeWanderingTrader || trader.Retaliate == 0 ||
		trader.Age-trader.lastDamageStamp > traderGrudgeTicks || g.taken && trader.lastDamageStamp == g.stamp {
		return false
	}
	p := g.m.targetByID(t, trader.Retaliate)
	if p == nil || !p.Huntable || t.playerByID(trader.Retaliate) != nil && !t.canAttackPlayer(p) {
		return false
	}
	g.attacker, g.nextStamp = trader.Retaliate, trader.lastDamageStamp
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
