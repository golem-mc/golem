package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: EndCrystal.readAdditionalSaveData
func TestRemovingShowBottomRestoresEndCrystalBase(t *testing.T) {
	t.Parallel()
	const name = "Tester"
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), name, servertest.OpsListing(t, name))
	servertest.HoldTicks(t, srv)
	const crystal = "@e[type=end_crystal,limit=1,sort=nearest]"

	c.ChatCommand("summon end_crystal ~ ~ ~3 {ShowBottom:0b}")
	spawn := c.AwaitSpawn(protocol.EntityTypeEndCrystal)
	display := servertest.EntityDisplayComponent("minecraft:end_crystal", "entity.minecraft.end_crystal", spawn.Uuid)
	servertest.AwaitCommandFeedbackText(t, c, "commands.summon.success", display)
	bottom, ok := c.MetaEntryWithinTicks(srv, 2, spawn.EntityID, protocol.MetadataIndexEndCrystalShowBottom)
	if !ok || bottom.Typ != protocol.MetadataBoolean || bottom.FlagVal {
		t.Fatalf("summoned crystal ShowBottom = %t (present %t, type %d), want boolean false", bottom.FlagVal, ok, bottom.Typ)
	}

	c.ChatCommand("data remove entity " + crystal + " ShowBottom")
	servertest.AwaitCommandFeedbackText(t, c, "commands.data.entity.modified", display)
	bottom, ok = c.MetaEntryWithinTicks(srv, 2, spawn.EntityID, protocol.MetadataIndexEndCrystalShowBottom)
	if !ok || bottom.Typ != protocol.MetadataBoolean || !bottom.FlagVal {
		t.Errorf("after removal, crystal ShowBottom = %t (present %t, type %d), want boolean true", bottom.FlagVal, ok, bottom.Typ)
	}

	c.ChatCommand("data get entity " + crystal + " ShowBottom")
	c.ExpectCommandFeedbackText("commands.data.entity.query", display, servertest.NBTArg("1b"))
}
