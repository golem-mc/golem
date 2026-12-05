package sounds

import (
	"github.com/golem-mc/golem/internal/server/servertest"

	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

type ambientKind struct {
	name       string
	at         [3]float64
	spawnType  int32
	sound      string
	category   int32
	wantVolume float32
}

var ambientTestKinds = []ambientKind{
	{"cow", [3]float64{2.5, 64, 1.5}, protocol.EntityTypeCow,
		"minecraft:entity.cow.ambient", protocol.SoundCategoryNeutral, 0.4},
	{"pig", [3]float64{-2.5, 64, 1.5}, protocol.EntityTypePig,
		"minecraft:entity.pig.ambient", protocol.SoundCategoryNeutral, 1.0},
	{"sheep", [3]float64{1.5, 64, -2.5}, protocol.EntityTypeSheep,
		"minecraft:entity.sheep.ambient", protocol.SoundCategoryNeutral, 1.0},
	{"chicken", [3]float64{-1.5, 64, -2.5}, protocol.EntityTypeChicken,
		"minecraft:entity.chicken.ambient", protocol.SoundCategoryNeutral, 1.0},
	{"zombie", [3]float64{2.5, 64, -14.5}, protocol.EntityTypeZombie,
		"minecraft:entity.zombie.ambient", protocol.SoundCategoryHostile, 1.0},
}

func checkAmbient(t *testing.T, what string, k ambientKind, x, y, z, category int32, volume, pitch float32) {
	t.Helper()
	if category != k.category {
		t.Errorf("the %s's moan played in category %d, want %d", what, category, k.category)
	}
	if volume != k.wantVolume {
		t.Errorf("the %s's moan played at volume %v, want the kind's %v", what, volume, k.wantVolume)
	}
	if pitch < 0.79 || pitch > 1.21 {
		t.Errorf("the %s's moan played at pitch %v, want the voice's own spread around one", what, pitch)
	}
	if y < 64*8-16 || y > 64*8+16 {
		t.Errorf("the %s's moan played at y=%d eighths, want the floor it stands on", what, y)
	}
	if dx := x - int32(k.at[0]*8); dx < -64*8 || dx > 64*8 {
		t.Errorf("the %s's moan played %d eighths from where it was planted, want it near the body", what, dx)
	}
	if dz := z - int32(k.at[2]*8); dz < -64*8 || dz > 64*8 {
		t.Errorf("the %s's moan played %d eighths from where it was planted, want it near the body", what, dz)
	}
}

func TestAPlantedAnimalMoansWithTheAmbientSoundOfItsKind(t *testing.T) {
	t.Parallel()

	for _, k := range ambientTestKinds {
		if _, ok := registry.SoundEventID(k.sound); !ok {
			t.Fatalf("the sound registry carries no %s", k.sound)
		}
	}

	srv, connect := servertest.Start(t, servertest.MobTestConfig())
	srv.StopTick()
	srv.SetDayTime(18000)
	c := connect().Join("Shepherd")

	pending := map[string]bool{}
	for _, k := range ambientTestKinds {
		id := srv.SpawnMob("minecraft:"+k.name, k.at[0], k.at[1], k.at[2])
		c.ExpectMobSpawn(k.spawnType)
		srv.SetMobSoundVariant(id, "minecraft:classic")
		pending[k.name] = true
	}

	for tick := 0; tick < servertest.AmbientTicks && len(pending) > 0; tick += 10 {
		srv.TickMobs(10)
		c.ReadTicks(srv, 0, func(id int32, data []byte) bool {
			if id != protocol.IDPlaySoundEffect {
				return false
			}
			name, category, x, y, z, volume, pitch := servertest.ReadAmbient(t, data)
			for _, k := range ambientTestKinds {
				if !pending[k.name] || name != k.sound {
					continue
				}
				delete(pending, k.name)
				checkAmbient(t, k.name, k, x, y, z, category, volume, pitch)
			}
			return false
		})
	}
	for _, k := range ambientTestKinds {
		if pending[k.name] {
			t.Errorf("the %s never moaned within %d ticks, want its %s", k.name, servertest.AmbientTicks, k.sound)
		}
	}
}
