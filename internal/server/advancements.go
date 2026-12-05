package server

import (
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/inventory"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func (c *client) BroadcastItemChanges() {
	progress := c.advancements.Load()
	if progress == nil {
		return
	}
	c.inventoryChangedAdvancements(progress)
	c.AnnounceAdvancements()
}

func (c *client) tickInventoryAdvancements() {
	progress := c.advancements.Load()
	if progress == nil {
		return
	}
	c.inventoryChangedAdvancements(progress)
	if c.player.Vitals().Dead || c.player.GameMode() == protocol.GameModeSpectator {
		return
	}
	if x, y, z, ok := c.waterInside(); ok {
		c.enteredBlockAdvancements(x, y, z)
	}
}

func (c *client) inventoryChangedAdvancements(progress *advancement.Progress) {
	c.inventoryAdvancementMu.Lock()
	defer c.inventoryAdvancementMu.Unlock()
	var inv advancement.Inventory
	changed := false
	c.player.Inventory(func(pi *player.Inventory) {
		slots := pi.Slots[player.ArmorSlot:]
		changedItems := c.changedScratch[:0]
		var changedStacks []protocol.ItemStack
		wantStacks := progress.TestsStacks()
		changed = len(slots) != len(c.lastInventory)
		for i := range slots {
			stack := &slots[i]
			if i < len(c.lastInventory) {
				previous := &c.lastInventory[i]
				if stack.Count <= 0 && previous.Count <= 0 || stack.Equal(*previous) {
					continue
				}
			}
			changed = true
			if !stack.Empty() {
				changedItems = append(changedItems, stack.ItemID)
				if wantStacks {
					changedStacks = append(changedStacks, *stack)
				}
			}
		}
		if changed {
			c.lastInventory = append(c.lastInventory[:0], slots...)
			inv = advancement.InventoryOf(slots, c.heldScratch)
			inv.Changed = changedItems
			c.heldScratch = inv.Held
			c.changedScratch = inv.Changed
			if wantStacks {
				inv.ChangedStacks = changedStacks
				for _, stack := range slots {
					if !stack.Empty() {
						inv.Stacks = append(inv.Stacks, stack)
					}
				}
			}
		}
	})
	if changed {
		progress.InventoryChanged(inv, time.Now())
	}
}

func (c *client) waterInside() (x, y, z int32, ok bool) {
	pos := c.player.Position()
	dims := c.dims(c.player.Appearance().Pose)
	w := c.theWorld()
	halfWidth := dims.Width / 2
	minX, maxX := rules.CellRange(pos.X-halfWidth, pos.X+halfWidth)
	minY, maxY := rules.CellRange(pos.Y, pos.Y+dims.Height)
	minZ, maxZ := rules.CellRange(pos.Z-halfWidth, pos.Z+halfWidth)
	for y := minY; y <= maxY; y++ {
		for z := minZ; z <= maxZ; z++ {
			for x := minX; x <= maxX; x++ {
				if registry.BlockOf(w.BlockAt(x, y, z)) == registry.BlockWater {
					return x, y, z, true
				}
			}
		}
	}
	return 0, 0, 0, false
}

func (c *client) changedDimensionAdvancements(from, to string) {
	if progress := c.advancements.Load(); progress != nil {
		progress.ChangedDimension(from, to, time.Now())
	}
}

func (s *Server) advancementEntity(kind string, w *world.World) advancement.Entity {
	return advancement.Entity{Type: kind, Dimension: s.dimensionOfWorld(w).name}
}

func (c *client) killedEntityAdvancements(victim advancement.Entity) {
	if progress := c.advancements.Load(); progress != nil {
		progress.PlayerKilledEntity(victim, time.Now())
	}
}

func (c *client) generatedLootAdvancements(table string) {
	if table == "" {
		return
	}
	if progress := c.advancements.Load(); progress != nil {
		progress.GeneratedContainerLoot(table, time.Now())
	}
}

func (c *client) heroOfTheVillageAdvancements() {
	if progress := c.advancements.Load(); progress != nil {
		progress.HeroOfTheVillage(time.Now())
	}
}

func (c *client) raidOmenAdvancements() {
	if progress := c.advancements.Load(); progress != nil {
		progress.RaidOmen(time.Now())
	}
}

func (c *client) usedEnderEyeAdvancements(dx, dz float64) {
	if progress := c.advancements.Load(); progress != nil {
		progress.UsedEnderEye(dx*dx+dz*dz, time.Now())
	}
}

func (c *client) beeNestDestroyedAdvancements(block string, enchantments map[int32]int32, bees int) {
	if progress := c.advancements.Load(); progress != nil {
		progress.BeeNestDestroyed(block, enchantments, bees, time.Now())
	}
}

func (c *client) avoidVibrationAdvancements() {
	if progress := c.advancements.Load(); progress != nil {
		progress.AvoidVibration(time.Now())
	}
}

func (c *client) honeySlideAdvancements(was, now player.Position) {
	progress := c.advancements.Load()
	if progress == nil || !rules.HoneyFalling(now.Y-was.Y, now.OnGround) {
		return
	}
	if gameTime, _ := c.srv.world.Time(); gameTime%20 != 0 {
		return
	}
	dims := c.dims(c.player.Appearance().Pose)
	half := dims.Width / 2
	w := c.theWorld()
	minX, maxX := rules.CellRange(now.X-half, now.X+half)
	minY, maxY := rules.CellRange(now.Y, now.Y+dims.Height)
	minZ, maxZ := rules.CellRange(now.Z-half, now.Z+half)
	for y := minY; y <= maxY; y++ {
		for z := minZ; z <= maxZ; z++ {
			for x := minX; x <= maxX; x++ {
				if registry.BlockOf(w.BlockAt(x, y, z)) == registry.BlockHoneyBlock &&
					rules.HoneySliding(x, y, z, now.X, now.Y, now.Z, now.Y-was.Y, dims.Width, now.OnGround) {
					progress.SlideDownBlock(time.Now())
					return
				}
			}
		}
	}
}

func (c *client) killedNearSculkCatalystAdvancements() {
	if progress := c.advancements.Load(); progress != nil {
		progress.KillMobNearSculkCatalyst(time.Now())
	}
}

func (c *client) killedByEntityAdvancements(killer advancement.Entity) {
	if progress := c.advancements.Load(); progress != nil {
		progress.EntityKilledPlayer(killer, time.Now())
	}
}

func (c *client) tickLocationAdvancements() {
	progress := c.advancements.Load()
	if progress == nil {
		return
	}
	v := c.player.Vitals()
	pos := c.player.Position()
	progress.Tick(time.Now())
	if v.LevitationStart != nil {
		progress.Moved(advancement.TriggerLevitation, *v.LevitationStart, point(pos), time.Now())
	}
	if v.LavaRideStart != nil || c.mount.Load() != nil {
		c.lavaRideAdvancements(progress, v, pos)
	}
	if v.Dead || v.AgeTicks%20 != 0 {
		return
	}
	w := c.theWorld()
	x, y, z := rules.BlockOf(pos.X), rules.BlockOf(pos.Y), rules.BlockOf(pos.Z)
	dims := c.dims(c.player.Appearance().Pose)
	on := w.BlockAt(rules.StandingBlock(w, pos.X, pos.Y, pos.Z, dims.Width/2))
	standing := advancement.Standing{Feet: c.boots().ItemID, OnGround: pos.OnGround, On: on}
	progress.Location(w.BiomeAt(x, y, z), func(ids []string) bool {
		return w.StructureHasPieceAt(x, y, z, ids)
	}, standing, time.Now())
}

func (c *client) consumedItemAdvancements(item protocol.ItemStack) {
	if progress := c.advancements.Load(); progress != nil {
		progress.ConsumeItem(item, time.Now())
	}
}

func (c *client) enchantedItemAdvancements(item protocol.ItemStack, levels int32) {
	if progress := c.advancements.Load(); progress != nil {
		progress.EnchantedItem(item, levels, time.Now())
	}
}

// The advancement lock is held, so the mob lock must be free.
func (s *Server) mobLoot(ent *mobEntity) func() rules.LootEntity {
	return func() rules.LootEntity {
		s.mobsMu.Lock()
		snap := s.mobSnapshot(ent, ent.w.Name(), nil)
		s.mobsMu.Unlock()
		if snap == nil {
			return rules.LootEntity{Type: ent.mob.Type.Name()}
		}
		return command.LootEntityOf(snap)
	}
}

func (s *Server) mobLootByEntityID(w *world.World, id int32) func() rules.LootEntity {
	s.mobsMu.Lock()
	ent := s.mobByEntityIDLocked(w, id)
	s.mobsMu.Unlock()
	if ent == nil {
		return nil
	}
	return s.mobLoot(ent)
}

func (s *Server) mobLootOf(w *world.World, m *entity.Mob) func() rules.LootEntity {
	s.mobsMu.Lock()
	ent := s.herdOf(w).book[m]
	s.mobsMu.Unlock()
	if ent == nil {
		return nil
	}
	return s.mobLoot(ent)
}

func subjects(by map[string]func() rules.LootEntity) *advancement.Subjects {
	return &advancement.Subjects{By: by}
}

func (c *client) bredAnimalsAdvancements(parent, partner, child string, ents map[string]func() rules.LootEntity) {
	if progress := c.advancements.Load(); progress != nil {
		progress.BredAnimals(parent, partner, child, subjects(ents), time.Now())
	}
}

func blocksAround(w *world.World, x, y, z int32) advancement.Blocks {
	return advancement.Blocks{
		At:     func(dx, dy, dz int32) uint16 { return w.BlockAt(x+dx, y+dy, z+dz) },
		Loaded: func(dx, dy, dz int32) bool { return w.LoadedAt(x+dx, y+dy, z+dz) },
	}
}

func (c *client) placedBlockAdvancements(w *world.World, x, y, z int32, tool protocol.ItemStack) {
	if progress := c.advancements.Load(); progress != nil {
		progress.PlacedBlock(blocksAround(w, x, y, z), tool, time.Now())
	}
}

func (c *client) itemUsedOnBlockAdvancements(w *world.World, x, y, z int32, tool protocol.ItemStack) {
	if progress := c.advancements.Load(); progress != nil {
		progress.ItemUsedOnBlock(blocksAround(w, x, y, z), tool, w.BiomeAt(x, y, z), time.Now())
	}
}

func (c *client) blockUseAdvancements(w *world.World, x, y, z int32, tool protocol.ItemStack) {
	progress := c.advancements.Load()
	if progress == nil {
		return
	}
	if c.defaultBlockUsed {
		progress.DefaultBlockUse(blocksAround(w, x, y, z), time.Now())
	}
	if c.itemUsedOn || c.blockUseConsumed {
		progress.AnyBlockUse(blocksAround(w, x, y, z), tool, time.Now())
	}
}

func (c *client) recipeUnlockedAdvancements(names []string) {
	if progress := c.advancements.Load(); progress != nil {
		for _, name := range names {
			progress.RecipeUnlocked(name, time.Now())
		}
	}
}

func (c *client) tameAnimalAdvancements(animal, variant string, ent func() rules.LootEntity) {
	if progress := c.advancements.Load(); progress != nil {
		progress.TameAnimal(animal, variant, subjects(map[string]func() rules.LootEntity{"entity": ent}), time.Now())
	}
}

func (c *client) interactedWithEntityAdvancements(e advancement.EntityInteraction, held protocol.ItemStack) {
	if progress := c.advancements.Load(); progress != nil {
		progress.InteractedWithEntity(e, held, c.wornArmourIDs(), time.Now())
	}
}

func (c *client) shearedEquipmentAdvancements(e advancement.EntityInteraction, item protocol.ItemStack) {
	if progress := c.advancements.Load(); progress != nil {
		progress.ShearedEquipment(e, item, c.wornArmourIDs(), time.Now())
	}
}

// Call with no locks held.
func (s *Server) thrownItemPickedUpAdvancements(w *world.World, thrower uuid.UUID, item protocol.ItemStack, collecting *client, collector advancement.Entity) {
	if thrower == uuid.Nil {
		return
	}
	var by advancement.Entity
	throwing := s.clientByUUID(thrower)
	if throwing != nil && throwing.theWorld() == w {
		by.Type, by.Loot = playerEntityType, throwing.LootEntity
		throwing.pickedUpAdvancements(true, item, collector)
	} else {
		throwing = nil
		s.mobsMu.Lock()
		if m := s.dimensionOfWorld(w).mobs.byUUID[thrower]; m != nil {
			by = advancement.Entity{Type: m.Type.Name(), Baby: m.IsBaby(), Loot: s.mobLoot(s.dimensionOfWorld(w).mobs.book[m])}
		}
		s.mobsMu.Unlock()
	}
	if collecting != nil && (throwing != nil || by.Type != "") {
		collecting.pickedUpAdvancements(false, item, by)
	}
}

const playerEntityType = "minecraft:player"

func (c *client) pickedUpAdvancements(byEntity bool, item protocol.ItemStack, other advancement.Entity) {
	progress := c.advancements.Load()
	if progress == nil {
		return
	}
	progress.ThrownItemPickedUp(byEntity, item, other, c.wornArmourIDs(), time.Now())
}

func (c *client) wornArmourIDs() []int32 {
	var worn []int32
	for _, piece := range c.wornArmour() {
		if !piece.Empty() {
			worn = append(worn, piece.ItemID)
		}
	}
	return worn
}

// Call with no locks held.
func (s *Server) allayDropAdvancements(w *world.World, ev entity.MobEvent) {
	c := s.clientByUUID(ev.Liked)
	if c == nil || c.theWorld() != w {
		return
	}
	if mode := c.player.GameMode(); mode != protocol.GameModeSurvival && mode != protocol.GameModeCreative {
		return
	}
	if progress := c.advancements.Load(); progress != nil {
		progress.AllayDropItemOnBlock(blocksAround(w, ev.DropOn[0], ev.DropOn[1], ev.DropOn[2]), ev.Stack, time.Now())
	}
}

func (c *client) filledBucketAdvancements(item protocol.ItemStack) {
	if progress := c.advancements.Load(); progress != nil {
		progress.FilledBucket(item, time.Now())
	}
}

func (c *client) effectsChangedAdvancements(source string) {
	progress := c.advancements.Load()
	if progress == nil {
		return
	}
	progress.EffectsChanged(entity.LootEffects(c.player.Effects()), source, nil, time.Now())
}

func (c *client) summonedEntityAdvancements(kind string, ent func() rules.LootEntity) {
	if progress := c.advancements.Load(); progress != nil {
		progress.SummonedEntity(kind, subjects(map[string]func() rules.LootEntity{"entity": ent}), time.Now())
	}
}

func (c *client) sleptInBedAdvancements() {
	if progress := c.advancements.Load(); progress != nil {
		progress.SleptInBed(time.Now())
	}
}

func (c *client) shotCrossbowAdvancements(item protocol.ItemStack) {
	if progress := c.advancements.Load(); progress != nil {
		progress.ShotCrossbow(item, time.Now())
	}
}

func (c *client) villagerTradeAdvancements() {
	if progress := c.advancements.Load(); progress != nil {
		progress.VillagerTrade(c.player.Position().Y, time.Now())
	}
}

func (c *client) constructBeaconAdvancements(level int32) {
	if progress := c.advancements.Load(); progress != nil {
		progress.ConstructBeacon(level, time.Now())
	}
}

func (c *client) brewedPotionAdvancements(potions []int32) {
	if progress := c.advancements.Load(); progress != nil {
		for _, potion := range potions {
			progress.BrewedPotion(potion, time.Now())
		}
	}
}

func (c *client) fishingRodHookedAdvancements(caught []protocol.ItemStack) {
	if progress := c.advancements.Load(); progress != nil {
		progress.FishingRodHooked(caught, time.Now())
	}
}

func (c *client) flushAdvancements() {
	progress := c.advancements.Load()
	if progress == nil {
		return
	}
	c.AnnounceAdvancements()
	if update, ok := progress.FlushTick(); ok {
		c.send(protocol.IDPlayUpdateAdvancements, updateAdvancementsPayload(update))
	}
}

func (c *client) sendAdvancementUpdate(progress *advancement.Progress, show bool) {
	c.AnnounceAdvancements()
	update, ok := progress.FlushShow(show)
	if !ok {
		return
	}
	c.send(protocol.IDPlayUpdateAdvancements, updateAdvancementsPayload(update))
}

func (c *client) AnnounceAdvancements() {
	// Release the dispatch lock before granting loot or functions, which can dispatch again.
	for _, r := range c.announceAdvancements() {
		if len(r.Loot) > 0 {
			c.giveAdvancementLoot(r.Loot)
		}
		if len(r.Recipes) > 0 {
			c.giveRecipesAndAnnounce(r.Recipes, true)
		}
		if r.Function != "" {
			c.runAdvancementFunction(r.Function)
		}
	}
}

type advancementRewards struct {
	Loot     []string
	Recipes  []string
	Function string
}

func (c *client) runAdvancementFunction(id string) {
	s := c.srv
	fn, ok := s.funcs.Load().lib.Get(id)
	if !ok {
		return
	}
	d := c.dimension()
	src := s.gameLoopSource()
	src.in = func() *dimension { return d }
	at, ok := src.InContext(command.Context{Silent: true, Executor: c, Pos: c.player.Position(), HasPos: true,
		Dim: d.name, HasDim: true})
	if !ok {
		return
	}
	command.RunFunction(at, fn)
}

func (c *client) giveAdvancementLoot(tables []string) {
	w := c.theWorld()
	pos := c.player.Position()
	for _, table := range tables {
		ctx := &rules.LootContext{Level: c.srv.lootLevelAt(w, pos.X, pos.Y, pos.Z), This: c.LootEntity(),
			Origin: [3]float64{pos.X, pos.Y, pos.Z}, HasOrigin: true}
		stacks, _ := c.srv.rollLootWith(ctx, table, 0)
		for _, st := range stacks {
			if c.addRewardStack(st) {
				c.playPickupSound()
			}
		}
	}
	c.BroadcastItemChanges()
}

func (c *client) addRewardStack(stack protocol.ItemStack) (added bool) {
	maxStack := registry.StackMaxStackSize(stack)
	for remaining := stack.Count; remaining > 0; {
		piece := stack
		piece.Count = min(maxStack, remaining)
		remaining -= piece.Count
		left := c.addToInventory(piece)
		if left < piece.Count {
			added = true
		}
		if left > 0 {
			piece.Count = left
			c.dropLeftover(piece)
		}
	}
	return added
}

func (c *client) announceAdvancements() (rewards []advancementRewards) {
	// Wait for grants already drained by another caller before returning.
	c.advancementAnnounceMu.Lock()
	defer c.advancementAnnounceMu.Unlock()
	progress := c.advancements.Load()
	if progress == nil {
		return nil
	}
	for {
		completed := progress.TakeCompleted()
		if len(completed) == 0 {
			return rewards
		}
		for _, n := range completed {
			if n.Experience > 0 {
				c.GiveExperiencePoints(int(n.Experience))
			}
			var recipes []string
			for _, name := range n.Recipes {
				if _, ok := registry.RecipeDisplayIDOfName(name); ok {
					recipes = append(recipes, name)
				}
			}
			if len(n.Loot) > 0 || len(recipes) > 0 || n.Function != "" {
				rewards = append(rewards, advancementRewards{n.Loot, recipes, n.Function})
			}
			var msg *protocol.Text
			if n.Display != nil && n.Display.AnnounceChat && c.theWorld().BoolRule(world.RuleShowAdvancementMsgs) {
				msg = &protocol.Text{
					Translate: "chat.type.advancement." + advancementFrames[n.Display.Frame],
					With:      []protocol.Text{c.DisplayName(), command.AdvancementName(n)},
				}
			}
			if msg = c.pluginAdvancementDone(n, msg); msg != nil {
				c.srv.broadcastSystemMessage(*msg)
			}
		}
	}
}

var advancementFrames = [...]string{"task", "challenge", "goal"}

func (c *client) handleSeenAdvancements(r *protocol.Reader) error {
	const openedTab = 0
	action := r.ReadVarInt()
	var tab string
	if action == openedTab {
		tab = registry.Qualify(r.ReadString(32767))
	}
	if err := r.Err(); err != nil {
		return c.decodeFailure("seen_advancements", err)
	}
	progress := c.advancements.Load()
	if action != openedTab || progress == nil {
		return nil
	}
	n := advancement.Current().Get(tab)
	if n == nil {
		return nil
	}
	if root, changed := progress.SelectTab(n); changed {
		c.send(protocol.IDPlaySelectAdvancementsTab, selectAdvancementsTabPayload(root))
	}
	return nil
}

func selectAdvancementsTabPayload(root *advancement.Node) []byte {
	var b protocol.Buffer
	b.PutBool(root != nil)
	if root != nil {
		b.PutString(root.ID)
	}
	return b.Bytes()
}

func updateAdvancementsPayload(u advancement.Update) []byte {
	var b protocol.Buffer
	b.PutBool(u.Reset)
	b.PutVarInt(int32(len(u.Added)))
	for _, n := range u.Added {
		b.PutString(n.ID)
		putAdvancement(&b, n)
		b.PutF32(n.X)
		b.PutF32(n.Y)
	}
	b.PutVarInt(int32(len(u.Removed)))
	for _, id := range u.Removed {
		b.PutString(id)
	}
	b.PutVarInt(int32(len(u.Progress)))
	for _, p := range u.Progress {
		b.PutString(p.Node.ID)
		b.PutVarInt(int32(len(p.Criteria)))
		for _, criterion := range p.Criteria {
			b.PutString(criterion.Name)
			obtained := !criterion.Obtained.IsZero()
			b.PutBool(obtained)
			if obtained {
				b.PutI64(criterion.Obtained.UnixMilli())
			}
		}
	}
	b.PutBool(u.Show)
	return b.Bytes()
}

func putAdvancement(b *protocol.Buffer, n *advancement.Node) {
	b.PutBool(n.Parent != "")
	if n.Parent != "" {
		b.PutString(n.Parent)
	}
	d := n.Display
	b.PutBool(d != nil)
	if d != nil {
		b.PutText(command.DisplayTitle(d))
		b.PutText(command.DisplayDescription(d))
		icon := protocol.ItemStack{ItemID: d.Icon, Count: d.IconCount}
		if d.IconStack != nil {
			icon = *d.IconStack
		}
		b.PutItemTemplate(icon)
		b.PutVarInt(d.Frame)
		var flags int32
		if d.Background != "" {
			flags |= 0x01
		}
		if d.ShowToast {
			flags |= 0x02
		}
		if d.Hidden {
			flags |= 0x04
		}
		b.PutI32(flags)
		if d.Background != "" {
			b.PutString(d.Background)
		}
	}
	b.PutVarInt(int32(len(n.Requirements)))
	for _, group := range n.Requirements {
		b.PutVarInt(int32(len(group)))
		for _, name := range group {
			b.PutString(name)
		}
	}
	b.PutBool(n.Telemetry)
}

func point(p player.Position) [3]float64 { return [3]float64{p.X, p.Y, p.Z} }

func fallBegan(v *player.Vitals, now player.Position) (impact [3]float64, cause string, ok bool) {
	if v.FallDistance <= 0 || v.FallStart != nil {
		return impact, "", false
	}
	if v.ExplosionImpact != nil && v.ExplosionImpact[1] <= now.Y {
		impact, cause, ok = *v.ExplosionImpact, v.ExplosionCause, true
	}
	v.ExplosionImpact, v.ExplosionCause = nil, ""
	return impact, cause, ok
}

func (c *client) fellAfterExplosion(impact [3]float64, cause string, now player.Position) {
	if progress := c.advancements.Load(); progress != nil {
		progress.FallAfterExplosion(impact, point(now), cause, time.Now())
	}
}

func fallEnded(v *player.Vitals, now player.Position) *[3]float64 {
	switch {
	case v.FallDistance > 0 && v.FallStart == nil:
		v.FallStart = &[3]float64{now.X, now.Y, now.Z}
	case v.FallDistance == 0 && v.FallStart != nil:
		start := v.FallStart
		v.FallStart = nil
		return start
	}
	return nil
}

func (c *client) fellAdvancements(start [3]float64, now player.Position) {
	progress := c.advancements.Load()
	if v := c.player.Vitals(); progress == nil || v.Dead || v.Health <= 0 {
		return
	}
	progress.Moved(advancement.TriggerFallFromHeight, start, point(now), time.Now())
}

func (c *client) levitationStarted(started bool) {
	pos := point(c.player.Position())
	c.player.UpdateVitals(func(v *player.Vitals) {
		v.LevitationStart = nil
		if started {
			v.LevitationStart = &pos
		}
	})
}

func (c *client) netherTravelAdvancements(from, to string, left [3]float64) {
	var entered *[3]float64
	c.player.UpdateVitals(func(v *player.Vitals) {
		entered = v.EnteredNether
		switch {
		case from == world.DimensionName && to == world.NetherName:
			v.EnteredNether = &left
		case to != world.NetherName:
			v.EnteredNether = nil
		}
	})
	if progress := c.advancements.Load(); progress != nil && entered != nil &&
		from == world.NetherName && to == world.DimensionName {
		progress.Moved(advancement.TriggerNetherTravel, *entered, point(c.player.Position()), time.Now())
	}
}

func (c *client) enteredBlockAdvancements(x, y, z int32) {
	if progress := c.advancements.Load(); progress != nil {
		progress.EnterBlock(blocksAround(c.theWorld(), x, y, z), time.Now())
	}
}

func (ent *mobEntity) playersAboard() []*client {
	if ent.rider == nil {
		return ent.extra
	}
	return append([]*client{ent.rider}, ent.extra...)
}

// Take the boat, cart and mob locks separately.
func (c *client) advancementRider() advancement.Rider {
	s := c.srv
	who := advancement.Rider{Dimension: s.dimensionOfWorld(c.theWorld()).name}
	if it := c.vehicle.Load(); it != nil {
		s.boatsMu.Lock()
		who.Vehicle = it.entityType()
		for _, p := range it.passengers {
			if p.c != nil {
				who.Passengers = append(who.Passengers, "minecraft:player")
			} else {
				who.Passengers = append(who.Passengers, p.ent.mob.Type.Name())
			}
		}
		s.boatsMu.Unlock()
	} else if it := c.minecart.Load(); it != nil {
		s.minecartsMu.Lock()
		who.Vehicle = it.kind.Name()
		for range it.passengers {
			who.Passengers = append(who.Passengers, "minecraft:player")
		}
		s.minecartsMu.Unlock()
	} else if ent := c.mount.Load(); ent != nil {
		s.mobsMu.Lock()
		who.Vehicle = ent.mob.Type.Name()
		for range ent.playersAboard() {
			who.Passengers = append(who.Passengers, "minecraft:player")
		}
		for _, m := range ent.mob.Passengers {
			who.Passengers = append(who.Passengers, m.Type.Name())
		}
		s.mobsMu.Unlock()
	} else if ent := c.cushion.Load(); ent != nil {
		s.fixturesMu.Lock()
		who.Vehicle = ent.kind
		for range ent.riders {
			who.Passengers = append(who.Passengers, "minecraft:player")
		}
		s.fixturesMu.Unlock()
	}
	return who
}

// Call with no locks held.
func startedRidingAdvancements(riders []*client) {
	for _, c := range riders {
		if progress := c.advancements.Load(); progress != nil {
			progress.StartedRiding(c.advancementRider(), time.Now())
		}
	}
}

func (c *client) usedTotemAdvancements(item protocol.ItemStack) {
	if progress := c.advancements.Load(); progress != nil {
		progress.UsedTotem(item, time.Now())
	}
}

func (c *client) hurtAdvancements(damageType registry.DamageType, cause *damageCause, original, taken float64, blocked bool) {
	blow := c.srv.blowOf(c.theWorld(), damageType, cause, original, taken, blocked)
	if progress := c.advancements.Load(); progress != nil {
		progress.EntityHurtPlayer(blow, time.Now())
	}
	if id := causeEntityID(cause); id != 0 {
		if k := c.srv.entityClient(id - 1); k != nil {
			k.hurtEntityAdvancements(advancement.Entity{Type: "minecraft:player", Loot: c.LootEntity, Blow: &blow})
		}
	}
}

func (c *client) hurtEntityAdvancements(victim advancement.Entity) {
	if progress := c.advancements.Load(); progress != nil {
		progress.PlayerHurtEntity(victim, time.Now())
	}
}

func (s *Server) blowOf(w *world.World, damageType registry.DamageType, cause *damageCause, original, taken float64, blocked bool) advancement.Blow {
	b := advancement.Blow{Dealt: original, Taken: taken, Blocked: blocked, Type: damageType}
	if cause == nil {
		return b
	}
	switch {
	case cause.directType != "":
		typ, burning, velocity := cause.directType, cause.directBurning, [3]float64{cause.flightVX, cause.flightVY, cause.flightVZ}
		b.Direct = func() rules.LootEntity {
			return rules.LootEntity{Type: typ, OnFire: burning, Facts: func() rules.LootFacts { return rules.LootFacts{Movement: velocity} }}
		}
		if cause.directIsSource {
			b.Attacker = b.Direct
			return b
		}
	case cause.directID != 0:
		b.Direct = s.entityLoot(w, cause.directID)
	}
	b.Attacker = s.entityLoot(w, causeEntityID(cause))
	if b.Direct == nil {
		b.Direct = b.Attacker
	}
	b.Indirect = !damageIsDirect(cause)
	return b
}

func (s *Server) entityLoot(w *world.World, id int32) func() rules.LootEntity {
	if id == 0 {
		return nil
	}
	if k := s.entityClient(id - 1); k != nil {
		return k.LootEntity
	}
	return s.lazyMobLoot(w, id-1)
}

func (s *Server) lazyMobLoot(w *world.World, id int32) func() rules.LootEntity {
	return func() rules.LootEntity {
		if load := s.mobLootByEntityID(w, id); load != nil {
			return load()
		}
		return rules.LootEntity{}
	}
}

func (c *client) targetHitAdvancements(signal int32, hit [3]float64) {
	if progress := c.advancements.Load(); progress != nil {
		progress.TargetHit(signal, point(c.player.Position()), hit, time.Now())
	}
}

// Call with no locks held.
func (c *client) woreItemAdvancements(item protocol.ItemStack, durability, delta int32) {
	if progress := c.advancements.Load(); progress != nil {
		progress.ItemDurabilityChanged(item, durability, delta, c.advancementRider(), time.Now())
	}
}

func (c *client) lavaRideAdvancements(progress *advancement.Progress, v player.Vitals, pos player.Position) {
	inLava := false
	if ent := c.mount.Load(); ent != nil {
		c.srv.mobsMu.Lock()
		inLava = ent.mob.InLava()
		c.srv.mobsMu.Unlock()
	}
	switch {
	case inLava && v.LavaRideStart != nil:
		progress.RodeInLava(c.advancementRider(), *v.LavaRideStart, point(pos), time.Now())
	case inLava:
		start := point(pos)
		c.player.UpdateVitals(func(v *player.Vitals) { v.LavaRideStart = &start })
	case v.LavaRideStart != nil:
		c.player.UpdateVitals(func(v *player.Vitals) { v.LavaRideStart = nil })
	}
}

func (c *client) recipeCraftedAdvancements(crafts []inventory.RecipeCraft) {
	if progress := c.advancements.Load(); progress != nil {
		for _, craft := range crafts {
			progress.RecipeCrafted(craft.ID, craft.Ingredients, time.Now())
		}
	}
}

func (s *Server) crafterRecipeAdvancements(w *world.World, x, y, z int32, craft inventory.RecipeCraft) {
	cx, cy, cz := float64(x)+0.5, float64(y)+0.5, float64(z)+0.5
	s.mu.RLock()
	var near []*client
	for _, o := range s.clients {
		if o.theWorld() != w || o.player.GameMode() == protocol.GameModeSpectator {
			continue
		}
		pos := o.player.Position()
		dims := o.dims(o.player.Appearance().Pose)
		half, height := dims.Width/2, dims.Height
		if math.Abs(pos.X-cx) <= 8.5+half && math.Abs(pos.Z-cz) <= 8.5+half &&
			pos.Y <= cy+8.5 && pos.Y+height >= cy-8.5 {
			near = append(near, o)
		}
	}
	s.mu.RUnlock()
	for _, o := range near {
		if progress := o.advancements.Load(); progress != nil {
			progress.CrafterRecipeCrafted(craft.ID, craft.Ingredients, time.Now())
		}
	}
}

func (c *client) usingItemAdvancements(item protocol.ItemStack) {
	if progress := c.advancements.Load(); progress != nil {
		progress.UsingItem(item, c.lookedAtType, time.Now())
	}
}

func (c *client) lookedAtType() string {
	c.srv.mobsMu.Lock()
	defer c.srv.mobsMu.Unlock()
	if m := c.lookedAtMobLocked(); m != nil {
		return m.Type.Name()
	}
	return ""
}

const lookingAtRange = 100

func (c *client) curedZombieVillagerAdvancements(zombie, villager func() rules.LootEntity) {
	if progress := c.advancements.Load(); progress != nil {
		progress.CuredZombieVillager(subjects(map[string]func() rules.LootEntity{"zombie": zombie, "villager": villager}), time.Now())
	}
}
