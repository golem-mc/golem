package blockchanges

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

// A /fill over open sky, then /tick freeze and a step, still sends the
// border watcher the relit chunk's Update Light with the fill's blocks.
// vanilla: ChunkHolder.broadcastChanges
func TestFillBeforeTickFreezeSendsLight(t *testing.T) {
	t.Parallel()
	srv, _, edge := edgeRig(t)
	srv.RunRconLine("fill 1 100 1 3 100 3 minecraft:stone")
	srv.RunRconLine("tick freeze")
	srv.RunRconLine("tick step 1")
	srv.WaitRelights()
	var light, blocks bool
	edge.ReadTicks(srv, 3, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayUpdateLight:
			x, z, _, _, _, _ := lightMasks(t, data)
			light = light || x == 0 && z == 0
		case protocol.IDPlayBlockUpdate, protocol.IDPlaySectionBlocks:
			blocks = true
		}
		return false
	})
	if !light || !blocks {
		t.Fatalf("watcher got light %v, blocks %v, want both", light, blocks)
	}
}
