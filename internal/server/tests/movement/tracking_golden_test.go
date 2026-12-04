package movement

import (
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

const trackingGolden = "00:\n01:01562a20ac581b36128ae9702103b6379b9f014021000000000000405400000000000040210000000000000000000000\n65:010000000614000f2a0110007fff\n00:\n"

func TestTrackingGolden(t *testing.T) {
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance = 4
	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Actor"))
	actor := connect()
	actorID := actor.JoinAs("Actor")
	watcher := connect()
	watcher.WatchBundles = true
	watcher.JoinAs("Watcher")
	actor.Settle()
	watcher.Settle()

	actor.ChatCommand("tp @s 300 80 8")
	removed := watcher.ReadTicks(srv, 40, func(id int32, data []byte) bool {
		return id == protocol.IDPlayRemoveEntities && strings.Contains(hex.EncodeToString(data), fmt.Sprintf("%02x", actorID))
	})
	if !removed {
		t.Fatal("the watcher never lost the actor")
	}
	actor.Settle()

	actor.ChatCommand("tp @s 8 80 8")
	var sb strings.Builder
	watcher.ReadTicks(srv, 40, func(id int32, data []byte) bool {
		if servertest.MobBackground(id) {
			return false
		}
		fmt.Fprintf(&sb, "%02x:%s\n", id, hex.EncodeToString(data))
		return false
	})
	if got := sb.String(); got != trackingGolden {
		t.Fatalf("golden mismatch, got:\n%s", got)
	}
}
