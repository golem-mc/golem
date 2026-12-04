package mobs

import (
	"encoding/hex"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

const trackingGolden = "01:01562a20ac581b36128ae9702103b6379b9f014021000000000000405400000000000040210000000000000000000000\n65:010000000614000f2a0110007fff\n68:01800081008200830084000500\n"

func TestTrackingGolden(t *testing.T) {
	cfg := config.Default()
	cfg.OnlineMode = false
	_, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Actor"))
	actor := connect().Join("Actor")
	watcher := connect().Join("Watcher")
	watcher.WatchBundles = true
	actor.ChatCommand("execute in minecraft:the_nether run tp @s 8 40 8")
	watcher.Settle()
	actor.ChatCommand("execute in minecraft:overworld run tp @s 8 80 8")
	var sb strings.Builder
	open := false
	for id, data := range watcher.Stream() {
		if id == protocol.IDPlayBundleDelimiter {
			if open {
				break
			}
			open = true
			continue
		}
		if open {
			sb.WriteString(hex.EncodeToString([]byte{byte(id)}) + ":" + hex.EncodeToString(data) + "\n")
		}
	}
	if got := sb.String(); got != trackingGolden {
		t.Fatalf("golden mismatch, got:\n%s", got)
	}
}
