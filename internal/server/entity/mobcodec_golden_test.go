package entity

import (
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const goldenFirstLoad = `{Health:7f,AbsorptionAmount:2f,Air:100s,Invulnerable:1b,Silent:1b,NoGravity:1b,Glowing:1b,TicksFrozen:30,
HasVisualFire:1b,data:{a:1b},equipment:{mainhand:{id:"minecraft:stone",count:2}},CanPickUpLoot:1b,PersistenceRequired:1b,
drop_chances:{mainhand:0.5f},LeftHanded:1b,NoAI:1b,Age:-100,ForcedAge:20,InLove:50,Owner:[I;1,2,3,4],CollarColor:3b,Sitting:1b,
hive_pos:[I;1,64,2],flower_pos:[I;3,64,4],HasNectar:1b,HasStung:1b,TicksSincePollination:9,CannotEnterHiveTicks:8,CropsGrownSincePollination:2,
MainGene:"weak",HiddenGene:"weak",Size:2,Sheared:1b,Color:5b,RabbitType:2,Temper:30,Tame:1b,Bred:1b,home_pos:[I;5,60,5],home_radius:12,
active_effects:[{id:"minecraft:speed",amplifier:1b,duration:600}],patrol_target:[I;7,64,7],PatrolLeader:1b,Johnny:1b,Strength:3,
Xp:4,anger_end_time:5000L,angry_at:[I;5,6,7,8],GotFish:1b,Moistness:2000,PuffState:1,type:"large",FromBucket:1b}`

const goldenSecondLoad = `{Health:18f,attributes:[{id:"minecraft:max_health",base:10d}],CanPickUpLoot:0b,CollarColor:9b,MainGene:"normal",HiddenGene:"normal",Sheared:0b,Age:40,hive_pos:[I;9,9,9],Air:50s}`

func TestMobCodecGolden(t *testing.T) {
	var got strings.Builder
	for id := range registry.EntityTypeCount {
		kind := MobType(id)
		if !KnownMobKind(kind) {
			continue
		}
		m := NewMob(kind, 1, 0.5, 64, 0.5, 7)
		for _, text := range []string{goldenFirstLoad, goldenSecondLoad} {
			tag, err := nbt.ParseSNBT(text)
			if err != nil {
				t.Fatal(err)
			}
			m.LoadFrom(tag, newTestWorld(), func() int64 { return 1000 })
		}
		out := nbt.Compound{}
		m.SaveTo(out, func() int64 { return 1000 })
		data, err := nbt.Encode("", out)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&got, "%s %s\n", kind.Name(), hex.EncodeToString(data))
	}
	const path = "testdata/mobcodec_golden.txt"
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(path, []byte(got.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != string(want) {
		gotLines, wantLines := strings.Split(got.String(), "\n"), strings.Split(string(want), "\n")
		for i := range min(len(gotLines), len(wantLines)) {
			if gotLines[i] != wantLines[i] {
				t.Errorf("saved mob differs: %s", strings.SplitN(gotLines[i], " ", 2)[0])
			}
		}
	}
}
