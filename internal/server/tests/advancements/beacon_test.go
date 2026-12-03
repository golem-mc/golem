package advancements

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: BeaconBlockEntity.tick, ConstructBeaconTrigger
func TestALitBeaconObtainsItsConstructionForPlayersInReach(t *testing.T) {
	t.Parallel()
	const criterion = "beacon"
	const createBeacon = "minecraft:nether/create_beacon"
	observers := []struct {
		name    string
		x, y, z float64
		want    bool
	}{
		{"Near", 6.5, 65, 6.5, true},
		{"Spectator", 6.5, 65, 9.5, false},
		{"AtUpperFace", 6.5, 69, 6.5, false},
		{"Outside", 20.5, 65, 6.5, false}, // Still in range of a level-one beacon's effects.
	}

	srv, connect := servertest.Start(t, servertest.BlockTestConfig(), func(s *server.Server) {
		servertest.FreezeUntilHeld(t, s)
	})
	for _, observer := range observers {
		connect().Join(observer.name)
	}
	servertest.HoldTicks(t, srv)
	srv.RunLine("gamemode spectator Spectator")
	if got := srv.PlayerGameMode("Spectator"); got != protocol.GameModeSpectator {
		t.Fatalf("Spectator's game mode = %d, want spectator", got)
	}
	for _, observer := range observers {
		srv.RunLine(fmt.Sprintf("tp %s %g %g %g", observer.name, observer.x, observer.y, observer.z))
	}
	srv.RunLine("fill 7 63 7 9 63 9 iron_block")
	srv.RunLine("setblock 8 64 8 beacon")
	servertest.RunTicks(t, srv, rules.BeaconUpdateTicks)

	for _, observer := range observers {
		pos := srv.PlayerPosition(observer.name)
		if pos.X != observer.x || pos.Y != observer.y || pos.Z != observer.z {
			t.Errorf("%s stood at (%g, %g, %g), want (%g, %g, %g)", observer.name, pos.X, pos.Y, pos.Z, observer.x, observer.y, observer.z)
			continue
		}
		if got := srv.AdvancementObtained(observer.name, createBeacon, criterion); got != observer.want {
			t.Errorf("%s obtained create_beacon = %t, want %t", observer.name, got, observer.want)
		}
	}
	if srv.AdvancementObtained("Near", "minecraft:nether/create_full_beacon", criterion) {
		t.Error("a one-layer pyramid obtained create_full_beacon")
	}
}
