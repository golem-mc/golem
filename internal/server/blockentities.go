package server

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/inventory"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func containerBlockKind(block registry.Block) (windowKind, bool) {
	switch block {
	case registry.BlockCraftingTable:
		return windowCrafting, true
	case registry.BlockFurnace:
		return windowFurnace, true
	case registry.BlockBlastFurnace:
		return windowBlastFurnace, true
	case registry.BlockSmoker:
		return windowSmoker, true
	case registry.BlockBrewingStand:
		return windowBrewingStand, true
	case registry.BlockCrafter:
		return windowCrafter, true
	case registry.BlockEnchantingTable:
		return windowEnchant, true
	case registry.BlockBarrel:
		return windowBarrel, true
	case registry.BlockShulkerBox:
		return windowShulker, true
	case registry.BlockEnderChest:
		return windowEnderChest, true
	case registry.BlockDispenser:
		return windowDispenser, true
	case registry.BlockDropper:
		return windowDropper, true
	case registry.BlockHopper:
		return windowHopper, true
	case registry.BlockAnvil, registry.BlockChippedAnvil, registry.BlockDamagedAnvil:
		return windowAnvil, true
	case registry.BlockStonecutter:
		return windowStonecutter, true
	case registry.BlockSmithingTable:
		return windowSmithing, true
	case registry.BlockGrindstone:
		return windowGrindstone, true
	case registry.BlockLoom:
		return windowLoom, true
	case registry.BlockCartographyTable:
		return windowCartography, true
	case registry.BlockBeacon:
		return windowBeacon, true
	case registry.BlockLectern:
		return windowLectern, true
	}
	if world.IsChestBlock(block) {
		return windowChest, true
	}
	if block.IsShulkerBox() {
		return windowShulker, true
	}
	return windowPlayer, false
}

func isCookingBlock(block registry.Block) bool {
	switch block {
	case registry.BlockFurnace, registry.BlockBlastFurnace, registry.BlockSmoker:
		return true
	}
	return false
}

func (c *client) spectatorUseBlock(x, y, z int32) (bool, error) {
	w := c.theWorld()
	state := w.BlockAt(x, y, z)
	kind, opens := containerBlockKind(registry.BlockOf(state))
	if !opens {
		return c.spectatorUsePortal(x, y, z, state)
	}
	if kind == windowLectern && !registry.StateBool(state, registry.PropHasBook) {
		return false, nil
	}
	if kind == windowEnderChest {
		return false, nil
	}
	if world.IsChestBlock(registry.BlockOf(state)) && w.ChestBlockedAt(x, y, z) {
		return false, nil
	}
	halves := [][3]int32{{x, y, z}}
	if world.IsChestBlock(registry.BlockOf(state)) {
		if first, second, paired := w.ChestPair(x, y, z); paired {
			halves = [][3]int32{first, second}
		}
	}
	for _, h := range halves {
		be := w.BlockEntity(h[0], h[1], h[2])
		if be == nil {
			continue
		}
		pending := false
		be.Use(func(b *world.BlockEntity) { pending = b.LootTable != "" })
		if pending {
			return false, nil
		}
	}
	return true, c.openContainer(kind, x, y, z)
}

func (c *client) sendCommandBlockData(x, y, z int32) {
	be := c.theWorld().BlockEntity(x, y, z)
	if be == nil || be.Kind != world.KindCommandBlock {
		return
	}
	var tag nbt.Compound
	be.Use(func(b *world.BlockEntity) { tag = b.UpdateTag() })
	c.send(protocol.IDPlayBlockEntityData, blockEntityData(x, y, z, be.TypeID(), tag))
}

func (c *client) useBlock(hand, x, y, z int32, ctx rules.PlacementContext) (used bool, err error) {
	c.useSwing = swingPredicted
	defer func() {
		if !used {
			c.useSwing = swingNone
		}
	}()
	facing := rules.PlayerDirection(ctx.Yaw)
	state := c.theWorld().BlockAt(x, y, z)
	block := registry.BlockOf(state)
	if block == registry.BlockNoteBlock && ctx.Face == protocol.FaceTop &&
		registry.Item(c.heldItem(hand).ItemID).InTag(registry.ItemTagIDNoteblockTopInstruments) {
		return false, nil
	}
	if hand == protocol.HandMain && rules.OpensGameMasterScreen(block) && c.canUseGameMasterBlocks() {
		c.sendCommandBlockData(x, y, z)
		return true, nil
	}
	if hand == protocol.HandMain && block == registry.BlockLight {
		c.useSwing = swingNone
		if c.canUseGameMasterBlocks() {
			c.useSwing = swingServer
			level, _ := registry.StateInt(state, registry.PropLevel)
			next, _ := registry.WithInt(state, registry.PropLevel, (level+1)%16)
			c.srv.writeBlock(c.theWorld(), x, y, z, next, nil, writeLight|writeLightAfter|writeNeighborShapes)
		}
		return true, nil
	}
	if block == registry.BlockDragonEgg {
		c.teleportDragonEgg(x, y, z)
		return true, nil
	}
	used, changes, effects, primes := c.srv.physicsFor(c.theWorld()).UseBlock(x, y, z, facing)
	if used {
		if block.InGroup(registry.GroupButton) && registry.StateBool(state, registry.PropPowered) {
			c.useSwing = swingNone
		}
		if block == registry.BlockNoteBlock {
			c.awardStat(player.Custom(registry.CustomStatTuneNoteblock), 1)
		}
		tell := func(e world.Effect) {
			c.srv.tellEffectFrom(c.theWorld(), c, e)
		}
		for _, e := range effects {
			if !e.HasBlockAction {
				tell(e)
			}
		}
		c.srv.tellBlockChanges(c.theWorld(), changes)
		for _, e := range effects {
			if e.HasBlockAction {
				tell(e)
			}
		}
		for _, t := range primes {
			c.srv.primeTNT(c.theWorld(), t)
		}
		c.srv.relightAsync(c.theWorld(), x, z)
		return true, nil
	}
	if block == registry.BlockLectern {
		return c.useLecternWithoutItem(hand, x, y, z, state)
	}
	if c.useBell(x, y, z, ctx) {
		return true, nil
	}
	if registry.BlockOf(state).InGroup(registry.GroupBed) {
		c.useSwing = swingServer
		return c.useBed(c.theWorld(), x, y, z, state)
	}
	if block == registry.BlockRespawnAnchor {
		return c.useRespawnAnchor(hand, x, y, z)
	}
	if registry.BlockOf(state).Type() == registry.BlockTypeCeilingHangingSign && ctx.Face == protocol.FaceBottom &&
		c.heldHangingSign(hand) && !c.signHasClicks(x, y, z, state) {
		return false, nil
	}
	if _, isSign := world.SignEntityKind(block); isSign {
		return c.useSign(block, x, y, z)
	}
	if block == registry.BlockEnderChest {
		if c.theWorld().EnderChestBlockedAt(x, y, z) {
			return true, nil
		}
	}
	if world.IsChestBlock(registry.BlockOf(state)) && c.theWorld().ChestBlockedAt(x, y, z) {
		return true, nil
	}
	kind, opens := containerBlockKind(registry.BlockOf(state))
	if !opens {
		return false, nil
	}
	if kind == windowShulker && c.shulkerLidBlockedAt(x, y, z, state) {
		return true, nil
	}
	err = c.openContainer(kind, x, y, z)
	c.awardOpenStat(block)
	if err == nil && registry.BlockOf(state).InTag(registry.TagIDGuardedByPiglins) {
		c.angerNearbyPiglins(true)
	}
	return true, err
}

func (c *client) shulkerLidBlockedAt(x, y, z int32, state uint16) bool {
	w := c.theWorld()
	if !w.ShulkerLidClosedAt(x, y, z) {
		return false
	}
	box := entity.ShulkerLidClearanceBox(registry.StateValue(state, registry.PropFacing), x, y, z)
	return w.BoxCollides(box.Corners()) || c.srv.hardEntityCollision(w, box)
}

func (c *client) containerPlaced(state uint16, x, y, z int32, stack protocol.ItemStack) {
	kind, ok := containerEntityKindOf(registry.BlockOf(state))
	if !ok {
		return
	}
	be := c.theWorld().EnsureBlockEntity(x, y, z, kind)
	if be == nil || kind == world.KindBell || kind == world.KindEnderChest ||
		kind == world.KindDaylightDetector || kind == world.KindConduit || kind == world.KindPotentSulfur ||
		kind == world.KindCreakingHeart || kind == world.KindSculkSensor ||
		kind == world.KindCalibratedSculkSensor || kind == world.KindSculkShrieker ||
		kind == world.KindSculkCatalyst {
		return
	}
	if typeID, tag, ok := stack.BlockEntityDataOf(); ok &&
		(!world.OpOnlyKind(kind) || c.canUseGameMasterBlocks()) {
		be.Use(func(b *world.BlockEntity) { b.LoadBlockEntityData(typeID, tag) })
		if kind == world.KindLectern {
			c.theWorld().ResolveLecternBook(x, y, z)
		}
		if _, has := tag["RecordItem"]; has && kind == world.KindJukebox {
			if next, ok := registry.WithBool(state, registry.PropHasRecord, true); ok {
				c.srv.writeBlock(c.theWorld(), x, y, z, next, nil, writeNeighborShapes)
			}
		}
	}
	be.Use(func(b *world.BlockEntity) { b.ApplyItemStack(stack) })
}

func brokenBlockEntity(w *world.World, x, y, z int32) (world.ItemComponents, func() nbt.Compound) {
	if be := w.BlockEntity(x, y, z); be != nil {
		var components world.ItemComponents
		var tag nbt.Compound
		be.Use(func(b *world.BlockEntity) {
			if lock := registry.LockTag(b.Lock); lock != nil {
				components.Lock = lock
			}
			if len(b.Components) > 0 {
				components.Extra = nbt.Copy(b.Components).(nbt.Compound)
			}
			if b.Kind == world.KindDecoratedPot {
				sherds, _ := nbt.CompoundView(b.Sherds)
				components.PotDecorations = world.PotDecorationsPatch(sherds)
			}
			components.ContainerLoot = protocol.ContainerLoot{Table: b.LootTable, Seed: b.LootTableSeed}
			if b.LootTable != "" || b.RecipesUsed.Len() > 0 {
				tag = b.EncodeNBT()
			}
		})
		if tag != nil {
			return components, func() nbt.Compound { return tag }
		}
		return components, func() nbt.Compound {
			var tag nbt.Compound
			be.Use(func(b *world.BlockEntity) { tag = b.EncodeNBT() })
			return tag
		}
	}
	tag, ok := w.BlockEntityTag(x, y, z)
	if !ok {
		return world.ItemComponents{}, nil
	}
	return world.ImplicitComponentsOf(tag), func() nbt.Compound { return tag }
}

func (c *client) carriedComponentsPlaced(w *world.World, b registry.Block, x, y, z int32, stack protocol.ItemStack) {
	id, ok := registry.BlockEntityTypes[b.Name()]
	if !ok {
		return
	}
	kind, _ := world.BlockEntityKindByName(id)
	tag, ok := w.PlaceBlockEntityComponents(x, y, z, kind, stack)
	if !ok {
		return
	}
	switch kind {
	case world.KindBanner, world.KindSkull:
		c.srv.broadcastBlockChunkExcept(w, nil, x, z, protocol.IDPlayBlockEntityData, blockEntityData(
			x, y, z, world.BlockEntityTypeID(id), tag))

	}
}

func containerEntityKindOf(block registry.Block) (world.BlockEntityKind, bool) {
	switch block {
	case registry.BlockCommandBlock, registry.BlockChainCommandBlock, registry.BlockRepeatingCommandBlock:
		return world.KindCommandBlock, true
	}
	if block == registry.BlockTrappedChest {
		return world.KindTrappedChest, true
	}
	if block.InTag(registry.TagIDCampfires) {
		return world.KindCampfire, true
	}
	if block == registry.BlockBell {
		return world.KindBell, true
	}
	if block == registry.BlockComparator {
		return world.KindComparator, true
	}
	if block == registry.BlockJukebox {
		return world.KindJukebox, true
	}
	if block == registry.BlockLectern {
		return world.KindLectern, true
	}
	if block == registry.BlockDaylightDetector {
		return world.KindDaylightDetector, true
	}
	if block == registry.BlockDecoratedPot {
		return world.KindDecoratedPot, true
	}
	if block.Type() == registry.BlockTypeShelf {
		return world.KindShelf, true
	}
	if block == registry.BlockChiseledBookshelf {
		return world.KindChiseledBookshelf, true
	}
	if block == registry.BlockConduit {
		return world.KindConduit, true
	}
	if block.InGroup(registry.GroupCopperGolemStatue) {
		return world.KindCopperGolemStatue, true
	}
	if block == registry.BlockEnchantingTable {
		return world.KindEnchantingTable, true
	}
	if block == registry.BlockPotentSulfur {
		return world.KindPotentSulfur, true
	}
	if block == registry.BlockSculkSensor {
		return world.KindSculkSensor, true
	}
	if block == registry.BlockCalibratedSculkSensor {
		return world.KindCalibratedSculkSensor, true
	}
	if block == registry.BlockSculkShrieker {
		return world.KindSculkShrieker, true
	}
	if block == registry.BlockSculkCatalyst {
		return world.KindSculkCatalyst, true
	}
	if block == registry.BlockCreakingHeart {
		return world.KindCreakingHeart, true
	}
	kind, _ := containerBlockKind(block)
	switch kind {
	case windowChest:
		return world.KindChest, true
	case windowFurnace:
		return world.KindFurnace, true
	case windowBlastFurnace:
		return world.KindBlastFurnace, true
	case windowSmoker:
		return world.KindSmoker, true
	case windowBrewingStand:
		return world.KindBrewingStand, true
	case windowCrafter:
		return world.KindCrafter, true
	case windowBarrel:
		return world.KindBarrel, true
	case windowShulker:
		return world.KindShulkerBox, true
	case windowEnderChest:
		return world.KindEnderChest, true
	case windowDispenser:
		return world.KindDispenser, true
	case windowDropper:
		return world.KindDropper, true
	case windowHopper:
		return world.KindHopper, true
	case windowBeacon:
		return world.KindBeacon, true
	}
	return world.KindNone, false
}

func (s *Server) removeBlockEntity(w *world.World, x, y, z int32, old uint16) *world.BlockEntity {
	be := w.RemoveBlockEntity(x, y, z)
	if be == nil {
		return nil
	}
	switch be.Kind {
	case world.KindJukebox:
		s.stopJukebox(w, x, y, z, old)

	case world.KindCreakingHeart:
		s.creakingRemoveProtector(w, be, false)

	case world.KindBeacon:
		s.broadcastNear(w, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, soundRange(1),
			protocol.IDPlaySoundEffect, soundEffectIDAt(registry.SoundBlockBeaconDeactivate,
				protocol.SoundCategoryBlock,
				float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0))
	}
	return be
}

func (c *client) breakContainer(x, y, z int32, old uint16) func() {
	w := c.theWorld()
	var spill func()
	c.srv.breakBlockEntity(w, x, y, z, old, false, func(be *world.BlockEntity, spills []protocol.ItemStack) {
		spill = func() {
			if world.IsCooking(be.Kind) {
				c.srv.payFurnaceSmelts(be, w, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, nil)
			}
			c.srv.spillContainer(w, x, y, z, spills)
		}
	})
	return spill
}

func (s *Server) breakBlockEntity(w *world.World, x, y, z int32, old uint16, payNow bool, spill func(*world.BlockEntity, []protocol.ItemStack)) (container []protocol.ItemStack, customName *protocol.Text) {
	be := s.removeBlockEntity(w, x, y, z, old)
	if be == nil {
		return nil, nil
	}
	s.shriekerRemoved(w, x, y, z, old, be)
	if be.Kind != world.KindShulkerBox {
		be.Use(func(b *world.BlockEntity) { w.UnpackLoot(b) })
	}
	container, customName = containerOf(be), customNameOf(be)
	if payNow && world.IsCooking(be.Kind) {
		s.payFurnaceSmelts(be, w, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, nil)
	}
	var spills []protocol.ItemStack
	switch {
	case be.Kind == world.KindJukebox:
		var disc protocol.ItemStack
		be.Use(func(b *world.BlockEntity) { disc = b.Slots[0] })
		if !disc.Empty() {
			s.spawnJukeboxRecord(w, x, y, z, disc)
		}
	case be.Kind == world.KindLectern:
		if registry.BlockOf(old) == registry.BlockLectern {
			var book protocol.ItemStack
			be.Use(func(b *world.BlockEntity) { book = b.Slots[0] })
			if registry.StateBool(old, registry.PropHasBook) && !book.Empty() {
				s.spawnLecternBook(w, x, y, z, old, book)
			}
		}
	case be.Kind != world.KindShulkerBox:
		be.Use(func(b *world.BlockEntity) {
			for _, stack := range b.Slots {
				if !stack.Empty() {
					spills = append(spills, stack)
				}
			}
		})
	}
	spill(be, spills)
	s.closeContainersAt(w, x, y, z)
	return container, customName
}

// Award orbs after releasing the block entity lock.
func (s *Server) payFurnaceSmelts(be *world.BlockEntity, w *world.World, x, y, z float64, extract func(item protocol.ItemStack, xp int) int) []inventory.RecipeCraft {
	var used map[string]int
	var slots []protocol.ItemStack
	be.Use(func(b *world.BlockEntity) {
		used = b.TakeRecipesUsed()
		for _, slot := range b.Slots {
			if !slot.Empty() {
				slots = append(slots, slot)
			}
		}
		w.TouchEntity(b)
	})
	var crafts []inventory.RecipeCraft
	var made protocol.ItemStack
	total := 0
	for id, count := range used {
		recipe, ok := registry.CookingRecipeByID(be.Kind.Name(), id)
		if !ok {
			continue
		}
		crafts = append(crafts, inventory.RecipeCraft{ID: id, Ingredients: slots})
		xp := rules.FurnaceExperience(count, recipe.Experience, float32(s.levelRng.Float64()))
		if extract == nil {
			s.spawnOrbs(w, x, y, z, xp)
			continue
		}
		total += xp
		if made.Count == 0 {
			made = registry.CookingResult(recipe)
			made.Count = 0
		}
		made.Count += int32(count) * recipe.ResultCount
	}
	if extract != nil && made.Count > 0 {
		s.spawnOrbs(w, x, y, z, extract(made, total))
	}
	slices.SortFunc(crafts, func(a, b inventory.RecipeCraft) int { return strings.Compare(a.ID, b.ID) })
	return crafts
}

type lidBehavior struct {
	action     bool
	rechecked  bool
	block      int32
	openSound  registry.Sound
	closeSound registry.Sound
}

func lidOf(w *world.World, x, y, z int32) (lidBehavior, bool) {
	state := w.BlockAt(x, y, z)
	b := registry.BlockOf(state)
	if b.InTag(registry.TagIDCopperChests) {
		openSound, closeSound := copperChestHingeSounds(b)
		return lidBehavior{
			action: true, rechecked: true, block: int32(b),
			openSound: openSound, closeSound: closeSound,
		}, true
	}
	switch b {
	case registry.BlockChest, registry.BlockTrappedChest:
		block := int32(protocol.BlockChest)
		if b == registry.BlockTrappedChest {
			block = protocol.BlockTrappedChest
		}
		return lidBehavior{
			action: true, rechecked: true, block: block,
			openSound: registry.SoundBlockChestOpen, closeSound: registry.SoundBlockChestClose,
		}, true
	case registry.BlockEnderChest:
		return lidBehavior{
			action: true, rechecked: true, block: protocol.BlockEnderChest,
			openSound: registry.SoundBlockEnderChestOpen, closeSound: registry.SoundBlockEnderChestClose,
		}, true
	case registry.BlockBarrel:
		return lidBehavior{
			openSound: registry.SoundBlockBarrelOpen, closeSound: registry.SoundBlockBarrelClose,
		}, true
	}
	if b.IsShulkerBox() {
		return lidBehavior{
			action: true, block: int32(b),
			openSound: registry.SoundBlockShulkerBoxOpen, closeSound: registry.SoundBlockShulkerBoxClose,
		}, true
	}
	return lidBehavior{}, false
}

func copperChestHingeSounds(b registry.Block) (open, close registry.Sound) {
	switch stage, _ := world.CopperChestStage(b); stage {
	case 2:
		return registry.SoundBlockCopperChestWeatheredOpen, registry.SoundBlockCopperChestWeatheredClose
	case 3:
		return registry.SoundBlockCopperChestOxidizedOpen, registry.SoundBlockCopperChestOxidizedClose
	default:
		return registry.SoundBlockCopperChestOpen, registry.SoundBlockCopperChestClose
	}
}

func (s *Server) sendLidAction(w *world.World, x, y, z int32, viewers int, block int32) {
	var b protocol.Buffer
	b.PutPosition(x, y, z)
	b.PutU8(protocol.ChestActionLid)
	b.PutU8(uint8(viewers))
	b.PutVarInt(block)
	s.broadcastBlockEvent(w, x, y, z, b.Bytes())
}

func (s *Server) containerLidOpened(w *world.World, x, y, z int32) {
	lid, isLid := lidOf(w, x, y, z)
	if !isLid {
		return
	}
	viewers := s.containerOpenerCount(w, x, y, z)
	if lid.action {
		s.sendLidAction(w, x, y, z, viewers, lid.block)
	}
	s.signalTrappedChest(w, x, y, z, viewers)
	s.moveShulkerLid(w, x, y, z, viewers)
	if lid.rechecked {
		s.scheduleLidRecheck(w, x, y, z)
	}
}

func (c *client) containerOpenSound(window *openWindow) error {
	for _, h := range window.halves() {
		lid, isLid := lidOf(window.w, h[0], h[1], h[2])
		if !isLid {
			continue
		}
		viewers := c.srv.containerOpenerCount(window.w, h[0], h[1], h[2])
		if viewers != 1 {
			continue
		}
		payload, plays := c.srv.containerSound(window.w, lid.openSound, h[0], h[1], h[2])
		if !plays {
			continue
		}
		c.srv.broadcastSoundPacketExcept(window.w, c, payload)
		if err := c.writePacket(protocol.IDPlaySoundEffect, "container open sound", payload); err != nil {
			return err
		}
	}
	return nil
}

const lockSoundEvent = registry.SoundBlockChestLocked

func (c *client) containerLocked(window *openWindow, name protocol.Text) error {
	payload := systemChatPayload(protocol.Text{Translate: "container.isLocked", With: []protocol.Text{name}}, true)
	if err := c.writePacket(protocol.IDPlaySystemChat, "locked container message", payload); err != nil {
		return err
	}
	sound := lockedContainerSound(window.w, window.kind, window.x, window.y, window.z)
	c.srv.broadcastSoundPacketExcept(window.w, nil, sound)
	return nil
}

func lockedContainerSound(w *world.World, kind windowKind, x, y, z int32) []byte {
	dx, dz := 0.0, 0.0
	if kind == windowDouble {
		sx, sz := world.ChestPartnerStep(w.BlockAt(x, y, z))
		dx, dz = float64(sx)/2, float64(sz)/2
	}
	return soundEffectIDAt(lockSoundEvent, protocol.SoundCategoryBlock,
		float64(x)+0.5+dx, float64(y)+0.5, float64(z)+0.5+dz, 1, 1)
}

func (s *Server) containerLidClosed(w *world.World, x, y, z int32) {
	lid, isLid := lidOf(w, x, y, z)
	if !isLid {
		return
	}
	viewers := s.containerOpenerCount(w, x, y, z)
	if viewers == 0 {
		s.playContainerSound(w, lid.closeSound, x, y, z)
	}
	if lid.action {
		s.sendLidAction(w, x, y, z, viewers, lid.block)
	}
	s.signalTrappedChest(w, x, y, z, viewers)
	s.moveShulkerLid(w, x, y, z, viewers)
}

func (s *Server) moveShulkerLid(w *world.World, x, y, z int32, viewers int) {
	if registry.IsShulkerBoxState(w.BlockAt(x, y, z)) {
		s.physicsFor(w).ShulkerViewersChanged(x, y, z, viewers)
	}
}

func (s *Server) signalTrappedChest(w *world.World, x, y, z int32, viewers int) {
	be := w.BlockEntity(x, y, z)
	if be == nil || be.Kind != world.KindTrappedChest {
		return
	}
	moved := false
	be.Use(func(b *world.BlockEntity) {
		moved = b.Openers != viewers
		b.Openers = viewers
	})
	if !moved {
		return
	}
	changes, effects, primes := s.physicsFor(w).TrappedChestOpenersChanged(x, y, z)
	for _, e := range effects {
		s.tellEffect(w, e)
	}
	for _, t := range primes {
		s.primeTNT(w, t)
	}
	s.tellBlockChanges(w, changes)
}

func (s *Server) containerSound(w *world.World, sound registry.Sound, x, y, z int32) ([]byte, bool) {
	dx, dy, dz := 0.5, 0.5, 0.5
	state := w.BlockAt(x, y, z)
	if sound == registry.SoundBlockBarrelOpen || sound == registry.SoundBlockBarrelClose {
		facing := registry.StateValue(state, registry.PropFacing)
		dx += barrelMouth[facing][0]
		dy += barrelMouth[facing][1]
		dz += barrelMouth[facing][2]
	}
	if world.IsChestBlock(registry.BlockOf(state)) {
		switch registry.StateValue(state, registry.PropType) {
		case "left":
			return nil, false
		case "right":
			sx, sz := world.ChestPartnerStep(state)
			dx += float64(sx) / 2
			dz += float64(sz) / 2
		}
	}
	return soundEffectIDAt(sound, protocol.SoundCategoryBlock,
		float64(x)+dx, float64(y)+dy, float64(z)+dz, 0.5, float32(0.9+s.soundRng.Float64()*0.1)), true
}

func (s *Server) playContainerSound(w *world.World, sound registry.Sound, x, y, z int32) {
	if payload, ok := s.containerSound(w, sound, x, y, z); ok {
		s.broadcastSoundPacketExcept(w, nil, payload)
	}
}

var barrelMouth = map[string][3]float64{
	"north": {0, 0, -0.5},
	"south": {0, 0, 0.5},
	"west":  {-0.5, 0, 0},
	"east":  {0.5, 0, 0},
	"up":    {0, 0.5, 0},
	"down":  {0, -0.5, 0},
}

type lidRecheck struct {
	w       *world.World
	x, y, z int32
}

const lidRecheckDelay = 5

// Rebooking leaves an already scheduled tick in place.
func (s *Server) scheduleLidRecheck(w *world.World, x, y, z int32) {
	key := lidRecheck{w: w, x: x, y: y, z: z}
	s.lidsMu.Lock()
	if _, booked := s.lids[key]; !booked {
		s.lids[key] = lidRecheckDelay
	}
	s.lidsMu.Unlock()
}

func (s *Server) tickLidRechecks() {
	// Broadcast and recount after releasing the lock.
	s.lidsMu.Lock()
	var due []lidRecheck
	for key, ticks := range s.lids {
		if ticks > 1 {
			s.lids[key] = ticks - 1
			continue
		}
		due = append(due, key)
		delete(s.lids, key)
	}
	s.lidsMu.Unlock()
	for _, key := range due {
		lid, isLid := lidOf(key.w, key.x, key.y, key.z)
		if !isLid || !lid.rechecked {
			continue
		}
		viewers := s.containerOpenerCount(key.w, key.x, key.y, key.z)
		s.sendLidAction(key.w, key.x, key.y, key.z, viewers, lid.block)
		s.signalTrappedChest(key.w, key.x, key.y, key.z, viewers)
		if viewers > 0 {
			s.scheduleLidRecheck(key.w, key.x, key.y, key.z)
		}
	}
}

type furnaceBurn struct {
	be *world.BlockEntity

	events                             *blockEntityEvents
	x, y, z                            int32
	litWas, litNow                     bool
	inputStack, fuelStack, outputStack protocol.ItemStack
	drops                              []protocol.ItemStack

	slotsMoved, progressed bool

	ran bool
}

const daylightDetectorCadence = 20

func (s *Server) tickBlockEntities() {
	age, _ := s.world.Time()
	gate := s.newEntityGate()
	for _, dim := range s.allDims() {
		dim.w.ResolvePendingLecternBooks()
		ticks := gate.blockFilter(dim)
		dim.carriedChunkBuf = dim.w.AppendTickingChunks(dim.carriedChunkBuf[:0])
		if ticks != nil {
			dim.carriedChunkBuf = slices.DeleteFunc(dim.carriedChunkBuf, func(pos world.ChunkPos) bool { return !ticks(pos) })
		}
		host := &spawnerHost{s: s, dim: dim}
		s.tickTrialSpawners(dim, host, age)
		s.tickHives(dim)
		s.tickEndGateways(dim)
		s.tickVaults(dim, &trialHost{s: s, dim: dim, spawn: host, now: age}, age)
		old := len(dim.tickingBuf)
		dim.tickingBuf = dim.w.AppendTickingBlockEntities(dim.tickingBuf[:0])
		if n := len(dim.tickingBuf); n < old {
			clear(dim.tickingBuf[n:old])
		}
		s.hopperVehicleQueries = 0
		var indexedItems, indexedCarts, checkedNoVehicles bool
		var tickCache [8][8]struct {
			pos        world.ChunkPos
			generation uint64
			valid      bool
			ticks      bool
		}
		for i, be := range dim.tickingBuf {
			if seam := s.blockEntityTickSeam; seam != nil {
				seam(be)
			}
			if be.Sleeping() {
				continue
			}
			pos := blockChunk(be.X, be.Z)
			entry := &tickCache[pos.X&7][pos.Z&7]
			// A ticket change during the filter must invalidate this entry on the next turn.
			generation := dim.w.TicketGeneration()
			if !entry.valid || entry.pos != pos || entry.generation != generation {
				entry.pos = pos
				entry.generation = generation
				entry.ticks = ticks(pos)
				entry.valid = true
			}
			if !entry.ticks {
				continue
			}
			switch {
			case world.IsCooking(be.Kind):
				step := furnaceBurn{be: be, events: s.blockEntityEvents(dim.w)}
				be.Tick(step.advance)
				if !step.ran {
					continue
				}
				if len(step.drops) > 0 {
					s.spillContainer(dim.w, step.x, step.y, step.z, step.drops)
				}
				if step.litNow != step.litWas {
					s.setFurnaceLit(dim.w, step.x, step.y, step.z, step.litNow)
				}
				if step.slotsMoved {
					dim.w.Touch(step.x, step.y, step.z)
				}
				if step.slotsMoved || step.progressed {
					s.tellFurnaceViewers(dim.w, step)
				}
			case be.Kind == world.KindBrewingStand:
				step := brewingStep{be: be, events: s.blockEntityEvents(dim.w)}
				be.Tick(step.advance)
				if !step.ran {
					continue
				}
				if step.slotsMoved || step.progressed {
					dim.w.Touch(step.x, step.y, step.z)
				}
				if step.brewed {
					s.broadcastLevelEvent(dim.w,
						protocol.WorldEventBrewing, step.x, step.y, step.z, 0)

				}
				if len(step.drops) > 0 {
					s.spillContainer(dim.w, step.x, step.y, step.z, step.drops)
				}
				if step.bottlesMoved {
					s.setBrewingBottles(dim.w, step.x, step.y, step.z, step.bottles)
				}
				if step.slotsMoved || step.progressed {
					s.tellBrewingViewers(dim.w, step)
				}
			case be.Kind == world.KindHopper:
				if !indexedItems {
					s.indexItemColumns(dim.w)
					indexedItems = true
				}
				s.tickHopper(dim.w, be, age)
				if !indexedCarts && s.hopperVehicleQueries > 0 {
					// Take the vehicle locks outside the hopper's block entity lock.
					if s.hopperVehicleQueries >= cartIndexQueries && i+cartIndexQueries < len(dim.tickingBuf) {
						indexedCarts = s.indexCartColumns(dim.w, false)
					} else if !checkedNoVehicles {
						checkedNoVehicles = true
						indexedCarts = s.indexCartColumns(dim.w, true)
					}
				}
			case be.Kind == world.KindCrafter:
				s.tickCrafter(dim.w, be)
			case be.Kind == world.KindConduit:
				s.tickConduit(dim.w, be, age)
			case be.Kind == world.KindBell:
				s.tickBell(dim, be)
			case be.Kind == world.KindPotentSulfur:
				s.tickPotentSulfur(dim, be, age)
			case be.Kind == world.KindJukebox:
				s.tickJukebox(dim.w, be)
			case be.Kind == world.KindDaylightDetector:
				if age%daylightDetectorCadence == 0 {
					s.tickDaylightDetector(dim.w, be)
				}
			case be.Kind == world.KindCreakingHeart:
				s.tickCreakingHeart(dim.w, be)
			case be.Kind == world.KindCampfire:
				s.tickCampfire(dim.w, be)
			case be.Kind == world.KindBeacon:
				s.tickBeacon(dim.w, be, age)
			case be.Kind == world.KindSpawner:
				s.tickSpawner(host, be)
			case be.Kind == world.KindSign || be.Kind == world.KindHangingSign:
				s.clearFarSignEditor(dim.w, be)
			}
		}
		if indexedItems {
			s.dropItemColumns()
		}
		if indexedCarts {
			s.dropCartColumns()
		}
	}
	s.tickLidRechecks()
}

func (s *Server) tickDaylightDetector(w *world.World, be *world.BlockEntity) {
	changes, effects, primes := s.physicsFor(w).DaylightDetectorUpdate(be.X, be.Y, be.Z)
	for _, e := range effects {
		s.tellEffect(w, e)
	}
	s.tellBlockChanges(w, changes)
	for _, t := range primes {
		s.primeTNT(w, t)
	}
}

func (b *furnaceBurn) advance(entity *world.BlockEntity) bool {
	b.x, b.y, b.z = entity.X, entity.Y, entity.Z
	b.ran = true

	input := entity.Slots[0]
	lit := entity.LitRemaining > 0
	b.litWas = lit
	if lit {
		entity.LitRemaining--
		b.progressed = true
		lit = entity.LitRemaining > 0
	}
	hasIngredient := !input.Empty()
	hasFuel := !entity.Slots[1].Empty()

	if lit || (hasFuel && hasIngredient) {
		if !hasIngredient {
			b.resetCook(entity)
		} else if result := registry.CookingMatchCached(entity.Kind.Name(), input, &entity.CookCheck); result != nil {
			cooked := registry.CookingResult(result)
			canSmelt := entity.Slots[2].Empty() ||
				(entity.Slots[2].Same(cooked) &&
					entity.Slots[2].Count+result.ResultCount <= registry.StackMaxStackSize(entity.Slots[2]))
			if canSmelt {
				if !lit {
					burn, speed := fuelLot(entity.Kind, entity.Slots[1])
					if burn > 0 && b.events != nil {
						burn = b.events.burn(entity, entity.Slots[1], burn)
					}
					entity.LitTotal, entity.LitRemaining = burn, burn
					entity.SpeedMultiplier = speed
					if entity.CookingTotal > 0 && entity.CookingSpent < entity.CookingTotal {
						done := float32(entity.CookingSpent) / float32(entity.CookingTotal)
						entity.CookingTotal = entity.CookTotalOf(result)
						entity.CookingSpent = int32(math.Ceil(float64(done * float32(entity.CookingTotal))))
					}
					if burn > 0 {
						slot, drop := spendOneWithRemainder(entity.Slots[1])
						entity.Put(1, slot)
						if !drop.Empty() {
							b.drops = []protocol.ItemStack{drop}
						}
						b.slotsMoved = true
						b.progressed = true
						lit = true
					}
				}
				if lit {
					entity.CookingSpent++
					b.progressed = true
					if entity.CookingSpent >= entity.CookingTotal {
						entity.CookingSpent = 0
						entity.CookingTotal = entity.CookTotalOf(result)
						produced, cooked := registry.CookingResult(result), true
						if b.events != nil {
							produced, cooked = b.events.cook(entity, input, produced)
						}
						if cooked {
							if entity.Slots[2].Empty() {
								entity.Put(2, produced)
							} else if entity.Slots[2].Same(produced) {
								output := entity.Slots[2]
								output.Count += produced.Count
								entity.Put(2, output)
							}
							if fill, ok := wetSpongeBucketFill(input, entity.Slots[1]); ok {
								entity.Put(1, fill)
							}
							left := input
							left.Count = input.Count - 1
							if left.Count <= 0 {
								left = protocol.ItemStack{}
							}
							entity.PutKeepingCook(0, left)
							entity.RecordRecipeUsed(result.ID)
							b.slotsMoved = true
						}
					}
				} else {
					b.resetCook(entity)
				}
			} else {
				b.resetCook(entity)
			}
		}
	} else if entity.CookingSpent > 0 {
		entity.CookingSpent = min(max(entity.CookingSpent-2, 0), entity.CookingTotal)
		b.progressed = true
	}

	b.litNow = entity.LitRemaining > 0
	b.inputStack = entity.Slots[0]
	b.fuelStack = entity.Slots[1]
	b.outputStack = entity.Slots[2]
	return !b.progressed && !b.slotsMoved && !b.litNow && entity.CookingSpent == 0
}

func fuelLot(kind world.BlockEntityKind, fuel protocol.ItemStack) (burn int32, speed float32) {
	fast := kind == world.KindBlastFurnace || kind == world.KindSmoker
	if count, mult, own, _ := registry.StackCookingFuel(fuel); own {
		block := registry.BlockFurnace
		switch kind {
		case world.KindBlastFurnace:
			block = registry.BlockBlastFurnace
		case world.KindSmoker:
			block = registry.BlockSmoker
		}
		return rules.ResolveFuel(count, mult, block.DefaultState())
	}
	if !registry.HasCookingFuel(fuel) {
		return 0, 1
	}
	burn = registry.FuelBurnTicks(fuel.ItemID)
	if burn > 0 && fast {
		return burn / 2, 2
	}
	return burn, 1
}

func (b *furnaceBurn) resetCook(entity *world.BlockEntity) {
	if entity.CookingSpent != 0 {
		entity.CookingSpent = 0
		b.progressed = true
	}
}

func wetSpongeBucketFill(input, fuel protocol.ItemStack) (protocol.ItemStack, bool) {
	if name := registry.Item(input.ItemID); name != registry.ItemWetSponge {
		return protocol.ItemStack{}, false
	}
	if name := registry.Item(fuel.ItemID); name != registry.ItemBucket {
		return protocol.ItemStack{}, false
	}
	return protocol.ItemStack{ItemID: int32(registry.ItemWaterBucket), Count: 1}, true
}

func spendOneWithRemainder(stack protocol.ItemStack) (slot, drop protocol.ItemStack) {
	remainder := registry.CraftingRemainder(stack.ItemID)
	if stack.Count <= 1 {
		return remainder, protocol.ItemStack{}
	}
	stack.Count--
	return stack, remainder
}

func (s *Server) setJukeboxHasRecord(w *world.World, x, y, z int32, has bool) {
	state := w.BlockAt(x, y, z)
	if registry.BlockOf(state) != registry.BlockJukebox {
		return
	}
	if registry.StateBool(state, registry.PropHasRecord) != has {
		newState, ok := registry.WithBool(state, registry.PropHasRecord, has)
		if !ok {
			return
		}
		if w.SetBlock(x, y, z, newState) {
			s.markChanged(w, x, y, z)
			s.blockChanged(w, x, y, z, state)
		}
	}
	s.gameEvent(w, rules.GameEventBlockChange, float64(x)+.5, float64(y)+.5, float64(z)+.5,
		rules.GameEventContext{Affected: w.BlockAt(x, y, z)})
}

func (s *Server) setBookshelfState(w *world.World, be *world.BlockEntity, last int) {
	state := w.BlockAt(be.X, be.Y, be.Z)
	if registry.BlockOf(state) != registry.BlockChiseledBookshelf {
		return
	}
	var values []registry.PropValue
	be.UseLive(func(b *world.BlockEntity) {
		b.LastInteractedSlot = last
		for slot := range b.Slots {
			values = append(values, registry.PropValue{P: registry.BookshelfSlotProps[slot], V: strconv.FormatBool(!b.Slots[slot].Empty())})
		}
	})
	if len(values) == 0 {
		return
	}
	newState, ok := registry.WithProps(state, values...)
	if !ok {
		return
	}
	if newState != state {
		s.setBlockAndTell(w, be.X, be.Y, be.Z, newState)
	}
	s.gameEvent(w, rules.GameEventBlockChange, float64(be.X)+0.5, float64(be.Y)+0.5, float64(be.Z)+0.5, rules.GameEventContext{Affected: newState})
}

func (s *Server) signalNeighborsChanged(w *world.World, x, y, z int32) {
	changes, effects, primes := s.physicsFor(w).SignalChanged(x, y, z)
	for _, e := range effects {
		s.tellEffect(w, e)
	}
	for _, t := range primes {
		s.primeTNT(w, t)
	}
	s.tellBlockChanges(w, changes)
}

func (s *Server) stopJukebox(w *world.World, x, y, z int32, state uint16) {
	s.gameEvent(w, registry.GameEventJukeboxStopPlay, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5,
		rules.GameEventContext{Affected: state})
	s.broadcastLevelEvent(w, protocol.WorldEventJukeboxStop, x, y, z, 0)
}

func (s *Server) tickJukebox(w *world.World, be *world.BlockEntity) {
	stopped, note, ran := false, false, false
	be.UseLive(func(b *world.BlockEntity) {
		ran = true
		if _, ok := b.JukeboxSong(); !ok || b.TicksSinceSongStarted < 0 {
			return
		}
		if b.JukeboxFinished() {
			b.TicksSinceSongStarted = -1
			stopped = true
			return
		}
		note = b.TicksSinceSongStarted%20 == 0
		b.TicksSinceSongStarted++
	})
	if !ran {
		return
	}
	if !stopped {
		if note {
			s.gameEvent(w, registry.GameEventJukeboxPlay, float64(be.X)+0.5, float64(be.Y)+0.5, float64(be.Z)+0.5,
				rules.GameEventContext{Affected: w.BlockAt(be.X, be.Y, be.Z)})
			s.allaysHearJukebox(w, be.X, be.Y, be.Z, true)
			f := float32(s.levelRng.Intn(4)) / 24
			s.sendParticles(w, protocol.ParticleNote,
				float64(be.X)+0.5, float64(be.Y)+1.2, float64(be.Z)+0.5, f, 0, 0, 1.0, 0)
		}
		return
	}
	s.stopJukebox(w, be.X, be.Y, be.Z, w.BlockAt(be.X, be.Y, be.Z))

	s.signalNeighborsChanged(w, be.X, be.Y, be.Z)
	w.Touch(be.X, be.Y, be.Z)
}

// Recheck the slot version after synchronous listeners can replace the record.
func jukeboxPlaybackNow(be *world.BlockEntity) (playing bool, version uint64, live bool) {
	be.UseLive(func(b *world.BlockEntity) {
		live = true
		version = b.InventoryVersion()
		playing = b.JukeboxPlaying()
	})
	return playing, version, live
}

func jukeboxStillPlays(be *world.BlockEntity, started uint64) bool {
	playing, version, live := jukeboxPlaybackNow(be)
	return live && playing && version == started
}

func jukeboxStillSilent(be *world.BlockEntity) bool {
	playing, _, live := jukeboxPlaybackNow(be)
	return live && !playing
}

// Run the effects with no lock held.
func (s *Server) syncJukeboxRecord(w *world.World, be *world.BlockEntity) {
	state := w.BlockAt(be.X, be.Y, be.Z)
	if registry.BlockOf(state) != registry.BlockJukebox {
		return
	}
	hasRecord := registry.StateBool(state, registry.PropHasRecord)
	var disc protocol.ItemStack
	songSet := false
	song, playable := "", false
	be.Use(func(b *world.BlockEntity) {
		disc = b.Slots[0]
		song, playable = registry.JukeboxSongForStack(disc)
		songSet = b.TicksSinceSongStarted >= 0
	})
	if playable {
		if hasRecord {
			return
		}
		var started uint64
		be.Use(func(b *world.BlockEntity) {
			b.TicksSinceSongStarted = 0
			started = b.InventoryVersion()
		})
		s.setJukeboxHasRecord(w, be.X, be.Y, be.Z, true)
		if jukeboxStillPlays(be, started) {
			s.broadcastLevelEvent(w,
				protocol.WorldEventJukeboxPlay, be.X, be.Y, be.Z, registry.JukeboxSongID(song))
		}
		return
	}
	if hasRecord {
		be.Use(func(b *world.BlockEntity) { b.TicksSinceSongStarted = -1 })
		s.setJukeboxHasRecord(w, be.X, be.Y, be.Z, false)
		if songSet && jukeboxStillSilent(be) {
			s.stopJukebox(w, be.X, be.Y, be.Z, w.BlockAt(be.X, be.Y, be.Z))
		}
	}
}

func (s *Server) setFurnaceLit(w *world.World, x, y, z int32, lit bool) {
	state := w.BlockAt(x, y, z)
	if !isCookingBlock(registry.BlockOf(state)) {
		return
	}
	if registry.StateBool(state, registry.PropLit) == lit {
		return
	}
	newState, ok := registry.WithBool(state, registry.PropLit, lit)
	if !ok {
		return
	}
	s.setBlockAndTell(w, x, y, z, newState)
}

func (s *Server) tellFurnaceViewers(w *world.World, step furnaceBurn) {
	s.containerViewers(w, step.x, step.y, step.z, nil, func(c *client) {
		window := c.openContainerWindow()
		if window == nil || !window.kind.Cooking() {
			return
		}
		if step.slotsMoved {
			c.queueContainerSlot(window.id, 0, step.inputStack)
			c.queueContainerSlot(window.id, 1, step.fuelStack)
			c.queueContainerSlot(window.id, 2, step.outputStack)
		}
		c.queueContainerProperty(window.id, protocol.FurnacePropertyFuelLeft, step.be.LitRemaining)
		c.queueContainerProperty(window.id, protocol.FurnacePropertyFuelTotal, step.be.LitTotal)
		c.queueContainerProperty(window.id, protocol.FurnacePropertyProgress, step.be.CookingSpent)
		c.queueContainerProperty(window.id, protocol.FurnacePropertyProgressTotal, step.be.CookingTotal)
	})
}

const brewingTicks = 400

type brewingStep struct {
	be *world.BlockEntity

	events  *blockEntityEvents
	x, y, z int32
	slots   [5]protocol.ItemStack
	bottles [3]bool
	drops   []protocol.ItemStack

	brewed      bool
	slotsMoved  bool
	progressed  bool
	totalsMoved bool

	bottlesMoved bool

	ran bool
}

func (step *brewingStep) advance(entity *world.BlockEntity) bool {
	step.x, step.y, step.z = entity.X, entity.Y, entity.Z
	step.ran = true

	if entity.Fuel <= 0 {
		if fuel := entity.Slots[4]; inventory.IsBrewingFuel(fuel) {
			uses, speed := registry.BrewingFuelUses(fuel.ItemID), float32(1)
			if count, mult, own, _ := registry.StackBrewingFuel(fuel); own {
				uses, speed = rules.ResolveFuel(count, mult, registry.BlockBrewingStand.DefaultState())
			}
			entity.Fuel = int(uses)
			entity.FuelTotal = entity.Fuel
			entity.SpeedMultiplier = speed
			step.spend(entity, 4, fuel)
			step.slotsMoved, step.progressed, step.totalsMoved = true, true, true
		}
	}

	brewable := inventory.Brewable(entity.Slots)
	ingredient := entity.Slots[3]
	switch {
	case entity.BrewTime > 0:
		entity.BrewTime--
		if entity.BrewTime == 0 && brewable {
			var mixed [3]protocol.ItemStack
			for slot := range mixed {
				mixed[slot] = inventory.BrewingMix(ingredient, entity.Slots[slot])
			}
			poured := true
			if step.events != nil {
				mixed, poured = step.events.brew(entity, ingredient, mixed)
			}
			if poured {
				for slot, mix := range mixed {
					entity.Put(slot, mix)
				}
				step.spend(entity, 3, ingredient)
				step.brewed = true
				step.slotsMoved = true
			}
		} else if !brewable || ingredient.ItemID != entity.BrewingIngredient {
			entity.BrewTime = 0
		}
		step.progressed = true
	case brewable && entity.Fuel > 0:
		entity.Fuel--
		entity.BrewTime = int(world.ScaledTicks(brewingTicks, entity.SpeedMultiplier))
		entity.BrewTotal = entity.BrewTime
		entity.BrewingIngredient = ingredient.ItemID
		step.progressed, step.totalsMoved = true, true
	}

	if step.slotsMoved || step.progressed {
		copy(step.slots[:], entity.Slots)
	}
	for slot := range entity.Slots[:3] {
		step.bottles[slot] = !entity.Slots[slot].Empty()
	}
	step.bottlesMoved = entity.BrewingBottles == nil || step.bottles != *entity.BrewingBottles
	if step.bottlesMoved {
		bottles := step.bottles
		entity.BrewingBottles = &bottles
	}
	return entity.BrewTime <= 0 && !step.progressed && !step.slotsMoved && !step.bottlesMoved
}

func (step *brewingStep) spend(entity *world.BlockEntity, slot int, stack protocol.ItemStack) {
	next, drop := spendOneWithRemainder(stack)
	entity.Put(slot, next)
	if !drop.Empty() {
		step.drops = append(step.drops, drop)
	}
}

func (s *Server) setBrewingBottles(w *world.World, x, y, z int32, has [3]bool) {
	state := w.BlockAt(x, y, z)
	if registry.BlockOf(state) != registry.BlockBrewingStand {
		return
	}
	values := make([]registry.PropValue, len(has))
	for slot, present := range has {
		values[slot] = registry.PropValue{P: registry.BrewingBottleProps[slot], V: strconv.FormatBool(present)}
	}
	newState, ok := registry.WithProps(state, values...)
	if !ok {
		return
	}
	s.writeBlock(w, x, y, z, newState, nil, writeNeighborShapes)
}

func (s *Server) tellBrewingViewers(w *world.World, step brewingStep) {
	s.containerViewers(w, step.x, step.y, step.z, nil, func(c *client) {
		window := c.openContainerWindow()
		if window == nil || window.kind != windowBrewingStand {
			return
		}
		if step.slotsMoved {
			for slot, stack := range step.slots {
				c.queueContainerSlot(window.id, int32(slot), stack)
			}
		}
		c.queueContainerProperty(window.id, protocol.BrewingPropertyBrewTime, int32(step.be.BrewTime))
		c.queueContainerProperty(window.id, protocol.BrewingPropertyFuel, int32(step.be.Fuel))
		if step.totalsMoved {
			c.queueContainerProperty(window.id, protocol.BrewingPropertyBrewTotal, int32(step.be.BrewTotal))
			c.queueContainerProperty(window.id, protocol.BrewingPropertyFuelTotal, int32(step.be.FuelTotal))
		}
	})
}

func (c *client) teleportDragonEgg(x, y, z int32) {
	w := c.theWorld()
	changes, to := c.srv.physicsFor(w).DragonEggTeleport(x, y, z, c.dimension().border.ContainsBlock)
	if len(changes) == 0 {
		return
	}
	c.srv.broadcastLevelEvent(w, protocol.WorldEventDragonEggTeleport, x, y, z,
		protocol.PackPosDiff(x, y, z, to[0], to[1], to[2], 16, 8, 16))
	c.srv.tellBlockChanges(w, changes)
}

func (c *client) useRedstoneOre(hand, x, y, z int32) bool {
	if !rules.IsRedstoneOre(c.theWorld().BlockAt(x, y, z)) {
		return false
	}
	c.lightRedstoneOre(x, y, z)
	held := c.heldItem(hand)
	if held.Count <= 0 {
		return true
	}
	_, isBlock := registry.Item(held.ItemID).Block()
	return !isBlock
}

func (c *client) lightRedstoneOre(x, y, z int32) {
	c.srv.lightRedstoneOre(c.theWorld(), x, y, z)
}

func (s *Server) lightRedstoneOre(w *world.World, x, y, z int32) {
	if changes := s.physicsFor(w).TouchRedstoneOre(x, y, z); len(changes) > 0 {
		s.tellBlockChanges(w, changes)
	}
}

func (c *client) heldHangingSign(hand int32) bool {
	b, ok := registry.Item(c.heldItem(hand).ItemID).Block()
	return ok && b.InTag(registry.TagIDAllHangingSigns)
}

func (c *client) signHasClicks(x, y, z int32, state uint16) bool {
	be := c.theWorld().BlockEntity(x, y, z)
	if be == nil {
		return false
	}
	pos := c.player.Position()
	front := rules.SignFrontFacing(state, x, z, pos.X, pos.Z)
	var events [4]nbt.Compound
	var waxed bool
	be.Use(func(b *world.BlockEntity) { _, events = b.SignClicks(front); waxed = b.Waxed })
	if !waxed {
		return false
	}
	for _, e := range events {
		if _, ok := nbt.Get[nbt.String](e, "action"); ok {
			return true
		}
	}
	return false
}
