package chat

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func hiddenChatOptionsLine() []byte {
	var b protocol.Buffer
	b.PutText(protocol.Text{Translate: "chat.disabled.options", Color: protocol.ColorRed})
	b.PutBool(false) // in the chat window, not over the hotbar
	return b.Bytes()
}

func expectNoPlayerChat(t *testing.T, srv *server.Server, speaker, c *servertest.Client) {
	t.Helper()
	speaker.SettleKeeping()
	c.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlayDisguisedChat, protocol.IDPlayPlayerChat))
}

func TestHiddenChatIsRefusedNotBroadcast(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg)
	alice := connect().Join("Alice")

	bob := connect().Join("Bob")
	alice.ExpectPlayerAdded("Bob")
	alice.ExpectAnnouncement("multiplayer.player.joined", "Bob")

	alice.SetChatMode(protocol.ChatModeHidden)
	alice.Chat("can you hear me?")

	if data := alice.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(data, hiddenChatOptionsLine()) {
		t.Errorf("the hidden chat answer = % X, want the red chat.disabled.options line", data)
	}
	expectNoPlayerChat(t, srv, alice, alice)
	expectNoPlayerChat(t, srv, alice, bob)

	alice.Disconnect()
	bob.Disconnect()
}

func TestCommandsOnlyPlayerChatsButHearsNoPlayerChat(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg)
	alice := connect().Join("Alice")

	bob := connect().Join("Bob")
	alice.ExpectPlayerAdded("Bob")
	alice.ExpectAnnouncement("multiplayer.player.joined", "Bob")

	alice.SetChatMode(1) // commands only
	alice.Chat("hello")

	if got := expectPlayerChat(t, bob, "minecraft:chat", "Alice",
		protocol.OfflineUUID("Alice"), "hello", "", servertest.ServerStampedChatTimestamp); got != 0 {
		t.Errorf("Bob's copy of Alice's message's index = %d, want 0", got)
	}
	expectNoPlayerChat(t, srv, alice, alice)

	bob.Chat("and to you")
	if got := expectPlayerChat(t, bob, "minecraft:chat", "Bob",
		protocol.OfflineUUID("Bob"), "and to you", "", servertest.ServerStampedChatTimestamp); got != 1 {
		t.Errorf("Bob's own echo's index = %d, want 1 behind Alice's message", got)
	}
	expectNoPlayerChat(t, srv, bob, alice)

	alice.Disconnect()
	bob.Disconnect()
}

func TestHiddenChatStillRunsCommands(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Bob"))
	alice := connect().Join("Alice")
	bob := connect().Join("Bob")
	alice.ExpectPlayerAdded("Bob")
	alice.ExpectAnnouncement("multiplayer.player.joined", "Bob")
	servertest.HoldTicks(t, srv)

	bob.SetChatMode(protocol.ChatModeHidden)
	bob.ChatCommand(`tellraw Alice "executed"`)
	var want protocol.Buffer
	want.PutText(protocol.Text{Text: "executed"})
	want.PutBool(false)
	if got := alice.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, want.Bytes()) {
		t.Errorf("command result = % X, want % X", got, want.Bytes())
	}
	bob.ChatCommand("msg Nobody hi")
	bob.ExpectNoneWithinTicks(srv, 10, servertest.PacketIs(protocol.IDPlaySystemChat))

	alice.Disconnect()
	bob.Disconnect()
}

func TestChatModeReturnsToFull(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, connect := servertest.Start(t, cfg)
	alice := connect().Join("Alice")

	bob := connect().Join("Bob")
	alice.ExpectPlayerAdded("Bob")
	alice.ExpectAnnouncement("multiplayer.player.joined", "Bob")

	alice.SetChatMode(protocol.ChatModeHidden)
	alice.Chat("hidden")
	if data := alice.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(data, hiddenChatOptionsLine()) {
		t.Errorf("the hidden chat answer = % X, want the red chat.disabled.options line", data)
	}

	alice.SetChatMode(protocol.ChatModeFull)
	alice.Settle()
	alice.Chat("visible")

	if got := expectPlayerChat(t, bob, "minecraft:chat", "Alice",
		protocol.OfflineUUID("Alice"), "visible", "", servertest.ServerStampedChatTimestamp); got != 0 {
		t.Errorf("Bob's copy of Alice's message's index = %d, want 0", got)
	}
	if got := expectPlayerChat(t, alice, "minecraft:chat", "Alice",
		protocol.OfflineUUID("Alice"), "visible", "", servertest.ServerStampedChatTimestamp); got != 0 {
		t.Errorf("Alice's own echo's index = %d, want 0: the hidden mode dropped hers", got)
	}

	alice.Disconnect()
	bob.Disconnect()
}
