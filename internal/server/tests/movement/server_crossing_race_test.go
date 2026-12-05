package movement

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
)

func spawnsAroundRespawn(t *testing.T, c *servertest.Client, id int32) (before, after bool) {
	t.Helper()
	respawned := false
	see := func(packetID int32, data []byte) {
		switch packetID {
		case protocol.IDPlayRespawn:
			respawned = true
		case protocol.IDPlaySpawnEntity:
			if protocol.NewReader(data).ReadVarInt() != id {
				return
			}
			if respawned {
				after = true
			} else {
				before = true
			}
		}
	}
	if !c.Pump(servertest.ExpectTimeout, nil, func(packetID int32, data []byte) bool {
		see(packetID, data)
		return respawned && packetID == protocol.IDPlayChunkBatchFinished
	}) {
		t.Fatal("the nether never arrived for the crossing player")
	}
	c.SettleAndCollect(see)
	return before, after
}
