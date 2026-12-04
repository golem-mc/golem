package mobs

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func TestFoxHuntWireGolden(t *testing.T) {
	srv, c := foxSceneClient(t, false)
	srv.SetSpawning(false)
	fox := srv.SpawnMobSeeded(foxType, foxX, 64, 0.5, 3)
	srv.SpawnMobSeeded("minecraft:chicken", foxX+10, 64, 0.5, 4)
	hash := sha256.New()
	packets := 0
	c.ReadTicks(srv, 140, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayEntityPosition, protocol.IDPlayEntityPositionRot, protocol.IDPlayEntityRotation, protocol.IDPlayEntityMetadata:
			if protocol.NewReader(data).ReadVarInt() == fox {
				fmt.Fprintf(hash, "%x %x\n", id, data)
				packets++
			}
		}
		return false
	})
	const want = "703db77088d4ee5117e07ff09622e71e01d2153202db04f0f960b76a996a23f9"
	if got := fmt.Sprintf("%x", hash.Sum(nil)); got != want {
		t.Errorf("%d fox packets hash to %s, want %s", packets, got, want)
	}
}
