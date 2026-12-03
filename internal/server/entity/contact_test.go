package entity

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

type contactReadWorld struct {
	testWorld
	reads int
}

func (w *contactReadWorld) BlockAt(x, y, z int32) uint16 {
	// An upper corner of the zombie's box, away from its feet and eyes.
	if x == 0 && y == 65 && z == 0 {
		w.reads++
	}
	return w.testWorld.BlockAt(x, y, z)
}

func TestMobContactScansOpenGroundOnce(t *testing.T) {
	w, m := openGroundZombie(t)
	watch := &contactReadWorld{testWorld: w}
	m.Tick(watch, nil)
	// Fluid and suffocation checks also read this cell.
	if watch.reads > 3 {
		t.Errorf("block reads at the upper corner of a stationary zombie: got %d, want at most 3", watch.reads)
	}
}

func TestMobContactRefreshesAfterEnteringCobweb(t *testing.T) {
	w := newTestWorld()
	floor64(w, t)
	w.set(1, 64, 0, defaultState(t, "minecraft:cobweb"))
	m := aimless(NewMob(TypeCow, 1, 0.5, 64, 0.5, 1))
	m.VX = 0.375
	m.Tick(w, nil)
	if m.X != 0.875 {
		t.Fatalf("x entering the cobweb = %v, want 0.875", m.X)
	}
	m.VX = 0.5
	m.Tick(w, nil)
	if moved := m.X - 0.875; moved != 0.125 {
		t.Errorf("moved %v after entering the cobweb, want 0.125", moved)
	}
}

// TestContactTableMatchesRules checks every state's contact bits against the
// predicates the contact steps read, so the table cannot drift from them.
func TestContactTableMatchesRules(t *testing.T) {
	for s := range uint16(registry.StateCount) {
		got := contactOf[registry.BlockOf(s)]
		_, campfire := rules.CampfireDamage(s)
		_, column := rules.BubbleColumnDrag(s)
		_, _, _, stuck := rules.StuckMultiplier(s, true, false)
		for _, c := range []struct {
			name string
			bit  contactSet
			is   bool
		}{
			{"fire", contactFire, campfire || rules.IsFire(s)},
			{"cactus", contactCactus, rules.IsCactus(s)},
			{"berry bush", contactBerryBush, rules.IsSweetBerryBush(s)},
			{"lava cauldron", contactLavaCauldron, rules.IsLavaCauldron(s)},
			{"powder snow", contactPowderSnow, rules.IsPowderSnow(s)},
			{"layered cauldron", contactLayeredCauldron, rules.IsLayeredCauldron(s)},
			{"wither rose", contactWitherRose, rules.IsWitherRose(s)},
			{"eyeblossom", contactEyeblossom, registry.BlockOf(s) == registry.BlockOpenEyeblossom},
			{"crop", contactCrop, rules.IsTrampledCrop(s)},
			{"bubble column", contactBubbleColumn, column},
			{"stuck multiplier", contactStuck, stuck},
		} {
			if c.is && got&c.bit == 0 {
				t.Fatalf("state %d: %s predicate holds but the table lacks its bit", s, c.name)
			}
		}
	}
}

// TestBaseTickContactEvents steps a mob through baseTick inside each contact
// block and checks the event it reports.
func TestBaseTickContactEvents(t *testing.T) {
	for _, c := range []struct {
		block string
		burn  bool
		want  MobEventKind
	}{
		{"minecraft:fire", false, MobBurned},
		{"minecraft:cactus", false, MobBurned},
		{"minecraft:lava_cauldron", false, MobBurned},
		{"minecraft:powder_snow", true, MobMeltedSnow},
		{"minecraft:water_cauldron", true, MobDousedCauldron},
		{"minecraft:wither_rose", false, MobEffectChanged},
		{"minecraft:grass_block", false, 0},
	} {
		t.Run(c.block, func(t *testing.T) {
			w := newTestWorld()
			w.set(0, 64, 0, defaultState(t, c.block))
			m := aimless(NewMob(TypeCow, 1, 0.5, 64, 0.5, 1))
			m.NoAI = true
			if c.burn {
				m.FireTicks = 100
			}
			events, _ := m.baseTick(w, new(contactScan), nil, nil)
			found := false
			for _, e := range events {
				found = found || e.Kind == c.want
			}
			if c.want != 0 && !found {
				t.Errorf("events %v lack kind %v", events, c.want)
			}
			if c.want == 0 && len(events) != 0 {
				t.Errorf("plain grass gave events %v", events)
			}
		})
	}
}
