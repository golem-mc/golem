package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestSummonedBreezeShootsAWindChargeAtASurvivalPlayer(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Target")
	servertest.HoldTicks(t, srv)
	srv.RunLine("fill 4 63 -4 12 63 4 water")
	srv.RunLine("summon minecraft:breeze 8.5 63 0.5")
	breeze := c.AwaitSpawn(protocol.EntityTypeBreeze)
	for _, want := range []int32{protocol.PoseInhaling, protocol.PoseLongJumping} {
		pose, ok := c.MetaEntryWithinTicks(srv, 20, breeze.EntityID, protocol.MetadataIndexPose)
		if !ok || pose.VarintVal != want {
			t.Fatalf("breeze in one block of water: pose = %d (present %t), want %d", pose.VarintVal, ok, want)
		}
	}
	if !servertest.ASpawnOfWithinTicks(c, srv, 200, protocol.EntityTypeBreezeWindCharge) {
		t.Fatal("summoned breeze did not shoot within 200 ticks")
	}
}
