package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestAStareAtAnEndermanSetsItsScreamingFlags(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.HostileTestConfig(), "Starer")
	srv.SetPaused(true)
	servertest.HoldTicks(t, srv)

	id := srv.SpawnMob("minecraft:enderman", 8.5, 64, 0.5)
	c.SendRotation(-90, -6.63, true)
	c.SettleKeeping()
	c.ExpectMobSpawn(protocol.EntityTypeEnderman)

	var screaming, staring bool
	pumpTicks(c, srv, 100, servertest.HostileSkip, func(packetID int32, data []byte) bool {
		if packetID != protocol.IDPlayEntityMetadata {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != id {
			return false
		}
		seen := servertest.VariantSeen{Meta: map[uint8][]int32{}}
		c.ReadVariantMetadata(r, &seen)
		if v, ok := seen.Meta[protocol.MetadataIndexEndermanScreaming]; ok && v[0] == 1 {
			screaming = true
		}
		if v, ok := seen.Meta[protocol.MetadataIndexEndermanStaring]; ok && v[0] == 1 {
			staring = true
		}
		return screaming && staring
	})
	if !staring {
		t.Error("the stare never set the enderman's staring flag")
	}
	if !screaming {
		t.Error("the stare never turned into a target and the screaming flag")
	}
}
