package entity

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

func armorStandWorld(t *testing.T) testWorld {
	t.Helper()
	w := newTestWorld()
	for x := int32(-2); x <= 2; x++ {
		for z := int32(-2); z <= 2; z++ {
			w.set(x, 63, z, defaultState(t, "minecraft:stone"))
		}
	}
	return w
}

func TestLocatedTrackTickEffects(t *testing.T) {
	for _, tc := range []struct {
		enchantment, slot string
		wantTick          int32
	}{
		{"minecraft:soul_speed", "feet", LocatedTick},
		{"minecraft:frost_walker", "feet", 0},
		{"minecraft:soul_speed", "mainhand", 0},
	} {
		t.Run(tc.enchantment+"/"+tc.slot, func(t *testing.T) {
			boots := protocol.ItemStack{
				ItemID: int32(registry.ItemDiamondBoots), Count: 1,
				Enchantments: map[int32]int32{registry.MustID("minecraft:enchantment", tc.enchantment): 2},
			}
			pieces := []rules.EnchPiece{{Stack: boots, Slot: tc.slot}}
			var track locatedTrack
			if got, want := track.step(pieces, 0, 64, 0), LocatedMoved|1|tc.wantTick; got != want {
				t.Errorf("first visit mask = %#x, want %#x", got, want)
			}
			if got := track.step(pieces, 0, 64, 0); got != tc.wantTick {
				t.Errorf("stationary mask = %#x, want %#x", got, tc.wantTick)
			}
		})
	}
}

func TestAStandFallsToTheFloorUnderGravity(t *testing.T) {
	w := armorStandWorld(t)
	s := NewArmorStand(1, 0.5, 65, 0.5)
	moved := false
	for range 40 {
		s.Step(w)
		if s.Y != 65 {
			moved = true
		}
	}
	if !moved {
		t.Fatal("the stand never fell at all")
	}
	if !s.OnGround {
		t.Errorf("the landed stand is not on the ground")
	}
	if s.Y != 64 {
		t.Errorf("the stand rests at y %v, want the floor's top 64", s.Y)
	}
	if s.VX != 0 || s.VZ != 0 {
		t.Errorf("the resting stand keeps horizontal velocity, want it burned off")
	}
	if want := -ArmorStandGravity * ArmorStandDrag; s.VY != want {
		t.Errorf("the resting stand's VY = %v, want the gravity tail's %v", s.VY, want)
	}
}

func TestArmorStandSlowFallingGravity(t *testing.T) {
	const cappedGravity = 0.01
	for _, tc := range []struct {
		name        string
		blockY      int32
		cell        registry.Block
		y, vy, want float64
		sinks       bool
	}{
		{"settled in air", 64, registry.BlockAir, 64, 0.002, -cappedGravity * ArmorStandDrag, false},
		{"settled in water", 64, registry.BlockWater, 64, 0.002, -0.003, true},
		{"settled in shallow lava", 64, registry.BlockLava, 64.55, 0.002, -0.003 - cappedGravity/4, true},
		{"ceiling hit", 66, registry.BlockStone, 64, 0.25, -cappedGravity * ArmorStandDrag, false},
		{"slime bounce", 63, registry.BlockSlimeBlock, 64, -0.05, (0.05 - ArmorStandGravity) * ArmorStandDrag, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newTestWorld()
			w.set(0, tc.blockY, 0, tc.cell.DefaultState())
			s := NewArmorStand(1, 0.5, tc.y, 0.5)
			s.VY = tc.vy
			s.AddEffect(effect.Instance{ID: registry.MobEffectSlowFalling, Duration: effect.Infinite})
			s.Step(w)
			if s.VY != tc.want {
				t.Errorf("vertical velocity = %v, want %v", s.VY, tc.want)
			}
			if tc.sinks {
				start := s.Y
				s.Step(w)
				if s.Y >= start {
					t.Errorf("stand moved from Y=%v to Y=%v, want it to sink", start, s.Y)
				}
			}
		})
	}
}

func TestArmorStandEffectsResetFallDistance(t *testing.T) {
	w := newTestWorld()
	for _, id := range []int32{registry.MobEffectSlowFalling, registry.MobEffectLevitation} {
		s := NewArmorStand(1, 0.5, 64, 0.5)
		s.FallDistance = 0.75
		s.AddEffect(effect.Instance{ID: id, Duration: effect.Infinite})
		s.Step(w)
		if s.FallDistance != 0 {
			t.Errorf("effect %d left fall distance %v, want 0", id, s.FallDistance)
		}
	}
}

func TestFireBreaksAStandWithinAFewTicks(t *testing.T) {
	w := armorStandWorld(t)
	w.set(0, 64, 0, defaultState(t, "minecraft:fire"))
	s := NewArmorStand(1, 0.5, 64, 0.5)
	var broke bool
	for tick := 0; tick < 10 && !broke; tick++ {
		for _, ev := range s.Step(w) {
			if ev.Kind == ArmorStandBroke {
				broke = true
			}
		}
	}
	if !broke {
		t.Fatalf("the stand in fire never burned out: health %v, fire %d", s.Health, s.FireTicks)
	}
	if !s.Dead {
		t.Error("the burned-out stand is not dead")
	}
	if s.FireTicks < fireTicksFire {
		t.Errorf("the broken stand's fire count = %d, want the cell's full %d", s.FireTicks, fireTicksFire)
	}

	w.set(0, 64, 0, defaultState(t, "minecraft:air"))
	s2 := NewArmorStand(2, 0.5, 64, 0.5)
	s2.FireTicks = 10
	w.rain = true
	s2.Step(w)
	if s2.FireTicks != 0 || s2.Health != ArmorStandHealth {
		t.Errorf("a rained-on burning stand kept fire %d and lost health %v, want the fire out whole",
			s2.FireTicks, ArmorStandHealth-s2.Health)
	}
}

func TestTheWaterDragsAStandWithItsOwnFraction(t *testing.T) {
	w := newTestWorld()
	w.set(0, 64, 0, defaultState(t, "minecraft:water"))
	s := NewArmorStand(1, 0.5, 64, 0.5)
	s.VX = 1
	s.Step(w)
	if s.VX != defaultWaterSlowDown {
		t.Errorf("the stand's drift after one tick in water = %v, want the water's drag %v", s.VX, defaultWaterSlowDown)
	}
}

func TestWaterCarriesAStandWithItsCurrent(t *testing.T) {
	w := newTestWorld()
	for x := int32(-2); x <= 2; x++ {
		for z := int32(-2); z <= 2; z++ {
			w.set(x, 62, z, defaultState(t, "minecraft:stone"))
		}
	}
	flowing, ok := registry.FindState("minecraft:water", map[string]string{"level": "1"})
	if !ok {
		t.Fatal("the registry carries no level-1 water")
	}
	w.set(0, 63, 0, defaultState(t, "minecraft:water"))
	w.set(1, 63, 0, flowing)

	s := NewArmorStand(1, 0.5, 63.5, 0.5)
	for range 20 {
		s.Step(w)
	}
	if s.X <= 0.5 {
		t.Fatalf("the stand still stands at x %v after a second in the current, want it carried east", s.X)
	}
	if s.VX == 0 && s.VZ == 0 && s.VY == 0 {
		t.Error("the current never pushed the stand's velocity")
	}
}

func (b AABB) hasHeightZero() bool {
	return b.maxY == b.minY
}

func TestPunchesShakeThenBreakTheStand(t *testing.T) {
	s := NewArmorStand(1, 0, 0, 0)
	if out := s.Punch(100, true); out != PunchBroke {
		t.Errorf("a creative punch = %d, want the break", out)
	}

	s = NewArmorStand(1, 0, 0, 0)
	if out := s.Punch(100, false); out != PunchShaken {
		t.Errorf("a first punch = %d, want the shake", out)
	}
	if s.LastHit != 100 {
		t.Errorf("the shaken stand's window = %d, want the punch's tick 100", s.LastHit)
	}
	if out := s.Punch(104, false); out != PunchBroke {
		t.Errorf("the punch within the window = %d, want the break", out)
	}
	if !s.Dead {
		t.Error("the window's second punch left the stand alive")
	}

	s = NewArmorStand(1, 0, 0, 0)
	s.Punch(100, false)
	if out := s.Punch(106, false); out != PunchShaken {
		t.Errorf("the punch after the window = %d, want a fresh shake", out)
	}
	if s.Dead {
		t.Error("the punch after the window broke the stand anyway")
	}
}

func TestAnInvulnerableStandTurnsAsideEveryHurtButAKill(t *testing.T) {
	s := NewArmorStand(1, 0, 0, 0)
	s.Invulnerable = true
	if !s.InvulnerableTo(rules.DamageTypePlayerAttack, false) {
		t.Error("a survival punch reaches an invulnerable stand")
	}
	if s.InvulnerableTo(rules.DamageTypePlayerAttack, true) {
		t.Error("a creative punch is turned aside by an invulnerable stand")
	}
	if s.InvulnerableTo(rules.DamageTypeGenericKill, false) {
		t.Error("generic_kill is turned aside by an invulnerable stand")
	}
	if out := s.Punch(100, false); out != PunchRefused {
		t.Errorf("a survival punch = %d, want the refusal", out)
	}
	if s.LastHit != 0 {
		t.Errorf("a refused punch wrote the window as %d, want it untouched", s.LastHit)
	}
	if s.Dead {
		t.Error("a refused punch broke the stand")
	}
}

func TestTheClickedSlotMapsTheStand(t *testing.T) {
	held := protocol.ItemStack{ItemID: 1, Count: 1}
	cases := []struct {
		name       string
		ox, oy, oz float64
		slots      []int
		want       int
	}{
		{"the head's crown", 0, 1.7, 0, []int{StandHead}, StandHead},
		{"the chest", 0, 1.2, 0, []int{StandChest}, StandChest},
		{"the chest's side", 0.3, 1.2, 0, []int{StandChest}, StandChest},
		{"the legs", 0, 0.6, 0, []int{StandLegs}, StandLegs},
		{"the feet", 0, 0.2, 0, []int{StandFeet}, StandFeet},
		{"a bare chest", 0, 1.2, 0, nil, StandMainHand},
		{"the main hand kept", 0, 1.2, 0, []int{StandMainHand}, StandMainHand},
		{"the off hand alone", 0, 1.2, 0, []int{StandOffHand}, StandOffHand},
	}
	for _, tc := range cases {
		s := NewArmorStand(1, 0, 0, 0)
		for _, slot := range tc.slots {
			s.SetStack(slot, held)
		}
		if got := s.ClickedSlot(tc.ox, tc.oy, tc.oz); got != tc.want {
			t.Errorf("%s (offset %v, %v, %v) picked slot %d, want %d",
				tc.name, tc.ox, tc.oy, tc.oz, got, tc.want)
		}
	}
	small := []struct {
		oy    float64
		slots []int
		want  int
	}{
		{0.9, []int{StandHead}, StandHead},
		{0.7, []int{StandChest}, StandChest},
		{0.3, []int{StandLegs}, StandLegs},
		{0.1, []int{StandFeet}, StandFeet},
	}
	for _, tc := range small {
		s := NewArmorStand(1, 0, 0, 0)
		s.Small = true
		for _, slot := range tc.slots {
			s.SetStack(slot, held)
		}
		if got := s.ClickedSlot(0, tc.oy, 0); got != tc.want {
			t.Errorf("a small stand clicked at y %v picked slot %d, want %d", tc.oy, got, tc.want)
		}
	}
}

func TestTheDisabledSlotsMaskLocksAPlayerOutOfASlot(t *testing.T) {
	for slot, bit := range map[int]uint{
		StandFeet: 1, StandLegs: 2, StandChest: 3, StandHead: 4,
	} {
		s := NewArmorStand(1, 0, 0, 0)
		s.DisabledSlots = int32(1) << bit
		if !s.SlotLocked(slot) {
			t.Errorf("the mask %#x left slot %d open, want its +0 bit locking it", s.DisabledSlots, slot)
		}
		s.DisabledSlots = int32(1) << (bit + 8)
		if s.SlotLocked(slot) {
			t.Errorf("the mask %#x locked slot %d, want the +0 bit alone doing it", s.DisabledSlots, slot)
		}
	}
	held := protocol.ItemStack{ItemID: 1, Count: 1}
	s := NewArmorStand(1, 0, 0, 0)
	s.DisabledSlots = 1 << 21
	if _, swapped := s.SwapItem(StandOffHand, held, false); swapped {
		t.Error("the 1<<21 mask let an item into the off hand, want the off-hand put bit locking it")
	}
	if _, swapped := s.SwapItem(StandHead, held, false); !swapped {
		t.Error("the 1<<21 mask locked the head, want the off hand alone")
	}
}

func TestASwapSplitsAStackAndCopiesForACreativeHand(t *testing.T) {
	s := NewArmorStand(1, 0, 0, 0)
	held := protocol.ItemStack{ItemID: 1, Count: 3}
	hand, swapped := s.SwapItem(StandHead, held, false)
	if !swapped {
		t.Fatal("a survival stack of three was refused")
	}
	if hand.Count != 2 || s.StackOf(StandHead).Count != 1 {
		t.Errorf("the split left hand %d and stand %d, want 2 and 1",
			hand.Count, s.StackOf(StandHead).Count)
	}

	s = NewArmorStand(1, 0, 0, 0)
	hand, swapped = s.SwapItem(StandHead, protocol.ItemStack{ItemID: 1, Count: 3}, true)
	if !swapped {
		t.Fatal("a creative copy of three was refused")
	}
	if hand.Count != 3 || s.StackOf(StandHead).Count != 1 {
		t.Errorf("the copy left hand %d and stand %d, want 3 and 1",
			hand.Count, s.StackOf(StandHead).Count)
	}
}
