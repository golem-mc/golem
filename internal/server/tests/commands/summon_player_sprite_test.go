package commands

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func TestSummonFeedbackKeepsPlayerSpriteName(t *testing.T) {
	t.Parallel()
	c := dataWorld(t, "Testificate")
	c.ChatCommand(`summon minecraft:marker 2.5 64 2.5 {CustomName:{player:"Steve"}}`)
	feedback := c.ExpectPlay(protocol.IDPlaySystemChat)
	if !bytes.Contains(feedback, []byte("Steve")) || bytes.Contains(feedback, []byte("entity.minecraft.marker")) {
		t.Errorf("summon feedback = % X, want the player sprite name", feedback)
	}
	c.Disconnect()
}
