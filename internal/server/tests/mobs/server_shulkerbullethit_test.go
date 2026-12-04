package mobs

import (
	"fmt"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestAPlayerBlowBreaksAShulkerBullet(t *testing.T) {
	t.Parallel()
	srv, c, y := shulkerTests(t)
	bystander := servertest.DialServer(t, srv).Join("Bystander")
	at := srv.PlayerPosition("Watcher")
	srv.RunLine(fmt.Sprintf("tp Bystander %g %g %g", at.X+160, at.Y, at.Z))
	if got := srv.PlayerPosition("Bystander").X; got-at.X <= 128 {
		t.Fatalf("bystander x = %g, still within bullet tracking range of x = %g", got, at.X)
	}
	for _, tc := range []struct {
		name, tag string
		want      []string
	}{
		{"audible", "{}", []string{"hurt sound", "15 crit particles", "removal"}},
		{"silent", "{Silent:1b}", []string{"15 crit particles", "removal"}},
	} {
		srv.RunLine(fmt.Sprintf("summon minecraft:shulker_bullet %f %f %f %s", at.X+1.5, y+1, at.Z, tc.tag))
		var bulletID int32
		c.SettleAndCollect(func(pid int32, data []byte) {
			if pid == protocol.IDPlaySpawnEntity {
				if id, kind := servertest.SpawnEntityHead(data); kind == protocol.EntityTypeShulkerBullet {
					bulletID = id
				}
			}
		})
		if bulletID == 0 {
			t.Fatalf("%s bullet did not spawn", tc.name)
		}
		bystander.SettleAndCollect(func(pid int32, data []byte) {
			if pid == protocol.IDPlaySpawnEntity && protocol.NewReader(data).ReadVarInt() == bulletID {
				t.Fatalf("bystander tracked the %s bullet", tc.name)
			}
		})

		c.Attack(bulletID)
		var got []string
		c.SettleAndCollect(func(pid int32, data []byte) {
			switch pid {
			case protocol.IDPlaySoundEffect:
				if name, _, _, _, _, _, _ := servertest.ReadAmbient(t, data); name == "minecraft:entity.shulker_bullet.hurt" {
					got = append(got, "hurt sound")
				}
			case protocol.IDPlayLevelParticles:
				r := protocol.NewReader(data)
				if r.ReadVarInt() == protocol.ParticleCrit {
					got = append(got, fmt.Sprintf("%d crit particles", servertest.ReadParticleTail(t, r).Count))
				}
			case protocol.IDPlayRemoveEntities:
				if slices.Contains(servertest.RemovedIDs(t, data), bulletID) {
					got = append(got, "removal")
				}
			}
		})
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s bullet packets = %q, want %q", tc.name, got, tc.want)
		}
		bystander.SettleAndCollect(func(pid int32, data []byte) {
			if pid == protocol.IDPlayRemoveEntities && slices.Contains(servertest.RemovedIDs(t, data), bulletID) {
				t.Errorf("bystander received removal for the untracked %s bullet", tc.name)
			}
		})
		if n := len(bulletsIn(srv)); n != 0 {
			t.Errorf("%d bullets still fly after the blow, want none", n)
		}
	}
}
