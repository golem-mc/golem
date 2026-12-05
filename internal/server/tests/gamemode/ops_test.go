package gamemode

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
)

func rootCommandNames(t *testing.T, nodes []servertest.TestCommandNode) []string {
	t.Helper()
	if len(nodes) == 0 || nodes[0].Typ != 0 {
		t.Fatal("commands packet has no root node")
	}
	var names []string
	for _, index := range nodes[0].Children {
		node := nodes[index]
		if node.Typ == 1 {
			names = append(names, node.Name)
		}
	}
	return names
}

func TestOpsFileGatesTheCommands(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, connect := servertest.Start(t, cfg, servertest.WriteOpsFile(t,
		servertest.OpRecord{UUID: protocol.OfflineUUID("Alice").String(), Name: "Alice", Level: 2},
	))

	alice := connect()
	alice.Login("Alice")
	alice.Configure()
	names := rootCommandNames(t, servertest.DecodeCommands(t, alice.AwaitPlay(protocol.IDPlayCommands)))
	for _, want := range []string{"list", "time", "gamemode", "give", "kill", "clear", "difficulty", "weather", "setblock", "seed", "say", "spawnpoint", "setworldspawn", "teleport", "tp"} {
		if !slices.Contains(names, want) {
			t.Errorf("commands offered to a gamemaster lack %q: %v", want, names)
		}
	}
	for _, absent := range []string{"op", "deop"} {
		if slices.Contains(names, absent) {
			t.Errorf("commands offered to a gamemaster include %q: %v", absent, names)
		}
	}
	alice.SkipJoin()
	alice.Disconnect()

	bob := connect()
	bob.Login("Bob")
	bob.Configure()
	names = rootCommandNames(t, servertest.DecodeCommands(t, bob.AwaitPlay(protocol.IDPlayCommands)))
	for _, absent := range []string{"time", "gamemode", "give", "kill", "clear", "difficulty", "weather", "op", "deop", "setblock", "say", "seed", "teleport", "tp"} {
		if slices.Contains(names, absent) {
			t.Errorf("commands offered to a non-op include %q: %v", absent, names)
		}
	}
	if !slices.Contains(names, "list") {
		t.Errorf("commands offered to a non-op lack list: %v", names)
	}
	bob.SkipJoin()

	bob.ChatCommand("time set 1000")
	bob.ExpectCommandError(
		servertest.CommandErrorMessageForTest("command.unknown.command"),
		servertest.CommandErrorContextForTest("time set 1000", 0),
	)
	bob.Disconnect()
}

func TestOpCommand(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg, servertest.WriteOpsFile(t,
		servertest.OpRecord{UUID: protocol.OfflineUUID("Alice").String(), Name: "Alice", Level: 4},
	))

	alice := connect().Join("Alice")

	bob := connect().Join("Bob")

	alice.ExpectPlayerAdded("Bob")
	alice.ExpectAnnouncement("multiplayer.player.joined", "Bob")

	alice.ChatCommand("op Bob")
	alice.ExpectCommandFeedback("commands.op.success", "Bob")

	names := rootCommandNames(t, servertest.DecodeCommands(t, bob.ExpectPlay(protocol.IDPlayCommands)))
	if !slices.Contains(names, "op") || !slices.Contains(names, "time") {
		t.Errorf("commands offered to a fresh operator = %v, want op and time among them", names)
	}
	event := protocol.NewReader(bob.ExpectPlay(protocol.IDPlayEntityEvent))
	event.ReadI32() // Bob's own entity, which the event is played on
	if got := event.ReadU8(); got != 24+4 {
		t.Errorf("entity event status = %d, want %d (permission level 4)", got, 24+4)
	}

	records := servertest.ReadOpsFile(t, srv)
	if len(records) != 2 {
		t.Fatalf("ops.json holds %d entries, want 2", len(records))
	}
	found := map[string]int{}
	for _, record := range records {
		found[record.Name] = record.Level
	}
	if found["Bob"] != 4 || found["Alice"] != 4 {
		t.Errorf("ops.json = %+v, want Alice and Bob at level 4", records)
	}

	alice.Disconnect()
	bob.Disconnect()
}
