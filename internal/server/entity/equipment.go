package entity

import (
	"math/rand"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const (
	wornFeet  = 0
	wornLegs  = 1
	wornChest = 2
	wornHead  = 3
)

var ArmorSlotNames = [...]string{"feet", "legs", "chest", "head"}

var populationOrder = [4]int{wornHead, wornChest, wornLegs, wornFeet}

var spawnArmour = [6][4]registry.Item{
	{
		registry.ItemLeatherBoots, registry.ItemLeatherLeggings,
		registry.ItemLeatherChestplate, registry.ItemLeatherHelmet,
	},
	{
		registry.ItemCopperBoots, registry.ItemCopperLeggings,
		registry.ItemCopperChestplate, registry.ItemCopperHelmet,
	},
	{
		registry.ItemGoldenBoots, registry.ItemGoldenLeggings,
		registry.ItemGoldenChestplate, registry.ItemGoldenHelmet,
	},
	{
		registry.ItemChainmailBoots, registry.ItemChainmailLeggings,
		registry.ItemChainmailChestplate, registry.ItemChainmailHelmet,
	},
	{
		registry.ItemIronBoots, registry.ItemIronLeggings,
		registry.ItemIronChestplate, registry.ItemIronHelmet,
	},
	{
		registry.ItemDiamondBoots, registry.ItemDiamondLeggings,
		registry.ItemDiamondChestplate, registry.ItemDiamondHelmet,
	},
}

const (
	armourRollOdds = 0.15
	armourLiftOdds = 0.1087
	armourStopHard = 0.1
	armourStopOdds = 0.25
)

func (m *Mob) rollSpawnArmour(dice Dice, local rules.LocalDifficulty) {
	if dice.NextFloat() >= armourRollOdds*local.Special {
		return
	}
	tier := int(dice.NextIntN(3))
	for range 3 {
		if dice.NextFloat() < armourLiftOdds {
			tier++
		}
	}
	stop := float32(armourStopOdds)
	if local.Hard {
		stop = armourStopHard
	}
	for i, slot := range populationOrder {
		if i > 0 && dice.NextFloat() < stop {
			return
		}
		if !m.Worn[slot].Empty() {
			continue
		}
		m.SetEquipment(protocol.EquipFeet+slot, protocol.ItemStack{ItemID: int32(spawnArmour[tier][slot]), Count: 1})
	}
}

const (
	zombieToolOdds     = 0.01
	zombieToolOddsHard = 0.05
	zombieToolDie      = 6
)

func (m *Mob) rollZombieTool(dice Dice, local rules.LocalDifficulty) {
	odds := float32(zombieToolOdds)
	if local.Hard {
		odds = zombieToolOddsHard
	}
	if dice.NextFloat() >= odds {
		return
	}
	tool := int32(registry.ItemIronShovel)
	switch dice.NextIntN(zombieToolDie) {
	case 0:
		tool = int32(registry.ItemIronSword)
	case 1:
		tool = int32(registry.ItemIronSpear)
	}
	m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{ItemID: tool, Count: 1})
}

const (
	drownedArmedOdds    = 0.9
	drownedTridentShare = 10
	drownedShellOdds    = 0.03
)

func (m *Mob) populateEquipment(dice Dice, local rules.LocalDifficulty) {
	switch m.Type {
	case TypeDrowned:
		m.rollDrownedHands(dice)
	case TypeZombifiedPiglin:
		m.rollPiglinHand(dice)
	default:
		m.rollSpawnArmour(dice, local)
		m.rollZombieTool(dice, local)
	}
	m.rollSpawnEnchantments(dice, local)
}

const (
	spawnWeaponEnchantOdds = 0.25
	spawnArmourEnchantOdds = 0.5
)

func (m *Mob) rollSpawnEnchantments(dice Dice, local rules.LocalDifficulty) {
	r := diceEnchantRandom{dice}
	enchant := func(stack *protocol.ItemStack, odds float32) {
		if stack.Empty() || dice.NextFloat() >= odds*local.Special {
			return
		}
		enchantForSpawn(r, stack, local)
	}
	stack := m.MainHand
	enchant(&stack, spawnWeaponEnchantOdds)
	m.SetEquipment(protocol.EquipMainHand, stack)
	for _, slot := range [4]int{wornFeet, wornLegs, wornChest, wornHead} {
		stack = m.Worn[slot]
		enchant(&stack, spawnArmourEnchantOdds)
		m.SetEquipment(protocol.EquipFeet+slot, stack)
	}
}

type diceEnchantRandom struct{ Dice }

func (d diceEnchantRandom) NextIntBound(bound int32) int32 { return d.NextIntN(bound) }

func enchantForSpawn(r rules.EnchantRandom, stack *protocol.ItemStack, local rules.LocalDifficulty) {
	enchantByKey("minecraft:mob_spawn_equipment", r, stack, local.Special)
}

func enchantByKey(key string, r rules.EnchantRandom, stack *protocol.ItemStack, special float32) {
	if p, ok := registry.EnchantmentProviderByName(key); ok {
		rules.EnchantByProvider(p, r, stack, special)
	}
}

const (
	halloweenHeadOdds    = 0.25
	halloweenLanternOdds = 0.1
	halloweenSalt        = 0x3B7A1C95E4D2086F
)

func (m *Mob) rollHalloweenHead(dice Dice, local rules.LocalDifficulty) {
	if !local.Halloween || !m.Worn[wornHead].Empty() {
		return
	}
	if dice.NextFloat() >= halloweenHeadOdds {
		return
	}
	item := int32(registry.ItemCarvedPumpkin)
	if dice.NextFloat() < halloweenLanternOdds {
		item = int32(registry.ItemJackOLantern)
	}
	m.SetEquipment(protocol.EquipFeet+wornHead, protocol.ItemStack{ItemID: item, Count: 1})
	m.DropChances[2+wornHead] = 0
}

const equipmentSalt = 0x1D8E4C6A2F09B7C3

func (m *Mob) equipmentDice() Dice { return GoDice{m.equipmentRand()} }

func (m *Mob) equipmentRand() *rand.Rand {
	return NewDice(m.lootSeed ^ equipmentSalt)
}

func (m *Mob) halloweenDice() Dice {
	return GoDice{NewDice(m.lootSeed ^ halloweenSalt)}
}

func (m *Mob) rollDrownedHands(dice Dice) {
	if float64(dice.NextFloat()) > drownedArmedOdds {
		if dice.NextIntN(16) < drownedTridentShare {
			m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{ItemID: int32(registry.ItemTrident), Count: 1})
		} else {
			m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{ItemID: int32(registry.ItemFishingRod), Count: 1})
		}
	}
}

type LootItem struct {
	X, Y, Z float64
	Stack   protocol.ItemStack
}

type LootTake struct {
	Mob    *Mob
	Item   int
	Slot   string
	Count  int32
	Banner bool
}

const lootReach = 1

func lootPickupBox(m *Mob) AABB {
	box := m.mobBox()
	if m.Type == TypeAllay {
		return box.Inflate(lootReach)
	}
	box.minX -= lootReach
	box.maxX += lootReach
	box.minZ -= lootReach
	box.maxZ += lootReach
	return box
}

func (loot *LootItem) box() AABB {
	return AABB{
		loot.X - halfSize, loot.Y - halfSize, loot.Z - halfSize,
		loot.X + halfSize, loot.Y + halfSize, loot.Z + halfSize,
	}
}

func lootWithinReach(box AABB, loot *LootItem) bool {
	return box.Crosses(loot.box())
}

func (m *Mob) lootPickupEligible() bool {
	return m.LootPickupEnabled() && m.Alive() &&
		(m.Type != TypeSulfurCube || !m.IsBaby() && !m.NoAI && m.sulfur.pickupTimer <= 0)
}

func (mobs Mobs) PrepareLootGrid(items []LootItem, grid *BoxGrid, mobGriefing bool) *BoxGrid {
	return mobs.lootGrid(items, grid, true, mobGriefing)
}

func (mobs Mobs) lootGrid(items []LootItem, grid *BoxGrid, sense, pickUp bool) *BoxGrid {
	const minPickers, minItems = 8, 32
	if len(mobs) < minPickers || len(items) < minItems {
		return nil
	}
	eligible := 0
	for _, m := range mobs {
		if pickUp && m.lootPickupEligible() || sense && m.wantedItemScanDue(pickUp) {
			eligible++
			if eligible == minPickers {
				break
			}
		}
	}
	if eligible < minPickers {
		return nil
	}
	grid.Reset()
	for i := range items {
		if loot := &items[i]; !loot.Stack.Empty() {
			grid.Add(int32(i), loot.box())
		}
	}
	return grid
}

func (mobs Mobs) TakeLoot(items []LootItem) []LootTake {
	var grid BoxGrid
	return mobs.TakeLootWithGrid(items, &grid)
}

func (mobs Mobs) TakeLootWithGrid(items []LootItem, grid *BoxGrid) []LootTake {
	return mobs.TakeLootWithPreparedGrid(items, mobs.lootGrid(items, grid, false, true))
}

func (mobs Mobs) TakeLootWithPreparedGrid(items []LootItem, grid *BoxGrid) []LootTake {
	var takes []LootTake
	for _, m := range mobs {
		if !m.lootPickupEligible() {
			continue
		}
		box := lootPickupBox(m)
		staged := stagedSlots{main: m.MainHand, off: m.OffHand, worn: m.Worn}
		swallowed := false
		take := func(i int) {
			loot := &items[i]
			if swallowed || loot.Stack.Empty() || !lootWithinReach(box, loot) {
				return
			}
			if m.Type == TypeSulfurCube {
				if registry.Item(loot.Stack.ItemID).InTag(registry.ItemTagIDSulfurCubeSwallowable) {
					takes = append(takes, LootTake{Mob: m, Item: i, Slot: "body", Count: 1})
					swallowed = true
				}
				return
			}
			if slot, count, ok := staged.take(m, loot.Stack); ok {
				takes = append(takes, LootTake{Mob: m, Item: i, Slot: slot, Count: count})
			}
		}
		if grid != nil {
			grid.Query(box, func(i int32) { take(int(i)) })
			continue
		}
		for i := range items {
			take(i)
			if swallowed {
				break
			}
		}
	}
	return takes
}

var LootSlotNames = [6]string{"mainhand", "offhand", "feet", "legs", "chest", "head"}

const GuaranteedDropChance = 2

const guaranteedDropChance = GuaranteedDropChance

func lootSlotIndex(slot string) int {
	for i, name := range LootSlotNames {
		if name == slot {
			return i
		}
	}
	return -1
}

func (m *Mob) slotStack(i int) protocol.ItemStack {
	switch i {
	case 0:
		return m.MainHand
	case 1:
		return m.OffHand
	}
	return m.Worn[i-2]
}

func (m *Mob) LootSlotStack(slot string) (stack protocol.ItemStack, ok bool) {
	i := lootSlotIndex(slot)
	if i < 0 {
		return protocol.ItemStack{}, false
	}
	return m.slotStack(i), true
}

func (m *Mob) EquipmentRevision() uint64 { return m.equipmentRevision }

func (m *Mob) EquipmentSlot(slot int) protocol.ItemStack {
	switch slot {
	case protocol.EquipBody:
		return m.Body
	case protocol.EquipSaddle:
		return m.SaddleSlot()
	default:
		return m.slotStack(slot)
	}
}

func (m *Mob) SetEquipment(slot int, stack protocol.ItemStack) {
	switch slot {
	case protocol.EquipMainHand:
		m.MainHand = stack
	case protocol.EquipOffHand:
		m.OffHand = stack
	case protocol.EquipBody:
		m.Body = stack
	case protocol.EquipSaddle:
		if m.Type == TypeCopperGolem {
			m.Antenna = stack
		} else {
			m.Horse.Saddle = stack
		}
	default:
		m.Worn[slot-protocol.EquipFeet] = stack
	}
	m.equipmentRevision++
}

func (m *Mob) setSlotStack(i int, stack protocol.ItemStack) { m.SetEquipment(i, stack) }

func (m *Mob) dropChance(i int) float32 {
	return m.DropChances[i]
}

func (m *Mob) TookLoot(take LootTake, stack protocol.ItemStack) protocol.ItemStack {
	if !m.Alive() {
		return protocol.ItemStack{}
	}
	if m.Type == TypeFox {
		m.Fox.TicksSinceEaten = 0
	}
	if m.Type == TypeAllay {
		m.barter.hasWanted = false
	}
	if m.Type == TypeSulfurCube && take.Slot == "body" {
		_, _ = m.AbsorbSulfurBlock(stack)
		return protocol.ItemStack{}
	}
	if take.Slot == "eat" {
		m.barter.ate = piglinEatCooldown
		return protocol.ItemStack{}
	}
	if take.Slot == "inventory" {
		stack.Count = take.Count
		return m.addToInventory(stack)
	}
	i := lootSlotIndex(take.Slot)
	if i < 0 {
		return protocol.ItemStack{}
	}
	if m.isPiglin() && take.Slot == "offhand" && isLoved(stack) {
		m.barter.admiring = piglinAdmireTicks
	}
	keepsPersistence := m.isPiglin() && stack.ItemID == int32(registry.ItemGoldIngot)
	if keepsPersistence || m.Type == TypeDolphin || m.Type == TypePanda || take.Banner {
		defer func(persistent bool) { m.Persistence = persistent }(m.Persistence)
	}
	var dropped protocol.ItemStack
	if current := m.slotStack(i); !current.Empty() {
		if m.Type == TypeFox {
			dropped = current
		} else if roll := m.Rand.Float32() - 0.1; max(roll, 0) < m.dropChance(i) {
			dropped = current
		}
	}
	equipped := stack
	equipped.Count = take.Count
	m.setSlotStack(i, equipped)
	m.DropChances[i] = guaranteedDropChance
	m.Persistence = true
	return dropped
}

type stagedSlots struct {
	main, off protocol.ItemStack
	worn      [4]protocol.ItemStack
}

func (s *stagedSlots) currentOf(slot string) protocol.ItemStack {
	switch slot {
	case "mainhand":
		return s.main
	case "offhand":
		return s.off
	}
	for i, name := range ArmorSlotNames {
		if name == slot {
			return s.worn[i]
		}
	}
	return protocol.ItemStack{}
}

func (s *stagedSlots) set(slot string, stack protocol.ItemStack) {
	switch slot {
	case "mainhand":
		s.main = stack
	case "offhand":
		s.off = stack
	default:
		for i, name := range ArmorSlotNames {
			if name == slot {
				s.worn[i] = stack
			}
		}
	}
}

func (s *stagedSlots) take(m *Mob, stack protocol.ItemStack) (slot string, count int32, ok bool) {
	if m.Type == TypePillager && !registry.IsBannerItem(stack.ItemID) {
		return "", 0, false
	}
	if m.Type == TypeDolphin {
		if !s.main.Empty() {
			return "", 0, false
		}
		s.main = stack
		return "mainhand", stack.Count, true
	}
	if m.Type == TypeFox {
		return s.takeFox(m, stack)
	}
	if m.Type == TypePanda {
		return s.takePanda(stack)
	}
	if m.isPiglin() {
		return s.takePiglin(m, stack)
	}
	if m.Type == TypeVillager {
		return s.takeVillager(m, stack)
	}
	if m.Type == TypeAllay {
		return s.takeAllay(m, stack)
	}
	if !m.wantsToPickUp(stack) {
		return "", 0, false
	}
	slot = lootSlotOf(stack)
	if !equippableInMobSlot(stack, slot) {
		return "", 0, false
	}
	current := s.currentOf(slot)
	replace := replaceLoot(m, stack, current, slot)
	if isArmourSlot(slot) && !replace {
		slot = "mainhand"
		current = s.currentOf(slot)
		replace = current.Empty()
	}
	if !replace {
		return "", 0, false
	}
	count = stack.Count
	if isArmourSlot(slot) {
		count = 1
	}
	equipped := stack
	equipped.Count = count
	s.set(slot, equipped)
	return slot, count, true
}

func lootSlotOf(stack protocol.ItemStack) string {
	item, ok := registry.StackEquippable(stack)
	if !ok {
		return "mainhand"
	}
	return item.Slot
}

func equippableInMobSlot(stack protocol.ItemStack, slot string) bool {
	item, ok := registry.StackEquippable(stack)
	if !ok {
		return slot == "mainhand"
	}
	return slot == item.Slot && lootSlotIndex(slot) >= 0
}

func isArmourSlot(slot string) bool {
	for _, name := range ArmorSlotNames {
		if name == slot {
			return true
		}
	}
	return false
}

func replaceLoot(m *Mob, found, current protocol.ItemStack, slot string) bool {
	if current.Empty() {
		return true
	}
	if m.isPiglin() {
		if player.HasBindingCurse(current) {
			return false
		}
		if wanted := m.piglinWants(found); wanted != m.piglinWants(current) {
			return wanted
		}
	}
	if m.Type == TypeDrowned && current.ItemID == int32(registry.ItemNautilusShell) {
		return false
	}
	if isArmourSlot(slot) {
		if player.HasBindingCurse(current) {
			return false
		}
		if better := attributeBattle(found, current, registry.AttributeArmor, slot); better != 0 {
			return better > 0
		}
		if better := attributeBattle(found, current, registry.AttributeArmorToughness, slot); better != 0 {
			return better > 0
		}
		return replaceEqualLoot(found, current)
	}
	if slot != "mainhand" {
		return false
	}
	if tag := m.preferredWeaponTag(); tag != "" {
		oldPreferred := registry.Item(current.ItemID).InTag(registry.ItemTagOf(tag))
		if oldPreferred != registry.Item(found.ItemID).InTag(registry.ItemTagOf(tag)) {
			return !oldPreferred
		}
	}
	if better := attributeBattle(found, current, registry.AttributeAttackDamage, slot); better != 0 {
		return better > 0
	}
	return replaceEqualLoot(found, current)
}

func attributeBattle(found, current protocol.ItemStack, attribute registry.AttributeID, slot string) float64 {
	return rules.ApproximateAttributeWith(found, attribute, slot, 0) -
		rules.ApproximateAttributeWith(current, attribute, slot, 0)
}

func replaceEqualLoot(found, current protocol.ItemStack) bool {
	if len(found.Enchantments) != len(current.Enchantments) {
		return len(found.Enchantments) > len(current.Enchantments)
	}
	if found.Damage != current.Damage {
		return found.Damage < current.Damage
	}
	return found.CustomName != nil && current.CustomName == nil
}

func (m *Mob) preferredWeaponTag() string {
	if m.is(TypeSkeleton) && m.Type != TypeWitherSkeleton {
		return "minecraft:skeleton_preferred_weapons"
	}
	if m.Type == TypeDrowned {
		return "minecraft:drowned_preferred_weapons"
	}
	if m.Type == TypePiglin && !m.IsBaby() {
		return "minecraft:piglin_preferred_weapons"
	}
	return ""
}

func (m *Mob) piglinWants(stack protocol.ItemStack) bool {
	tag := m.preferredWeaponTag()
	return isLoved(stack) || tag != "" && registry.Item(stack.ItemID).InTag(registry.ItemTagOf(tag))
}

func (m *Mob) wantsToPickUp(stack protocol.ItemStack) bool {
	if m.Type == TypeWitherSkeleton && registry.Item(stack.ItemID).InTag(registry.ItemTagIDWitherSkeletonDislikedWeapons) {
		return false
	}
	if m.is(TypeZombie) {
		if stack.ItemID == int32(registry.ItemGlowInkSac) {
			return false
		}
		if m.IsBaby() && m.RidesVehicle && registry.Item(stack.ItemID).InTag(registry.ItemTagIDEggs) {
			return false
		}
	}
	if (m.is(TypeSkeleton) || m.Type == TypeDrowned) && registry.Item(stack.ItemID).InTag(registry.ItemTagIDSpears) {
		return false
	}
	return true
}

func (m *Mob) EquipRolled(stacks []protocol.ItemStack, chances map[string]float32) {
	var taken []string
	for _, stack := range stacks {
		if stack.Empty() {
			continue
		}
		slot := "mainhand"
		if eq, ok := registry.StackEquippable(stack); ok {
			slot = eq.Slot
		}
		if slices.Contains(taken, slot) {
			continue
		}
		taken = append(taken, slot)
		i := lootSlotIndex(slot)
		if i < 0 {
			continue
		}
		m.setSlotStack(i, stack)
		if chance, ok := chances[slot]; ok {
			m.DropChances[i] = chance
		}
	}
}

func (m *Mob) CanUseSlot(slot string) bool {
	grown := m.Alive() && !m.IsBaby()
	switch {
	case m.Type == TypeHorse || IsUndeadHorse(m.Type) || IsLlama(m.Type):
		return true
	case IsNautilus(m.Type):
		return slot != "saddle" && slot != "body" || m.NautilusCanEquip()
	case slot == "saddle" && IsEquine(m.Type):
		return grown && (m.Horse.Tame || IsCamel(m.Type))
	case slot == "saddle" && (m.Type == TypePig || m.IsStrider()):
		return grown
	case slot == "body" && (m.Type == TypeHappyGhast || m.Type == TypeSulfurCube):
		return grown
	}
	return true
}

func (m *Mob) TakesInSlot(slot string, stack protocol.ItemStack) bool {
	if stack.Empty() {
		return true
	}
	if m.Type == TypeSulfurCube && registry.Item(stack.ItemID).InTag(registry.ItemTagIDSulfurCubeSwallowable) {
		return slot == "body"
	}
	item, ok := registry.StackEquippable(stack)
	return ok && item.Slot == slot && m.CanUseSlot(slot)
}
