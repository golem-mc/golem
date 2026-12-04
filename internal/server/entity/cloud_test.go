package entity

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/registry"
)

func cloudBody(id int32, x, z float64) CloudTarget {
	const half, height = 0.45, 1.4
	return CloudTarget{
		EntityID: id,
		Type:     cowUnitType,
		MinX:     x - half, MinY: 64, MinZ: z - half,
		MaxX: x + half, MaxY: 64 + height, MaxZ: z + half,
		FeetX: x, FeetZ: z,
	}
}

var cowUnitType = registryEntityType("minecraft:cow")

func registryEntityType(name string) int32 {
	id, ok := registry.EntityTypeID(name)
	if !ok {
		panic("entity: no such type " + name)
	}
	return id
}

func poisonCloud() *Cloud {
	poison := effect.New(registry.MustMobEffect("minecraft:poison"), 900, 0, false, true, true)
	return NewCloud(1, 0.5, 64, 0.5, []effect.Instance{poison})
}

func TestACloudWaitsThenPoisonsEveryFifthTick(t *testing.T) {
	c := poisonCloud()
	body := cloudBody(2, 0.5, 0.5)

	for i := 1; i < CloudWaitTime; i++ {
		if reached := c.Step([]CloudTarget{body}); len(reached) != 0 {
			t.Fatalf("tick %d reached %d bodies, want the wait's none", i, len(reached))
		}
		if !c.Waiting() {
			t.Fatalf("tick %d was not waiting, want the wait still holding", i)
		}
	}
	if reached := c.Step([]CloudTarget{body}); len(reached) != 1 || reached[0].EntityID != 2 {
		t.Fatalf("tick %d reached %+v, want the standing body's one", CloudWaitTime, reached)
	}

	for i := CloudWaitTime + 1; i < CloudWaitTime+CloudReapplication; i++ {
		if reached := c.Step([]CloudTarget{body}); len(reached) != 0 {
			t.Fatalf("tick %d reached %d bodies, want the held-off victim's none", i, len(reached))
		}
	}
	if reached := c.Step([]CloudTarget{body}); len(reached) != 1 {
		t.Fatalf("tick %d reached %d bodies, want the reapplication's one", CloudWaitTime+CloudReapplication, len(reached))
	}
}

func TestACloudsTouchTakesHalfItsRadius(t *testing.T) {
	c := poisonCloud()
	body := cloudBody(2, 0.5, 0.5)

	stepTo := func(n int) {
		for c.TickCount < n {
			c.Step([]CloudTarget{body})
		}
	}
	stepTo(CloudWaitTime)
	if r := c.Radius() - CloudRadiusOnUse; r < CloudStartRadius-0.05 || r > CloudStartRadius {
		t.Fatalf("the touched radius = %v, want the first touch's half a block off three, less the shrink's share", float64(c.Radius()))
	}
	touches := 1
	for c.TickCount < CloudDuration {
		stepTo(c.TickCount + CloudReapplication)
		touches++
		if c.Dead {
			break
		}
	}
	if touches != 5 {
		t.Fatalf("the touched cloud died on touch %d, want the fifth", touches)
	}
	if c.Radius() < cloudMinRadius {
		t.Fatalf("the cloud kept the radius %v it died under, want the floor never gone past", float64(c.Radius()))
	}
}

func TestCloudApplicationKeepsWorkingRadius(t *testing.T) {
	c := poisonCloud()
	c.WaitTime = 0
	c.RadiusOnUse = -0.25
	c.Restore(4, 31, 2)

	near := cloudBody(2, 0.5, 0.5)
	edge := cloudBody(3, 32.75, 0.5)
	if reached := c.Step([]CloudTarget{near, edge}); len(reached) != 2 {
		t.Errorf("reached %d bodies, want both cows", len(reached))
	}
	if got := c.Radius(); got != 32 {
		t.Errorf("stored radius = %g, want 32", got)
	}
}

func TestASplashReachesWhatItsBoxesMakeOfIt(t *testing.T) {
	potion := NewThrown(1, ThrownSnowball, 0, 64, 0, 0, 0, 0, 0, 1)
	potion.TickCount = 4
	margin := thrownHitMargin(4)

	in := cloudBody(2, 0.5, 0.5)
	near := cloudBody(3, 3.0, 0.5)
	far := cloudBody(4, 8.0, 0.5)
	hits := potion.SplashHits(0.5, 64, 0.5, []ArrowTarget{in.ArrowTarget, near.ArrowTarget, far.ArrowTarget})
	if len(hits) != 2 {
		t.Fatalf("the splash reached %d bodies, want the two the range covers", len(hits))
	}
	by := map[int32]float64{}
	for _, hit := range hits {
		by[hit.Target.EntityID] = hit.Scale
	}
	if s, ok := by[2]; !ok || math.Abs(s-1) > 1e-9 {
		t.Errorf("the body holding the shatter scaled at %v, want one", s)
	}
	gap := 3.0 - 0.45 - (0.5 + ThrownHalfSize) - margin
	if s, ok := by[3]; !ok || math.Abs(s-(1-gap/4)) > 1e-9 {
		t.Errorf("the body at 3 scaled %v, want %v", s, 1-gap/4)
	}
	if _, ok := by[4]; ok {
		t.Error("the body eight blocks out was reached")
	}
}
