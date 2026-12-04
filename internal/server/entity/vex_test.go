package entity

func vexView(w World, players []Player, others []*Mob) *tickView {
	return &tickView{w: w, players: players, others: others}
}

func vexCharges(m *Mob, v *tickView, n int) int {
	g := &vexChargeGoal{m: m}
	started := 0
	for range n {
		if g.CanStart(v) {
			started++
		}
	}
	return started
}
