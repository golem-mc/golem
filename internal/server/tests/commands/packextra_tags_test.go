package commands

import (
	"bytes"
	"log/slog"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

type syncLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestPackGameEventPotionAndPOITags(t *testing.T) {
	t.Cleanup(func() {
		registry.ApplyPackTags(nil)
		registry.ApplyPackLoot(nil, nil, nil)
	})
	var logs syncLogBuffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	cfg := packWorld(t)
	pack := filepath.Join(cfg.LevelName, "datapacks", "a", "data")
	writeFile(t, filepath.Join(pack, "pk", "tags", "point_of_interest_type", "study.json"),
		`{"values":["minecraft:librarian"]}`)
	writeFile(t, filepath.Join(pack, "pk", "tags", "potion", "quick.json"),
		`{"values":["minecraft:swiftness"]}`)
	writeFile(t, filepath.Join(pack, "pk", "tags", "game_event", "custom_events.json"),
		`{"values":["minecraft:step"]}`)
	writeFile(t, filepath.Join(pack, "minecraft", "tags", "game_event", "vibrations.json"),
		`{"replace":true,"values":["minecraft:block_place"]}`)
	writeFile(t, filepath.Join(pack, "pk", "predicate", "holding_quick.json"),
		`{"type":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:equipment":{"mainhand":{"predicates":{"minecraft:potion_contents":{"potions":"#pk:quick"}}}}}}`)
	writeFile(t, filepath.Join(pack, "pk", "predicate", "cloud_quick.json"),
		`{"type":"minecraft:entity_properties","entity":"this","predicate":{"minecraft:predicates":{"minecraft:potion_contents":{"potions":"#pk:quick"}}}}`)

	srv, c := joinPacks(t, cfg)
	servertest.HoldTicks(t, srv)

	if got := logs.String(); strings.Contains(got, "Ignoring data pack tags") || strings.Contains(got, "Couldn't load tag") {
		t.Fatalf("unexpected tag load warning/error:\n%s", got)
	}
	if !registry.GameEventStep.InTag(registry.GameEventTagOf("pk:custom_events")) {
		t.Error("minecraft:step not in custom game_event tag pk:custom_events")
	}

	pos := srv.PlayerPosition("Testificate")
	x, y, z := int32(math.Floor(pos.X)), int32(math.Floor(pos.Y)), int32(math.Floor(pos.Z))
	srv.SetBlock(x+3, y, z, registry.BlockLectern.DefaultState())
	c.ChatCommand("locate poi #pk:study")
	expectLocateAnswer(t, srv, c, locateFeedback("commands.locate.poi.success",
		protocol.Text{Text: "#pk:study (minecraft:librarian)"},
		locateCoordinates(int64(x+3), protocol.Text{Text: "~"}, int64(z), "~"), num(3)))

	says := func(command string, want bool) {
		t.Helper()
		if want {
			c.ChatCommand(command + " run say hi")
			if got := c.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, sayPayloadForTest("Testificate", "hi")) {
				t.Errorf("%s said % X, want hi", command, got)
			}
			return
		}
		c.ChatCommand(command)
		if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.execute.conditional.fail")) {
			t.Errorf("%s answered % X, want conditional failure", command, got)
		}
	}

	says("execute if predicate pk:holding_quick", false)
	c.ChatCommand(`item replace entity @s weapon.mainhand with minecraft:potion[minecraft:potion_contents={potion:"minecraft:water"}]`)
	if _, chats := servertest.AwaitSlotUpdates(t, c, 1); len(chats) == 0 {
		c.ExpectPlay(protocol.IDPlaySystemChat)
	}
	says("execute if predicate pk:holding_quick", false)
	c.ChatCommand(`item replace entity @s weapon.mainhand with minecraft:potion[minecraft:potion_contents={potion:"minecraft:swiftness"}]`)
	if _, chats := servertest.AwaitSlotUpdates(t, c, 1); len(chats) == 0 {
		c.ExpectPlay(protocol.IDPlaySystemChat)
	}
	says("execute if predicate pk:holding_quick", true)

	c.ChatCommand(`summon minecraft:area_effect_cloud ~ ~ ~ {Duration:100,potion_contents:{potion:"minecraft:swiftness"},Tags:["qcloud"]}`)
	servertest.FeedbackComponent(t, c)
	says("execute if entity @e[tag=qcloud,predicate=pk:cloud_quick]", true)

	srv.SetBlock(x+1, y, z+2, registry.BlockSculkSensor.DefaultState())
	srv.SetBlock(x+2, y, z+2, registry.BlockSlimeBlock.DefaultState())
	c.BreakBlock(x+2, y, z+2)
	c.Settle()
	if got := registry.BlockOf(srv.BlockAt(x+2, y, z+2)); got != registry.BlockAir {
		t.Fatalf("slime block did not break: got %s", got.Name())
	}
	servertest.RunTicks(t, srv, 10)
	if phase := registry.StateValue(srv.BlockAt(x+1, y, z+2), registry.PropSculkSensorPhase); phase != "inactive" {
		t.Errorf("sculk sensor phase after removed block_destroy = %q, want inactive", phase)
	}
	srv.GiveSlot("Testificate", 36, servertest.ItemStack(t, "minecraft:stone", 1))
	c.PlaceBlock(x+2, y-1, z+2, 1)
	c.Settle()
	servertest.UntilTicks(t, srv, 15, "sculk sensor activates on block_place", func() bool {
		return registry.StateValue(srv.BlockAt(x+1, y, z+2), registry.PropSculkSensorPhase) == "active"
	})

	srv.SetDifficulty(2)
	warden := srv.SpawnMob("minecraft:warden", pos.X+5, pos.Y, pos.Z)
	c.SendSneak(true)
	c.Settle()
	c.MoveToGround(pos.X, pos.Y+3, pos.Z, false)
	c.MoveToGround(pos.X, pos.Y, pos.Z, true)
	c.Settle()
	servertest.RunTicks(t, srv, 10)
	if got := srv.WardenAnger(warden, protocol.OfflineUUID("Testificate")); got != 0 {
		t.Errorf("warden anger after sneaking vibration with step removed from #vibrations = %d, want 0", got)
	}
	c.SendSneak(false)
	c.Settle()
	c.MoveToGround(pos.X, pos.Y+3, pos.Z, false)
	c.MoveToGround(pos.X, pos.Y, pos.Z, true)
	c.Settle()
	servertest.UntilTicks(t, srv, 15, "warden hears non-sneaking hit_ground via #warden_can_listen", func() bool {
		return srv.WardenAnger(warden, protocol.OfflineUUID("Testificate")) > 0
	})
}
