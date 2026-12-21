package commands

import (
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestNonMobBodiesKeepTeleportAndRotateAngles(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Op", servertest.OpsListing(t, "Op"))
	servertest.HoldTicks(t, srv)
	passes := func(line string) bool {
		return strings.Contains(fmt.Sprint(srv.RunLine("execute if entity "+line)), "conditional.pass")
	}
	for _, tc := range []struct{ kind, extra string }{
		{"armor_stand", ""},
		{"oak_boat", ""},
		{"tnt", ",fuse:200"},
		{"falling_block", `,BlockState:{Name:"minecraft:sand"}`},
		{"end_crystal", ""},
		{"experience_orb", ""},
		{"area_effect_cloud", ",Duration:-1"},
		{"item", `,Item:{id:"minecraft:stick",count:1}`},
		{"arrow", ""},
		{"snowball", ""},
		{"fireball", ""},
		{"firework_rocket", ""},
	} {
		c.Run(t, tc.kind, func(t *testing.T) {
			srv.RunLine(`summon minecraft:marker 5.5 64 5.5 {Tags:["x"]}`)
			srv.RunLine(`summon minecraft:` + tc.kind + ` 5.5 64 5.5 {Tags:["t"],NoGravity:1b,Rotation:[0f,45f]` + tc.extra + `}`)
			defer srv.RunLine("kill @e[tag=t]")
			defer srv.RunLine("kill @e[tag=x]")
			one := "@e[tag=t,limit=1]"
			srv.RunLine("tp " + one + " 8.5 64 8.5 70 50")
			if !passes(one + " if entity @e[tag=t,nbt={Rotation:[70.0f,50.0f]}]") {
				t.Error("tp did not set the angles")
			}
			srv.RunLine("tp " + one + " 8.5 64 8.5 facing 8.5 64 18.5")
			if !passes("@e[tag=t,nbt={Rotation:[0.0f,0.0f]}]") {
				t.Error("tp facing did not set the angles")
			}
			srv.RunLine("rotate " + one + " 20 -30")
			if !passes("@e[tag=t,nbt={Rotation:[20.0f,-30.0f]}]") {
				t.Error("rotate did not set the angles")
			}
			srv.RunLine("execute as @e[tag=t] rotated as @s run tp @e[tag=x,limit=1] 5.5 64 5.5 ~ ~")
			if !passes("@e[tag=x,nbt={Rotation:[20.0f,-30.0f]}]") {
				t.Error("rotated as did not read the angles")
			}
			srv.RunLine("rotate " + one + " 270 360")
			if got := plainQuery(t, srv, "data get entity "+one+" Rotation", "commands.data.entity.query"); got != "[270.0f, 90.0f]" {
				t.Errorf("Rotation after /rotate 270 360 = %s, want [270.0f, 90.0f]", got)
			}
			if tc.kind == "armor_stand" {
				kind, stand, _, _ := servertest.ReadSpawnEntity(t, c.ExpectWithinTicks(srv, 0, protocol.IDPlaySpawnEntity))
				if kind != protocol.EntityTypeArmorStand || stand.EntityID == 0 {
					t.Fatalf("spawn type %d, ID %d, want an armor stand with a nonzero ID", kind, stand.EntityID)
				}
				if stand.Pitch != 45 {
					t.Errorf("spawn pitch = %v, want 45", stand.Pitch)
				}
				move := servertest.ParseEntityPositionSync(c.ExpectWithinTicks(srv, 3, protocol.IDPlayTeleportEntity))
				if move.ID != stand.EntityID || move.Yaw != 270 || move.Pitch != 90 {
					t.Errorf("watcher received rotation (%v, %v) for entity %d, want (270, 90) for stand %d", move.Yaw, move.Pitch, move.ID, stand.EntityID)
				}
				srv.RunLine("rotate " + one + " 270 0")
				var rotCount, syncCount int
				var rotYaw, rotPitch uint8
				c.ReadTicks(srv, 3, func(id int32, data []byte) bool {
					r := protocol.NewReader(data)
					switch id {
					case protocol.IDPlayEntityRotation:
						if r.ReadVarInt() == stand.EntityID {
							r.ReadBool()
							rotYaw, rotPitch = r.ReadU8(), r.ReadU8()
							rotCount++
						}
					case protocol.IDPlayTeleportEntity:
						if r.ReadVarInt() == stand.EntityID {
							syncCount++
						}
					}
					return false
				})
				if rotCount != 1 || syncCount != 0 || rotYaw != 192 || rotPitch != 0 {
					t.Errorf("pitch-only rotate sent %d rotation (%d, %d) and %d position sync packets, want 1 rotation (192, 0) and 0 position syncs", rotCount, rotYaw, rotPitch, syncCount)
				}
			}
		})
	}
}

func TestRotateKeepsBodyMotion(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Op", servertest.OpsListing(t, "Op"))
	servertest.HoldTicks(t, srv)
	for _, tc := range []struct{ kind, extra string }{
		{"armor_stand", ""},
		{"falling_block", `,BlockState:{Name:"minecraft:sand"}`},
		{"experience_orb", ""},
		{"item", `,Item:{id:"minecraft:stick",count:1}`},
		{"tnt", ",fuse:200"},
		{"eye_of_ender", ""},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			srv.RunLine(`summon minecraft:` + tc.kind + ` 5.5 64 5.5 {Tags:["t"],NoGravity:1b,Motion:[0.0,0.5,0.0]` + tc.extra + `}`)
			defer srv.RunLine("kill @e[tag=t]")
			srv.RunLine("rotate @e[tag=t,limit=1] 20 -30")
			if !strings.Contains(fmt.Sprint(srv.RunLine("execute if entity @e[tag=t,nbt={Motion:[0.0d,0.5d,0.0d]}]")), "conditional.pass") {
				t.Error("rotate changed the motion")
			}
		})
	}
}
