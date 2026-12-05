package chat

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

func TestSayCommand(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	c.ChatCommand("say hello world")
	servertest.ExpectDisguisedChat(t, c, "minecraft:say_command", "Testificate", "hello world", "")
	c.Disconnect()
}

func TestMeCommand(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, c := servertest.Join(t, cfg, "Testificate")

	c.ChatCommand("me waves hello")
	servertest.ExpectDisguisedChat(t, c, "minecraft:emote_command", "Testificate", "waves hello", "")
	c.Disconnect()
}

func TestSayCommandResolvesSelector(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Alice"))

	alice := connect().Join("Alice")

	bob := connect().Join("Bob")
	alice.ExpectPlayerAdded("Bob")
	alice.ExpectAnnouncement("multiplayer.player.joined", "Bob")

	alice.ChatCommand("say @a")
	servertest.ExpectDisguisedChatComponent(t, alice, "minecraft:say_command", "Alice",
		protocol.Text{Extra: []protocol.Text{{Extra: []protocol.Text{
			servertest.PlayerDisplayComponent("Alice"),
			{Text: ", ", Color: protocol.ColorGray},
			servertest.PlayerDisplayComponent("Bob"),
		}}}}, "")

	alice.ChatCommand("say @s @Cmd hi")
	servertest.ExpectDisguisedChatComponent(t, alice, "minecraft:say_command", "Alice",
		protocol.Text{Extra: []protocol.Text{
			servertest.PlayerDisplayComponent("Alice"),
			{Text: " @Cmd hi"},
		}}, "")

	alice.Disconnect()
	bob.Disconnect()
}

func TestSayCommandRefusesOverlongMessage(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	message := strings.Repeat("a", 257)
	c.ChatCommand("say " + message)
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("argument.message.too_long", "257", "256"))
	c.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlaySystemChat))
	c.Disconnect()
}

func TestMessageSelectorsNeedPermission(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg)

	alice := connect().Join("Alice")

	bob := connect().Join("Bob")
	alice.ExpectPlayerAdded("Bob")
	alice.ExpectAnnouncement("multiplayer.player.joined", "Bob")

	alice.ChatCommand("me @a")
	servertest.ExpectDisguisedChat(t, alice, "minecraft:emote_command", "Alice", "@a", "")
	servertest.ExpectDisguisedChat(t, bob, "minecraft:emote_command", "Alice", "@a", "")

	alice.ChatCommand("msg Bob @a")
	servertest.ExpectDisguisedChat(t, bob, "minecraft:msg_command_incoming", "Alice", "@a", "")
	servertest.ExpectDisguisedChat(t, alice, "minecraft:msg_command_outgoing", "Alice", "@a", "Bob")

	alice.ChatCommand("me " + strings.Repeat("a", 257))
	alice.ExpectCommandFailure(servertest.CommandErrorMessageForTest("argument.message.too_long", "257", "256"))
	alice.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlaySystemChat))

	alice.Disconnect()
	bob.Disconnect()
}

func TestMsgCommand(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T, alice, bob *servertest.Client)
	}{
		{"unsigned command is disguised", func(t *testing.T, alice, bob *servertest.Client) {
			alice.ChatCommand("msg Bob psst")
			servertest.ExpectDisguisedChat(t, bob, "minecraft:msg_command_incoming", "Alice", "psst", "")
			servertest.ExpectDisguisedChat(t, alice, "minecraft:msg_command_outgoing", "Alice", "psst", "Bob")
		}},
		{"target, sender and aliases", func(t *testing.T, alice, bob *servertest.Client) {
			alice.ChatCommand("msg Bob secret plans")
			servertest.ExpectDisguisedChat(t, bob, "minecraft:msg_command_incoming", "Alice", "secret plans", "")
			servertest.ExpectDisguisedChat(t, alice, "minecraft:msg_command_outgoing", "Alice", "secret plans", "Bob")

			bob.ChatCommand("w Alice thanks")
			servertest.ExpectDisguisedChat(t, alice, "minecraft:msg_command_incoming", "Bob", "thanks", "")
			servertest.ExpectDisguisedChat(t, bob, "minecraft:msg_command_outgoing", "Bob", "thanks", "Alice")
		}},
		{"resolves selector", func(t *testing.T, alice, bob *servertest.Client) {
			alice.ChatCommand("msg Bob @s hi")
			message := protocol.Text{Extra: []protocol.Text{
				servertest.PlayerDisplayComponent("Alice"),
				{Text: " hi"},
			}}
			servertest.ExpectDisguisedChatComponent(t, bob, "minecraft:msg_command_incoming", "Alice", message, "")
			servertest.ExpectDisguisedChatComponent(t, alice, "minecraft:msg_command_outgoing", "Alice", message, "Bob")
		}},
	}
	cfg := config.Default()
	cfg.OnlineMode = false
	_, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Alice"))

	alice := connect().Join("Alice")
	bob := connect().Join("Bob")
	alice.ExpectPlayerAdded("Bob")
	alice.ExpectAnnouncement("multiplayer.player.joined", "Bob")

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { tt.run(t, alice, bob) })
	}

	alice.Disconnect()
	bob.Disconnect()
}

func TestTeamMsgCommand(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Alice"))
	alice := connect().Join("Alice")
	bob := connect().Join("Bob")
	alice.ExpectPlayerAdded("Bob")
	alice.ExpectAnnouncement("multiplayer.player.joined", "Bob")
	carol := connect().Join("Carol")
	alice.ExpectPlayerAdded("Carol")
	alice.ExpectAnnouncement("multiplayer.player.joined", "Carol")

	alice.ChatCommand("team add red")
	alice.ChatCommand("team modify red color red")
	alice.ChatCommand("team join red Alice")
	alice.ChatCommand("team join red Bob")
	redAlice := servertest.TeamPlayerDisplayComponent("Alice", "", "red")
	redBob := servertest.TeamPlayerDisplayComponent("Bob", "", "red")
	red := protocol.Text{Translate: "chat.square_brackets", With: []protocol.Text{{Text: "red"}}, Color: "red",
		ClickCommand: "/teammsg ", HoverText: &protocol.Text{Translate: "chat.type.team.hover"}}

	alice.ChatCommand("teammsg hi team")
	servertest.ExpectDisguisedChatTo(t, alice, "minecraft:team_msg_command_outgoing", redAlice, protocol.Text{Text: "hi team"}, &red)
	servertest.ExpectDisguisedChatTo(t, bob, "minecraft:team_msg_command_incoming", redAlice, protocol.Text{Text: "hi team"}, &red)

	bob.ChatCommand("tm got it")
	servertest.ExpectDisguisedChatTo(t, bob, "minecraft:team_msg_command_outgoing", redBob, protocol.Text{Text: "got it"}, &red)
	servertest.ExpectDisguisedChatTo(t, alice, "minecraft:team_msg_command_incoming", redBob, protocol.Text{Text: "got it"}, &red)

	alice.ChatCommand("msg Carol only you")
	servertest.ExpectDisguisedChat(t, carol, "minecraft:msg_command_incoming", redAlice, "only you", "")
	carol.ChatCommand("teammsg anyone?")
	carol.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.teammsg.failed.noteam"))

	alice.Disconnect()
	bob.Disconnect()
	carol.Disconnect()
}

func TestSeedCommand(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()

	data, err := nbt.Encode("", nbt.Compound{"Data": nbt.Compound{
		"WorldGenSettings": nbt.Compound{"seed": nbt.Long(12345)},
	}})
	if err != nil {
		t.Fatalf("encode level.dat: %v", err)
	}
	if err := servertest.WriteGzip(filepath.Join(cfg.LevelName, "level.dat"), data); err != nil {
		t.Fatalf("write level.dat: %v", err)
	}

	_, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))

	c.ChatCommand("seed")
	if seed := c.ExpectSeed(); seed != 12345 {
		t.Errorf("/seed named %d, want 12345", seed)
	}
	c.Disconnect()
}
