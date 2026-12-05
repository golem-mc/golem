package entity

import (
	"math/rand"
	"testing"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/server/rules"
)

func TestAWolfShakesFor42DryTicksAndSoundsOnce(t *testing.T) {
	w := newTestWorld()
	m := NewMob(TypeWolf, 1, 0.5, 64, 0.5, 1)
	m.OnGround = true
	m.wolf.wet = true
	sounds, ticks := 0, 0
	for ; m.wolf.wet && ticks < 100; ticks++ {
		for _, ev := range m.wolfWetStep(w, nil) {
			if ev.Kind == MobWolfShakeSound {
				sounds++
			}
		}
	}
	if sounds != 1 {
		t.Errorf("shake sounds = %d, want 1", sounds)
	}
	if ticks != 42 {
		t.Errorf("the wolf dried after %d ticks, want 42", ticks)
	}
}

func TestAStruckWolfTurnsOnItsAttackerAndRalliesThePack(t *testing.T) {
	w := newTestWorld()
	floor64(w, t)
	wolf := NewMob(TypeWolf, 1, 0.5, 64, 0.5, 3)
	packmate := NewMob(TypeWolf, 2, 3.5, 64, 3.5, 4)
	attacker := survivor(7, 5.5)
	wolf.TakeAttack(1, rules.DamageTypePlayerAttack, attacker, 0, true)
	for range 5 {
		wolf.tick(w, []Player{attacker}, []*Mob{packmate})
	}
	if wolf.TargetID != 7 {
		t.Errorf("a struck wolf targeted %d, want 7", wolf.TargetID)
	}
	if packmate.TargetID != 7 {
		t.Errorf("the packmate targeted %d, want 7", packmate.TargetID)
	}
}

func TestAWolfBitesForFour(t *testing.T) {
	w := newTestWorld()
	floor64(w, t)
	wolf := NewMob(TypeWolf, 1, 0.5, 64, 0.5, 3)
	attacker := survivor(7, 1.0)
	wolf.TakeAttack(1, rules.DamageTypePlayerAttack, attacker, 0, true)
	bitten := false
	for i := 0; i < 60 && !bitten; i++ {
		for _, ev := range wolf.Tick(w, []Player{attacker}) {
			if ev.Kind == MobAttackedPlayer {
				bitten = true
				if ev.Damage != 4 {
					t.Errorf("bite = %v, want 4", ev.Damage)
				}
			}
		}
	}
	if !bitten {
		t.Error("the struck wolf never bit")
	}
}

var (
	ownerA = uuid.MustParse("00000000-0000-0000-0000-00000000000a")
	ownerB = uuid.MustParse("00000000-0000-0000-0000-00000000000b")
)

func tameWolf(id int32, x, z float64, owner uuid.UUID) *Mob {
	m := NewMob(TypeWolf, id, x, 64, z, int64(id))
	m.OnGround = true
	m.Tamable.Tame, m.Tamable.Owner = true, owner
	return m
}

func TestATameWolfSitsWithoutItsOwnerAndStandsWithThem(t *testing.T) {
	w := newTestWorld()
	floor64(w, t)
	away := tameWolf(1, 0.5, 0.5, ownerA)
	near := tameWolf(2, 0.5, 0.5, ownerA)
	owner := Player{X: 3.5, Y: 64, Z: 0.5, EntityID: 7, Huntable: true, UUID: ownerA}
	for range 6 {
		away.tick(w, nil, nil)
		near.tick(w, []Player{owner}, nil)
	}
	if !away.Tamable.SittingPose {
		t.Error("a tame wolf without its owner stands")
	}
	if near.Tamable.SittingPose {
		t.Error("a tame wolf beside its owner sits unordered")
	}
	near.ToggleSit()
	for range 6 {
		near.tick(w, []Player{owner}, nil)
	}
	if !near.Tamable.SittingPose {
		t.Error("an ordered wolf stands")
	}
	near.TakeAttack(1, rules.DamageTypePlayerAttack, survivor(9, 3), 0, true)
	for range 6 {
		near.tick(w, []Player{owner}, nil)
	}
	if near.Tamable.OrderedToSit || near.Tamable.SittingPose {
		t.Error("a hurt wolf is still sitting")
	}
}

func TestAWolfTakesItsVariantFromTheBiomeAndItsPackKeepsIt(t *testing.T) {
	for biome, want := range map[string]string{
		"minecraft:forest":                  "minecraft:woods",
		"minecraft:savanna":                 "minecraft:spotted",
		"minecraft:jungle":                  "minecraft:rusty",
		"minecraft:badlands":                "minecraft:striped",
		"minecraft:grove":                   "minecraft:snowy",
		"minecraft:old_growth_pine_taiga":   "minecraft:black",
		"minecraft:snowy_taiga":             "minecraft:ashen",
		"minecraft:old_growth_spruce_taiga": "minecraft:chestnut",
		"minecraft:plains":                  "minecraft:pale",
	} {
		first := NewMob(TypeWolf, 1, 0, 64, 0, 1)
		group := NewSpawnGroup(GoDice{rand.New(rand.NewSource(1))})
		first.FinalizeSpawn(GoDice{first.Rand}, testBiome(biome), group, rules.LocalDifficulty{})
		if first.Variant != want {
			t.Errorf("%s: variant %q, want %q", biome, first.Variant, want)
		}
		next := NewMob(TypeWolf, 2, 0, 64, 0, 2)
		next.FinalizeSpawn(GoDice{next.Rand}, testBiome("minecraft:desert"), group, rules.LocalDifficulty{})
		if next.Variant != want {
			t.Errorf("%s: the pack's next wolf is %q, want %q", biome, next.Variant, want)
		}
		if first.SoundVariant == "" {
			t.Errorf("%s: no sound variant", biome)
		}
	}
}

func spawnGroundCases(t *testing.T, typ MobType, cases map[string]bool) {
	t.Helper()
	rng := rand.New(rand.NewSource(1))
	for ground, want := range cases {
		w := newSpawnTestWorld()
		w.sky = 15
		floor(w.testWorld, -4, -4, 4, 4, 63, defaultState(t, ground))
		if got := validSpawnPositionAt(w, GoDice{rng}, typ, 0.5, 64, 0.5, 0, CategoryCreature); got != want {
			t.Errorf("%v on %s = %v, want %v", typ, ground, got, want)
		}
	}
}
