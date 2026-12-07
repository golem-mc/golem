package entity

import (
	"math/rand"
	"testing"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestParrotVariantsAreRolledAndSaved(t *testing.T) {
	seen := map[int]bool{}
	for i := range 200 {
		m := NewMob(TypeParrot, int32(i+1), 0, 64, 0, int64(i))
		m.FinalizeSpawn(GoDice{m.Rand}, testBiome("minecraft:jungle"), nil, rules.LocalDifficulty{})
		seen[m.Parrot.Variant] = true
	}
	if len(seen) != parrotVariants {
		t.Fatalf("rolled variants %v, want all %d", seen, parrotVariants)
	}
	m := NewMob(TypeParrot, 1, 0, 64, 0, 1)
	m.SetParrotVariant(4)
	saved := nbt.Compound{}
	m.SaveTo(saved, nil)
	back := NewMob(TypeParrot, 2, 0, 64, 0, 2)
	back.LoadFrom(saved, nil, nil)
	if back.Parrot.Variant != 4 {
		t.Fatalf("loaded variant %d, want 4", back.Parrot.Variant)
	}
}

func TestParrotImitationConsumesPitchDraws(t *testing.T) {
	w := flatWorld(t)
	for _, tc := range []struct {
		name   string
		kind   MobType
		silent bool
		sound  registry.Sound
	}{
		{"happy ghast", TypeHappyGhast, false, registry.SoundIntentionallyEmpty},
		{"zombie", TypeZombie, false, registry.SoundEntityParrotImitateZombie},
		{"silent happy ghast", TypeHappyGhast, true, registry.SoundNone},
		{"cow", TypeCow, false, registry.SoundNone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := NewMob(TypeParrot, 1, 0.5, 64, 0.5, 1)
			other := NewMob(tc.kind, 2, 5.5, 64, 0.5, 1)
			other.Silent = tc.silent
			m.SetParrotSoundRandom(rand.New(rand.NewSource(1562)))
			m.Rand = rand.New(rand.NewSource(1))
			own := rand.New(rand.NewSource(1))
			want := rand.New(rand.NewSource(1562))
			if want.Intn(400) != 0 || want.Intn(2) != 0 {
				t.Fatal("seed did not open the imitation gates")
			}
			herd := Mobs{m}
			if tc.kind != TypeCow {
				herd = append(herd, NewMob(TypeCreeper, 3, 18.5, 64, 0.5, 3))
				if want.Intn(2) != 1 {
					t.Fatal("seed did not select the second target")
				}
			}
			herd = append(herd, other)
			for i := range villagerGridMinHerd {
				herd = append(herd, NewMob(TypeCreeper, int32(i+4), float64(40+i), 64, 0.5, int64(i+4)))
			}
			grid := takePushGrid(len(herd), nil)
			defer grid.release()
			grid.build(herd)
			m.push = grid
			var pitch float32
			if tc.sound != registry.SoundNone {
				pitch = (want.Float32()-want.Float32())*0.2 + 1
			}
			tick := tickView{w: w, others: herd}
			m.parrotStep(&tick)
			if tc.sound == registry.SoundNone {
				if len(tick.events) != 0 {
					t.Fatalf("unexpected imitation: %+v", tick.events)
				}
			} else if len(tick.events) != 1 {
				t.Errorf("got %d imitation events, want 1", len(tick.events))
			} else if ev := tick.events[0]; ev.Kind != MobSounded || ev.SoundID != tc.sound || ev.Volume != 0.7 || ev.Pitch != pitch {
				t.Errorf("imitation = %+v, want sound %v at pitch %g", ev, tc.sound, pitch)
			}
			if got, next := m.Parrot.rng.Int63(), want.Int63(); got != next {
				t.Errorf("next level random draw = %d, want %d", got, next)
			}
			if got, next := m.Rand.Int63(), own.Int63(); got != next {
				t.Errorf("next entity random draw = %d, want %d", got, next)
			}
		})
	}
}

func TestParrotAmbientUsesLevelRandomAndEntityPitch(t *testing.T) {
	for _, tc := range []struct {
		name              string
		seed              int64
		peaceful, imitate bool
	}{
		{name: "ambient", seed: 1},
		{name: "imitation", seed: 1744, imitate: true},
		{name: "peaceful", seed: 1744, peaceful: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, entitySeed := range []int64{1, 1744} {
				m := NewMob(TypeParrot, 1, 0, 64, 0, 1)
				m.SetParrotSoundRandom(rand.New(rand.NewSource(tc.seed)))
				m.Parrot.quiet = tc.peaceful
				m.Rand = rand.New(rand.NewSource(entitySeed))
				level := rand.New(rand.NewSource(tc.seed))
				own := rand.New(rand.NewSource(entitySeed))
				want := registry.SoundEntityParrotAmbient
				if !tc.peaceful {
					roll := level.Intn(1000)
					if (roll == 0) != tc.imitate {
						t.Fatal("seed did not choose expected ambient branch")
					}
				}
				if tc.imitate {
					want = parrotImitationSounds[level.Intn(len(parrotImitationSounds))]
				}
				m.Sounds()
				sound, volume, pitch := m.AmbientVoice()
				wantPitch := (own.Float32()-own.Float32())*0.2 + 1
				if sound != want || volume != 1 || pitch != wantPitch {
					t.Errorf("ambient = %v/%g/%g, want %v/1/%g", sound, volume, pitch, want, wantPitch)
				}
				if got, next := m.Parrot.rng.Int63(), level.Int63(); got != next {
					t.Errorf("next level draw = %d, want %d", got, next)
				}
				if got, next := m.Rand.Int63(), own.Int63(); got != next {
					t.Errorf("next entity draw = %d, want %d", got, next)
				}
			}
		})
	}
}
