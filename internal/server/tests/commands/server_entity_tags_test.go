package commands

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"slices"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

func TestTagAddsListsAndRemovesAPlayersTag(t *testing.T) {
	t.Parallel()
	_, c := servertest.Join(t, servertest.MobTestConfig(), "Keeper", servertest.OpsListing(t, "Keeper"))

	c.ChatCommand("tag @s add hello")
	c.ExpectCommandFeedbackText("commands.tag.add.success.single",
		protocol.Text{Text: "hello"}, servertest.PlayerDisplayComponent("Keeper"))
	c.ChatCommand("tag @s add world")
	c.ExpectCommandFeedbackText("commands.tag.add.success.single",
		protocol.Text{Text: "world"}, servertest.PlayerDisplayComponent("Keeper"))

	c.ChatCommand("tag @s list")
	c.ExpectCommandFeedbackText("commands.tag.list.single.success",
		servertest.PlayerDisplayComponent("Keeper"), servertest.TagCountText(2), servertest.GreenTagText("hello", "world"))

	c.ChatCommand("tag @s add hello")
	c.ExpectTagRefusal("commands.tag.add.failed")
	c.ChatCommand("tag @s remove what")
	c.ExpectTagRefusal("commands.tag.remove.failed")

	c.ChatCommand("tag @s remove hello")
	c.ExpectCommandFeedbackText("commands.tag.remove.success.single",
		protocol.Text{Text: "hello"}, servertest.PlayerDisplayComponent("Keeper"))
	c.ChatCommand("tag @s remove world")
	c.ExpectCommandFeedbackText("commands.tag.remove.success.single",
		protocol.Text{Text: "world"}, servertest.PlayerDisplayComponent("Keeper"))

	c.ChatCommand("tag @s list")
	c.ExpectCommandFeedbackText("commands.tag.list.multiple.empty", servertest.TagCountText(0))
	c.ChatCommand("tag @s add alpha")
	c.ExpectCommandFeedbackText("commands.tag.add.success.single",
		protocol.Text{Text: "alpha"}, servertest.PlayerDisplayComponent("Keeper"))
	c.CommandSuggestion(1, "/tag @s remove al")
	if _, start, _, matches := c.ExpectCommandSuggestions(); start != int32(len("/tag @s remove ")) || !slices.Equal(matches, []string{"alpha"}) {
		t.Errorf("the remove suggestions = start %d %v, want the held alpha from %d", start, matches, len("/tag @s remove "))
	}
	c.CommandSuggestion(1, "/tag @s remove x")
	if _, start, length, matches := c.ExpectCommandSuggestions(); start != 0 || length != 0 || matches != nil {
		t.Errorf("an unheld tag's remove suggestions = start %d length %d %v, want none", start, length, matches)
	}

	c.Disconnect()
}

func TestTheTagSelectorMatchesASummonsTags(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Keeper", servertest.OpsListing(t, "Keeper"))

	c.ChatCommand(`summon minecraft:pig 1.5 64 0.5 {Tags:["b"]}`)
	tagged := c.ExpectMobSpawn(protocol.EntityTypePig)
	c.ChatCommand("summon minecraft:pig 3.5 64 0.5")
	plain := c.ExpectMobSpawn(protocol.EntityTypePig)

	c.ChatCommand("kill @e[tag=b]")
	servertest.AwaitCommandFeedbackText(t, c, "commands.kill.success.single",
		servertest.EntityDisplayComponent("minecraft:pig", "entity.minecraft.pig", tagged.Uuid))
	c.ChatCommand("tag @e[type=minecraft:pig,tag=] add marked")
	servertest.AwaitCommandFeedbackText(t, c, "commands.tag.add.success.single",
		protocol.Text{Text: "marked"}, servertest.EntityDisplayComponent("minecraft:pig", "entity.minecraft.pig", plain.Uuid))
	c.ChatCommand("kill @e[type=minecraft:pig,tag=!marked]")
	c.ExpectTagRefusal("argument.entity.notfound.entity")

	c.CommandSuggestion(1, "/tag @e[type=minecraft:pig] remove mar")
	var skipped []servertest.PushedPacket
	defer func() { c.Unread(skipped...) }()
	c.ReadTicks(srv, 200, func(packetID int32, data []byte) bool {
		if packetID != protocol.IDPlayCommandSuggestions {
			skipped = append(skipped, servertest.PushedPacket{Id: packetID, Data: data})
			return false
		}
		r := protocol.NewReader(data)
		if id := r.ReadVarInt(); id != 1 {
			skipped = append(skipped, servertest.PushedPacket{Id: packetID, Data: data})
			return false
		}
		start := r.ReadVarInt()
		r.ReadVarInt() // length, which the one match spells by itself
		var matches []string
		for range r.ReadVarInt() {
			matches = append(matches, r.ReadString(32767))
			r.ReadBool() // tooltip, which the server does not send
		}
		if start != int32(len("/tag @e[type=minecraft:pig] remove ")) || !slices.Equal(matches, []string{"marked"}) {
			t.Errorf("the remove suggestions = start %d %v, want the held marked from %d", start, matches, len("/tag @e[type=minecraft:pig] remove "))
		}
		return true
	})

	servertest.PollUntil(t, 10*time.Second, func() bool { return srv.MobCount() == 1 })
	c.Disconnect()
}

func TestTagsSurviveASaveAndReload(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Keeper"))
	c := connect().Join("Keeper")

	c.ChatCommand(`summon minecraft:pig 1.5 64 0.5 {Tags:["b"]}`)
	pig := c.ExpectMobSpawn(protocol.EntityTypePig)
	c.ChatCommand("tag @e[type=minecraft:pig] add a")
	servertest.AwaitCommandFeedbackText(t, c, "commands.tag.add.success.single",
		protocol.Text{Text: "a"}, servertest.EntityDisplayComponent("minecraft:pig", "entity.minecraft.pig", pig.Uuid))
	c.ChatCommand("tag @s add mine")
	servertest.AwaitCommandFeedbackText(t, c, "commands.tag.add.success.single",
		protocol.Text{Text: "mine"}, servertest.PlayerDisplayComponent("Keeper"))

	c.Disconnect()
	servertest.PollUntil(t, 10*time.Second, func() bool { return srv.MobCount() == 0 })
	srv.FlushMobs()

	saved := servertest.SavedMobsByUUID(t, cfg.LevelName)
	compound, ok := saved[pig.Uuid]
	if !ok {
		t.Fatalf("the pig's save was not written at all")
	}
	list, ok := nbt.Get[nbt.List](compound, "Tags")
	if !ok {
		t.Fatalf("the saved pig carries no Tags, want a and b")
	}
	var tags []string
	for _, item := range list.Items {
		tags = append(tags, string(item.(nbt.String)))
	}
	slices.Sort(tags)
	if !slices.Equal(tags, []string{"a", "b"}) {
		t.Errorf("the saved pig's Tags = %v, want a and b", tags)
	}

	second := connect().Join("Keeper")
	second.ChatCommand("tag @e[type=minecraft:pig,tag=b] list")
	servertest.AwaitCommandFeedbackText(t, second, "commands.tag.list.single.success",
		servertest.EntityDisplayComponent("minecraft:pig", "entity.minecraft.pig", pig.Uuid),
		servertest.TagCountText(2), servertest.GreenTagText("a", "b"))
	second.ChatCommand("tag @s list")
	servertest.AwaitCommandFeedbackText(t, second, "commands.tag.list.single.success",
		servertest.PlayerDisplayComponent("Keeper"), servertest.TagCountText(1), servertest.GreenTagText("mine"))
	second.Disconnect()
}
