package entity

import "testing"

type strollClock struct {
	Goal
	m              *Mob
	tick           *int
	walking        bool
	walks, lastEnd int
	gaps, gapTicks int
}

func (c *strollClock) Start(t *tickView) {
	c.Goal.Start(t)
	if len(c.m.navOf().nav.path) == 0 {
		return
	}
	if c.walks > 0 {
		c.gaps++
		c.gapTicks += *c.tick - c.lastEnd
	}
	c.walks++
	c.walking = true
}

func (c *strollClock) watch() {
	if c.walking && len(c.m.navOf().nav.path) == 0 {
		c.walking = false
		c.lastEnd = *c.tick
	}
}

func TestAnIdleHoglinStrollsAgainWithinAPause(t *testing.T) {
	t.Parallel()
	w := newTestWorld()
	// Fill seven layers so below-surface stroll picks climb out of solid ground.
	stone := defaultState(t, "minecraft:stone")
	for y := int32(57); y <= 63; y++ {
		floor(w, -40, -40, 40, 40, y, stone)
	}
	gaps, gapTicks := 0, 0
	for seed := range int64(6) {
		m := NewMob(TypeHoglin, 1, 0.5, 64, 0.5, seed+1)
		m.ZombificationImmune = true
		var idle *runOneGoal
		for _, g := range m.ai.goals {
			if r, ok := g.Goal.(*runOneGoal); ok {
				idle = r
			}
		}
		if idle == nil {
			t.Fatal("the hoglin has no idle RunOne")
		}
		walk, ok := idle.choices[0].(*walkPause)
		if !ok {
			t.Fatalf("the idle RunOne's first choice is %T, want the stroll's walkPause", idle.choices[0])
		}
		tick := 0
		clock := &strollClock{Goal: walk.Goal, m: m, tick: &tick}
		walk.Goal = clock
		for tick = range 4000 {
			m.Tick(w, nil)
			clock.watch()
		}
		gaps += clock.gaps
		gapTicks += clock.gapTicks
	}
	if gaps < 60 {
		t.Fatalf("six hoglins strolled again %d times in 4000 ticks each", gaps)
	}
	if mean := float64(gapTicks) / float64(gaps); mean < 35 || mean > 60 {
		t.Errorf("mean gap from a walk's end to the next stroll = %.1f ticks over %d gaps, want 35 to 60", mean, gaps)
	}
}
