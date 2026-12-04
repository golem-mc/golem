package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const signLineMax = 384

func (c *client) signPlaced(b registry.Block, x, y, z int32, stack protocol.ItemStack) {
	kind, ok := world.SignEntityKind(b)
	if !ok {
		return
	}
	w := c.theWorld()
	w.RemoveBlockEntity(x, y, z)
	be := w.EnsureBlockEntity(x, y, z, kind)
	if be == nil {
		return
	}
	var written, editable bool
	typeID, tag, hasData := stack.BlockEntityDataOf()
	hasData = hasData && typeID == be.TypeID() && (!world.OpOnlyKind(kind) || c.canUseGameMasterBlocks())
	if hasData {
		tag = w.ResolveSignTag(x, y, z, tag)
	}
	be.Use(func(b *world.BlockEntity) {
		if hasData {
			b.LoadBlockEntityData(typeID, tag)
		}
		b.ApplySignComponents(stack)
		blank := world.SignText{Color: "black"}
		written = b.Waxed || b.SignFront.HasMessage() || b.SignBack.HasMessage() ||
			b.SignFront.Color != blank.Color || b.SignBack.Color != blank.Color ||
			b.SignFront.Glowing || b.SignBack.Glowing
		editable = !b.Waxed && b.SignFront.Editable()
	})
	if written {
		c.srv.broadcastBlockEntity(w, x, y, z, be)
	}
	if editable {
		c.openSignEditor(x, y, z, true)
	}
}

type signResolver struct {
	s *Server
	w *world.World
}

func (r signResolver) ResolveSignLine(x, y, z int32, line nbt.Tag) nbt.Tag {
	src := &commandBlockSource{name: "Sign"}
	src.worldScope = worldScope{srv: r.s, in: func() *dimension { return r.s.dimensionOfWorld(r.w) }, by: src.Profile}
	src.pos = player.Position{X: float64(x) + 0.5, Y: float64(y) + 0.5, Z: float64(z) + 0.5}
	return command.ResolveComponent(src, line)
}

func (c *client) openSignEditor(x, y, z int32, front bool) {
	w := c.theWorld()
	be := w.BlockEntity(x, y, z)
	if be == nil || !world.IsSignKind(be.Kind) {
		return
	}
	be.Use(func(b *world.BlockEntity) { b.Editor = c.player.UUID })
	c.send(protocol.IDPlayBlockUpdate, blockUpdate(x, y, z, w.BlockAt(x, y, z)))
	c.send(protocol.IDPlayOpenSignEditor, openSignEditorPayload(x, y, z, front))
}

func openSignEditorPayload(x, y, z int32, front bool) []byte {
	var b protocol.Buffer
	b.PutPosition(x, y, z)
	b.PutBool(front)
	return b.Bytes()
}

func (s *Server) clearFarSignEditor(w *world.World, be *world.BlockEntity) {
	editor := be.SignEditor()
	if editor == uuid.Nil {
		return
	}
	s.mu.RLock()
	c := s.clients[editor]
	s.mu.RUnlock()
	if c != nil && c.theWorld() == w {
		pos := c.player.Position()
		if rules.WithinContainerRange(c.blockRange(),
			pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z, float64(be.X), float64(be.Y), float64(be.Z)) {
			return
		}
	}
	be.ReleaseSignEditor(editor)
}

func (c *client) handleSignUpdate(r *protocol.Reader) error {
	x, y, z := r.ReadPosition()
	var lines [4]string
	for i := range lines {
		lines[i] = rules.StripFormatting(r.ReadString(signLineMax))
	}
	slot := r.ReadVarInt()
	if err := r.Err(); err != nil {
		return c.decodeFailure("sign_update", err)
	}
	front := slot == 1 // any other slot is the back. vanilla: SignTextSlot.BY_ID
	w := c.theWorld()
	be := w.BlockEntity(x, y, z)
	if be == nil || !world.IsSignKind(be.Kind) {
		return nil
	}
	pos := c.player.Position()
	refused := !rules.WithinContainerRange(c.blockRange(),
		pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z, float64(x), float64(y), float64(z))
	if !refused && c.pluginListening(pluginruntime.SignChange) {
		var cancelled bool
		if lines, cancelled = c.pluginSignChange(x, y, z, front, lines); cancelled {
			be.ReleaseSignEditor(c.player.UUID)
			c.srv.broadcastBlockEntity(w, x, y, z, be)
			return nil
		}
	}
	if !refused {
		be.Use(func(b *world.BlockEntity) { refused = !b.WriteSign(c.player.UUID, front, lines) })
	}
	if refused {
		c.log.Debug("refused a sign update", "x", x, "y", y, "z", z)
		return nil
	}
	w.Touch(x, y, z)
	c.srv.broadcastBlockEntity(w, x, y, z, be)
	return nil
}

func (s *Server) broadcastBlockEntity(w *world.World, x, y, z int32, be *world.BlockEntity) {
	var data nbt.Compound
	be.Use(func(b *world.BlockEntity) { data = b.UpdateTag() })
	s.broadcastBlockChunkExcept(w, nil, x, z, protocol.IDPlayBlockEntityData, blockEntityData(x, y, z, be.TypeID(), data))
}

func (c *client) useSign(b registry.Block, x, y, z int32) (bool, error) {
	kind, ok := world.SignEntityKind(b)
	if !ok {
		return false, nil
	}
	w := c.theWorld()
	be := w.EnsureBlockEntity(x, y, z, kind)
	if be == nil {
		return false, nil
	}
	pos := c.player.Position()
	front := rules.SignFrontFacing(w.BlockAt(x, y, z), x, z, pos.X, pos.Z)
	clicked := c.runSignClicks(w, be, x, y, z, front)
	var waxed, other, editable bool
	be.Use(func(b *world.BlockEntity) { waxed, other, editable = b.SignUse(c.player.UUID, front) })
	if waxed {
		c.useSwing = swingServer
		c.srv.broadcastSoundID(w,
			world.SignWaxedFailSound(kind), protocol.SoundCategoryBlock,
			float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)

		return true, nil
	}
	if clicked {
		c.useSwing = swingServer
		return true, nil
	}
	if other || !editable || !rules.ModeMayBuild(c.player.GameMode()) {
		return false, nil
	}
	c.openSignEditor(x, y, z, front)
	c.useSwing = swingServer
	return true, nil
}

func (c *client) runSignClicks(w *world.World, be *world.BlockEntity, x, y, z int32, front bool) bool {
	var allowed bool
	var events [4]nbt.Compound
	be.Use(func(b *world.BlockEntity) { allowed, events = b.SignClicks(front) })
	clicked := false
	for _, event := range events {
		action, _ := nbt.Get[nbt.String](event, "action")
		switch action {
		case "run_command":
			if allowed {
				line, _ := nbt.Get[nbt.String](event, "command")
				c.srv.runBlockCommand(c.srv.newSignClickSource(w, c, x, y, z), string(line))
			}
		case "show_dialog":
			if allowed {
				if dialog, ok := command.DialogOf(event["dialog"]); ok {
					c.ShowDialog(dialog)
				}
			}
		case "custom":
			if allowed {
				c.pluginSignClick(event)
				c.log.Debug("received custom click action", "id", event["id"], "payload", event["payload"])
			}
		default:
			continue
		}
		clicked = true
	}
	if !allowed && clicked {
		c.send(protocol.IDPlaySystemChat, systemChatPayload(
			protocol.Text{Translate: "sign.click_actions_disabled", Color: protocol.ColorRed}, true))
	}
	return clicked
}

func (s *Server) newSignClickSource(w *world.World, c *client, x, y, z int32) *commandBlockSource {
	src := &commandBlockSource{name: c.player.Name, self: c}
	src.worldScope = worldScope{
		srv: s,
		in:  func() *dimension { return s.dimensionOfWorld(w) },
		by:  src.Profile,
	}
	src.pos = player.Position{X: float64(x) + 0.5, Y: float64(y) + 0.5, Z: float64(z) + 0.5}
	return src
}

func (c *client) useSignApplicator(hand, x, y, z int32) bool {
	w := c.theWorld()
	state := w.BlockAt(x, y, z)
	kind, isSign := world.SignEntityKind(registry.BlockOf(state))
	if !isSign {
		return false
	}
	if !rules.ModeMayBuild(c.player.GameMode()) {
		return false
	}
	be := w.EnsureBlockEntity(x, y, z, kind)
	if be == nil {
		return false
	}
	held := c.heldItem(hand)
	dyeColour, _ := rules.DyeItemColour(held)
	pos := c.player.Position()
	front := rules.SignFrontFacing(state, x, z, pos.X, pos.Z)

	var applied bool
	var sound registry.Sound
	var waxEvent bool
	var data nbt.Compound
	be.Use(func(b *world.BlockEntity) {
		if sound, waxEvent, applied = b.ApplySignItem(registry.Item(held.ItemID), dyeColour, c.player.UUID, front); applied {
			data = b.UpdateTag()
		}
	})
	if !applied {
		return false
	}
	w.Touch(x, y, z)
	c.srv.broadcastBlockChunkExcept(w, nil, x, z, protocol.IDPlayBlockEntityData, blockEntityData(x, y, z, be.TypeID(), data))
	c.runSignClicks(w, be, x, y, z, front)
	if waxEvent {
		c.srv.broadcastLevelEvent(w, protocol.WorldEventWaxOn, x, y, z, 0)
		c.srv.broadcastSoundID(w, rules.SoundWaxOn, protocol.SoundCategoryBlock,
			float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)
	} else {
		c.srv.broadcastSoundID(w,
			sound, protocol.SoundCategoryBlock,
			float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)

	}
	c.gameEventAt(rules.GameEventBlockChange, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, w.BlockAt(x, y, z))
	c.awardUsedHeld(hand)
	c.spendHeld(hand)
	return true
}
