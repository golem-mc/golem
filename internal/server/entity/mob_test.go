package entity

import (
	"math"
	"math/rand"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func floor(w testWorld, x0, z0, x1, z1, y int32, state uint16) {
	for x := x0; x <= x1; x++ {
		for z := z0; z <= z1; z++ {
			w.set(x, y, z, state)
		}
	}
}

// Extend the solid floor downward so targets below the feet still find support.
func groundTo(w testWorld, x0, z0, x1, z1, y int32, state uint16) {
	for dy := range int32(9) {
		floor(w, x0, z0, x1, z1, y-dy, state)
	}
}

func slabState(t *testing.T) uint16 {
	t.Helper()
	state, ok := registry.FindState("minecraft:stone_slab", map[string]string{"type": "bottom"})
	if !ok {
		t.Fatal("the block registry has no bottom stone slab")
	}
	return state
}

func itemID(t *testing.T, name string) int32 {
	t.Helper()
	id, ok := registry.ItemID(name)
	if !ok {
		t.Fatalf("the item registry has no %s", name)
	}
	return id
}

func aimless(m *Mob) *Mob {
	m.ai = goalSelector{}
	return m
}

func TestAFallingMobFollowsTheVanillaFormulaAndLands(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	w := newTestWorld()
	floor(w, -2, 0, 2, 2, 63, stone)

	cow := aimless(NewMob(TypeCow, 1, 0.5, 68.5, 0.5, 1))
	first := (0 - mobGravity) * float64(float32(verticalDrag))
	cow.Tick(w, nil)
	if !closeEnough(cow.VY, first) {
		t.Errorf("vy after one tick = %v, want %v", cow.VY, first)
	}
	if !closeEnough(cow.Y, 68.5) {
		t.Errorf("y after one tick = %v, want 68.5, the resting velocity's move", cow.Y)
	}
	cow.Tick(w, nil)
	if !closeEnough(cow.VY, (first-mobGravity)*float64(float32(verticalDrag))) {
		t.Errorf("vy after two ticks = %v, want %v", cow.VY, (first-mobGravity)*float64(float32(verticalDrag)))
	}
	if !closeEnough(cow.Y, 68.5+first) {
		t.Errorf("y after two ticks = %v, want %v", cow.Y, 68.5+first)
	}
	if cow.FallDistance <= 0 {
		t.Errorf("fall distance during the fall = %v, want it banked", cow.FallDistance)
	}

	for range 400 {
		cow.Tick(w, nil)
		if cow.OnGround {
			break
		}
	}
	if !cow.OnGround {
		t.Fatal("the cow never came to rest on the floor")
	}
	if !closeEnough(cow.Y, 64) {
		t.Errorf("resting y = %v, want the floor's own top face at 64", cow.Y)
	}
	if !closeEnough(cow.VY, first) {
		t.Errorf("resting vy = %v, want the landing's zero less one tick's gravity, %v", cow.VY, first)
	}
	if cow.FallDistance != 0 {
		t.Errorf("fall distance after landing = %v, want it spent", cow.FallDistance)
	}
	if !closeEnough(cow.Health, 9) {
		t.Errorf("health after a %v-block fall = %v, want 9", 68.5-64, cow.Health)
	}
	if !closeEnough(cow.MaxHealth, 10) {
		t.Errorf("max health = %v, want the vanilla 10 of a cow", cow.MaxHealth)
	}

	cow.Tick(w, nil)
	if !cow.OnGround || !closeEnough(cow.Y, 64) || !closeEnough(cow.Health, 9) {
		t.Fatalf("a resting mob did not stay resting: y=%v ground=%v health=%v",
			cow.Y, cow.OnGround, cow.Health)
	}
}

func TestAMobWalkingIntoAWallStopsAtItsFace(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	w := newTestWorld()
	floor(w, 6, -2, 12, 2, 63, stone)
	for _, y := range []int32{64, 65, 66} {
		for z := int32(-6); z <= 6; z++ {
			w.set(9, y, z, stone)
		}
	}

	cow := aimless(NewMob(TypeCow, 1, 10.5, 64, 0.5, 1))
	cow.VX = -1.0
	for range 40 {
		cow.Tick(w, nil)
		if cow.X > 10.46 || cow.X < 10.43 {
			t.Fatalf("x after %v ticks = %v, want it stopped at the wall's face (10.45)",
				cow.Age, cow.X)
		}
	}
	if !cow.OnGround {
		t.Error("the cow pushing a wall is off the ground, want it standing")
	}
}

func TestAMobJumpsUpAOneBlockStep(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	type scene struct {
		name           string
		kind           MobType
		raised         func(x, z int32) bool
		roof           func(x int32) int32
		startZ, tx, tz float64
	}
	straight := func(x, _ int32) bool { return x >= 6 }
	corner := func(x, z int32) bool { return x >= 6 && z >= 1 }
	overStep := func(int32) int32 { return 67 }
	lowOverFloor := func(x int32) int32 {
		if x < 6 {
			return 66
		}
		return 67
	}
	scenes := []scene{
		{"cow, open step", TypeCow, straight, nil, 0.5, 9.5, 0.5},
		{"cow, roofed step", TypeCow, straight, overStep, 0.5, 9.5, 0.5},
		{"cow, corner", TypeCow, corner, nil, -2.5, 9.5, 4.5},
		{"sheep, open step", TypeSheep, straight, nil, 0.5, 9.5, 0.5},
		{"chicken, open step", TypeChicken, straight, nil, 0.5, 9.5, 0.5},
		{"chicken, low roof", TypeChicken, straight, lowOverFloor, 0.5, 9.5, 0.5},
		{"chicken, corner", TypeChicken, corner, nil, -2.5, 9.5, 4.5},
	}
	for _, s := range scenes {
		t.Run(s.name, func(t *testing.T) {
			w := newTestWorld()
			floor(w, -6, -6, 14, 8, 63, stone)
			for x := int32(-6); x <= 14; x++ {
				for z := int32(-6); z <= 8; z++ {
					if s.raised(x, z) {
						w.set(x, 64, z, stone)
					}
					if s.roof != nil {
						w.set(x, s.roof(x), z, stone)
					}
				}
			}

			m := aimless(NewMob(s.kind, 1, 3.5, 64, s.startZ, 1))
			jumped := false
			for range 100 {
				m.seekTo(w, s.tx, 65, s.tz, 1.0, 0)
				wasY := m.Y
				m.Tick(w, nil)
				if !jumped && m.Y > wasY {
					jumped = true
					if rise := m.Y - wasY; math.Abs(rise-0.42) > 1e-6 {
						t.Errorf("the jump's first tick rose %v, want vanilla's whole 0.42", rise)
					}
				}
				if m.OnGround && closeEnough(m.Y, 65) && s.raised(m.cell().X, m.cell().Z) {
					return
				}
			}
			t.Errorf("after 100 ticks the %s is at (%.3f, %.3f, %.3f), want it on top of the step at y=65",
				s.kind, m.X, m.Y, m.Z)
		})
	}
}

func TestAHurtCowPanicsWhileItsHurtIsFresh(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	w := newTestWorld()
	floor(w, -30, -30, 30, 30, 63, stone)

	cow := NewMob(TypeCow, 1, 0.5, 64, 0.5, 2)
	if !cow.TakeAttack(3, rules.DamageTypePlayerAttack, Player{X: 0.5, Y: 64, Z: 1.5}, 0, true).Accepted {
		t.Fatal("the hit did not land")
	}
	if got := cow.LastDamageType(); got != rules.DamageTypePlayerAttack {
		t.Errorf("the hurt's source after the hit = %q, want the swing's own", got)
	}
	startX, startZ := cow.X, cow.Z
	for range 40 {
		cow.Tick(w, nil)
	}
	if math.Hypot(cow.X-startX, cow.Z-startZ) < 1 {
		t.Errorf("the panicked cow ended %v blocks from the hit, want it well into its flee",
			math.Hypot(cow.X-startX, cow.Z-startZ))
	}

	if got := cow.LastDamageType(); got != rules.DamageTypePlayerAttack {
		t.Errorf("the hurt's source after forty ticks = %q, want it still fresh", got)
	}
	cow.Tick(w, nil)
	if got := cow.LastDamageType(); got != 0 {
		t.Errorf("the hurt's source after forty-one ticks = %q, want it spent", got)
	}

	for range 50 {
		cow.Tick(w, nil)
	}
	if panicking(cow) {
		t.Error("the panic outlived the hurt's freshness")
	}
}

func TestAnInvulnerableMobTurnsAsideOrdinaryHarms(t *testing.T) {
	cow := NewMob(TypeCow, 1, 0.5, 64, 0.5, 1)
	cow.Invulnerable = true
	beforeVX, beforeVY, beforeVZ := cow.VX, cow.VY, cow.VZ

	if hurt := cow.HurtByShot(2, -2, 0, 0, HurtSource{ID: 7, Living: true, Player: true}, rules.DamageTypeArrow, nil); hurt.Accepted {
		t.Error("a survival arrow landed on an invulnerable cow")
	}
	if landed := cow.HurtByMobWith(2, rules.DamageTypeMobAttack, NewMob(TypeZombie, 2, 0.5, 64, 0.5, 2), 0, uuid.Nil, nil).Accepted; landed {
		t.Error("a mob's blow landed on an invulnerable cow")
	}
	if cow.VX != beforeVX || cow.VY != beforeVY || cow.VZ != beforeVZ {
		t.Errorf("a refused arrow or blow shoved the cow to (%v, %v, %v), want (%v, %v, %v)",
			cow.VX, cow.VY, cow.VZ, beforeVX, beforeVY, beforeVZ)
	}
	cow.HurtByCausedBlast(2, -1, 0, 0, rules.DamageTypeExplosion, HurtSource{})
	if cow.Health != 10 {
		t.Errorf("an invulnerable cow lost health to ordinary harms: %v", cow.Health)
	}
	if cow.VX != beforeVX-1 || cow.VY != beforeVY || cow.VZ != beforeVZ {
		t.Errorf("the blast shoved the cow to (%v, %v, %v), want (%v, %v, %v)",
			cow.VX, cow.VY, cow.VZ, beforeVX-1, beforeVY, beforeVZ)
	}

	if hurt := cow.HurtByShot(2, 0, 0, 0, HurtSource{ID: 7, Living: true, Player: true, Creative: true}, rules.DamageTypeArrow, nil); !hurt.Accepted {
		t.Error("a creative arrow was turned aside by the flag")
	}
	if cow.Health >= 10 {
		t.Errorf("a creative arrow left the cow at %v, want it hurt", cow.Health)
	}

	fresh := NewMob(TypeCow, 3, 0.5, 64, 0.5, 1)
	fresh.Invulnerable = true
	if hurt := fresh.HurtByWorld(2, rules.DamageTypeOutOfWorld); !hurt.Accepted {
		t.Error("out_of_world was turned aside by the flag")
	}
}

func panicking(m *Mob) bool { return panicOf(m) != nil }

func panicOf(m *Mob) *panicGoal {
	for _, g := range m.ai.running {
		if p, ok := g.Goal.(*panicGoal); ok {
			return p
		}
	}
	return nil
}

func panicLegs(t *testing.T, cow *Mob, w testWorld, legsWanted int) (legs int, angles []float64) {
	t.Helper()
	lastX, lastZ := 0.0, 0.0
	for cycle := 0; cycle < 3 && legs < legsWanted; cycle++ {
		foot := cow.cell()
		w.set(foot.X, foot.Y, foot.Z, defaultState(t, "minecraft:fire"))
		for tick := 0; tick < 300 && legs < legsWanted; tick++ {
			cow.Health = cow.MaxHealth
			wasX, wasZ := cow.X, cow.Z
			cow.Tick(w, nil)
			if g := panicOf(cow); g != nil && (g.fleeX != lastX || g.fleeZ != lastZ) {
				legs++
				angles = append(angles, math.Atan2(g.fleeZ-wasZ, g.fleeX-wasX))
				lastX, lastZ = g.fleeX, g.fleeZ
			}
			if cow.Dead {
				t.Fatal("the burning cow died in its legs")
			}
			if cow.FireTicks == 0 && cow.LastDamageType() == 0 {
				break
			}
		}
	}
	return legs, angles
}

func TestAKnockbackShovesAMobAwayFromTheHit(t *testing.T) {
	cow := NewMob(TypeCow, 1, 5.5, 64, 0.5, 1)
	cow.OnGround = true

	if !cow.TakeAttack(1, rules.DamageTypePlayerAttack, Player{X: 7.5, Y: 64, Z: 0.5}, 0, true).Accepted {
		t.Fatal("the first hit did not land")
	}
	if !closeEnough(cow.VX, -knockbackStrength) || !closeEnough(cow.VY, knockbackStrength) || cow.VZ != 0 {
		t.Errorf("knockback velocity = (%v, %v, %v), want (%v, %v, 0)",
			cow.VX, cow.VY, cow.VZ, -knockbackStrength, knockbackStrength)
	}

	before := cow.VX
	if !cow.TakeAttack(5, rules.DamageTypePlayerAttack, Player{X: 5.6, Y: 64, Z: 0.5}, 0, true).Accepted {
		t.Error("a hit of five with four of excess over the last hurt was absorbed outright")
	}
	if cow.VX != before {
		t.Errorf("a window-softened hit changed the velocity: %v, want %v", cow.VX, before)
	}
	if cow.Health != cow.MaxHealth-1-4 {
		t.Errorf("a hit of five over the last hurt's one left %v health, want the excess's %v",
			cow.Health, cow.MaxHealth-1-4)
	}

	hen := NewMob(TypeChicken, 2, 5.5, 64, 0.5, 7)
	hen.OnGround = true
	if !hen.TakeAttack(1, rules.DamageTypePlayerAttack, Player{X: hen.X, Y: hen.Y + 2, Z: hen.Z}, 0, true).Accepted {
		t.Fatal("the overhead hit did not land")
	}
	if got := math.Hypot(hen.VX, hen.VZ); !closeEnough(got, knockbackStrength) {
		t.Errorf("an overhead hit shoved along the ground at %v, want the random direction's %v", got, knockbackStrength)
	}
	if hen.VY != knockbackStrength {
		t.Errorf("an overhead hit jumped at %v, want the vanilla push up", hen.VY)
	}
}

func TestABabyIsTheSmallerBoxItsKindGrowsOutOf(t *testing.T) {
	hen := NewMob(TypeChicken, 1, 0.5, 64, 0.5, 1)
	if hen.BbWidth() != 0.4 || hen.BbHeight() != 0.7 || !closeEnough(hen.EyeHeight(), 0.644) {
		t.Fatalf("the grown chicken's measures are not the grown ones: %v %v %v",
			hen.BbWidth(), hen.BbHeight(), hen.EyeHeight())
	}
	hen.SetBaby(true)
	if !hen.IsBaby() {
		t.Fatal("a hen set baby is no baby")
	}
	if !closeEnough(hen.BbWidth(), 0.3) || !closeEnough(hen.BbHeight(), 0.4) || !closeEnough(hen.EyeHeight(), 0.28125) {
		t.Errorf("the chick's measures = %v %v %v, want the 0.3 by 0.4 box with its eyes 0.28125 up",
			hen.BbWidth(), hen.BbHeight(), hen.EyeHeight())
	}
	hen.SetBaby(false)
	if hen.IsBaby() || hen.BbWidth() != 0.4 || !closeEnough(hen.EyeHeight(), 0.644) {
		t.Error("a grown hen did not come back to the grown measures")
	}

	zombie := NewMob(TypeZombie, 2, 0.5, 64, 0.5, 2)
	if !closeEnough(zombie.Pace(), float64(float32(0.23))) {
		t.Errorf("the grown zombie's pace = %v, want the vanilla 0.23", zombie.Pace())
	}
	zombie.SetBaby(true)
	if !closeEnough(zombie.BbWidth(), 0.49) || !closeEnough(zombie.BbHeight(), 0.98) || !closeEnough(zombie.EyeHeight(), 0.775) {
		t.Errorf("the baby zombie's box = %v by %v with its eyes %v up, want the vanilla baby's",
			zombie.BbWidth(), zombie.BbHeight(), zombie.EyeHeight())
	}
	if !closeEnough(zombie.Pace(), float64(float32(0.23))*1.5) {
		t.Errorf("the baby zombie's pace = %v, want the haste's half again 0.345", zombie.Pace())
	}

	calf := NewMob(TypeCow, 3, 0.5, 64, 0.5, 3)
	calf.SetBaby(true)
	if !closeEnough(calf.BbWidth(), 0.45) || !closeEnough(calf.BbHeight(), 0.7) || !closeEnough(calf.EyeHeight(), 0.69) {
		t.Errorf("the calf's box = %v by %v with its eyes %v up, want the vanilla calf's",
			calf.BbWidth(), calf.BbHeight(), calf.EyeHeight())
	}

	spider := NewMob(TypeSpider, 4, 0.5, 64, 0.5, 4)
	spider.SetBaby(true)
	if spider.IsBaby() {
		t.Error("a spider read as a baby")
	}
	if spider.BbWidth() != 1.4 || spider.BbHeight() != 0.9 {
		t.Errorf("the spider's box = %v by %v, want the grown one it has no baby of", spider.BbWidth(), spider.BbHeight())
	}
}

func TestAPigFollowsAPlayerHoldingACarrot(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	w := newTestWorld()
	floor(w, -30, -30, 30, 30, 63, stone)

	pig := NewMob(TypePig, 1, 0.5, 64, 0.5, 2)
	stoneHand := Player{X: 0.5, Y: 64, Z: 6.5, HeldItem: protocol.ItemStack{ItemID: itemID(t, "minecraft:stone"), Count: 1}}
	for range 100 {
		pig.Tick(w, []Player{stoneHand})
	}
	if drifted := math.Hypot(pig.X-0.5, pig.Z-0.5); drifted > 0.5 {
		t.Errorf("the pig drifted %v toward a player holding stone, want it unmoved", drifted)
	}

	carrotHand := Player{X: 0.5, Y: 64, Z: 6.5, HeldItem: protocol.ItemStack{ItemID: itemID(t, "minecraft:carrot"), Count: 1}}
	for range 200 {
		pig.Tick(w, []Player{carrotHand})
	}
	if distance := math.Hypot(pig.X-carrotHand.X, pig.Z-carrotHand.Z); distance > 3 {
		t.Errorf("the pig stands %v from the player holding a carrot, want it come along", distance)
	}
}

func temptingOnly(m *Mob) *Mob {
	m.ai = goalSelector{}
	m.ai.wire(goalEntry{&temptGoal{m: m}, priorityTempt, dynamicGoalFlags, goalAlternateTicks})
	return m
}

func TestAMobOutOfHealthDiesAndItsTickSaysSo(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	w := newTestWorld()
	floor(w, -10, -10, 10, 10, 63, stone)

	cow := NewMob(TypeCow, 1, 0.5, 64, 0.5, 3)
	if cow.Dead {
		t.Fatal("a fresh cow is dead, want it alive with its ten")
	}
	if !cow.TakeAttack(6, rules.DamageTypePlayerAttack, Player{X: 2.5, Y: 64, Z: 0.5}, 0, true).Accepted {
		t.Fatal("the first hit did not land")
	}
	if cow.Dead || cow.Health != 4 {
		t.Fatalf("after six off ten: dead=%v health=%v, want alive at four", cow.Dead, cow.Health)
	}
	for range hurtCooldown + 1 {
		cow.Tick(w, nil)
	}
	if !cow.TakeAttack(4, rules.DamageTypePlayerAttack, Player{X: 2.5, Y: 64, Z: 0.5}, 0, true).Accepted {
		t.Fatal("the mortal hit did not land")
	}
	if !cow.Dead || cow.Health != 0 {
		t.Fatalf("after the last four: dead=%v health=%v, want dead at zero", cow.Dead, cow.Health)
	}
	if cow.TakeAttack(1, rules.DamageTypePlayerAttack, Player{X: 2.5, Y: 64, Z: 0.5}, 0, true).Accepted {
		t.Error("a hit on a dead mob landed, want it refused")
	}

	events := cow.Tick(w, nil)
	if len(events) != 1 || events[0].Kind != MobDied || events[0].Mob != cow {
		t.Fatalf("a dead mob's tick reported %v, want its one death", events)
	}
	if morbid := cow.Tick(w, nil); len(morbid) != 0 {
		t.Errorf("a dead mob ticked twice: %v, want death told once", morbid)
	}
}

func fallFrom(t *testing.T, y float64, in *effect.Instance) *Mob {
	t.Helper()
	w := newTestWorld()
	floor(w, -2, 0, 2, 2, 63, defaultState(t, "minecraft:stone"))
	cow := aimless(NewMob(TypeCow, 1, 0.5, y, 0.5, 1))
	if in != nil {
		if _, ok := cow.AddEffect(*in); !ok {
			t.Fatal("the cow refused the effect")
		}
	}
	for range 2000 {
		cow.Tick(w, nil)
		if cow.OnGround {
			break
		}
	}
	return cow
}

func TestSlowFallingSparesAMobTheFall(t *testing.T) {
	slow := effect.New(registry.MustMobEffect("minecraft:slow_falling"), 100000, 0, false, true, true)
	cow := fallFrom(t, 84, &slow)
	if !cow.OnGround {
		t.Fatal("the slow-falling cow never landed")
	}
	if cow.Health != 10 {
		t.Errorf("health after a slow fall = %v, want it unhurt", cow.Health)
	}
	if bare := fallFrom(t, 84, nil); bare.Health >= 10 {
		t.Errorf("the control cow took no damage from twenty blocks")
	}
}

func TestLevitationLiftsAMob(t *testing.T) {
	w := newTestWorld()
	floor(w, -2, 0, 2, 2, 63, defaultState(t, "minecraft:stone"))
	cow := aimless(NewMob(TypeCow, 1, 0.5, 70, 0.5, 1))
	cow.FallDistance = 5
	lev := effect.New(registry.MustMobEffect("minecraft:levitation"), 100000, 1, false, true, true)
	cow.AddEffect(lev)
	cow.Tick(w, nil)
	if want := (0 + (0.05*2-0)*0.2) * verticalDrag; !closeEnough(cow.VY, want) {
		t.Errorf("vy after one tick = %v, want %v", cow.VY, want)
	}
	if cow.FallDistance != 0 {
		t.Errorf("fall distance under levitation = %v, want it written off", cow.FallDistance)
	}
	for range 40 {
		cow.Tick(w, nil)
	}
	if cow.Y <= 70 {
		t.Errorf("y after 41 ticks of levitation = %v, want it risen above 70", cow.Y)
	}
}

func TestAHappyGhastlingFlies(t *testing.T) {
	w := newTestWorld()
	stone := defaultState(t, "minecraft:stone")
	floor(w, -2, 0, 2, 2, 63, stone)

	ghastling := NewMob(TypeHappyGhast, 1, 0.5, 100, 0.5, 1)
	ghastling.SetBaby(true)

	startX, startZ := ghastling.X, ghastling.Z
	for tick := range 100 {
		ghastling.Tick(w, nil)
		if ghastling.Y < 70 {
			t.Fatalf("the ghastling fell to %v after %d ticks, want it holding its height", ghastling.Y, tick)
		}
	}
	if math.Abs(ghastling.X-startX) < 0.1 && math.Abs(ghastling.Z-startZ) < 0.1 {
		t.Errorf("the ghastling stayed on its cell at (%v, %v), want it to drift off", ghastling.X, ghastling.Z)
	}
}

func TestAPlayersHitKnocksAMobLikeLivingEntityKnockback(t *testing.T) {
	zombie := NewMob(TypeZombie, 1, 0.5, 70, 0.5, 1)
	zombie.OnGround = false
	zombie.VX, zombie.VY = 0.6, -0.5
	if hurt := zombie.TakeAttack(1, rules.DamageTypePlayerAttack, Player{X: 3.5, Y: 70, Z: 0.5}, 0, true); !hurt.Accepted {
		t.Fatal("the hit did not land")
	}
	if want := 0.3 - knockbackStrength; !closeEnough(zombie.VX, want) {
		t.Errorf("VX = %v, want half the old motion under the push %v", zombie.VX, want)
	}
	if !closeEnough(zombie.VY, -0.5) {
		t.Errorf("an airborne zombie's VY = %v, want its own -0.5 kept", zombie.VY)
	}

	ground := NewMob(TypeZombie, 2, 0.5, 64, 0.5, 2)
	ground.OnGround = true
	ground.VY = 0.1
	ground.TakeAttack(1, rules.DamageTypePlayerAttack, Player{X: 3.5, Y: 64, Z: 0.5}, 0, true)
	if !closeEnough(ground.VY, 0.4) {
		t.Errorf("a grounded zombie's VY = %v, want the cap 0.4", ground.VY)
	}

	over := NewMob(TypeZombie, 3, 0.5, 64, 0.5, 3)
	over.OnGround = true
	over.TakeAttack(1, rules.DamageTypePlayerAttack, Player{X: 0.5, Y: 66, Z: 0.5}, 0, true)
	if h := math.Hypot(over.VX, over.VZ); !closeEnough(h, knockbackStrength) {
		t.Errorf("a hit from overhead pushed %v sideways, want %v in a random direction", h, knockbackStrength)
	}
}

func TestKnockbackResistanceScalesAMobsShove(t *testing.T) {
	golem := NewMob(TypeIronGolem, 1, 0.5, 64, 0.5, 1)
	golem.OnGround = true
	if hurt := golem.TakeAttack(1, rules.DamageTypePlayerAttack, Player{X: 3.5, Y: 64, Z: 0.5}, 0.5, true); !hurt.Accepted {
		t.Fatal("the hit did not land")
	}
	if golem.VX != 0 || golem.VZ != 0 || golem.VY != 0 {
		t.Errorf("an iron golem was shoved to (%v, %v, %v)", golem.VX, golem.VY, golem.VZ)
	}
	cow := NewMob(TypeCow, 2, 0.5, 64, 0.5, 2)
	cow.OnGround = true
	cow.TakeAttack(1, rules.DamageTypePlayerAttack, Player{X: 3.5, Y: 64, Z: 0.5}, 0, true)
	if cow.VX == 0 {
		t.Error("a cow with no resistance was not shoved")
	}
}

func TestASpiderPackSharesOneHardEffect(t *testing.T) {
	hard := rules.NewLocalDifficulty(rules.DifficultyHard, 4)
	normal := rules.NewLocalDifficulty(rules.DifficultyNormal, 4)
	pack := func(seed int64, typ MobType, local rules.LocalDifficulty) []*Mob {
		g := NewSpawnGroup(GoDice{rand.New(rand.NewSource(seed))})
		var out []*Mob
		for i := range 3 {
			m := NewMob(typ, int32(i+1), 0.5, 64, 0.5, int64(i+1))
			m.FinalizeSpawn(GoDice{m.Rand}, testBiome("minecraft:plains"), g, local)
			out = append(out, m)
		}
		return out
	}
	rolled := 0
	for seed := range int64(200) {
		spiders := pack(seed, TypeSpider, hard)
		n := len(spiders[0].AllEffects())
		if n > 1 {
			t.Fatalf("seed %d: %d effects on one spider", seed, n)
		}
		for _, m := range spiders {
			all := m.AllEffects()
			if len(all) != n || (n == 1 && (all[0].ID != spiders[0].AllEffects()[0].ID || !all[0].IsInfinite())) {
				t.Fatalf("seed %d: the pack does not share one permanent effect", seed)
			}
		}
		if n == 1 {
			rolled++
		}
		{
			typ := TypeCaveSpider
			for _, m := range pack(seed, typ, hard) {
				if len(m.AllEffects()) != 0 {
					t.Fatalf("seed %d: a cave spider got an effect", seed)
				}
			}
		}
		for _, m := range pack(seed, TypeSpider, normal) {
			if len(m.AllEffects()) != 0 {
				t.Fatalf("seed %d: a normal-difficulty spider got an effect", seed)
			}
		}
	}
	if rolled == 0 || rolled > 60 {
		t.Errorf("%d of 200 hard packs rolled an effect, want about 20", rolled)
	}
}

type movingGate struct {
	to *Mob
	x  float64
}

func (g movingGate) Listening() bool { return true }
func (g movingGate) Ask(*HurtProbe)  { g.to.X = g.x }

func TestAMobBlowShovesFromTheAttackersPositionAfterTheGate(t *testing.T) {
	cow := NewMob(TypeCow, 1, 0.5, 64, 0.5, 1)
	zombie := NewMob(TypeZombie, 2, 2.5, 64, 0.5, 2)
	cow.Gate = movingGate{to: zombie, x: -1.5}
	if !cow.HurtByMobWith(2, rules.DamageTypeMobAttack, zombie, 0, uuid.Nil, nil).Accepted {
		t.Fatal("the blow did not land")
	}
	if cow.VX <= 0 {
		t.Errorf("cow vx = %v, want a shove away from the attacker's new place (+x)", cow.VX)
	}
}

func TestAdultFarmAnimalsUseTheirTypesEyeHeight(t *testing.T) {
	for _, c := range []struct {
		t    MobType
		want float64
	}{{TypeCow, 1.3}, {TypeMooshroom, 1.3}, {TypeSheep, 1.235}, {TypeChicken, 0.644}} {
		if got := NewMob(c.t, 1, 0, 0, 0, 1).EyeHeight(); got != c.want {
			t.Errorf("type %v: EyeHeight = %v, want %v", c.t, got, c.want)
		}
	}
}
