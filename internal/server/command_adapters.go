package server

import (
	"github.com/golem-mc/golem/internal/server/advancement"
	"log/slog"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/chatsecurity"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func (c *client) Name() string { return c.player.Name }

func (c *client) Info(msg string, args ...any) { c.log.Info(msg, args...) }

func (c *client) Feedback(key string, with ...protocol.Text) error {
	return c.FeedbackText(protocol.Text{Translate: key, With: with})
}

func (c *client) FeedbackText(text protocol.Text) error {
	if !c.theWorld().BoolRule(world.RuleSendFeedback) {
		return nil
	}
	var b protocol.Buffer
	b.PutText(text)
	b.PutBool(false) // in the chat window, not over the hotbar
	c.send(protocol.IDPlaySystemChat, b.Bytes())
	return nil
}

func (c *client) InformAdmins(message protocol.Text) { c.informAdminsAs(c.DisplayName(), message) }

type adminEchoer interface {
	informAdminsAs(name, message protocol.Text)
}

func (c *client) informAdminsAs(name, message protocol.Text) {
	c.srv.informAdmins(c.player.UUID, true, name, message)
}

func (s *Server) informAdmins(runner uuid.UUID, logAdmin bool, name, message protocol.Text) {
	echo := protocol.Text{
		Translate: "chat.type.admin",
		With:      []protocol.Text{name, message},
		Color:     protocol.ColorGray,
		Italic:    true,
	}
	send, _, logAdminRule := s.world.FeedbackRules()
	if send {
		for _, other := range s.playerClients() {
			if other.player.UUID == runner || s.ops.Level(other.player.UUID) == 0 {
				continue
			}
			other.Notify(echo)
		}
	}
	if !logAdmin || !logAdminRule {
		return
	}
	slog.Info(echo.Plain(), protocol.LogComponentKey, echo)
}

func (c *client) Error(key string) error {
	c.sendFailure(protocol.Text{Translate: key})
	return nil
}

func (c *client) Message(text protocol.Text) error {
	var b protocol.Buffer
	b.PutText(text)
	b.PutBool(false) // in the chat window, not over the hotbar
	c.send(protocol.IDPlaySystemChat, b.Bytes())
	return nil
}

func (c *client) CommandTree() *command.Node {
	return c.srv.pluginCommandTree(c, c.PermLevel())
}

func (c *client) SelfEntity() command.Entity { return c }

func (c *client) DataTag() (nbt.CompoundTag, bool) {
	state, ok := c.savedTag()
	if !ok {
		return nil, false
	}
	c.addSelectedItem(state)
	return state, true
}

func (c *client) BaseDataTag(key string) (nbt.Tag, bool) {
	if c.player == nil {
		return nil, false
	}
	switch key {
	case "UUID":
		return nbt.UUIDToIntArray(c.player.UUID), true
	case "Pos":
		pos := c.player.Position()
		return vec3Tag(pos.X, pos.Y, pos.Z), true
	case "Rotation":
		pos := c.player.Position()
		return nbt.List{Elem: nbt.TypeFloat, Items: []nbt.Tag{nbt.Float(pos.Yaw), nbt.Float(pos.Pitch)}}, true
	}
	return nil, false
}

func (c *client) addSelectedItem(state *nbt.OrderedCompound) {
	if held := c.heldItem(protocol.HandMain); !held.Empty() {
		state.Set("SelectedItem", registry.StackTag(held))
	}
}

func (c *client) savedTag() (*nbt.OrderedCompound, bool) {
	if c.player == nil {
		return nil, false
	}
	return c.playerSaveState(c.savedVehicle(false), c.srv.savedPearlTags(c.player.UUID)), true
}

func (c *client) playerSaveState(vehicle nbt.Compound, pearls []nbt.Tag) *nbt.OrderedCompound {
	c.srv.wardenMu.Lock()
	tracker := c.wardenTracker
	c.srv.wardenMu.Unlock()
	extra := playerSaveExtras{warden: tracker.Tag()}
	if at, ok := c.srv.raidOmenPosition(c.player.UUID); ok {
		extra.raid = nbt.IntArray{int32(at.X), int32(at.Y), int32(at.Z)}
	}
	post := nbt.Compound{}
	c.storePostEffects(post)
	extra.post = post["post_effects"]
	if st := c.abilities.Load(); st != nil {
		extra.speeds = st
	}
	return orderedPlayerState(c.saved, c.player, c.flying.Load(), c.dimension().name, c.xpSeed.Load(), c.spawnPoint.Load(), vehicle, pearls, c.recipeBook.Load(), c.portalCooldown.Load(), extra)
}

func (c *client) ChatArgument(string) *chatsecurity.Message { return nil }

func (c *client) BroadcastSay(message *chatsecurity.Message, resolved protocol.Text) {
	c.srv.broadcastCommandChat("minecraft:say_command", c.DisplayName(), message, resolved, c.enqueueChatRelay)
}

func (c *client) BroadcastMe(message *chatsecurity.Message, resolved protocol.Text) {
	c.srv.broadcastCommandChat("minecraft:emote_command", c.DisplayName(), message, resolved, c.enqueueChatRelay)
}

func (c *client) OutgoingMessage(from protocol.Text, message *chatsecurity.Message, to protocol.Text, resolved protocol.Text) {
	c.commandChat("minecraft:msg_command_outgoing", from, message, &to, resolved)
}

func (c *client) TeamMessage(outgoing bool, from protocol.Text, message *chatsecurity.Message, team protocol.Text, resolved protocol.Text) {
	chatType := "minecraft:team_msg_command_incoming"
	if outgoing {
		chatType = "minecraft:team_msg_command_outgoing"
	}
	c.commandChat(chatType, from, message, &team, resolved)
}

func (c *client) ErrorWith(key string, with ...protocol.Text) error {
	c.sendFailure(protocol.Text{Translate: key, With: with})
	return nil
}

func (c *client) Advancements() *advancement.Progress { return c.advancements.Load() }

func (c *client) FlushAdvancements(show bool) {
	if progress := c.advancements.Load(); progress != nil {
		c.sendAdvancementUpdate(progress, show)
	}
}

func (c *client) GiveExperiencePoints(points int) {
	c.giveExperiencePoints(points, rules.GiveExperiencePoints)
}

func (c *client) giveExperiencePoints(points int, award func(*player.Vitals, int) *rules.LevelUp) {
	points = c.pluginExpChange(points)
	if points == 0 {
		return
	}
	c.giveExperience(func(v *player.Vitals) *rules.LevelUp { return award(v, points) })
}

func (c *client) GiveExperienceLevels(levels int) {
	c.giveExperience(func(v *player.Vitals) *rules.LevelUp { return rules.GiveExperienceLevels(v, levels) })
}

func (c *client) giveExperience(give func(*player.Vitals) *rules.LevelUp) {
	var levelUp *rules.LevelUp
	var was, now int
	c.player.UpdateVitals(func(v *player.Vitals) {
		was = v.ExperienceLevel
		levelUp = give(v)
		now = v.ExperienceLevel
	})
	defer c.pluginLevelChange(was, now)
	if err := c.sendExperience(); err != nil {
		c.log.Debug("could not send experience", "error", err)
	}
	c.srv.broadcastWorld(c.theWorld(), protocol.IDPlayEntityMetadata, scoreMetadata(c.player))
	if levelUp != nil {
		pos := c.player.Position()
		c.srv.broadcastSoundID(c.theWorld(),
			registry.SoundEntityPlayerLevelup, protocol.SoundCategoryPlayer,
			pos.X, pos.Y, pos.Z,
			levelUp.Volume, levelUp.Pitch)

	}
}

func (c *client) SetExperiencePoints(points int) bool {
	var accepted, changed bool
	c.player.UpdateVitals(func(v *player.Vitals) {
		accepted, changed = rules.SetExperiencePoints(v, points)
	})
	if changed {
		if err := c.sendExperience(); err != nil {
			c.log.Debug("could not send experience", "error", err)
		}
	}
	return accepted
}

func (c *client) SetExperienceLevels(levels int) bool {
	var changed bool
	var was, now int
	c.player.UpdateVitals(func(v *player.Vitals) {
		was = v.ExperienceLevel
		changed = rules.SetExperienceLevels(v, levels)
		now = v.ExperienceLevel
	})
	if changed {
		defer c.pluginLevelChange(was, now)
		if err := c.sendExperience(); err != nil {
			c.log.Debug("could not send experience", "error", err)
		}
	}
	return changed
}

func (c *client) ExperiencePoints() int {
	vitals := c.player.Vitals()
	return rules.ExperiencePointsWithinLevel(&vitals)
}

func (c *client) ExperienceLevels() int {
	return c.player.Vitals().ExperienceLevel
}

func (c *client) Silent() bool { return false }
