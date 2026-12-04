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
	at := srv.PlayerPosition("Watcher")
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
				r := protocol.NewReader(data)
				for range r.ReadVarInt() {
					if r.ReadVarInt() == bulletID {
						got = append(got, "removal")
					}
				}
			}
		})
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s bullet packets = %q, want %q", tc.name, got, tc.want)
		}
		if n := len(bulletsIn(srv)); n != 0 {
			t.Errorf("%d bullets still fly after the blow, want none", n)
		}
	}
}
