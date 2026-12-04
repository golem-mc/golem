package entity

import (
	"testing"
)

func lover(id int32, x float64, kind MobType) *Mob {
	m := NewMob(kind, id, x, 64, 0.5, int64(id))
	m.InLove = loveTicks
	return m
}

func breedTickView(mobs ...*Mob) *tickView {
	return &tickView{w: testWorld{}, others: mobs}
}

func TestBreedCourtshipTiming(t *testing.T) {
	for _, kind := range []MobType{TypeCow, TypeAxolotl} {
		t.Run(kind.Name(), func(t *testing.T) {
			seen := map[int]bool{}
			for seed := range int64(100) {
				a, b := lover(2, 0.5, kind), lover(3, 1.5, kind)
				a.Rand.Seed(seed)
				want := 59
				if kind == TypeAxolotl {
					want = 61 + NewDice(seed).Intn(50)
				}
				tv := breedTickView(a, b)
				var bredAt int
				for tick := 1; tick <= 120; tick++ {
					a.Age = 99 + tick
					a.ai.run(a, tv)
					for _, ev := range tv.events {
						if ev.Kind == MobBred {
							bredAt = tick
						}
					}
					if bredAt != 0 {
						break
					}
				}
				if bredAt != want {
					t.Fatalf("seed %d: bred on tick %d, want %d", seed, bredAt, want)
				}
				seen[bredAt] = true
			}
			if kind == TypeAxolotl && len(seen) < 2 {
				t.Fatal("brain courtship duration did not vary across seeds")
			}
		})
	}
}

func TestABredLambWearsItsParentsMixedColour(t *testing.T) {
	mother, partner := lover(1, 0.5, TypeSheep), lover(2, 1.5, TypeSheep)
	mother.Colour, partner.Colour = "red", "blue"
	lamb := NewMob(TypeSheep, 3, 0.5, 64, 0.5, 8)
	mother.BreedInto(lamb, partner)
	if lamb.Colour != "purple" {
		t.Errorf("a red and a blue sheep bred %q, want purple", lamb.Colour)
	}

	for s := range 50 {
		mother, partner := NewMob(TypeSheep, 1, 0.5, 64, 0.5, int64(s)), lover(2, 1.5, TypeSheep)
		mother.Colour, partner.Colour = "blue", "yellow"
		lamb := NewMob(TypeSheep, 3, 0.5, 64, 0.5, 8)
		mother.BreedInto(lamb, partner)
		if lamb.Colour != "blue" && lamb.Colour != "yellow" {
			t.Errorf("seed %d: a blue and a yellow sheep bred %q, want one of the parents", s, lamb.Colour)
		}
	}
}
