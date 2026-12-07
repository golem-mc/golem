package server

import (
	"fmt"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

func (c *client) handlePosition(r *protocol.Reader) error {
	x, y, z := r.ReadF64(), r.ReadF64(), r.ReadF64()
	flags := r.ReadU8()
	if err := r.Err(); err != nil {
		return c.decodeFailure("move_player_pos", err)
	}
	if containsInvalidValues(x, y, z, 0, 0) {
		return c.invalidPlayerMovement()
	}
	if !c.clientLoaded() {
		return nil
	}
	if c.isPassenger() {
		return nil
	}
	pos := c.player.Position()
	pos.X, pos.Y, pos.Z = clampHorizontal(x), clampVertical(y), clampHorizontal(z)
	pos.Yaw, pos.Pitch = snapLook(pos.Yaw, pos.Pitch)
	pos.OnGround = flags&movementOnGround != 0
	c.horizontalCollision.Store(flags&movementHorizontalCollision != 0)
	c.moveReported(pos)
	c.sendChunksAsync()
	return nil
}

func (c *client) handlePositionAndRotation(r *protocol.Reader) error {
	x, y, z := r.ReadF64(), r.ReadF64(), r.ReadF64()
	yaw, pitch := r.ReadF32(), r.ReadF32()
	flags := r.ReadU8()
	if err := r.Err(); err != nil {
		return c.decodeFailure("move_player_pos_rot", err)
	}
	if containsInvalidValues(x, y, z, yaw, pitch) {
		return c.invalidPlayerMovement()
	}
	if !c.clientLoaded() {
		return nil
	}
	if !c.isPassenger() {
		c.horizontalCollision.Store(flags&movementHorizontalCollision != 0)
	}
	return c.applyPositionAndRotation(x, y, z, yaw, pitch, flags&movementOnGround != 0)
}

func (c *client) applyPositionAndRotation(x, y, z float64, yaw, pitch float32, onGround bool) error {
	yaw, pitch = snapLook(yaw, pitch)
	if c.isPassenger() {
		c.rotatePassenger(yaw, pitch)
		return nil
	}
	c.moveReported(player.Position{
		X: clampHorizontal(x), Y: clampVertical(y), Z: clampHorizontal(z),
		Yaw: yaw, Pitch: pitch,
		OnGround: onGround,
	})
	c.sendChunksAsync()
	return nil
}

func (c *client) handleRotation(r *protocol.Reader) error {
	yaw, pitch := r.ReadF32(), r.ReadF32()
	flags := r.ReadU8()
	if err := r.Err(); err != nil {
		return c.decodeFailure("move_player_rot", err)
	}
	if !finite(float64(yaw), float64(pitch)) {
		return c.invalidPlayerMovement()
	}
	if !c.clientLoaded() {
		return nil
	}
	yaw, pitch = snapLook(yaw, pitch)
	if c.isPassenger() {
		c.rotatePassenger(yaw, pitch)
		return nil
	}
	pos := c.player.Position()
	pos.Yaw, pos.Pitch = yaw, pitch
	pos.OnGround = flags&movementOnGround != 0
	c.horizontalCollision.Store(flags&movementHorizontalCollision != 0)
	c.moveReported(pos)
	return nil
}

func (c *client) rotatePassenger(yaw, pitch float32) {
	c.tp.mu.Lock()
	pos := c.player.Position()
	pos.Yaw, pos.Pitch = yaw, pitch
	if !c.ignoreMove(pos) {
		c.player.SetPosition(pos)
	}
	c.tp.mu.Unlock()
}

func (c *client) handleMovementFlags(r *protocol.Reader) error {
	flags := r.ReadU8()
	if err := r.Err(); err != nil {
		return c.decodeFailure("move_player_status_only", err)
	}
	if !c.clientLoaded() {
		return nil
	}
	if c.isPassenger() {
		return nil
	}
	pos := c.player.Position()
	pos.Yaw, pos.Pitch = snapLook(pos.Yaw, pos.Pitch)
	pos.OnGround = flags&movementOnGround != 0
	c.horizontalCollision.Store(flags&movementHorizontalCollision != 0)
	c.moveReported(pos)
	return nil
}

func wireHand(hand int32) int32 {
	return protocol.IDOrZero(hand, 2)
}

func (c *client) handleUseItem(r *protocol.Reader) error {
	c.useSwing = swingNone
	hand := r.ReadVarInt()
	seq := r.ReadVarInt() // the block change sequence the click answers with
	yaw, pitch := r.ReadF32(), r.ReadF32()
	if err := r.Err(); err != nil {
		return c.decodeFailure("use_item", err)
	}
	hand = wireHand(hand)
	defer c.swingForUse(hand)
	if !c.clientLoaded() {
		return nil
	}
	if finite(float64(yaw), float64(pitch)) {
		if held := c.heldItem(hand); !held.Empty() {
			c.player.UpdatePosition(func(pos *player.Position) {
				pos.Yaw, pos.Pitch = snapLook(yaw, pitch)
			})
		}
	}
	if c.demoLocked() {
		c.ackBlock(seq)
		return nil
	}
	if e := c.pluginInteract(plugin.RightClickAir, hand, nil, 0, plugin.Vec3{}); e != nil && (e.Cancelled() || e.DenyItem) {
		c.ackBlock(seq)
		return nil
	}
	held := c.heldItem(hand)
	if c.onCooldown(held) {
		c.ackBlock(seq)
		return nil
	}
	equipped, err := c.equipHeldItem(hand, held)
	if err != nil {
		return err
	}
	if equipped {
		c.useSwing = swingPredicted
		c.ackBlock(seq)
		return nil
	}
	c.handleUseEating(hand)
	c.handleUseShield(hand)
	c.handleUseSpear(hand)
	c.handleUseBow(hand)
	c.handleUseSpyglass(hand)
	c.handleUseCrossbow(hand)
	c.handleUseTrident(hand)
	c.handleUseInstrument(hand)
	var change itemUseChange
	c.itemUse = &change
	used := false
	for _, use := range []func(int32) bool{
		c.handleUseBundle, c.handleUseThrown, c.handleUseEye, c.handleUseFishingRod,
		c.handleUseSteeringStick, c.handleUseCarrotStick, c.handleUseFirework,
		c.handleUseSpawnEgg, c.handleUseBucket, c.handleUseBottle,
		c.handleUseMap, c.handleUseBoat, c.handleUsePlaceOnWater,
		c.handleUseBook, c.handleUseKnowledgeBook,
	} {
		c.useSwing = swingPredicted
		if use(hand) {
			used = true
			break
		}
		c.useSwing = swingNone
	}
	c.itemUse = nil
	if used || change.pending() {
		c.finishItemUse(hand, held, change, useInAir, used && rules.DefaultUseIsInstant(held))
	}
	c.ackBlock(seq)
	return nil
}

func (c *client) handlePlayerAction(r *protocol.Reader) error {
	status := r.ReadVarInt()
	x, y, z := r.ReadPosition()
	face := int32(r.ReadI8())
	seq := r.ReadVarInt()
	if err := r.Err(); err != nil {
		return c.decodeFailure("player_action", err)
	}
	if status < 0 || status > protocol.PlayerActionStab {
		return c.decodeFailure("player_action",
			fmt.Errorf("player action carries status %d, which is not an action", status))
	}
	if !c.clientLoaded() {
		return nil
	}
	switch status {
	case protocol.PlayerActionStartedDigging, protocol.PlayerActionChangeDestroyDirection,
		protocol.PlayerActionCancelledDigging, protocol.PlayerActionFinishedDigging:
		if c.demoLocked() {
			c.ackBlock(seq)
			return nil
		}
		pos := c.player.Position()
		if !rules.WithinBlockInteractionRange(c.blockRange(),
			pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z, float64(x), float64(y), float64(z)) {
			if status == protocol.PlayerActionCancelledDigging && c.isDigging() {
				c.abortDig(x, y, z)
			}
			c.ackBlock(seq)
			return nil
		}
		if status == protocol.PlayerActionStartedDigging || status == protocol.PlayerActionChangeDestroyDirection {
			c.dig.mu.Lock()
			c.dig.face = face
			c.dig.mu.Unlock()
		}
		switch status {
		case protocol.PlayerActionStartedDigging:
			mode := c.player.GameMode()
			if mode != protocol.GameModeSpectator {
				if e := c.pluginInteract(plugin.LeftClickBlock, protocol.HandMain, &[3]int32{x, y, z}, face, plugin.Vec3{}); e != nil && (e.Cancelled() || e.DenyBlock) {
					w := c.theWorld()
					c.sendIn(w, protocol.IDPlayBlockUpdate, blockUpdate(x, y, z, w.BlockAt(x, y, z)))
					break
				}
			}
			if c.underSpawnProtection(x, z) {
				c.sendSpawnProtection(x, y, z)
			} else if !c.mayInteractAt(x, z) {
				w := c.theWorld()
				c.sendIn(w, protocol.IDPlayBlockUpdate, blockUpdate(x, y, z, w.BlockAt(x, y, z)))
			} else if mode == protocol.GameModeCreative {
				if cancelled, _ := c.pluginBlockDamage(x, y, z, true); cancelled {
					w := c.theWorld()
					c.sendIn(w, protocol.IDPlayBlockUpdate, blockUpdate(x, y, z, w.BlockAt(x, y, z)))
				} else {
					c.destroyBlock(x, y, z, false)
				}
			} else if mode != protocol.GameModeSpectator {
				w := c.theWorld()
				state := w.BlockAt(x, y, z)
				if rules.BlockActionRestricted(mode, c.heldItem(protocol.HandMain), adventureTarget(w, x, y, z, state)) {
					c.sendIn(w, protocol.IDPlayBlockUpdate, blockUpdate(x, y, z, state))
				} else if cancelled, instant := c.pluginBlockDamage(x, y, z, state != airBlockState && c.destroyProgress(state) >= 1); cancelled {
					c.sendIn(w, protocol.IDPlayBlockUpdate, blockUpdate(x, y, z, state))
				} else {
					changes, effects := c.srv.physicsFor(w).AttackBlock(x, y, z)
					if registry.BlockOf(state) == registry.BlockNoteBlock {
						c.awardStat(player.Custom(registry.CustomStatPlayNoteblock), 1)
					}
					for _, e := range effects {
						c.srv.tellEffectFrom(w, c, e)
					}
					c.srv.tellBlockChanges(w, changes)
					c.teleportDragonEgg(x, y, z)
					progress := float32(1)
					if state != airBlockState {
						progress = c.destroyProgress(state)
					}
					if state != airBlockState && (progress >= 1 || instant) {
						c.destroyBlock(x, y, z, false)
					} else {
						c.startDig(x, y, z, progress)
					}
				}
			}
		case protocol.PlayerActionCancelledDigging:
			c.abortDig(x, y, z)
		case protocol.PlayerActionFinishedDigging:
			c.stopDigging(x, y, z)
		}
		c.ackBlock(seq)
		return nil
	case protocol.PlayerActionDropItem, protocol.PlayerActionDropItemStack:
		if c.player.GameMode() == protocol.GameModeSpectator {
			return nil
		}
		return c.dropHeld(status == protocol.PlayerActionDropItemStack)
	case protocol.PlayerActionSwapItemInHand:
		if c.player.GameMode() == protocol.GameModeSpectator {
			return nil
		}
		err := c.swapHands()
		c.stopUsingItem()
		return err
	case protocol.PlayerActionReleaseUseItem:
		c.handleReleaseUse()
	case protocol.PlayerActionStab:
		c.stab()
	default:
		c.log.Debug("ignoring player action", "status", status)
	}
	return nil
}

func (c *client) handleUseItemOn(r *protocol.Reader) error {
	c.useSwing = swingNone
	hand := r.ReadVarInt()
	x, y, z := r.ReadPosition()
	face := r.ReadVarInt()
	cursorX := r.ReadF32()
	cursorY := r.ReadF32()
	cursorZ := r.ReadF32()
	inside := r.ReadBool() // inside block
	r.ReadBool()           // world border hit
	seq := r.ReadVarInt()
	if err := r.Err(); err != nil {
		return c.decodeFailure("use_item_on", err)
	}
	hand, face = wireHand(hand), protocol.IDWrap(face, int32(len(protocol.FaceOffset)))
	defer c.swingForUse(hand)
	if !c.clientLoaded() {
		return nil
	}
	if c.demoLocked() {
		c.ackBlock(seq)
		return nil
	}
	pos := c.player.Position()
	if !rules.WithinBlockInteractionRange(c.blockRange(),
		pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z, float64(x), float64(y), float64(z)) {
		c.ackBlock(seq)
		return nil
	}
	if w := c.theWorld(); y > w.MinY()+w.Height()-1 || y < w.MinY() {
		if y < w.MinY() {
			c.sendBuildLimit(false, w.MinY())
		} else {
			c.sendBuildLimit(true, w.MinY()+w.Height()-1)
		}
		c.ackBlock(seq)
		return nil
	}
	ctx := rules.PlacementContext{
		Face:     face,
		Yaw:      pos.Yaw,
		Pitch:    pos.Pitch,
		CursorX:  cursorX,
		CursorY:  cursorY,
		CursorZ:  cursorZ,
		Sneaking: c.player.Appearance().Sneaking,
		Inside:   inside,
	}
	if !c.mayInteractAt(x, z) {
		w := c.theWorld()
		if c.underSpawnProtection(x, z) {
			c.sendSpawnProtection(x, y, z)
		} else {
			c.sendBuildLimit(true, w.MinY()+w.Height()-1)
		}
		err := c.useItemOnTail(w, x, y, z, face)
		c.ackBlock(seq)
		return err
	}
	w := c.theWorld()
	if e := c.pluginInteract(plugin.RightClickBlock, hand, &[3]int32{x, y, z}, face,
		plugin.Vec3{X: float64(cursorX), Y: float64(cursorY), Z: float64(cursorZ)}); e != nil {
		if e.Cancelled() {
			err := c.useItemOnTail(w, x, y, z, face)
			c.resyncHand(hand)
			c.ackBlock(seq)
			return err
		}
		c.denyBlockUse, c.denyItemUse = e.DenyBlock, e.DenyItem
		defer func() { c.denyBlockUse, c.denyItemUse = false, false }()
		if e.DenyItem {
			defer c.resyncHand(hand)
		}
	}
	off := protocol.FaceOffset[face]
	held := c.heldItem(hand)
	clicked, beside := w.BlockAt(x, y, z), w.BlockAt(x+off[0], y+off[1], z+off[2])
	var change itemUseChange
	c.itemUse = &change
	c.usedStackEmpty = held.Empty()
	err := c.placeBlock(hand, x, y, z, ctx)
	c.itemUse = nil
	var tool protocol.ItemStack
	itemUsed := c.itemUsedOn && !c.blockUseConsumed && err == nil
	if itemUsed || change.pending() {
		tool = c.finishItemUse(hand, held, change, useOnBlock, itemUsed)
	} else if !c.usedStackEmpty {
		tool = c.heldItem(hand)
	}
	if err == nil {
		err = c.useItemOnTail(w, x, y, z, face)
	}
	if c.itemUsedOn {
		c.itemUsedOnBlockAdvancements(c.theWorld(), x, y, z, held)
	}
	c.blockUseAdvancements(x, y, z, tool)
	c.sendBuildLimitIfRefused(hand, held, clicked, beside, x, y, z, face)
	c.ackBlock(seq)
	return err
}

func (c *client) handlePickItemFromBlock(r *protocol.Reader) error {
	x, y, z := r.ReadPosition()
	includeData := r.ReadBool()
	if err := r.Err(); err != nil {
		return c.decodeFailure("pick_item_from_block", err)
	}
	includeData = includeData && c.player.GameMode() == protocol.GameModeCreative
	state := c.theWorld().BlockAt(x, y, z)
	if state == airBlockState {
		return nil
	}
	pos := c.player.Position()
	if !rules.WithinBlockInteractionRange(c.blockRange(),
		pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z, float64(x), float64(y), float64(z)) {
		return nil
	}
	itemID, ok := registry.CloneItem(state)
	if !ok {
		return nil
	}
	pick := protocol.ItemStack{ItemID: itemID, Count: 1}
	if props, ok := registry.CloneItemStateProps(state, includeData); ok {
		tag := make(nbt.Compound, len(props))
		for key, value := range props {
			tag[key] = nbt.String(value)
		}
		registry.SetStackBlockState(&pick, tag)
	}
	if includeData {
		if components, ok := c.theWorld().ItemComponentsAt(x, y, z); ok {
			for name, value := range components.Extra {
				registry.ReadComponent(&pick, name, value)
			}
			if components.Container != nil {
				pick.Container = components.Container
			}
			if components.CustomName != nil {
				pick.CustomName = components.CustomName
			}
			if components.BannerPatterns != nil {
				pick.SetBannerPatterns(components.BannerPatterns)
			}
			if components.Profile != nil {
				pick.SetProfile(*components.Profile)
			}
			if components.NoteBlockSound != "" {
				pick.SetNoteBlockSound(components.NoteBlockSound)
			}
			if components.Bees != nil {
				pick.SetBees(components.Bees)
			}
			if components.PotDecorations != nil {
				pick.SetPotDecorations(*components.PotDecorations)
			}
			if components.SignFront != nil {
				pick.SetSignText(true, *components.SignFront)
			}
			if components.SignBack != nil {
				pick.SetSignText(false, *components.SignBack)
			}
			if components.Waxed {
				pick.SetWaxed()
			}
			pick.Lock = components.Lock
			pick.ContainerLoot = components.ContainerLoot
			if components.BlockEntityData != nil {
				pick.SetBlockEntityData(components.BlockEntityType, components.BlockEntityData)
			}
		}
	}
	return c.pickBlock(pick)
}

func (c *client) handleHeldItemChange(r *protocol.Reader) error {
	selected := int32(r.ReadI16())
	if err := r.Err(); err != nil {
		return c.decodeFailure("set_carried_item", err)
	}
	if selected < 0 || selected >= player.HotbarSlots {
		return nil
	}
	var previous int32
	c.player.Inventory(func(inv *player.Inventory) { previous = inv.Selected })
	if previous != selected && !c.pluginItemHeld(previous, selected) {
		return c.writePacket(protocol.IDPlayHeldItem, "set held item", player.HeldItem(previous))
	}
	var changed bool
	c.player.Inventory(func(inv *player.Inventory) {
		changed = inv.Selected != selected
		inv.Selected = selected
	})
	if changed {
		if app := c.player.Appearance(); !app.Eating || app.EatingHand != protocol.HandOff {
			c.stopUsingItem()
		}
		c.broadcastEquipment()
	}
	return nil
}

func (c *client) handleSwingArm(_ *protocol.Reader) error {
	if c.pluginListening(pluginruntime.PlayerAnimation) {
		e := &plugin.PlayerAnimationEvent{Player: c.pluginSelf(), Hand: plugin.MainHand}
		if c.pluginFire(e, false) && e.Cancelled() {
			return nil
		}
	}
	c.pluginLeftClickAir()
	held := c.heldItem(protocol.HandMain)
	started := c.swing.startIfAble(c.swingDuration(registry.StackAttackAnimation(held)))
	c.attackStrengthTicks.Store(0)
	if started {
		c.srv.broadcastExcept(c, protocol.IDPlaySwingAnimation, swingAttackArm(c.player, held))
	}
	return nil
}

func (c *client) handlePlayerInput(r *protocol.Reader) error {
	flags := r.ReadU8()
	if err := r.Err(); err != nil {
		return c.decodeFailure("player_input", err)
	}
	c.moveKeys.Store(uint32(flags))
	if !c.clientLoaded() {
		return nil
	}
	sneak := flags&protocol.InputSneak != 0
	if sneak != c.player.Appearance().Sneaking && !c.pluginToggle(pluginruntime.PlayerToggleSneak, sneak) {
		return nil
	}
	c.updateAppearance(func(a *player.Appearance) {
		a.Sneaking = sneak
	})
	c.steerCamel(flags&protocol.InputForward != 0 && flags&protocol.InputBackward == 0)
	if sneak && (c.ridingBoat() || c.ridingMob() || c.ridingMinecart() || c.ridingCushion()) && !c.dismountAllowed() {
		return nil
	}
	if sneak && c.ridingBoat() {
		c.dismountBoat(true)
	}
	if sneak && c.ridingMob() {
		c.dismountMob(true)
	}
	if sneak && c.ridingMinecart() {
		c.dismountMinecart(true)
	}
	if sneak && c.ridingCushion() {
		c.dismountCushion(true)
	}
	return nil
}

func (c *client) handlePlayerAbilities(r *protocol.Reader) error {
	flags := r.ReadI8()
	if err := r.Err(); err != nil {
		return c.decodeFailure("player_abilities", err)
	}
	if c.abilityFlags()&protocol.AbilityAllowFlying == 0 {
		return nil
	}
	wasFlying := c.flying.Load()
	if now := flags&protocol.AbilityFlying != 0; now != wasFlying && !c.pluginToggle(pluginruntime.PlayerToggleFlight, now) {
		return c.sendAbilities()
	}
	c.flying.Store(flags&protocol.AbilityFlying != 0)
	if wasFlying != c.flying.Load() {
		c.updateSwimming()
	}
	return nil
}

func (c *client) handleChangeGameMode(r *protocol.Reader) error {
	mode := r.ReadVarInt()
	if err := r.Err(); err != nil {
		return c.decodeFailure("change_game_mode", err)
	}
	if mode < protocol.GameModeSurvival || mode > protocol.GameModeSpectator {
		mode = protocol.GameModeSurvival
	}
	if c.PermLevel() < command.PermLevelGamemasters {
		c.log.Warn("player tried to change game mode without permission", "player", c.player.Name)
		return nil
	}
	return command.SetOwnGameMode(c, mode)
}

func (c *client) handleChangeDifficulty(r *protocol.Reader) error {
	d := r.ReadVarInt()
	if err := r.Err(); err != nil {
		return c.decodeFailure("change_difficulty", err)
	}
	if c.PermLevel() < command.PermLevelGamemasters {
		c.log.Warn("player tried to change difficulty without permission", "player", c.player.Name)
		return nil
	}
	d = ((d % 4) + 4) % 4
	w := c.theWorld()
	if !w.ChangeDifficulty(uint8(d)) {
		return nil
	}
	c.srv.broadcastDifficultyOf(w)
	return nil
}

func (c *client) handleLockDifficulty(r *protocol.Reader) error {
	locked := r.ReadBool()
	if err := r.Err(); err != nil {
		return c.decodeFailure("lock_difficulty", err)
	}
	if c.PermLevel() < command.PermLevelGamemasters {
		return nil
	}
	w := c.theWorld()
	w.SetDifficultyLocked(locked)
	c.srv.broadcastDifficultyOf(w)
	return nil
}

func (c *client) handlePlayerCommand(r *protocol.Reader) error {
	r.ReadVarInt() // entity ID, which the vanilla server ignores: a client can only speak for itself
	action := r.ReadVarInt()
	jumpBoost := r.ReadVarInt() // only the horse jump carries one
	if err := r.Err(); err != nil {
		return c.decodeFailure("player_command", err)
	}
	if action < 0 || action > protocol.PlayerCommandStartFlyingElytra {
		return c.decodeFailure("player_command",
			fmt.Errorf("player command carries action %d, which is not an action", action))
	}
	if !c.clientLoaded() {
		return nil
	}
	switch action {
	case protocol.PlayerCommandStartSprinting, protocol.PlayerCommandStopSprinting:
		on := action == protocol.PlayerCommandStartSprinting
		if on != c.player.Appearance().Sprinting && !c.pluginToggle(pluginruntime.PlayerToggleSprint, on) {
			return nil
		}
		c.updateAppearance(func(a *player.Appearance) {
			a.Sprinting = action == protocol.PlayerCommandStartSprinting
			a.Swimming = c.swimmingNow(*a)
		})
	case protocol.PlayerCommandStartRidingJump:
		c.horseJump(jumpBoost)
	case protocol.PlayerCommandOpenInventory:
		return c.openRiddenMountScreen()
	case protocol.PlayerCommandLeaveBed:
		c.stopSleeping(false, true)
	case protocol.PlayerCommandStartFlyingElytra:
		c.tryToStartFallFlying()
	default:
		c.log.Debug("ignoring player command", "action", action)
	}
	return nil
}

func (c *client) sendBuildLimitIfRefused(hand int32, held protocol.ItemStack, clicked, beside uint16, x, y, z, face int32) {
	w := c.theWorld()
	maxY, minY := w.MinY()+w.Height()-1, w.MinY()
	tooHigh := face == protocol.FaceTop && y >= maxY
	if !tooHigh && (face != protocol.FaceBottom || y > minY) {
		return
	}
	if c.blockUseConsumed || c.itemUsedOn || held.Empty() || !placesBlockOrFluid(registry.Item(held.ItemID)) {
		return
	}
	now := c.heldItem(hand)
	off := protocol.FaceOffset[face]
	if c.onCooldown(held) || now.ItemID != held.ItemID || now.Count != held.Count ||
		w.BlockAt(x, y, z) != clicked || w.BlockAt(x+off[0], y+off[1], z+off[2]) != beside {
		return
	}
	if tooHigh {
		c.sendBuildLimit(true, maxY)
	} else {
		c.sendBuildLimit(false, minY)
	}
}

func placesBlockOrFluid(item registry.Item) bool {
	switch item {
	case registry.ItemWaterBucket, registry.ItemLavaBucket, registry.ItemPowderSnowBucket,
		registry.ItemPufferfishBucket, registry.ItemSalmonBucket, registry.ItemCodBucket,
		registry.ItemTropicalFishBucket, registry.ItemAxolotlBucket, registry.ItemSulfurCubeBucket,
		registry.ItemTadpoleBucket:
		return true
	}
	_, ok := item.Block()
	return ok
}
