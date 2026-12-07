package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

func (c *client) useCakeOrCandle(hand, x, y, z int32, ctx rules.PlacementContext) rules.BlockUseKind {
	w := c.theWorld()
	state := w.BlockAt(x, y, z)
	held := c.heldItem(hand)
	if held.Empty() {
		if out, ok := rules.CandleOut(state, ctx.CursorY); ok &&
			(rules.ModeMayBuild(c.player.GameMode()) || !registry.BlockOf(state).InTag(registry.TagIDCandles)) {
			c.srv.broadcastSoundPacketExcept(w, nil, candleExtinguishSound(float64(x), float64(y), float64(z)))
			c.setUsedBlock(w, x, y, z, out)
			c.gameEventAtCell(rules.GameEventBlockChange, x, y, z)
			return rules.BlockUseItem
		}
	} else if candleCake, ok := rules.CandleOnCake(state, registry.Item(held.ItemID)); ok {
		c.srv.broadcastSoundID(w, registry.SoundBlockCakeAddCandle,
			protocol.SoundCategoryBlock, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)

		c.setUsedBlock(w, x, y, z, candleCake)
		c.gameEventAtCell(rules.GameEventBlockChange, x, y, z)
		c.awardUsedHeld(hand)
		c.spendHeld(hand)
		return rules.BlockUseItem
	}
	if hand != protocol.HandMain {
		return rules.BlockUsePass
	}
	after, ok := rules.CakeBite(state)
	if !ok {
		return rules.BlockUsePass
	}
	if registry.BlockOf(state) != registry.BlockCake && (registry.Item(held.ItemID) == registry.ItemFlintAndSteel || registry.Item(held.ItemID) == registry.ItemFireCharge) {
		return rules.BlockUsePass // the candle is the item's to light
	}
	if c.player.GameMode() != protocol.GameModeCreative && c.player.Vitals().Food >= rules.MaxFood {
		return rules.BlockUsePass
	}
	if registry.BlockOf(state) != registry.BlockCake {
		loot := rules.LootContext{BlockState: state, HasBlock: true, Level: c.srv.lootLevelAtBlock(w, x, y, z)}
		for _, stack := range rules.RollLoot(rules.BlockLootTable(registry.BlockOf(state)), &loot, c.srv.lootRng) {
			c.srv.spawnBlockDrop(w, x, y, z, stack)
		}
	}
	c.awardStat(player.Custom(registry.CustomStatEatCakeSlice), 1)
	vitals := c.player.UpdateVitals(func(v *player.Vitals) { rules.Eat(v, rules.CakeSlice) })
	c.sendHealth(vitals)
	c.gameEventAtCell(rules.GameEventEat, x, y, z)
	c.setUsedBlock(w, x, y, z, after)
	if after == airBlockState {
		c.gameEventAtCell(rules.GameEventBlockDestroy, x, y, z)
	}
	return rules.BlockUseDefault
}

func (c *client) useFlowerPot(hand, x, y, z int32) rules.BlockUseKind {
	w := c.theWorld()
	held := c.heldItem(hand)
	item := registry.Item(held.ItemID)
	if held.Empty() {
		item = registry.ItemAir
	}
	state := w.BlockAt(x, y, z)
	after, taken, handBack, use := rules.FlowerPotUse(state, item, hand == protocol.HandMain)
	if use == rules.BlockUsePass {
		return use
	}
	if after == state {
		c.useSwing = swingNone
		return use
	}
	c.setUsedBlock(w, x, y, z, after)
	c.gameEventAtCell(rules.GameEventBlockChange, x, y, z)
	if taken {
		c.awardStat(player.Custom(registry.CustomStatPotFlower), 1)
		c.spendHeld(hand)
	}
	if handBack != registry.ItemAir {
		c.takeResult(protocol.ItemStack{ItemID: int32(handBack), Count: 1})
	}
	return use
}

func (c *client) useComposter(hand, x, y, z int32) rules.BlockUseKind {
	w := c.theWorld()
	state := w.BlockAt(x, y, z)
	held := c.heldItem(hand)
	if !held.Empty() && registry.BlockOf(state) == registry.BlockComposter {
		ctx := c.srv.blockInteractLootContext(w, x, y, z, state, protocol.ItemStack{}, c.LootEntity())
		if after, inserted, used := rules.ComposterInsert(state, held, &ctx, c.srv.levelRng); used {
			if inserted {
				rose := int32(0)
				if after != state {
					rose = 1
					c.setUsedBlock(w, x, y, z, after)
					c.gameEventAtCell(rules.GameEventBlockChange, x, y, z)
				}
				c.srv.broadcastLevelEvent(w, rules.LevelEventComposterFill, x, y, z, rose)
				c.awardUsedHeld(hand)
				c.spendHeld(hand)
			}
			return rules.BlockUseItem
		}
	}
	if hand != protocol.HandMain || !rules.ComposterReady(state) {
		return rules.BlockUsePass
	}
	c.srv.spawnPoppedItem(w, x, y, z, protocol.ItemStack{ItemID: int32(registry.ItemBoneMeal), Count: 1})
	c.setUsedBlock(w, x, y, z, registry.BlockComposter.DefaultState())
	c.gameEventAtCell(rules.GameEventBlockChange, x, y, z)
	c.srv.broadcastSoundID(w, registry.SoundBlockComposterEmpty,
		protocol.SoundCategoryBlock, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)

	return rules.BlockUseDefault
}

func (c *client) useCauldron(hand, x, y, z int32) bool {
	w := c.theWorld()
	held := c.heldItem(hand)
	if held.Empty() {
		return false
	}
	use, refused, ok := rules.CauldronBucketUse(w.BlockAt(x, y, z), registry.Item(held.ItemID), rules.IsWater(w.BlockAt(x, y+1, z)))
	if !ok && !refused {
		return c.useCauldronItem(hand, x, y, z, held)
	}
	if !ok || refused {
		return ok
	}
	state, allowed := c.pluginCauldronChange(w, x, y, z, use.State)
	if !allowed {
		return true
	}
	use.State = state
	c.awardItemStat(registry.StatTypeUsed, held.ItemID, 1)
	if use.Bucket == registry.ItemBucket {
		c.awardStat(player.Custom(registry.CustomStatFillCauldron), 1)
	} else {
		c.awardStat(player.Custom(registry.CustomStatUseCauldron), 1)
	}
	c.blockUseTool = c.filledResult(hand, protocol.ItemStack{ItemID: int32(use.Bucket), Count: 1}, true)
	c.setUsedBlock(w, x, y, z, use.State)
	fluidEvent := rules.GameEventFluidPickup
	if use.Bucket == registry.ItemBucket {
		fluidEvent = rules.GameEventFluidPlace
	}
	c.srv.gameEvent(w, fluidEvent, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, rules.GameEventContext{})
	c.srv.broadcastSoundID(w, use.Sound,
		protocol.SoundCategoryBlock, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)

	return true
}

func (c *client) useCauldronItem(hand, x, y, z int32, held protocol.ItemStack) bool {
	w := c.theWorld()
	use, ok := rules.CauldronItemUse(w.BlockAt(x, y, z), held)
	if !ok {
		return false
	}
	state, allowed := c.pluginCauldronChange(w, x, y, z, use.State)
	if !allowed {
		return true
	}
	use.State = state
	if name := registry.Item(held.ItemID); name == registry.ItemGlassBottle || name == registry.ItemPotion {
		c.awardItemStat(registry.StatTypeUsed, held.ItemID, 1)
	}
	if use.Stat != registry.NoCustomStat {
		c.awardStat(player.Custom(use.Stat), 1)
	}
	if use.InPlace {
		c.replaceHeldWith(hand, use.Result)
	} else {
		c.blockUseTool = c.filledResult(hand, use.Result, use.LimitCreative)
	}
	before := w.BlockAt(x, y, z)
	c.setUsedBlock(w, x, y, z, use.State)
	c.cauldronItemEvents(w, x, y, z, before, use)
	if use.Sound != registry.SoundNone {
		c.srv.broadcastSoundID(w, use.Sound,
			protocol.SoundCategoryBlock, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)

	}
	return true
}

func (c *client) cauldronItemEvents(w *world.World, x, y, z int32, before uint16, use rules.CauldronItem) {
	was, _ := registry.StateInt(before, registry.PropLevel)
	now, _ := registry.StateInt(use.State, registry.PropLevel) // 0 for the emptied cauldron
	lowered := registry.BlockOf(before) == registry.BlockWaterCauldron && now < was
	if lowered {
		c.srv.gameEvent(w, rules.GameEventBlockChange, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, rules.GameEventContext{Affected: use.State})
	}
	var fluid rules.GameEvent
	switch use.Sound {
	case registry.SoundItemBottleFill:
		fluid = rules.GameEventFluidPickup
	case registry.SoundItemBottleEmpty:
		fluid = rules.GameEventFluidPlace
	default:
		return
	}
	c.srv.gameEvent(w, fluid, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, rules.GameEventContext{})
}

func (c *client) useWaterBottleOnMud(hand, x, y, z, face int32) bool {
	held := c.heldItem(hand)
	if name := registry.Item(held.ItemID); name != registry.ItemPotion && name != registry.ItemSplashPotion && name != registry.ItemLingeringPotion {
		return false
	}
	contents, ok := held.PotionContentsOf()
	if !ok || !rules.PotionIsWater(contents) {
		return false
	}
	w := c.theWorld()
	mud, ok := rules.MudConversion(w.BlockAt(x, y, z), face)
	if !ok {
		return false
	}
	c.srv.broadcastSoundID(w,
		registry.SoundEntityGenericSplash, protocol.SoundCategoryBlock,
		float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)

	c.blockUseTool = c.filledResult(hand, protocol.ItemStack{ItemID: int32(registry.ItemGlassBottle), Count: 1}, true)
	for range 5 {
		c.srv.sendParticles(w, protocol.ParticleSplash,
			float64(x)+c.srv.levelRng.Float64(), float64(y)+1, float64(z)+c.srv.levelRng.Float64(),
			0, 0, 0, 1.0, 1)
	}
	c.srv.broadcastSoundID(w,
		registry.SoundItemBottleEmpty, protocol.SoundCategoryBlock,
		float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)

	c.setUsedBlock(w, x, y, z, mud)
	c.srv.gameEvent(w, rules.GameEventFluidPlace, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, rules.GameEventContext{})
	c.awardItemStat(registry.StatTypeUsed, held.ItemID, 1)
	return true
}

func (c *client) spendHeld(hand int32) {
	if c.player.GameMode() != protocol.GameModeCreative {
		_ = c.consumeHeld(hand)
	}
}

func (c *client) useJukebox(hand, x, y, z int32) bool {
	w := c.theWorld()
	state := w.BlockAt(x, y, z)
	if registry.BlockOf(state) != registry.BlockJukebox {
		return false
	}
	be := w.EnsureBlockEntity(x, y, z, world.KindJukebox)
	if be == nil {
		return false
	}
	if registry.StateBool(state, registry.PropHasRecord) {
		if hand != protocol.HandMain {
			c.useSwing = swingNone
			return true
		}
		return c.ejectJukebox(w, be, x, y, z)
	}
	held := c.heldItem(hand)
	song, playable := registry.JukeboxSongForStack(held)
	if !playable {
		return false
	}
	one := held
	one.Count = 1
	inserted := false
	var started uint64
	be.Use(func(b *world.BlockEntity) {
		if b.Slots[0].Empty() {
			b.Put(0, one)
			started = b.InventoryVersion()
			b.TicksSinceSongStarted = 0
			inserted = true
		}
	})
	if !inserted {
		return false
	}
	c.spendHeld(hand)
	c.awardStat(player.Custom(registry.CustomStatPlayRecord), 1)
	before := w.BlockAt(x, y, z)
	c.srv.setJukeboxHasRecord(w, x, y, z, true)
	if jukeboxStillPlays(be, started) {
		c.srv.broadcastLevelEvent(w,
			protocol.WorldEventJukeboxPlay, x, y, z, registry.JukeboxSongID(song))
	}
	c.srv.gameEvent(w, rules.GameEventBlockChange, float64(x)+.5, float64(y)+.5, float64(z)+.5, c.gameEventContext(before))

	return true
}

func (c *client) ejectJukebox(w *world.World, be *world.BlockEntity, x, y, z int32) bool {
	var disc protocol.ItemStack
	playing := false
	be.Use(func(b *world.BlockEntity) {
		disc = b.Slots[0]
		if disc.Empty() {
			return
		}
		playing = b.JukeboxPlaying()
		b.Put(0, protocol.ItemStack{})
		b.TicksSinceSongStarted = -1
	})
	if disc.Empty() {
		return true
	}
	c.srv.setJukeboxHasRecord(w, x, y, z, false)
	if playing && jukeboxStillSilent(be) {
		c.srv.broadcastLevelEvent(w,
			protocol.WorldEventJukeboxStop, x, y, z, 0)
	}
	c.srv.spawnJukeboxRecord(w, x, y, z, disc)
	return true
}

func (c *client) useChiseledBookshelf(hand, x, y, z int32, ctx rules.PlacementContext) bool {
	w := c.theWorld()
	state := w.BlockAt(x, y, z)
	if registry.BlockOf(state) != registry.BlockChiseledBookshelf {
		return false
	}
	slot, hit := rules.ContainerHitSlot(registry.StateValue(state, registry.PropFacing), 2, 3, ctx)
	if !hit {
		return false
	}
	be := w.EnsureBlockEntity(x, y, z, world.KindChiseledBookshelf)
	if be == nil {
		return false
	}
	occupied := registry.StateBool(state, registry.BookshelfSlotProps[slot])
	if held := c.heldItem(hand); !held.Empty() && registry.Item(held.ItemID).InTag(registry.ItemTagIDBookshelfBooks) && !occupied {
		one := held
		one.Count = 1
		be.Use(func(b *world.BlockEntity) {
			b.Put(slot, one)
			b.LastInteractedSlot = slot
		})
		c.awardUsedHeld(hand)
		c.spendHeld(hand)
		c.srv.broadcastSoundID(w,
			bookshelfSound("insert", one.ItemID), protocol.SoundCategoryBlock,
			float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)

		c.srv.setBookshelfState(w, be, slot)
		return true
	}
	if hand != protocol.HandMain {
		return false
	}
	if !occupied {
		c.useSwing = swingNone
		return true
	}
	var book protocol.ItemStack
	be.Use(func(b *world.BlockEntity) {
		book = b.Slots[slot]
		if !book.Empty() {
			b.Put(slot, protocol.ItemStack{})
			b.LastInteractedSlot = slot
		}
	})
	c.srv.broadcastSoundID(w,
		bookshelfSound("pickup", book.ItemID), protocol.SoundCategoryBlock,
		float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)

	if book.Empty() {
		return true
	}
	c.takeResult(book)
	c.srv.setBookshelfState(w, be, slot)
	c.gameEventAtCell(rules.GameEventBlockChange, x, y, z)
	return true
}

func (c *client) useShelf(hand, x, y, z int32, ctx rules.PlacementContext) bool {
	w := c.theWorld()
	state := w.BlockAt(x, y, z)
	if registry.BlockOf(state).Type() != registry.BlockTypeShelf {
		return false
	}
	if hand != protocol.HandMain {
		return false
	}
	slot, hit := rules.ContainerHitSlot(registry.StateValue(state, registry.PropFacing), 1, 3, ctx)
	if !hit {
		return false
	}
	c.useSwing = swingServer
	if registry.StateBool(state, registry.PropPowered) {
		return c.shelfSwapHotbar(x, y, z)
	}
	return c.shelfSwapSingle(x, y, z, slot, state)
}

func (c *client) shelfSwapSingle(x, y, z int32, slot int, state uint16) bool {
	w := c.theWorld()
	be := w.EnsureBlockEntity(x, y, z, world.KindShelf)
	if be == nil {
		return false
	}
	var held, removed, newStack protocol.ItemStack
	var payload []byte
	swapped, present := false, false
	creative := c.player.GameMode() == protocol.GameModeCreative
	c.player.Inventory(func(inv *player.Inventory) {
		handSlot := player.HotbarSlot + int(inv.Selected)
		held = inv.Slots[handSlot]
		be.Use(func(b *world.BlockEntity) {
			removed = b.Slots[slot]
			// Lock order: inventory, entity, world.
			if !w.TouchEntity(b) {
				return
			}
			present = true
			if removed.Empty() && held.Empty() {
				return
			}
			b.Put(slot, held)
			swapped = true
		})
		if !swapped {
			return
		}
		if removed.Empty() && creative {
			newStack = held
		} else {
			newStack = removed
		}
		inv.Set(handSlot, newStack)
		payload = inv.WindowSlot(playerWindowID, int32(handSlot), newStack)
	})
	if present && registry.StackInteractVibrations(newStack) {
		c.srv.gameEvent(w, rules.GameEventItemInteractFinish, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, rules.GameEventContext{Affected: state})
	}
	if !swapped {
		return false
	}
	c.blockUseTool = stackMoved
	_ = c.writePacket(protocol.IDPlayContainerSlot, "set container slot", payload)
	c.broadcastEquipment()
	sound := registry.SoundBlockShelfTakeItem
	switch {
	case removed.Empty():
		sound = registry.SoundBlockShelfPlaceItem
	case !held.Empty():
		sound = registry.SoundBlockShelfSingleSwap
	}
	c.srv.broadcastSoundID(w,
		sound, protocol.SoundCategoryBlock,
		float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)

	c.srv.broadcastBlockEntity(w, x, y, z, be)
	return true
}

func (c *client) shelfSwapHotbar(x, y, z int32) bool {
	w := c.theWorld()
	chain := c.srv.physicsFor(w).ShelfChain(x, y, z)
	// Resolve block entities before taking the inventory lock.
	type shelfBE struct {
		i       int
		x, y, z int32
		be      *world.BlockEntity
	}
	var touched []shelfBE
	for i, pos := range chain {
		be := w.EnsureBlockEntity(pos[0], pos[1], pos[2], world.KindShelf)
		if be == nil {
			continue
		}
		touched = append(touched, shelfBE{i, pos[0], pos[1], pos[2], be})
	}
	var payloads [][]byte
	var anySwapped bool
	c.player.Inventory(func(inv *player.Inventory) {
		for _, t := range touched {
			marked := false
			for s := range 3 {
				hotbar := 9 - (len(chain)-t.i)*3 + s
				if hotbar < 0 || hotbar >= player.HotbarSlots {
					continue
				}
				inventorySlot := player.HotbarSlot + hotbar
				t.be.Use(func(b *world.BlockEntity) {
					cell, stack := b.Slots[s], inv.Slots[inventorySlot]
					if cell.Empty() && stack.Empty() {
						return
					}
					// Lock order: inventory, entity, world.
					if !marked {
						if !w.TouchEntity(b) {
							return
						}
						marked = true
					}
					b.Put(s, stack)
					inv.Set(inventorySlot, cell)
					anySwapped = true
					payloads = append(payloads,
						inv.WindowSlot(playerWindowID, int32(inventorySlot), cell))
				})
			}
		}
	})
	for _, payload := range payloads {
		_ = c.writePacket(protocol.IDPlayContainerSlot, "set container slot", payload)
	}
	c.broadcastEquipment()
	for _, t := range touched {
		c.srv.gameEvent(w, rules.GameEventEntityInteract, float64(t.x)+0.5, float64(t.y)+0.5, float64(t.z)+0.5,
			rules.GameEventContext{Affected: w.BlockAt(t.x, t.y, t.z)})
		c.srv.broadcastBlockEntity(w, t.x, t.y, t.z, t.be)
	}
	c.useSwing = swingNone
	if anySwapped {
		c.blockUseTool = stackMoved
		c.useSwing = swingServer
		c.srv.broadcastSoundID(w,
			registry.SoundBlockShelfMultiSwap, protocol.SoundCategoryBlock,
			float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0)

	}
	return true
}

func bookshelfSound(kind string, item int32) registry.Sound {
	if registry.Item(item) == registry.ItemEnchantedBook {
		if kind == "insert" {
			return registry.SoundBlockChiseledBookshelfInsertEnchanted
		}
		return registry.SoundBlockChiseledBookshelfPickupEnchanted
	}
	if kind == "insert" {
		return registry.SoundBlockChiseledBookshelfInsert
	}
	return registry.SoundBlockChiseledBookshelfPickup
}

func (c *client) useDecoratedPot(hand, x, y, z int32) bool {
	w := c.theWorld()
	state := w.BlockAt(x, y, z)
	if registry.BlockOf(state) != registry.BlockDecoratedPot {
		return false
	}
	be := w.EnsureBlockEntity(x, y, z, world.KindDecoratedPot)
	if be == nil {
		return false
	}
	held := c.heldItem(hand)
	inserted := false
	var pitch float32
	if !held.Empty() {
		one := held
		one.Count = 1
		be.Use(func(b *world.BlockEntity) {
			w.UnpackLoot(b)
			slot := b.Slots[0]
			maxCount := registry.StackMaxStackSize(held)
			fits := slot.Empty() || (slot.Same(held) && slot.Count < maxCount)
			if !fits || !w.TouchEntity(b) {
				return
			}
			switch {
			case slot.Empty():
				b.Put(0, one)
				pitch = 1 / float32(maxCount)
			case slot.Same(held) && slot.Count < maxCount:
				slot.Count++
				b.Put(0, slot)
				pitch = float32(slot.Count) / float32(maxCount)
			default:
				return
			}
			inserted = true
		})
	}
	block := int32(registry.BlockIDs["minecraft:decorated_pot"])
	if inserted {
		c.awardUsedHeld(hand)
		c.spendHeld(hand)
		c.srv.tellEffect(w, world.Effect{
			SoundID: registry.SoundBlockDecoratedPotInsert, X: x, Y: y, Z: z,
			Volume: 1, Pitch: 0.7 + 0.5*pitch,
			HasBlockAction: true, BlockAction: potWobbleEvent,
			BlockActionData: potWobblePositive, BlockActionBlock: block,
		})
		c.srv.sendParticles(w, protocol.ParticleDustPlume, float64(x)+0.5, float64(y)+1.2, float64(z)+0.5, 0, 0, 0, 0, 7)
		c.gameEventAtCell(rules.GameEventBlockChange, x, y, z)
		return true
	}
	if hand != protocol.HandMain {
		return false
	}
	c.srv.tellEffect(w, world.Effect{
		SoundID: registry.SoundBlockDecoratedPotInsertFail, X: x, Y: y, Z: z,
		Volume: 1, Pitch: 1,
		HasBlockAction: true, BlockAction: potWobbleEvent,
		BlockActionData: potWobbleNegative, BlockActionBlock: block,
	})
	c.gameEventAtCell(rules.GameEventBlockChange, x, y, z)
	return true
}

const (
	potWobbleEvent    = 1
	potWobblePositive = 0
	potWobbleNegative = 1
)

func (c *client) useBell(x, y, z int32, ctx rules.PlacementContext) bool {
	if !rules.BellHit(c.theWorld().BlockAt(x, y, z), ctx.Face, ctx.CursorY) {
		return false
	}
	if c.srv.ringBell(c.theWorld(), x, y, z, uint8(ctx.Face), c.gameEventContext(0), c) {
		c.awardStat(player.Custom(registry.CustomStatBellRing), 1)
	}
	return true
}

func (s *Server) ringBell(w *world.World, x, y, z int32, dir uint8, ctx rules.GameEventContext, by *client) bool {
	if s.pluginOn(pluginruntime.BellRing) {
		e := &plugin.BellRingEvent{Block: s.pluginBlock(w, x, y, z), Face: plugin.BlockFace(dir)}
		if by != nil {
			e.Entity = by.pluginSelf()
			if !by.pluginFire(e, false) {
				return true
			}
		} else {
			s.plugins.Fire(e)
		}
		if e.Cancelled() {
			return false
		}
	}
	s.gameEvent(w, rules.GameEventBlockChange, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, ctx)
	s.tellEffect(w, world.Effect{
		SoundID:          registry.SoundBlockBellUse,
		X:                x,
		Y:                y,
		Z:                z,
		Volume:           2,
		Pitch:            1,
		HasBlockAction:   true,
		BlockAction:      1, // vanilla: BellBlock.EVENT_BELL_RING
		BlockActionData:  dir,
		BlockActionBlock: protocol.BlockBell,
	})
	return true
}

func (c *client) filledResult(hand int32, result protocol.ItemStack, limitCreative bool) usedStack {
	held := c.heldItem(hand)
	if c.player.GameMode() == protocol.GameModeCreative {
		if !limitCreative {
			c.takeResult(result)
			return stackInHand
		}
		has := false
		c.player.Inventory(func(inv *player.Inventory) {
			for _, s := range inv.Slots[player.ArmorSlot:] {
				if !s.Empty() && s.Same(result) {
					has = true
				}
			}
		})
		if !has {
			c.takeResult(result)
		}
		return stackInHand
	}
	if c.itemUse != nil {
		c.itemUse.fill(result)
		if held.Count <= 1 {
			return stackConsumed
		}
		return stackInHand
	}
	return c.exchangeOneHeld(hand, held, result)
}

func (c *client) exchangeOneHeld(hand int32, held, result protocol.ItemStack) usedStack {
	if held.Count <= 1 {
		c.replaceHeldWith(hand, result)
		return stackConsumed
	}
	_ = c.consumeHeld(hand)
	c.takeResult(result)
	return stackInHand
}

func (c *client) takeResult(result protocol.ItemStack) {
	if left := c.addToInventory(result); left > 0 && c.player.GameMode() != protocol.GameModeCreative {
		leftover := result
		leftover.Count = left
		c.throwItem(leftover)
	}
}
