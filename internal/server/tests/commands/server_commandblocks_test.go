package commands

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func commandBlockSelectState(t *testing.T, name, facing string, conditional bool) uint16 {
	t.Helper()
	props := map[string]string{"facing": facing, "conditional": "false"}
	if conditional {
		props["conditional"] = "true"
	}
	state, ok := registry.FindState(name, props)
	if !ok {
		t.Fatalf("no %s state with %v", name, props)
	}
	return state
}

func TestImpulseCommandBlockRunsOnceOnTheRise(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 2, 64, 0, "command_block[facing=north,conditional=false]")
	c.Settle()
	c.ProgramCommandBlock(2, 64, 0, "say hi", servertest.ProgramModeImpulse, true, false, false)
	servertest.AwaitCommandFeedback(t, c, "advMode.setCommand.success", "say hi")
	servertest.Setblock(t, c, 2, 65, 0, "lever[face=floor,facing=north]")
	c.Settle()

	c.UseBlock(2, 65, 0)
	c.ExpectSayLine(t, "@", "hi")
	c.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayDisguisedChat))

	c.UseBlock(2, 65, 0)
	c.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayDisguisedChat))
	c.UseBlock(2, 65, 0)
	c.ExpectSayLine(t, "@", "hi")
	c.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayDisguisedChat))

	c.ChatCommand("gamerule command_blocks_work false")
	servertest.AwaitCommandFeedback(t, c, "commands.gamerule.set", "command_blocks_work", "false")
	if srv.GameRule("command_blocks_work") {
		t.Fatal("setup: command_blocks_work is not off")
	}
	c.UseBlock(2, 65, 0)
	c.UseBlock(2, 65, 0)
	c.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayDisguisedChat))

	c.ChatCommand("gamerule command_blocks_work true")
	servertest.AwaitCommandFeedback(t, c, "commands.gamerule.set", "command_blocks_work", "true")
	c.UseBlock(2, 65, 0)
	c.UseBlock(2, 65, 0)
	c.ExpectSayLine(t, "@", "hi")
}

func TestRepeatingCommandBlockRunsEveryTick(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 2, 64, 0, "repeating_command_block[facing=north,conditional=false]")
	c.Settle()
	c.ProgramCommandBlock(2, 64, 0, "say again", servertest.ProgramModeRepeating, true, false, false)
	servertest.AwaitCommandFeedback(t, c, "advMode.setCommand.success", "say again")
	c.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayDisguisedChat))

	servertest.Setblock(t, c, 2, 65, 0, "lever[face=floor,facing=north]")
	c.Settle()
	c.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayDisguisedChat))

	c.UseBlock(2, 65, 0)
	c.ExpectSayLine(t, "@", "again")
	c.ExpectSayLine(t, "@", "again")

	c.UseBlock(2, 65, 0)
	c.PumpTicks(srv, 10, func(int32, []byte) bool { return false })
	c.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayDisguisedChat))

	c.ChatCommand("gamerule command_blocks_work false")
	servertest.AwaitCommandFeedback(t, c, "commands.gamerule.set", "command_blocks_work", "false")
	if srv.GameRule("command_blocks_work") {
		t.Fatal("setup: command_blocks_work is not off")
	}
	c.UseBlock(2, 65, 0)
	c.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayDisguisedChat))

	c.ChatCommand("gamerule command_blocks_work true")
	servertest.AwaitCommandFeedback(t, c, "commands.gamerule.set", "command_blocks_work", "true")
	c.ExpectSayLine(t, "@", "again")
	c.UseBlock(2, 65, 0)
	c.PumpTicks(srv, 10, func(int32, []byte) bool { return false })
	c.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayDisguisedChat))
}

func TestChainCommandBlockRunsAfterTheBlockBehindIt(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 2, 64, 0, "command_block[facing=east,conditional=false]")
	servertest.Setblock(t, c, 3, 64, 0, "chain_command_block[facing=east,conditional=true]")
	servertest.Setblock(t, c, 2, 65, 0, "lever[face=floor,facing=north]")
	c.Settle()
	c.ProgramCommandBlock(2, 64, 0, "say one", servertest.ProgramModeImpulse, true, false, false)
	servertest.AwaitCommandFeedback(t, c, "advMode.setCommand.success", "say one")
	c.ProgramCommandBlock(3, 64, 0, "say chained", servertest.ProgramModeChain, true, true, true)
	servertest.AwaitCommandFeedback(t, c, "advMode.setCommand.success", "say chained")
	c.Settle()

	c.UseBlock(2, 65, 0)
	c.ExpectSayLine(t, "@", "one")
	c.ExpectSayLine(t, "@", "chained")
	c.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayDisguisedChat))
	chainTag, ok := srv.BlockEntityTagAt(3, 64, 0)
	if !ok {
		t.Fatal("the chain block has no entity")
	}
	if met, _ := nbt.Get[nbt.Byte](chainTag, "conditionMet"); met == 0 {
		t.Error("the chain walk did not store the condition it met")
	}

	c.ProgramCommandBlock(2, 64, 0, "notacommand hi", servertest.ProgramModeImpulse, true, false, false)
	servertest.AwaitCommandFeedback(t, c, "advMode.setCommand.success", "notacommand hi")
	c.Settle()
	c.UseBlock(2, 65, 0)
	c.UseBlock(2, 65, 0)
	c.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayDisguisedChat))

	c.ProgramCommandBlock(2, 64, 0, "say one", servertest.ProgramModeImpulse, true, false, false)
	servertest.AwaitCommandFeedback(t, c, "advMode.setCommand.success", "say one")
	c.Settle()
	c.UseBlock(2, 65, 0)
	c.UseBlock(2, 65, 0)
	c.ExpectSayLine(t, "@", "one")
	c.ExpectSayLine(t, "@", "chained")
	c.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayDisguisedChat))
}

func TestFailedCommandBlockCommandLeavesAChainSilent(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 2, 64, 0, "command_block[facing=east,conditional=false]")
	servertest.Setblock(t, c, 3, 64, 0, "chain_command_block[facing=east,conditional=true]")
	servertest.Setblock(t, c, 2, 65, 0, "lever[face=floor,facing=north]")
	c.Settle()
	c.ProgramCommandBlock(3, 64, 0, "say chained", servertest.ProgramModeChain, true, true, true)
	servertest.AwaitCommandFeedback(t, c, "advMode.setCommand.success", "say chained")
	c.Settle()

	for _, command := range []string{"clear Actor"} {
		c.ProgramCommandBlock(2, 64, 0, command, servertest.ProgramModeImpulse, true, false, false)
		servertest.AwaitCommandFeedback(t, c, "advMode.setCommand.success", command)
		c.Settle()
		c.UseBlock(2, 65, 0)
		c.UseBlock(2, 65, 0)
		c.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayDisguisedChat))
	}
}

func TestSetblockAutoCommandBlockStartsItself(t *testing.T) {
	t.Parallel()
	_, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 2, 64, 0,
		`repeating_command_block[facing=north,conditional=false]{auto:1b,Command:"say loop"}`)
	c.ExpectSayLine(t, "@", "loop")
}

func TestProgrammingACommandBlockNeedsACreativeOp(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 2, 64, 0, "command_block[facing=north,conditional=false]")
	c.Settle()

	c.ChatCommand("gamemode survival")
	servertest.AwaitCommandFeedbackText(t, c, "commands.gamemode.success.self",
		protocol.Text{Translate: "gameMode.survival"})
	c.ProgramCommandBlock(2, 64, 0, "say no", servertest.ProgramModeChain, true, true, true)
	servertest.AwaitCommandFeedback(t, c, "advMode.notAllowed")
	if got := srv.BlockAt(2, 64, 0); got != commandBlockSelectState(t, "minecraft:command_block", "north", false) {
		t.Error("a survival operator's programming changed the block")
	}

	c.ChatCommand("gamemode creative")
	servertest.AwaitCommandFeedbackText(t, c, "commands.gamemode.success.self",
		protocol.Text{Translate: "gameMode.creative"})
	c.ProgramCommandBlock(2, 64, 0, "say yes", servertest.ProgramModeImpulse, true, false, false)
	servertest.AwaitCommandFeedback(t, c, "advMode.setCommand.success", "say yes")
	servertest.Setblock(t, c, 2, 65, 0, "lever[face=floor,facing=north]")
	c.Settle()
	c.UseBlock(2, 65, 0)
	c.ExpectSayLine(t, "@", "yes")
}

func TestCommandBlockAlwaysActiveDefaults(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 2, 64, 0, "chain_command_block[facing=north,conditional=false]")
	servertest.Setblock(t, c, 3, 64, 0, "repeating_command_block[facing=north,conditional=false]")
	servertest.Setblock(t, c, 4, 64, 0, "command_block[facing=north,conditional=false]")
	c.Settle()

	for _, tc := range []struct {
		x, y, z   int32
		name      string
		automatic nbt.Byte
	}{
		{2, 64, 0, "chain", 1},
		{3, 64, 0, "repeating", 0},
		{4, 64, 0, "impulse", 0},
	} {
		tag, ok := srv.BlockEntityTagAt(tc.x, tc.y, tc.z)
		if !ok {
			t.Fatalf("the %s block has no entity", tc.name)
		}
		if auto, _ := nbt.Get[nbt.Byte](tag, "auto"); auto != tc.automatic {
			t.Errorf("the %s block's auto = %d, want %d", tc.name, auto, tc.automatic)
		}
	}
}
