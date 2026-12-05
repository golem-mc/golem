package commands

import (
	"bytes"
	"github.com/golem-mc/golem/internal/server/servertest"
	"math"
	"reflect"
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func feedbackArgsForTest(key string, args []string) []protocol.Text {
	with := make([]protocol.Text, 0, len(args))
	for _, arg := range args {
		if key == "commands.setblock.success" {
			n, err := strconv.ParseInt(arg, 10, 64)
			if err != nil {
				panic(err)
			}
			with = append(with, protocol.Text{Number: &n})
			continue
		}
		with = append(with, protocol.Text{Text: arg})
	}
	return with
}

func TestTeleportToCoordinates(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	_, c := servertest.Dial(t, cfg, servertest.OpsListing(t, "Testificate"))
	c.Login("Testificate")
	c.Configure()
	c.SpawnedAt() // (0.5, 64, 0.5) in the flat world
	c.SkipJoin()

	c.ChatCommand("tp 10 64 20")
	servertest.AwaitCommandFeedbackText(t, c, "commands.teleport.success.location.single",
		servertest.PlayerDisplayComponent("Testificate"),
		protocol.Text{Text: "10.500000"}, protocol.Text{Text: "64.000000"}, protocol.Text{Text: "20.500000"})
	if pos := servertest.ExpectTeleport(t, c); pos.X != 10.5 || pos.Y != 64 || pos.Z != 20.5 {
		t.Errorf("teleport = %v, want (10.5, 64, 20.5)", pos)
	}
	c.Settle()

	c.ChatCommand("tp ~5 ~ ~-5")
	if pos := servertest.ExpectTeleport(t, c); pos.X != 15.5 || pos.Y != 64 || pos.Z != 15.5 {
		t.Errorf("relative teleport = %v, want (15.5, 64, 15.5)", pos)
	}

	c.ChatCommand("tp @s ~ ~ ~ 90 -20")
	if pos := servertest.ExpectTeleport(t, c); pos.Yaw != 90 || pos.Pitch != -20 {
		t.Errorf("rotated teleport yaw = %v pitch = %v, want 90 and -20", pos.Yaw, pos.Pitch)
	}
	c.Disconnect()
}

func TestTeleportToAPlayer(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	_, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Mover"))

	helper := connect().Join("Helper")

	mover := connect().Join("Mover")

	helper.ExpectPlayerAdded("Mover")
	helper.ExpectAnnouncement("multiplayer.player.joined", "Mover")

	helper.MoveToGround(20.5, 64, 30.5, true)
	helper.Settle()

	mover.ChatCommand("tp Helper")
	servertest.AwaitCommandFeedbackText(t, mover, "commands.teleport.success.entity.single",
		servertest.PlayerDisplayComponent("Mover"), servertest.PlayerDisplayComponent("Helper"))
	if pos := servertest.ExpectTeleport(t, mover); pos.X != 20.5 || pos.Z != 30.5 {
		t.Errorf("teleport = %v, want Helper's (20.5, 30.5)", pos)
	}
	mover.Disconnect()
	helper.Disconnect()
}

func TestTeleportToTeamedPlayerNamesTeamFormattedDestination(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Mover"))

	mover := connect().Join("Mover")
	servertest.HoldTicks(t, srv)

	run := func(command, key string, with ...protocol.Text) {
		t.Helper()
		var want protocol.Buffer
		want.PutText(protocol.Text{Translate: key, With: with})
		want.PutBool(false)
		mover.ChatCommand(command)
		if !mover.ReadTicks(srv, 0, func(id int32, data []byte) bool {
			return id == protocol.IDPlaySystemChat && bytes.Equal(data, want.Bytes())
		}) {
			t.Fatalf("%q: no %s feedback", command, key)
		}
	}
	setup := func(command string) {
		t.Helper()
		mover.ChatCommand(command)
		mover.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat)
	}
	for _, line := range []string{"team add red", "team modify red color red", "team join red Mover", "tag @s add t"} {
		setup(line)
	}
	setup("summon armor_stand 0 64 0 {Tags:[\"t\"]}")

	dest := servertest.TeamPlayerDisplayComponent("Mover", "", "red")
	run("tp @s", "commands.teleport.success.entity.single", dest, dest)
	two := int64(2)
	run("tp @e[tag=t] @s", "commands.teleport.success.entity.multiple", protocol.Text{Number: &two}, dest)
	mover.Disconnect()
}

func TestTeleportTargetsMovesEveryone(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	_, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Alice"))

	alice := connect().Join("Alice")

	bob := connect().Join("Bob")
	alice.ExpectPlayerAdded("Bob")
	alice.ExpectAnnouncement("multiplayer.player.joined", "Bob")

	carol := connect().Join("Carol")
	alice.ExpectPlayerAdded("Carol")
	alice.ExpectAnnouncement("multiplayer.player.joined", "Carol")

	alice.ChatCommand("tp @a 40 64 50")
	count := int64(3)
	servertest.AwaitCommandFeedbackText(t, alice, "commands.teleport.success.location.multiple",
		protocol.Text{Number: &count},
		protocol.Text{Text: "40.500000"}, protocol.Text{Text: "64.000000"}, protocol.Text{Text: "50.500000"})
	for _, watcher := range []struct {
		name   string
		client *servertest.Client
	}{
		{"Alice", alice},
		{"Bob", bob},
		{"Carol", carol},
	} {
		if pos := servertest.ExpectTeleport(t, watcher.client); pos.X != 40.5 || pos.Y != 64 || pos.Z != 50.5 {
			t.Errorf("%s teleport = %v, want (40.5, 64, 50.5)", watcher.name, pos)
		}
	}

	alice.Disconnect()
	bob.Disconnect()
	carol.Disconnect()
}

func TestTeleportRefusesWordsTheTreeReadsAsTargets(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	_, c := servertest.Dial(t, cfg, servertest.OpsListing(t, "Testificate"))
	c.Login("Testificate")
	c.Configure()
	c.SpawnedAt() // (0.5, 64, 0.5) in the flat world
	c.SkipJoin()

	c.ChatCommand("teleport 1 2 3 4 5 6")
	servertest.ExpectCommandError(t, c, "argument.entity.notfound.entity")

	c.ChatCommand("teleport 1")
	servertest.ExpectCommandError(t, c, "argument.entity.notfound.entity")

	c.Disconnect()
}

func TestKillCommand(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, c, entityID := servertest.JoinAs(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	killMessage := protocol.Text{
		Translate: "death.attack.genericKill",
		With:      []protocol.Text{servertest.PlayerDisplayComponent("Testificate")},
	}
	c.ChatCommand("kill")
	servertest.ExpectDeathSequence(t, c, entityID, killMessage)
	c.Disconnect()
}

func TestKillNamesAPlayer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, command string }{
		{"by name", "kill Bob"},
		{"nearest player by name option", "kill @p[name=Bob]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Default()
			cfg.OnlineMode = false

			_, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Alice"))

			alice := connect().Join("Alice")
			alice.MoveToGround(12.5, 64, 8.5, true)
			alice.Settle()

			bob := connect()
			bobID := bob.JoinAs("Bob")
			alice.ExpectPlayerAdded("Bob")
			alice.ExpectAnnouncement("multiplayer.player.joined", "Bob")

			alice.ChatCommand(tc.command)
			servertest.AwaitCommandFeedbackText(t, alice, "commands.kill.success.single", servertest.PlayerDisplayComponent("Bob"))

			killMessage := protocol.Text{
				Translate: "death.attack.genericKill",
				With:      []protocol.Text{servertest.PlayerDisplayComponent("Bob")},
			}
			servertest.ExpectDeathSequence(t, bob, bobID, killMessage)

			alice.Disconnect()
			bob.Disconnect()
		})
	}
}

func TestSpawnpointMovesTheRespawn(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()

	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Testificate"))
	c := connect()
	entityID := c.JoinAs("Testificate")

	c.MoveToGround(12.5, 64, 8.5, true)
	c.Settle()
	c.ChatCommand("spawnpoint")
	cx, cy, cz := int64(12), int64(64), int64(8)
	cyaw, cpitch := float32(0), float32(0)
	servertest.AwaitCommandFeedbackText(t, c, "commands.spawnpoint.success.single",
		protocol.Text{Number: &cx}, protocol.Text{Number: &cy}, protocol.Text{Number: &cz},
		protocol.Text{Float: &cyaw}, protocol.Text{Float: &cpitch},
		protocol.Text{Text: "minecraft:overworld"}, servertest.PlayerDisplayComponent("Testificate"))

	killMessage := protocol.Text{
		Translate: "death.attack.genericKill",
		With:      []protocol.Text{servertest.PlayerDisplayComponent("Testificate")},
	}
	c.ChatCommand("kill")
	servertest.ExpectDeathSequence(t, c, entityID, killMessage)
	c.Send(protocol.IDPlayClientCommandIn, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.ClientCommandPerformRespawn)
	})
	c.AwaitPacket(protocol.IDPlayRespawn)
	if got := c.ExpectHealth(); got.Health != 20 {
		t.Errorf("health after the respawn = %v, want 20", got.Health)
	}
	c.Expect(protocol.IDPlaySetExperience)
	c.Expect(protocol.IDPlayAbilities)
	if pos := servertest.ExpectTeleport(t, c); pos.X != 12.5 || math.Abs(pos.Y-64.1) > 1e-9 || pos.Z != 8.5 {
		t.Errorf("respawn = %v, want the spawn point (12.5, 64.1, 8.5)", pos)
	}

	c.Disconnect()

	root := servertest.ReadPlayerFile(t, servertest.PlayerFile(cfg.LevelName, "Testificate"))
	want := nbt.Compound{
		"pos":       nbt.IntArray{12, 64, 8},
		"dimension": nbt.String(world.DimensionName),
		"yaw":       nbt.Float(0),
		"pitch":     nbt.Float(0),
		"forced":    nbt.Byte(1),
	}
	respawn, ok := nbt.Get[nbt.Compound](root, "respawn")
	if !ok {
		t.Fatal("the spawnpoint was not saved")
	}
	if !reflect.DeepEqual(respawn, want) {
		t.Errorf("respawn =\n%v\nwant\n%v", respawn, want)
	}

	again := connect()
	again.JoinAs("Testificate")
	if spawn, forced, ok := srv.SpawnPointOf("Testificate"); !ok ||
		spawn != (world.SpawnPos{X: 12, Y: 64, Z: 8}) || !forced {
		t.Errorf("the rejoin carried spawn point (%d, %d, %d) forced %v, %v; want (12, 64, 8) forced, true",
			spawn.X, spawn.Y, spawn.Z, forced, ok)
	}
	again.Disconnect()
}

func TestSetworldspawnMovesTheWorldSpawn(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Testificate"))

	c := connect().Join("Testificate")

	c.ChatCommand("setworldspawn 5 64 5")
	servertest.AwaitCommandFeedback(t, c, "commands.setworldspawn.success",
		"5", "64", "5", "0.0", "0.0", "minecraft:overworld")

	spawn := protocol.NewReader(c.ExpectPlay(protocol.IDPlaySpawnPosition))
	if got := spawn.ReadString(32767); got != "minecraft:overworld" {
		t.Errorf("spawn dimension = %q, want minecraft:overworld", got)
	}
	spawnX, spawnY, spawnZ := spawn.ReadPosition()
	if spawnX != 5 || spawnY != 64 || spawnZ != 5 {
		t.Errorf("world spawn = (%d, %d, %d), want (5, 64, 5)", spawnX, spawnY, spawnZ)
	}

	late := connect()
	late.Login("Late")
	late.Configure()
	if pos := late.SpawnedAt(); pos.X != 5.5 || pos.Y != 64 || pos.Z != 5.5 {
		t.Errorf("late arrival = %v, want the new spawn (5.5, 64, 5.5)", pos)
	}
	late.SkipJoin()

	c.Disconnect()
	late.Disconnect()
}

func TestClearCommand(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	diamond, ok := registry.ItemID("minecraft:diamond")
	if !ok {
		t.Fatal("the registry has no diamond")
	}
	c.ChatCommand("give @s minecraft:diamond 5")
	updates, chats := servertest.AwaitSlotUpdates(t, c, 1)
	if updates[0].Slot != 36 || updates[0].Stack.ItemID != diamond || updates[0].Stack.Count != 5 {
		t.Errorf("give slot update = %+v, want the hotbar holding five diamonds", updates[0])
	}
	five := int64(5)
	servertest.ExpectFeedbackSoon(t, c, chats, "commands.give.success.single",
		protocol.Text{Number: &five},
		protocol.Text{Translate: "chat.square_brackets", Color: "white",
			With:      []protocol.Text{{Extra: []protocol.Text{{Translate: "item.minecraft.diamond"}}}},
			HoverItem: &protocol.HoverItem{ID: "minecraft:diamond", Count: 1}},
		servertest.PlayerDisplayComponent("Testificate"))

	c.ChatCommand("clear")
	fiveOut := int64(5)
	servertest.AwaitCommandFeedbackText(t, c, "commands.clear.success.single",
		protocol.Text{Number: &fiveOut}, servertest.PlayerDisplayComponent("Testificate"))

	content := protocol.NewReader(c.AwaitPlay(protocol.IDPlayContainerContent))
	content.ReadVarInt() // window ID
	content.ReadVarInt() // state ID
	slots := content.ReadVarInt()
	for range slots {
		if stack := servertest.MustReadSlot(t, content); !stack.Empty() {
			t.Errorf("cleared inventory slot holds %v, want nothing", stack)
		}
	}

	c.ChatCommand("clear")
	servertest.AwaitCommandErrorText(t, c, "clear.failed.single", servertest.PlayerDisplayComponent("Testificate"))
	c.Disconnect()
}

func TestATargetThatMatchesNobodyStopsTheCommand(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	for _, cmd := range []string{"kill Nobody", "tp Nobody", "xp add Nobody 5"} {
		c.ChatCommand(cmd)
		var want []byte
		if cmd == "kill Nobody" || cmd == "tp Nobody" {
			want = servertest.CommandErrorMessageForTest("argument.entity.notfound.entity")
		} else {
			want = servertest.CommandErrorMessageForTest("argument.entity.notfound.player")
		}
		if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, want) {
			t.Errorf("/%s answered % X, want the not-found refusal % X", cmd, got, want)
		}
	}

	c.ChatCommand("seed")
	got := c.ExpectPlay(protocol.IDPlaySystemChat)
	if !bytes.Contains(got, []byte("commands.seed.success")) {
		t.Errorf("after the refusals came % X, want the seed's feedback", got)
	}
	c.Disconnect()
}

func TestClearTakesTheHotbarFirst(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalConfig()
	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	ten := protocol.ItemStack{ItemID: servertest.MustItem("minecraft:stone"), Count: 10}
	srv.GiveSlot("Testificate", player.HotbarSlot, ten)
	srv.GiveSlot("Testificate", player.MainSlot, ten)
	srv.GiveSlot("Testificate", player.ArmorSlot, ten)
	srv.GiveSlot("Testificate", player.OffHandSlot, ten)

	c.ChatCommand("clear @s minecraft:stone 25")
	twentyFive := int64(25)
	servertest.AwaitCommandFeedbackText(t, c, "commands.clear.success.single",
		protocol.Text{Number: &twentyFive}, servertest.PlayerDisplayComponent("Testificate"))

	if got := srv.InventorySlot("Testificate", player.HotbarSlot); !got.Empty() {
		t.Errorf("the hotbar slot = %+v, want it emptied first", got)
	}
	if got := srv.InventorySlot("Testificate", player.MainSlot); !got.Empty() {
		t.Errorf("the main slot = %+v, want it emptied second", got)
	}
	if got := srv.InventorySlot("Testificate", player.ArmorSlot); got.Count != 5 {
		t.Errorf("the armour slot = %+v, want five left of ten", got)
	}
	if got := srv.InventorySlot("Testificate", player.OffHandSlot); got.Count != 10 {
		t.Errorf("the off-hand slot = %+v, want the ten untouched", got)
	}
	c.Disconnect()
}
