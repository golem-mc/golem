package commands

import (
	"bytes"
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
)

func TestKillSelectorSkipsADyingCow(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Join(t, cfg, "Testificate", servertest.OpsListing(t, "Testificate"))
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()

	srv.StopTick()
	cow := srv.SpawnMob("minecraft:cow", 2.5, 64, 0.5)
	cowUUID, ok := srv.MobUUID(cow)
	if !ok {
		t.Fatal("the cow has no UUID to be named by")
	}
	c.Settle()

	c.ChatCommand("kill @e[type=cow]")
	servertest.AwaitCommandFeedbackText(t, c, "commands.kill.success.single",
		servertest.EntityDisplayComponent("minecraft:cow", "entity.minecraft.cow", mustUUID(t, cowUUID)))

	c.ChatCommand("kill @e[type=cow]")
	expectNotfoundEntity(t, c)

	c.Disconnect()
}

func expectNotfoundEntity(t *testing.T, c *servertest.Client) {
	t.Helper()
	data := c.AwaitPacket(protocol.IDPlaySystemChat)
	if want := servertest.CommandErrorMessageForTest("argument.entity.notfound.entity"); !bytes.Equal(data, want) {
		t.Errorf("the empty sweep answered % X, want the not-found refusal % X", data, want)
	}
}

func expectNoChat(t *testing.T, c *servertest.Client) {
	t.Helper()
	c.Send(protocol.IDPlayPingRequest, func(b *protocol.Buffer) { b.PutI64(1) })
	for id, data := range c.Stream() {
		t.Helper()
		switch id {
		case protocol.IDPlayPingResponse:
			return
		case protocol.IDPlayDisguisedChat, protocol.IDPlaySystemChat:
			t.Fatalf("a chat arrived where silence was wanted: % X", data)
		}
	}
	t.Fatal("the ping was never answered")
}
