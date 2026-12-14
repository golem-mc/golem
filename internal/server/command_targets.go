package server

import (
	"cmp"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/chatsecurity"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// Player-list (join) order is the order targets resolve in.
func (s *Server) playerClients() []*client {
	s.mu.RLock()
	clients := make([]*client, 0, len(s.clients))
	for _, c := range s.clients {
		clients = append(clients, c)
	}
	s.mu.RUnlock()
	slices.SortFunc(clients, func(a, b *client) int {
		return cmp.Compare(a.joinSeq.Load(), b.joinSeq.Load())
	})
	return clients
}

func (s *Server) clientByUUID(id uuid.UUID) *client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.clients[id]
}

// Player-list order, with a player who crossed in last.
func (s *Server) playerClientsIn(name string) []*client {
	s.mu.RLock()
	clients := make([]*client, 0, len(s.clients))
	for _, c := range s.clients {
		if c.dimension().name == name {
			clients = append(clients, c)
		}
	}
	s.mu.RUnlock()
	slices.SortFunc(clients, func(a, b *client) int {
		return cmp.Compare(a.dimSeq.Load(), b.dimSeq.Load())
	})
	return clients
}

func (c *client) Profile() player.Profile { return c.player.Profile }

func (c *client) Position() player.Position { return c.player.Position() }

func (c *client) EyePosition() player.Position {
	pos := c.player.Position()
	pos.Y += c.dims(c.player.Appearance().Pose).EyeHeight
	return pos
}

func (c *client) DisplayName() protocol.Text {
	if name := c.pluginDisplayName.Load(); name != nil {
		return *name
	}
	name := c.player.Name
	text := command.TeamFormattedName(c.srv.scoreboard, name, protocol.Text{Text: name})
	text.Insertion = name
	text.ClickCommand = "/tell " + name + " "
	text.HoverEntity = &protocol.HoverEntity{
		Name: protocol.Text{Text: name},
		ID:   "minecraft:player",
		UUID: uuidWords(c.player.UUID),
	}
	return text
}

func (c *client) PlainName() string { return c.player.Name }

func (c *client) EntityType() string { return "minecraft:player" }

func (c *client) UUID() uuid.UUID { return c.player.UUID }

func (c *client) EntityID() int32 { return c.player.EntityID }

func (c *client) Box() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	b := c.bodyBox()
	return b[0], b[1], b[2], b[3], b[4], b[5]
}

// bodyBox takes the player's lock.
func (c *client) bodyBox() [6]float64 {
	return c.bodyBoxAt(c.player.Position())
}

func (c *client) bodyBoxAt(pos player.Position) [6]float64 {
	d := c.dims(c.player.Appearance().Pose)
	halfWidth, height := float64(float32(d.Width)/2), float64(float32(d.Height))
	return [6]float64{pos.X - halfWidth, pos.Y, pos.Z - halfWidth, pos.X + halfWidth, pos.Y + height, pos.Z + halfWidth}
}

func (c *client) Alive() bool { return !c.player.Vitals().Dead }

func (c *client) Tags() []string { return c.player.Tags() }

func (c *client) AddTag(tag string) bool { return c.player.AddTag(tag) }

func (c *client) RemoveTag(tag string) bool { return c.player.RemoveTag(tag) }

func (c *client) GameModeNumber() int32 { return c.player.GameMode() }

func (c *client) SetGameMode(mode int32) bool {
	if c.player.GameMode() == mode || !c.pluginGameMode(mode) {
		return false
	}
	if mode != protocol.GameModeSpectator {
		c.clearCamera()
	}
	c.resetFlightGrant()
	c.player.UpdateVitals(func(v *player.Vitals) {
		v.PreviousGameMode, v.HasPreviousGameMode = v.GameMode, true
		v.GameMode = mode
		if mode == protocol.GameModeCreative {
			rules.ResetImpulse(v)
		}
	})
	switch mode {
	case protocol.GameModeSpectator:
		c.removeEntitiesOnShoulder()
		c.flying.Store(true)
		c.stopUsingItem()
		c.dismountBoat(true)
		c.dismountMinecart(true)
		c.dismountCushion(true)
	case protocol.GameModeCreative:
		if c.flying.Load() && c.inRangeOfGround() {
			c.flying.Store(false)
		}
	default:
		c.flying.Store(false)
	}

	c.send(protocol.IDPlayGameEvent, gameEventPayload(protocol.GameEventChangeGameMode, float32(mode)))
	c.send(protocol.IDPlayAbilities, c.abilitiesPayload())
	c.srv.broadcast(protocol.IDPlayPlayerInfoUpdate, playerInfoGameMode(c.player))
	c.srv.updateSleepingPlayerList()
	c.log.Debug("game mode set", "mode", gameModeNames[mode])
	return true
}

func (c *client) Notify(text protocol.Text) {
	var b protocol.Buffer
	b.PutText(text)
	b.PutBool(false) // in the chat window, not over the hotbar
	c.send(protocol.IDPlaySystemChat, b.Bytes())
}

func (c *client) ShowTitle(kind command.TitleKind, text protocol.Text) {
	id := int32(protocol.IDPlayTitleText)
	switch kind {
	case command.TitleSubtitle:
		id = protocol.IDPlaySubtitleText
	case command.TitleActionBar:
		id = protocol.IDPlayActionBarText
	}
	var b protocol.Buffer
	b.PutText(text)
	c.send(id, b.Bytes())
}

func (c *client) SetTitleTimes(fadeIn, stay, fadeOut int32) {
	var b protocol.Buffer
	b.PutI32(fadeIn)
	b.PutI32(stay)
	b.PutI32(fadeOut)
	c.send(protocol.IDPlayTitlesAnimation, b.Bytes())
}

func (c *client) ClearTitles(reset bool) {
	var b protocol.Buffer
	b.PutBool(reset)
	c.send(protocol.IDPlayClearTitles, b.Bytes())
}

func (c *client) Teleport(move command.Move, dim string, by string) {
	move, dim, ok := c.srv.pluginTeleport(c, move, dim, by)
	if !ok {
		return
	}
	c.clearCamera()
	if d := c.srv.findDimension(dim); d != nil && d != c.dimension() {
		move.RelX, move.RelY, move.RelZ = false, false, false
		if err := c.enterDimension(d, move, respawnNone, false); err != nil {
			c.log.Warn("teleport across dimensions failed", "error", err)
			return
		}
	} else {
		c.leaveVehicleForTeleport()
		c.teleport(move)
		c.tp.mu.Lock()
		c.sendMovement(c.player.Position())
		c.tp.mu.Unlock()
	}
	if move.LookAt != nil {
		c.sendLookAt(*move.LookAt)
	}
	c.log.Info("player teleported",
		"x", move.Pos.X, "y", move.Pos.Y, "z", move.Pos.Z, "by", by)
}

func (c *client) sendLookAt(look command.LookAt) {
	pos := look.Pos
	if look.Entity != 0 {
		c.send(protocol.IDPlayLookAt, playerLookAtEntityPayload(look.FromEyes,
			pos.X, pos.Y, pos.Z, look.Entity, look.ToEyes))
		return
	}
	c.send(protocol.IDPlayLookAt, playerLookAtPayload(look.FromEyes, pos.X, pos.Y, pos.Z))
}

func (c *client) Rotate(yaw float32, relYaw bool, pitch float32, relPitch bool) {
	c.player.UpdatePosition(func(p *player.Position) {
		absYaw := yaw
		if relYaw {
			absYaw += p.Yaw
		}
		absPitch := pitch
		if relPitch {
			absPitch += p.Pitch
		}
		p.Yaw, p.Pitch = absYaw, clampBodyPitch(absPitch)
	})
	var b protocol.Buffer
	b.PutF32(yaw)
	b.PutBool(relYaw)
	b.PutF32(pitch)
	b.PutBool(relPitch)
	c.send(protocol.IDPlayPlayerRotation, b.Bytes())
}

func (c *client) LookAt(yaw, pitch float32, look command.LookAt) {
	pitch = clampBodyPitch(pitch)
	c.player.UpdatePosition(func(p *player.Position) {
		p.Yaw, p.Pitch = yaw, pitch
	})
	c.sendLookAt(look)
}

const killDamage = 3.4e38

func (c *client) Kill() { c.kill(nil) }

func (c *client) kill(cause *damageCause) {
	c.player.UpdateVitals(func(v *player.Vitals) {
		v.InvulnerableTicks = 0
	})
	c.hurt(killDamage, rules.DamageTypeGenericKill, cause)
}

func (c *client) HasAttributes() bool { return true }

func (c *client) WithAttributes(fn func(a *player.Attributes)) {
	c.player.Attributes(func(a *player.Attributes) { fn(a) })
}

func (c *client) Swing(offHand bool, anim registry.SwingAnimation) bool {
	c.srv.broadcastWorld(c.theWorld(), protocol.IDPlaySwingAnimation, swingAnimationWith(c.player.EntityID, handOf(offHand), anim))
	return true
}

func handOf(offHand bool) int32 {
	if offHand {
		return protocol.HandOff
	}
	return protocol.HandMain
}

func (c *client) addToInventory(stack protocol.ItemStack) int32 {
	var slotPackets [][]byte
	visible := false
	var left int32
	c.player.Inventory(func(inv *player.Inventory) {
		var changed []int
		left, changed = inv.Add(stack)
		for _, slot := range changed {
			slotPackets = append(slotPackets, inv.WindowSlot(playerWindowID, int32(slot), inv.Slots[slot]))
			visible = visible || player.VisibleSlot(inv, slot)
		}
	})
	for _, packet := range slotPackets {
		c.send(protocol.IDPlayContainerSlot, packet)
	}
	if visible {
		c.equipmentDue.Store(true)
	}
	if left == stack.Count && c.player.GameMode() == protocol.GameModeCreative {
		return 0
	}
	return left
}

func (c *client) GiveItem(stack protocol.ItemStack) {
	maxStack := registry.StackMaxStackSize(stack)
	for remaining := stack.Count; remaining > 0; {
		chunk := min(maxStack, remaining)
		remaining -= chunk
		piece := stack
		piece.Count = chunk
		if left := c.addToInventory(piece); left > 0 {
			leftover := stack
			leftover.Count = left
			c.dropLeftover(leftover)
			continue
		}
		fake := stack
		fake.Count = 1
		c.dropFakeItem(fake)
		c.playPickupSound()
		c.BroadcastItemChanges()
	}
}

func (c *client) AddItem(stack protocol.ItemStack) bool {
	maxStack := registry.StackMaxStackSize(stack)
	added := c.player.GameMode() == protocol.GameModeCreative
	for remaining := stack.Count; remaining > 0; {
		piece := stack
		piece.Count = min(maxStack, remaining)
		remaining -= piece.Count
		if c.addToInventory(piece) < piece.Count {
			added = true
		}
	}
	return added
}

// NBT is read when the roll asks, taking the inventory lock, so a roll under a lower-ranked lock reads it first (lootOpener).
func (c *client) LootEntity() rules.LootEntity {
	v := c.player.Vitals()
	out := rules.LootEntity{Type: "minecraft:player", OnFire: rules.OnFire(&v), ScoreHolder: c.Name(), Profile: c.lootProfile(), Player: c.lootPlayer(),
		NBT: c.lootNBT}
	command.FillLootEntity(&out, c)
	out.Team, _ = c.srv.scoreboard.PlayerTeam(c.player.Name)
	return out
}

// lootNBT can run during a roll holding the mob or projectile lock, so it carries no ride or pearls.
func (c *client) lootNBT() nbt.Compound { return c.lootTag(nil, nil) }

// lootNBTRiding reads the ride and pearls now, with no server lock held.
func (c *client) lootNBTRiding() func() nbt.Compound {
	if c.player == nil {
		return c.lootNBT
	}
	vehicle, pearls := c.savedVehicle(false), c.srv.savedPearlTags(c.player.UUID)
	return func() nbt.Compound { return c.lootTag(vehicle, pearls) }
}

func (c *client) lootTag(vehicle nbt.Compound, pearls []nbt.Tag) nbt.Compound {
	if c.player == nil {
		return nil
	}
	tag := c.playerSaveState(vehicle, pearls)
	c.addSelectedItem(tag)
	return tag.Entries()
}

func (c *client) lootProfile() *protocol.Profile {
	props := make([]protocol.ProfileProperty, len(c.player.Properties))
	for i, p := range c.player.Properties {
		props[i] = protocol.ProfileProperty{Name: p.Name, Value: p.Value, Signature: p.Signature, Signed: p.Signature != ""}
	}
	return &protocol.Profile{UUID: c.player.UUID, Name: c.player.Name, HasUUID: true, HasName: true, Properties: props}
}

func (c *client) dropLeftover(stack protocol.ItemStack) {
	owner := c.player.UUID
	c.dropItem(stack, &owner, false, 0, uuid.Nil, false)
}

func (c *client) dropFakeItem(stack protocol.ItemStack) {
	c.dropItem(stack, nil, true, 0, uuid.Nil, false)
}

func (c *client) playPickupSound() {
	pos := c.player.Position()
	dice := c.ownDice()
	pitch := ((dice.Float32()-dice.Float32())*0.7 + 1) * 2
	c.srv.broadcastNear(c.theWorld(), pos.X, pos.Y, pos.Z, soundRange(0.2), protocol.IDPlaySoundEffect,
		soundEffectIDAt(registry.SoundEntityItemPickup, protocol.SoundCategoryPlayer,
			pos.X, pos.Y, pos.Z, 0.2, pitch))
}

func (c *client) ClearInventory(filter command.ItemFilter, count int64, hasCount bool) int64 {
	countOnly := hasCount && count == 0
	var content []byte
	removed := int64(0)
	visibleRemoved := false
	c.player.Inventory(func(inv *player.Inventory) {
		carried := &c.container.click.Carried
		if filter == nil {
			for _, stack := range inv.Slots {
				removed += int64(stack.Count)
			}
			removed += int64(inv.Body.Count + inv.Saddle.Count)
			inv.Clear()
			visibleRemoved = true
			removed += int64(carried.Count)
			*carried = protocol.ItemStack{}
			content = inv.ContainerContentWith(*carried)
			return
		}
		remaining := count
		take := func(stack *protocol.ItemStack) int64 {
			if stack.Empty() || !filter(*stack) {
				return 0
			}
			n := int64(stack.Count)
			if countOnly {
				return n
			}
			if hasCount {
				if remaining <= 0 {
					return 0
				}
				n = min(n, remaining)
			}
			stack.Count -= int32(n)
			if stack.Empty() {
				*stack = protocol.ItemStack{}
			}
			remaining -= n
			return n
		}
		for _, i := range clearOrder {
			n := take(&inv.Slots[i])
			removed += n
			visibleRemoved = visibleRemoved || n > 0 && player.VisibleSlot(inv, i)
		}
		bodyRemoved := take(&inv.Body) + take(&inv.Saddle)
		removed += bodyRemoved
		visibleRemoved = visibleRemoved || bodyRemoved > 0
		for i := 1; i < player.ArmorSlot; i++ { // the grid, not the crafting output
			removed += take(&inv.Slots[i])
		}
		removed += take(carried)
		if !countOnly {
			content = inv.ContainerContentWith(*carried)
		}
	})
	if removed > 0 && !countOnly {
		c.send(protocol.IDPlayContainerContent, content)
		if visibleRemoved {
			c.equipmentDue.Store(true)
		}
	}
	return removed
}

var clearOrder = buildClearOrder()

func buildClearOrder() []int {
	slots := make([]int, 0, 45)
	for i := player.HotbarSlot; i < player.HotbarSlot+player.HotbarSlots; i++ {
		slots = append(slots, i)
	}
	for i := player.MainSlot; i < player.HotbarSlot; i++ {
		slots = append(slots, i)
	}
	for i := player.ArmorSlot + player.ArmorSlots - 1; i >= player.ArmorSlot; i-- {
		slots = append(slots, i)
	}
	slots = append(slots, player.OffHandSlot)
	return slots
}

func itemSlotKind(raw command.ItemSlot) (kind itemSlotPlace, index int) {
	switch {
	case raw >= 0 && raw < player.HotbarSlots:
		return itemSlotHotbar, int(raw)
	case raw >= player.HotbarSlots && raw < player.HotbarSlot:
		return itemSlotWindow, int(raw)
	case raw == command.ItemSlotMainHand:
		return itemSlotSelected, 0
	case raw == command.ItemSlotOffHand:
		return itemSlotWindow, player.OffHandSlot
	case raw >= command.ItemSlotCraftBase && raw < command.ItemSlotCraftBase+4:
		return itemSlotWindow, craftingGridSlot + int(raw-command.ItemSlotCraftBase)
	case raw >= command.ItemSlotFeet && raw < command.ItemSlotFeet+player.ArmorSlots:
		return itemSlotWindow, player.ArmorSlot + player.ArmorSlots - 1 - int(raw-command.ItemSlotFeet)
	case raw >= command.ItemSlotEnder && raw < command.ItemSlotEnder+player.EnderSlots:
		return itemSlotEnder, int(raw - command.ItemSlotEnder)
	case raw == command.ItemSlotCursor:
		return itemSlotCursor, 0
	case raw == command.ItemSlotBody:
		return itemSlotBody, 0
	case raw == command.ItemSlotSaddle:
		return itemSlotSaddle, 0
	}
	return itemSlotNone, 0
}

type itemSlotPlace uint8

const (
	itemSlotNone itemSlotPlace = iota
	itemSlotWindow
	itemSlotHotbar
	itemSlotSelected
	itemSlotEnder
	itemSlotCursor
	itemSlotBody
	itemSlotSaddle
)

func (c *client) ItemIn(slot command.ItemSlot) (protocol.ItemStack, bool) {
	kind, index := itemSlotKind(slot)
	if kind == itemSlotNone {
		return protocol.ItemStack{}, false
	}
	var stack protocol.ItemStack
	c.player.ReadInventory(func(inv *player.Inventory) {
		switch kind {
		case itemSlotEnder:
			stack = inv.Ender[index]
		case itemSlotCursor:
			stack = c.container.click.Carried
		case itemSlotBody:
			stack = inv.Body
		case itemSlotSaddle:
			stack = inv.Saddle
		default:
			stack = inv.Slots[itemWindowSlot(kind, index, inv)]
		}
	})
	return stack, true
}

func itemWindowSlot(kind itemSlotPlace, index int, inv *player.Inventory) int {
	switch kind {
	case itemSlotWindow:
		return index
	case itemSlotHotbar:
		return player.HotbarSlot + index
	case itemSlotSelected:
		return player.HotbarSlot + int(inv.Selected)
	}
	return -1
}

func (c *client) SetItemIn(slot command.ItemSlot, stack protocol.ItemStack) bool {
	if !itemSlotAccepts(slot, stack) {
		return false
	}
	return c.UpdateItemIn(slot, func(protocol.ItemStack) (protocol.ItemStack, bool) {
		return stack, true
	})
}

// One hold of the player's lock, so the stack handed to update is the one written.
func (c *client) UpdateItemIn(slot command.ItemSlot, update func(protocol.ItemStack) (protocol.ItemStack, bool)) bool {
	kind, index := itemSlotKind(slot)
	if kind == itemSlotNone {
		return false
	}
	var (
		stack   protocol.ItemStack
		old     protocol.ItemStack
		write   bool
		content []byte
		result  []byte
		visible bool
	)
	windowSlot := -1
	c.player.Inventory(func(inv *player.Inventory) {
		switch kind {
		case itemSlotEnder:
			stack = inv.Ender[index]
		case itemSlotCursor:
			stack = c.container.click.Carried
		case itemSlotBody:
			stack = inv.Body
		case itemSlotSaddle:
			stack = inv.Saddle
		default:
			stack = inv.Slots[itemWindowSlot(kind, index, inv)]
		}
		old = stack
		stack, write = update(stack)
		if !write {
			return
		}
		switch kind {
		case itemSlotEnder:
			enderSlots{inv: inv}.Put(index, stack)
		case itemSlotCursor:
			c.container.click.Carried = stack
		case itemSlotBody:
			inv.Body = stack
			delete(inv.Stored, player.BodyStored)
		case itemSlotSaddle:
			inv.Saddle = stack
			delete(inv.Stored, player.SaddleStored)
		default:
			windowSlot = itemWindowSlot(kind, index, inv)
		}
		if windowSlot >= 0 {
			inv.Set(windowSlot, stack)
			content = inv.WindowSlot(playerWindowID, int32(windowSlot), inv.Slots[windowSlot])
			visible = player.VisibleSlot(inv, windowSlot)
			if inCraftingGrid(windowSlot) {
				_, crafted := inv.CraftMatch(inv.Slots[craftingGridSlot:craftingGridSlot+craftingGridSlots], craftingGridWidth)
				result = inv.WindowSlot(playerWindowID, 0, crafted)
			}
		}
	})
	if !write {
		return true
	}
	if windowSlot >= player.ArmorSlot && windowSlot < player.ArmorSlot+player.ArmorSlots {
		c.armorChanged(windowSlot, old, stack)
	}
	switch kind {
	case itemSlotWindow, itemSlotHotbar, itemSlotSelected:
		c.send(protocol.IDPlayContainerSlot, content)
		if len(result) > 0 {
			c.send(protocol.IDPlayContainerSlot, result)
		}
		if visible {
			c.equipmentDue.Store(true)
		}
	case itemSlotBody, itemSlotSaddle:
		c.equipmentDue.Store(true)
	case itemSlotEnder:
		if w := c.openContainerWindow(); w != nil && w.kind == windowEnderChest {
			c.queueContainerSlot(w.id, int32(index), stack)
		}
	case itemSlotCursor:
		if err := c.sendCursorItem(stack); err != nil {
			c.log.Debug("could not send cursor item", "error", err)
		}
	}
	return true
}

func inCraftingGrid(windowSlot int) bool {
	return windowSlot >= craftingGridSlot && windowSlot < craftingGridSlot+craftingGridSlots
}

func itemSlotAccepts(slot command.ItemSlot, stack protocol.ItemStack) bool {
	if stack.Empty() {
		return true
	}
	want, ok := armorSlotName(slot)
	if !ok {
		return true
	}
	item, ok := registry.StackEquippable(stack)
	return ok && item.Slot == want
}

func armorSlotName(slot command.ItemSlot) (string, bool) {
	switch slot {
	case command.ItemSlotFeet:
		return "feet", true
	case command.ItemSlotLegs:
		return "legs", true
	case command.ItemSlotChest:
		return "chest", true
	case command.ItemSlotBody:
		return "body", true
	case command.ItemSlotSaddle:
		return "saddle", true
	}
	return "", false
}

const (
	craftingGridSlot  = 1
	craftingGridSlots = 4
	craftingGridWidth = 2
)

func (c *client) SetSpawnPoint(pos world.SpawnPos, yaw, pitch float32, dimension string) {
	c.setRespawn(pos, yaw, pitch, dimension, true)
}

func (c *client) PlaySound(name string, source int32, x, y, z float64, volume, pitch float32, seed int64) {
	c.send(protocol.IDPlaySoundEffect, playSoundEffect(name, source, x, y, z, volume, pitch, seed))
}

func (c *client) StopSound(source int32, sound string) {
	var b protocol.Buffer
	var flags byte
	if source >= 0 {
		flags |= 0x01
	}
	if sound != "" {
		flags |= 0x02
	}
	b.PutU8(flags)
	if source >= 0 {
		b.PutVarInt(source)
	}
	if sound != "" {
		b.PutString(sound)
	}
	c.send(protocol.IDPlayStopSound, b.Bytes())
}

func (c *client) SendParticle(id int32, data []byte, force bool, x, y, z float64, dx, dy, dz, speed float32, count int32) {
	c.send(protocol.IDPlayLevelParticles, particleDataPayload(id, data, force, x, y, z, dx, dy, dz, speed, count))
}

func (c *client) Transfer(host string, port int32) {
	var b protocol.Buffer
	b.PutString(host)
	b.PutVarInt(port)
	c.send(protocol.IDPlayTransfer, b.Bytes())
}

func (c *client) setRespawn(pos world.SpawnPos, yaw, pitch float32, dimension string, forced bool) {
	c.spawnPoint.Store(&respawnPos{
		pos:    pos,
		dim:    dimension,
		yaw:    command.WrapDegrees(yaw),
		pitch:  command.ClampPitch(pitch),
		forced: forced,
	})
}

func (c *client) IncomingMessage(from protocol.Text, message *chatsecurity.Message, resolved protocol.Text) {
	c.commandChat("minecraft:msg_command_incoming", from, message, nil, resolved)
}

func (c *client) commandChat(chatType string, from protocol.Text, message *chatsecurity.Message, to *protocol.Text, resolved protocol.Text) {
	if !c.acceptsChatMessages() {
		return
	}
	if c.srv.Config.PreventChatReports {
		c.sendConvertedChat(chatType, from, resolved, to)
		return
	}
	if message == nil {
		c.send(protocol.IDPlayDisguisedChat, disguisedChatPayload(chatType, from, resolved, to))
		return
	}
	c.srv.chatOrderMu.Lock()
	defer c.srv.chatOrderMu.Unlock()
	c.sendVerifiedChat(chatType, from, *message, resolved, to)
}

func (c *client) IP() string { return c.remoteIP() }

func (c *client) Disconnect(reason protocol.Text) { c.disconnectAfterDrain(reason) }

func (c *client) PermLevel() int         { return int(c.permLevel.Load()) }
func (c *client) SetPermLevel(level int) { c.permLevel.Store(int32(level)) }

func (c *client) ResendPermissionState() {
	if r := c.srv.plugins; r != nil && (c.srv.pluginCommands.active.Load() || r.Has(pluginruntime.PlayerCommandSend)) {
		r.Post(func() {
			level := c.PermLevel()
			c.sendPermissionState(level, c.commandTreePacket(level))
		})
		return
	}
	level := c.PermLevel()
	c.sendPermissionState(level, command.Encode(c.srv.pluginCommandTree(c, level)))
}

func (c *client) sendPermissionState(level int, tree []byte) {
	c.send(protocol.IDPlayCommands, tree)
	c.send(protocol.IDPlayEntityEvent,
		entityEventPayload(c.player.EntityID, uint8(protocol.EntityStatusOpLevelBase+level)))
	c.log.Info("permission level changed", "level", level)
}

func (c *client) ShowDialog(dialog command.DialogRef) {
	var b protocol.Buffer
	if dialog.Inline == nil {
		b.PutVarInt(int32(dialog.Index) + 1)
	} else {
		b.PutVarInt(0)
		data, err := nbt.EncodeNetwork(dialog.Inline)
		if err != nil {
			c.log.Warn("dialog did not encode", "err", err)
			return
		}
		b.PutRaw(data)
	}
	c.send(protocol.IDPlayShowDialog, b.Bytes())
}

func (c *client) ClearDialog() { c.send(protocol.IDPlayClearDialog, nil) }

func (c *client) advancementContext() (*rules.LootContext, rules.LootRand) {
	ctx := &rules.LootContext{This: c.LootEntity()}
	command.FillLootWorld(ctx, c, c.Position())
	return ctx, c.Random()
}
