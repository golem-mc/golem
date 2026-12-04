package entity

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"testing"

	"github.com/golem-mc/golem/nbt"
)

func TestMobSaveGolden(t *testing.T) {
	now := func() int64 { return 1000 }
	var seen []MobType
	for typInt, kind := range kinds {
		typ := MobType(typInt)
		if kind != nil {
			seen = append(seen, typ)
		}
	}
	slices.Sort(seen)
	for _, typ := range seen {
		m := NewMob(typ, 1, 0.5, 64, 0.5, 7)
		tag := nbt.NewOrderedCompound(64)
		m.SaveWith(tag, now, nil, nil, nil, nil)
		data, err := nbt.Encode("", tag)
		if err != nil {
			t.Fatalf("%s: save: %v", typ.Name(), err)
		}
		sum := sha256.Sum256(data)
		got := hex.EncodeToString(sum[:])
		if old, ok := mobSaveGoldenHashes[typ]; !ok || got != old {
			t.Fatalf("%s: save hash = %s, recorded %q", typ.Name(), got, old)
		}

		wrongTypedSaveKeys := map[string]bool{
			"AbsorptionAmount": true, "Age": true, "ForcedAge": true, "AgeLocked": true,
			"InLove": true, "LoveCause": true, "Size": true, "IsBaby": true,
			"InWaterTime": true, "ExplosionPower": true, "ExplosionRadius": true,
			"ignited": true, "SpellTicks": true, "anchor_pos": true, "size": true,
			"anger_end_time": true, "angry_at": true, "hive_pos": true, "flower_pos": true,
			"home_pos": true, "bound_pos": true, "life_ticks": true, "Johnny": true,
			"AttackTick": true, "variant": true, "Variant": true, "sound_variant": true,
			"type": true, "Type": true, "VillagerData": true,
			"VillagerDataFinalized": true, "AssignProfessionWhenSpawned": true,
		}
		wrong := nbt.Compound{}
		for key := range wrongTypedSaveKeys {
			wrong[key] = nbt.String("wrong")
		}
		loaded := NewMob(typ, 2, 1.5, 64, 1.5, 8)
		loaded.LoadFrom(wrong, nil, now)
		round := nbt.NewOrderedCompound(64)
		loaded.SaveWith(round, now, nil, nil, nil, nil)
		roundData, err := nbt.Encode("", round)
		if err != nil {
			t.Fatalf("%s: round-trip save: %v", typ.Name(), err)
		}
		sum = sha256.Sum256(roundData)
		got = hex.EncodeToString(sum[:])
		if old, ok := mobRoundTripGoldenHashes[typ]; !ok || got != old {
			t.Fatalf("%s: round-trip hash = %s, recorded %q", typ.Name(), got, old)
		}
	}
}
