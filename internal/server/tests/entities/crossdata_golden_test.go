package entities

import (
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

var printGolden = flag.Bool("print-golden", false, "")

func TestGoldenDataMergeAndCrossDimensionTeleport(t *testing.T) {
	const golden = "testdata/crossdata.golden"
	kinds := []struct{ typ, summon, merge string }{
		{"cow", `{}`, `{CustomName:'"x"',Glowing:1b,Health:5f,Invulnerable:1b}`},
		{"item", `{Item:{id:"minecraft:stone",count:3}}`, `{Item:{id:"minecraft:dirt",count:2},Age:100s,Glowing:1b}`},
		{"arrow", `{}`, `{crit:1b,Glowing:1b}`},
		{"experience_orb", `{}`, `{Value:7s,Glowing:1b}`},
		{"tnt", `{fuse:60s}`, `{fuse:40s,block_state:{Name:"minecraft:stone"},Glowing:1b}`},
		{"falling_block", `{BlockState:{Name:"minecraft:sand"},NoGravity:1b}`, `{BlockState:{Name:"minecraft:gravel"},Glowing:1b}`},
		{"snowball", `{NoGravity:1b}`, `{Glowing:1b,Item:{id:"minecraft:egg",count:1}}`},
		{"armor_stand", `{}`, `{ShowArms:1b,Pose:{Head:[10f,0f,0f]},equipment:{head:{id:"minecraft:stone"}},CustomName:'"x"'}`},
		{"mannequin", `{}`, `{equipment:{head:{id:"minecraft:stone"}},CustomName:'"x"',Glowing:1b}`},
		{"end_crystal", `{}`, `{ShowBottom:0b,Glowing:1b}`},
		{"area_effect_cloud", `{Duration:-1,WaitTime:0,Radius:2f}`, `{Radius:4f,Glowing:1b,CustomName:'"x"'}`},
		{"evoker_fangs", `{}`, `{Warmup:5,Glowing:1b,CustomName:'"x"'}`},
		{"eye_of_ender", `{}`, `{Glowing:1b,CustomName:'"x"'}`},
		{"lightning_bolt", `{}`, `{Glowing:1b,CustomName:'"x"'}`},
		{"firework_rocket", `{LifeTime:100000}`, `{ShotAtAngle:1b,Glowing:1b,CustomName:'"x"'}`},
		{"painting", `{variant:"minecraft:kebab",facing:2b}`, `{variant:"minecraft:pool",Glowing:1b,CustomName:'"x"'}`},
		{"item_frame", `{Facing:2b}`, `{Item:{id:"minecraft:stone",count:1},ItemRotation:2b,Glowing:1b}`},
		{"leash_knot", `{}`, `{Glowing:1b,CustomName:'"x"'}`},
		{"oak_boat", `{}`, `{Glowing:1b,CustomName:'"x"'}`},
		{"minecart", `{}`, `{Glowing:1b,CustomName:'"x"'}`},
		{"text_display", `{text:'"a"'}`, `{text:'"b"',Glowing:1b}`},
	}
	var mu sync.Mutex
	got := map[string][]string{}
	t.Run("kinds", func(t *testing.T) {
		for _, k := range kinds {
			t.Run(k.typ, func(t *testing.T) {
				t.Parallel()
				typ, ok := registry.EntityTypeID("minecraft:" + k.typ)
				if !ok {
					t.Fatalf("no entity type %s", k.typ)
				}
				srv, connect := servertest.Start(t, servertest.CrossingTestConfig(t), servertest.OpsListing(t, "Op"))
				c := connect().Join("Op")
				c.ChatCommand("gamerule spawn_mobs false")
				c.Settle()
				servertest.HoldTicks(t, srv)
				r := servertest.NewMetadataRecorder(t, srv, c)
				var lines []string
				note := func(label string, id int32, packets []servertest.PushedPacket) {
					for _, p := range packets {
						rd := protocol.NewReader(p.Data)
						switch p.Id {
						case protocol.IDPlaySpawnEntity:
							sid := rd.ReadVarInt()
							rd.ReadUUID()
							if rd.ReadVarInt() == typ {
								rest := p.Data[len(p.Data)-rd.Remaining():]
								lines = append(lines, fmt.Sprintf("%s spawn id=%t %x", label, sid == id, rest))
							}
						case protocol.IDPlayEntityMetadata, protocol.IDPlayEntityEquipment, protocol.IDPlaySetEntityMotion,
							protocol.IDPlaySetEntityLink, protocol.IDPlayTeleportEntity, protocol.IDPlayTeleportEntityRelative,
							protocol.IDPlayEntityPosition, protocol.IDPlayEntityPositionRot, protocol.IDPlayEntityRotation:
							if rd.ReadVarInt() == id {
								lines = append(lines, fmt.Sprintf("%s %#x %s", label, p.Id, hex.EncodeToString(p.Data[len(p.Data)-rd.Remaining():])))
							}
						case protocol.IDPlayRemoveEntities:
							n := rd.ReadVarInt()
							for range n {
								if rd.ReadVarInt() == id {
									lines = append(lines, label+" remove")
								}
							}
						}
					}
				}
				srv.RunLine("execute in minecraft:the_nether run forceload add 0 0")
				packets := r.Run(fmt.Sprintf(`summon minecraft:%s 5.5 64 5.5 {Tags:["g"],UUID:[I;1,2,3,4],%s`, k.typ, strings.TrimPrefix(k.summon, "{")))
				id := servertest.SpawnedID(packets, typ)
				if id == 0 {
					t.Fatalf("summoning %s sent no spawn", k.typ)
				}
				note("summon", id, packets)
				note("summon", id, r.Read(3))
				note("merge", id, r.Run(`data merge entity @e[tag=g,limit=1] `+k.merge))
				note("merge", id, r.Read(3))
				note("tp", id, r.Run(`execute in minecraft:the_nether run tp @e[tag=g,limit=1] 5.5 64 5.5`))
				note("tp", id, r.Read(3))
				servertest.UntilTicks(t, srv, 200, k.typ+" to arrive in the nether", func() bool {
					return len(srv.RunLine(`execute in minecraft:the_nether if entity @e[tag=g]`)) > 0
				})
				for _, tx := range srv.RunLine(`execute in minecraft:the_nether run data get entity @e[tag=g,limit=1]`) {
					lines = append(lines, "arrived "+tx.Plain())
				}
				mu.Lock()
				got[k.typ] = lines
				mu.Unlock()
			})
		}
	})
	if t.Failed() {
		return
	}
	var names []string
	for n := range got {
		names = append(names, n)
	}
	sort.Strings(names)
	var out strings.Builder
	for _, n := range names {
		fmt.Fprintf(&out, "== %s\n%s\n", n, strings.Join(got[n], "\n"))
	}
	if *printGolden {
		fmt.Printf("GOLDEN-BEGIN\n%sGOLDEN-END\n", out.String())
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != out.String() {
		wl, gl := strings.Split(string(want), "\n"), strings.Split(out.String(), "\n")
		for i := range min(len(wl), len(gl)) {
			if wl[i] != gl[i] {
				t.Fatalf("line %d differs:\nwant %s\n got %s", i+1, wl[i], gl[i])
			}
		}
		t.Fatalf("length differs: want %d lines, got %d", len(wl), len(gl))
	}
}
