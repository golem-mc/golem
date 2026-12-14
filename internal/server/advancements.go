package server

import (
	"math"
	"sync"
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

func (c *client) beeNestDestroyedAdvancements(state uint16, tool protocol.ItemStack, bees int) {
	if progress := c.advancements.Load(); progress != nil {
		progress.BeeNestDestroyed(state, tool, bees, time.Now())
	}
}

func (c *client) avoidVibrationAdvancements() {
	if progress := c.advancements.Load(); progress != nil {
		progress.AvoidVibration(time.Now())
	}
}

func (c *client) honeySlideAdvancements(was, now player.Position) {
	progress := c.advancements.Load()
	dy := now.Y - was.Y
	if progress == nil || !rules.HoneyStepFalling(dy, now.OnGround) {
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
					rules.HoneyStepSliding(x, y, z, now.X, now.Y, now.Z, dy, dims.Width, now.OnGround) {
					progress.SlideDownBlock(c.triggerPlace(x, y, z, nil), time.Now())
					return
				}
			}
		}
	}
}

func (c *client) killedNearSculkCatalystAdvancements(victim advancement.Entity) {
	if progress := c.advancements.Load(); progress != nil {
		progress.KillMobNearSculkCatalyst(victim, time.Now())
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
		progress.Levitation(*v.LevitationStart, point(pos), v.AgeTicks-v.LevitationStartTick, time.Now())
	}
	if v.LavaRideStart != nil || c.mount.Load() != nil {
		c.lavaRideAdvancements(progress, v, pos)
	}
	if v.Dead || v.AgeTicks%20 != 0 {
		return
	}
	progress.Location(time.Now())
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

func (c *client) bredAnimalsAdvancements(ents map[string]func() rules.LootEntity) {
	if progress := c.advancements.Load(); progress != nil {
		progress.BredAnimals(subjects(ents), time.Now())
	}
}

func (c *client) startPlace(pos [3]float64) advancement.Place {
	return sync.OnceValues(func() (*rules.LootContext, rules.LootRand) {
		ctx := &rules.LootContext{}
		command.FillLootWorld(ctx, c, player.Position{X: pos[0], Y: pos[1], Z: pos[2]})
		return ctx, c.Random()
	})
}

func (c *client) triggerPlace(x, y, z int32, tool *protocol.ItemStack) advancement.Place {
	return sync.OnceValues(func() (*rules.LootContext, rules.LootRand) {
		ctx := &rules.LootContext{This: c.LootEntity(), BlockState: c.theWorld().BlockAt(x, y, z), HasBlock: true}
		if tool != nil {
			ctx.Tool = rules.ToolOf(*tool)
			if tool.Empty() {
				ctx.Tool.Item = registry.ItemAir.Name()
			}
		}
		command.FillLootWorld(ctx, c, player.Position{X: float64(x) + 0.5, Y: float64(y) + 0.5, Z: float64(z) + 0.5})
		return ctx, c.Random()
	})
}

func (c *client) placedBlockAdvancements(w *world.World, x, y, z int32, tool protocol.ItemStack) {
	if progress := c.advancements.Load(); progress != nil {
		progress.PlacedBlock(c.triggerPlace(x, y, z, &tool), tool, time.Now())
	}
}

func (c *client) itemUsedOnBlockAdvancements(w *world.World, x, y, z int32, tool protocol.ItemStack) {
	if progress := c.advancements.Load(); progress != nil {
		progress.ItemUsedOnBlock(c.triggerPlace(x, y, z, &tool), tool, time.Now())
	}
}

type usedStack uint8

const (
	stackInHand usedStack = iota
	stackConsumed
	stackMoved
)

func (c *client) blockUseAdvancements(hand, x, y, z int32, tool protocol.ItemStack) {
	progress := c.advancements.Load()
	if progress == nil {
		return
	}
	if c.defaultBlockUsed {
		progress.DefaultBlockUse(c.triggerPlace(x, y, z, nil), time.Now())
	}
	if c.itemUsedOn || c.blockUseConsumed {
		if c.blockUseTool == stackInHand && !tool.Empty() {
			tool = c.heldItem(hand)
		}
		if c.blockUseTool == stackConsumed || tool.Empty() {
			tool = protocol.ItemStack{}
		}
		progress.AnyBlockUse(c.triggerPlace(x, y, z, &tool), tool, time.Now())
	}
}

func (c *client) recipeUnlockedAdvancements(names []string) {
	if progress := c.advancements.Load(); progress != nil {
		for _, name := range names {
			progress.RecipeUnlocked(name, time.Now())
		}
	}
}

func (c *client) tameAnimalAdvancements(ent func() rules.LootEntity) {
	if progress := c.advancements.Load(); progress != nil {
		progress.TameAnimal(advancement.Entity{Loot: ent}, time.Now())
	}
}

func (c *client) interactedWithEntityAdvancements(e advancement.Entity, held protocol.ItemStack) {
	c.interactAwarded = true
	if progress := c.advancements.Load(); progress != nil {
		progress.InteractedWithEntity(e, held, time.Now())
	}
}

func (c *client) shearedEquipmentAdvancements(e advancement.Entity, item protocol.ItemStack) {
	if progress := c.advancements.Load(); progress != nil {
		progress.ShearedEquipment(e, item, time.Now())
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
		by.Loot = throwing.LootEntity
		throwing.pickedUpAdvancements(true, item, collector)
	} else {
		throwing = nil
		s.mobsMu.Lock()
		if m := s.dimensionOfWorld(w).mobs.byUUID[thrower]; m != nil {
			by.Loot = s.mobLoot(s.dimensionOfWorld(w).mobs.book[m])
		}
		s.mobsMu.Unlock()
	}
	if collecting != nil && by.Loot != nil {
		collecting.pickedUpAdvancements(false, item, by)
	}
}

func (c *client) pickedUpAdvancements(byEntity bool, item protocol.ItemStack, other advancement.Entity) {
	progress := c.advancements.Load()
	if progress == nil {
		return
	}
	progress.ThrownItemPickedUp(byEntity, item, other, time.Now())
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
		progress.AllayDropItemOnBlock(c.triggerPlace(ev.DropOn[0], ev.DropOn[1], ev.DropOn[2], &ev.Stack), ev.Stack, time.Now())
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
	progress.EffectsChanged(entity.LootEffects(c.player.Effects()), source, time.Now())
}

func (c *client) summonedEntityAdvancements(ent func() rules.LootEntity) {
	if progress := c.advancements.Load(); progress != nil {
		progress.SummonedEntity(advancement.Entity{Loot: ent}, time.Now())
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

func (c *client) villagerTradeAdvancements(villager func() rules.LootEntity, item protocol.ItemStack) {
	if progress := c.advancements.Load(); progress != nil {
		progress.VillagerTrade(advancement.Entity{Loot: villager}, item, time.Now())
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

func (c *client) fishingRodHookedAdvancements(rod protocol.ItemStack, entity func() rules.LootEntity, items []protocol.ItemStack) {
	if progress := c.advancements.Load(); progress != nil {
		progress.FishingRodHooked(rod, entity, items, time.Now())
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
		progress.FallAfterExplosion(impact, point(now), c.startPlace(impact), cause, time.Now())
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
	progress.Moved(advancement.TriggerFallFromHeight, start, point(now), c.startPlace(start), time.Now())
}

func (c *client) levitationStarted(started bool) {
	pos := point(c.player.Position())
	c.player.UpdateVitals(func(v *player.Vitals) {
		v.LevitationStart = nil
		if started {
			v.LevitationStart = &pos
			v.LevitationStartTick = v.AgeTicks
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
		progress.Moved(advancement.TriggerNetherTravel, *entered, point(c.player.Position()), c.startPlace(*entered), time.Now())
	}
}

func (c *client) enteredBlockAdvancements(x, y, z int32) {
	if progress := c.advancements.Load(); progress != nil {
		progress.EnterBlock(c.triggerPlace(x, y, z, nil), time.Now())
	}
}

func (ent *mobEntity) playersAboard() []*client {
	if ent.rider == nil {
		return ent.extra
	}
	return append([]*client{ent.rider}, ent.extra...)
}

// Call with no locks held.
func startedRidingAdvancements(riders []*client) {
	for _, c := range riders {
		if progress := c.advancements.Load(); progress != nil {
			progress.StartedRiding(time.Now())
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
			k.hurtEntityAdvancements(advancement.Entity{Loot: c.LootEntity, Blow: &blow})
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

func trackedLoot[E comparable, S any](s *Server, k *trackedKind[E, S], ops *entityOps, w *world.World, id int32) func() rules.LootEntity {
	var none E
	body := k.byID(s, w, id)
	if body == none {
		return nil
	}
	return func() rules.LootEntity {
		mu := k.lock(s)
		mu.Lock()
		snap := s.snapshotOf(ops, body, nil)
		mu.Unlock()
		if snap == nil {
			return rules.LootEntity{}
		}
		return command.LootEntityOf(snap)
	}
}

func (s *Server) interactTargetLoot(w *world.World, id int32) func() rules.LootEntity {
	for _, find := range []func() func() rules.LootEntity{
		func() func() rules.LootEntity { return trackedLoot(s, &boatTracker, &boatEntityOps, w, id) },
		func() func() rules.LootEntity { return trackedLoot(s, &minecartTracker, &minecartEntityOps, w, id) },
		func() func() rules.LootEntity { return trackedLoot(s, &frameTracker, &frameEntityOps, w, id) },
		func() func() rules.LootEntity { return trackedLoot(s, &knotTracker, &knotEntityOps, w, id) },
		func() func() rules.LootEntity { return trackedLoot(s, &standTracker, &armorStandEntityOps, w, id) },
		func() func() rules.LootEntity { return trackedLoot(s, &fixtureTracker, &fixtureEntityOps, w, id) },
		func() func() rules.LootEntity { return s.mobLootByEntityID(w, id) },
	} {
		if loot := find(); loot != nil {
			return loot
		}
	}
	return nil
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
		progress.TargetHit(signal, hit, time.Now())
	}
}

// Call with no locks held.
func (c *client) woreItemAdvancements(item protocol.ItemStack, durability, delta int32) {
	if progress := c.advancements.Load(); progress != nil {
		progress.ItemDurabilityChanged(item, durability, delta, time.Now())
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
		progress.Moved(advancement.TriggerRideInLava, *v.LavaRideStart, point(pos), c.startPlace(*v.LavaRideStart), time.Now())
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
		progress.UsingItem(item, time.Now())
	}
}

const lookingAtRange = 100

func (c *client) curedZombieVillagerAdvancements(zombie, villager func() rules.LootEntity) {
	if progress := c.advancements.Load(); progress != nil {
		progress.CuredZombieVillager(subjects(map[string]func() rules.LootEntity{"zombie": zombie, "villager": villager}), time.Now())
	}
}
