package entity

import (
	"math/rand"
	"testing"
)

func TestAvoidThreatGridMatchesHerdScan(t *testing.T) {
	w := patrolFloor(t)
	rng := rand.New(rand.NewSource(7))
	kinds := []MobType{TypeWolf, TypeZombie, TypeCow, TypeSkeleton, TypeCat, TypeCreaking}
	for round := range 30 {
		herd := make([]*Mob, 0, 120)
		rabbit := NewMob(TypeRabbit, 1, 0, 64, 0, 1)
		herd = append(herd, rabbit)
		for i := range 119 {
			x := float64(rng.Intn(41)-20) + rng.Float64()*float64(rng.Intn(2))
			z := float64(rng.Intn(41)-20) + rng.Float64()*float64(rng.Intn(2))
			y := 64 + float64(rng.Intn(9)-4)
			herd = append(herd, NewMob(kinds[rng.Intn(len(kinds))], int32(i+2), x, y, z, int64(i)))
		}
		grid := takePushGrid(len(herd), nil)
		grid.build(herd)
		for _, avoid := range []avoidKind{avoidWolves, avoidMonsters} {
			rg := &rabbitAvoidGoal{m: rabbit, avoid: avoid, maxDist: 10}
			if avoid == avoidMonsters {
				rg.maxDist = 4
			}
			tv := &tickView{w: w, others: herd}
			rabbit.push = nil
			x, y, z, ok := rg.nearest(tv)
			rabbit.push = grid
			gx, gy, gz, gok := rg.nearest(tv)
			if ok != gok || x != gx || y != gy || z != gz {
				t.Fatalf("round %d: scan (%v %v %v %v), grid (%v %v %v %v)", round, x, y, z, ok, gx, gy, gz, gok)
			}
		}
		for _, mobs := range [][]MobType{{TypeWolf}, {TypeCat, TypeCreaking}} {
			ag := &avoidGoal{m: rabbit, active: func() bool { return true }, maxDist: 8, mobs: mobs}
			tv := &tickView{w: w, others: herd}
			rabbit.push = nil
			x, y, z, _, mob, ok := ag.nearestThreat(tv)
			rabbit.push = grid
			gx, gy, gz, _, gmob, gok := ag.nearestThreat(tv)
			if ok != gok || x != gx || y != gy || z != gz || mob != gmob {
				t.Fatalf("round %d: scan (%v %v %v %v), grid (%v %v %v %v)", round, x, y, z, ok, gx, gy, gz, gok)
			}
		}
		rabbit.push = nil
		grid.release()
	}
}

func TestMobTargetGridMatchesHerdScanOnTies(t *testing.T) {
	w := patrolFloor(t)
	hunter := NewMob(TypeEnderman, 1, 0.5, 64, 0.5, 1)
	herd := []*Mob{hunter}
	for i, d := range []float64{6, -6, 3, -3} {
		herd = append(herd, NewMob(TypeEndermite, int32(i+2), 0.5+d, 64, 0.5, int64(i)), NewMob(TypeEndermite, int32(i+10), 0.5, 64, 0.5+d, int64(i)))
	}
	for i := range 100 {
		herd = append(herd, NewMob(TypeCow, int32(i+20), float64(i%10*3-15), 64, float64(i/10*3-15), int64(i)))
	}
	grid := takePushGrid(len(herd), nil)
	grid.build(herd)
	defer grid.release()
	var picks [2]int32
	for i, g := range []*pushGrid{nil, grid} {
		hunter.push = g
		hunter.TargetID = 0
		goal := &mobTargetGoal{m: hunter, victim: TypeEndermite, eager: true}
		if !goal.CanStart(&tickView{w: w, others: herd}) {
			t.Fatal("hunter found no endermite")
		}
		picks[i] = hunter.TargetID
	}
	hunter.push = nil
	if picks[0] != picks[1] {
		t.Fatalf("scan picked %d, grid picked %d", picks[0], picks[1])
	}
}
