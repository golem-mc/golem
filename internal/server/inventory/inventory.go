package inventory

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

type Kind int8

const (
	KindPlayer Kind = iota
	KindChest
	KindCrafting
	KindFurnace
	KindBlastFurnace
	KindSmoker
	KindBrewingStand
	KindCrafter
	KindEnchant
	KindBarrel
	KindShulker
	KindEnderChest
	KindDispenser
	KindDropper
	KindHopper
	KindAnvil
	KindDoubleChest
	KindJukebox
	KindStonecutter
	KindSmithing
	KindGrindstone
	KindBeacon
	KindDecoratedPot
	KindShelf
	KindChiseledBookshelf
	KindComposterInput
	KindComposterOutput
	KindComposterFull
	KindCartography
	KindMerchant
	KindLectern
	KindHorse
	KindLoom
	KindMenu
)

func (k Kind) Cooking() bool {
	return k == KindFurnace || k == KindBlastFurnace || k == KindSmoker
}

func (k Kind) EntitySlots() bool {
	switch k {
	case KindChest, KindDoubleChest, KindFurnace, KindBlastFurnace, KindSmoker,
		KindBrewingStand, KindCrafter, KindBarrel, KindShulker,
		KindDispenser, KindDropper, KindHopper, KindLectern:
		return true
	}
	return false
}

func (k Kind) HasLid() bool {
	switch k {
	case KindChest, KindDoubleChest, KindBarrel, KindEnderChest, KindShulker:
		return true
	}
	return false
}

type Layout struct {
	Menu    int32
	InvBase int32
	Title   string
}

var layouts = map[Kind]Layout{
	KindPlayer:       {InvBase: player.MainSlot},
	KindCrafting:     {Menu: protocol.MenuCrafting, InvBase: 10, Title: "container.crafting"},
	KindChest:        {Menu: protocol.MenuGeneric9x3, InvBase: 27, Title: "container.chest"},
	KindDoubleChest:  {Menu: protocol.MenuGeneric9x6, InvBase: 54, Title: "container.chestDouble"},
	KindFurnace:      {Menu: protocol.MenuFurnace, InvBase: 3, Title: "container.furnace"},
	KindBlastFurnace: {Menu: protocol.MenuBlastFurnace, InvBase: 3, Title: "container.blast_furnace"},
	KindSmoker:       {Menu: protocol.MenuSmoker, InvBase: 3, Title: "container.smoker"},
	KindBrewingStand: {Menu: protocol.MenuBrewingStand, InvBase: 5, Title: "container.brewing"},
	KindCrafter:      {Menu: protocol.MenuCrafter, InvBase: 9, Title: "container.crafter"},
	KindEnchant:      {Menu: protocol.MenuEnchantment, InvBase: 2, Title: "container.enchant"},
	KindBarrel:       {Menu: protocol.MenuGeneric9x3, InvBase: 27, Title: "container.barrel"},
	KindShulker:      {Menu: protocol.MenuShulkerBox, InvBase: 27, Title: "container.shulkerBox"},
	KindEnderChest:   {Menu: protocol.MenuGeneric9x3, InvBase: 27, Title: "container.enderchest"},
	KindDispenser:    {Menu: protocol.MenuGeneric3x3, InvBase: 9, Title: "container.dispenser"},
	KindDropper:      {Menu: protocol.MenuGeneric3x3, InvBase: 9, Title: "container.dropper"},
	KindHopper:       {Menu: protocol.MenuHopper, InvBase: 5, Title: "container.hopper"},
	KindAnvil:        {Menu: protocol.MenuAnvil, InvBase: 3, Title: "container.repair"},
	KindStonecutter:  {Menu: protocol.MenuStonecutter, InvBase: 2, Title: "container.stonecutter"},
	KindSmithing:     {Menu: protocol.MenuSmithing, InvBase: 4, Title: "container.upgrade"},
	KindGrindstone:   {Menu: protocol.MenuGrindstone, InvBase: 3, Title: "container.grindstone_title"},
	KindBeacon:       {Menu: protocol.MenuBeacon, InvBase: 1, Title: "container.beacon"},
	KindCartography:  {Menu: protocol.MenuCartography, InvBase: 3, Title: "container.cartography_table"},
	KindMerchant:     {Menu: protocol.MenuMerchant, InvBase: 3, Title: "entity.minecraft.villager"},
	KindLectern:      {Menu: protocol.MenuLectern, InvBase: 1, Title: "container.lectern"},
	KindLoom:         {Menu: protocol.MenuLoom, InvBase: 4, Title: "container.loom"},
	KindHorse:        {InvBase: HorseBaseSlots},
	KindMenu:         {Title: "container.chest"},
}

func (k Kind) Layout() Layout { return layouts[k] }

const (
	playerCraftingResult = 0
	playerCraftingGrid   = 1
	playerGridSlots      = 4
	playerGridWidth      = 2

	craftingTableResult = 0
	craftingTableGrid   = 1

	CraftingGridCells = 9

	craftingGridWidth = 3

	furnaceResultSlot = 2

	brewingBottleSlots = 3

	AnvilResultSlot = 2

	StonecutterResultSlot = 1

	SmithingResultSlot = 3

	GrindstoneResultSlot = 2

	CartographyResultSlot = 2

	LoomResultSlot = 3

	MerchantResultSlot = 2
)

const (
	HorseSaddleSlot = 0
	HorseArmorSlot  = 1
	HorseBaseSlots  = 2

	HorseChestRows = 3
)

type Fitter interface {
	Fits(slot int, stack protocol.ItemStack) bool
}

type Container interface {
	Slot(slot int) protocol.ItemStack

	Put(slot int, stack protocol.ItemStack)
}

type View struct {
	Kind Kind
	ID   int32

	Grid []protocol.ItemStack

	Menu []protocol.ItemStack

	Entity Container

	Columns int32

	Rows int32

	AnvilName string

	StonecutterRecipe string

	Offers []Offer
	Hint   int32

	Loom *Window
}

var HorseSlotNames = [...]string{HorseSaddleSlot: "saddle", HorseArmorSlot: "body"}

func (v View) InvBase() int32 {
	if v.Kind == KindMenu {
		return 9 * v.Rows
	}
	if v.Kind == KindHorse {
		return HorseBaseSlots + HorseChestRows*v.Columns
	}
	return v.Kind.Layout().InvBase
}

func (v View) Slots() int32 {
	if v.Kind == KindPlayer {
		return player.OffHandSlot + 1
	}
	if v.Kind == KindLectern {
		return 1
	}
	if v.Kind == KindCrafter {
		return v.InvBase() + player.MainInvSlots + 1
	}
	return v.InvBase() + player.MainInvSlots
}

func (v View) windowSlotOfInv(invSlot int) (int32, bool) {
	switch {
	case v.Kind == KindLectern:
		return 0, false
	case invSlot >= player.MainSlot && invSlot < player.MainSlot+player.MainInvSlots:
		return v.InvBase() + int32(invSlot-player.MainSlot), true
	case v.Kind == KindPlayer:
		return int32(invSlot), true
	}
	return 0, false
}

type slotLoc int8

const (
	slotAbsent slotLoc = iota
	slotResult
	slotInv
	slotGrid
	slotMenu
	slotAnvilResult
	slotStonecutterResult
	slotSmithingResult
	slotGrindstoneResult
	slotCartographyResult
	slotLoomResult
	slotMerchantResult
	slotEntity
)

func (v View) resolve(slot int32) (slotLoc, int) {
	invBase := v.InvBase()
	switch {
	case slot < 0 || slot >= v.Slots():
		return slotAbsent, 0

	case slot >= invBase:
		if slot < invBase+player.MainInvSlots {
			return slotInv, player.MainSlot + int(slot-invBase)
		}
		if v.Kind == KindPlayer && slot == player.OffHandSlot {
			return slotInv, player.OffHandSlot
		}
		if v.Kind == KindCrafter && slot == invBase+player.MainInvSlots {
			return slotResult, 0
		}
		return slotAbsent, 0
	}

	switch v.Kind {
	case KindPlayer:
		switch {
		case slot == playerCraftingResult:
			return slotResult, 0
		case slot < player.ArmorSlot+player.ArmorSlots:
			return slotInv, int(slot)
		}
		return slotAbsent, 0

	case KindCrafting:
		if slot == craftingTableResult {
			return slotResult, 0
		}
		return slotGrid, int(slot - craftingTableGrid)

	case KindEnchant:
		return slotMenu, int(slot)

	case KindBeacon:
		return slotMenu, int(slot)

	case KindAnvil:
		if slot == AnvilResultSlot {
			return slotAnvilResult, 0
		}
		return slotMenu, int(slot)

	case KindStonecutter:
		if slot == StonecutterResultSlot {
			return slotStonecutterResult, 0
		}
		return slotMenu, int(slot)

	case KindSmithing:
		if slot == SmithingResultSlot {
			return slotSmithingResult, 0
		}
		return slotMenu, int(slot)

	case KindGrindstone:
		if slot == GrindstoneResultSlot {
			return slotGrindstoneResult, 0
		}
		return slotMenu, int(slot)

	case KindCartography:
		if slot == CartographyResultSlot {
			return slotCartographyResult, 0
		}
		return slotMenu, int(slot)

	case KindLoom:
		if slot == LoomResultSlot {
			return slotLoomResult, 0
		}
		return slotMenu, int(slot)

	case KindHorse:
		return slotEntity, int(slot)

	case KindMerchant:
		if slot == MerchantResultSlot {
			return slotMerchantResult, 0
		}
		return slotMenu, int(slot)

	case KindCrafter:
		return slotGrid, int(slot)

	case KindChest, KindFurnace, KindBlastFurnace, KindSmoker, KindBrewingStand,
		KindBarrel, KindShulker, KindEnderChest, KindDispenser, KindDropper,
		KindHopper, KindDoubleChest, KindMenu:
		return slotEntity, int(slot)
	}
	return slotAbsent, 0
}

func (v View) isResult(slot int32) bool {
	loc, _ := v.resolve(slot)
	return loc == slotResult
}

func (v View) resultSlotAt(slot int32) *resultSlot {
	loc, _ := v.resolve(slot)
	switch loc {
	case slotAnvilResult:
		return &anvilResultSlot
	case slotStonecutterResult:
		return &stonecutterResultSlot
	case slotSmithingResult:
		return &smithingResultSlot
	case slotGrindstoneResult:
		return &grindstoneResultSlot
	case slotCartographyResult:
		return &cartographyResultSlot
	case slotLoomResult:
		return &loomResultSlot
	case slotMerchantResult:
		return &merchantResultSlot
	}
	return nil
}

func (v View) isAnvilResult(slot int32) bool {
	loc, _ := v.resolve(slot)
	return loc == slotAnvilResult
}

func (v View) isStonecutterResult(slot int32) bool {
	loc, _ := v.resolve(slot)
	return loc == slotStonecutterResult
}

func (v View) isSmithingResult(slot int32) bool {
	loc, _ := v.resolve(slot)
	return loc == slotSmithingResult
}

func (v View) isGrindstoneResult(slot int32) bool {
	loc, _ := v.resolve(slot)
	return loc == slotGrindstoneResult
}

func (v View) isCartographyResult(slot int32) bool {
	loc, _ := v.resolve(slot)
	return loc == slotCartographyResult
}

func (v View) isLoomResult(slot int32) bool {
	loc, _ := v.resolve(slot)
	return loc == slotLoomResult
}

func (v View) isMerchantResult(slot int32) bool {
	loc, _ := v.resolve(slot)
	return loc == slotMerchantResult
}

func (v View) addresses(slot int32) bool {
	loc, _ := v.resolve(slot)
	return loc != slotAbsent
}

func armorFits(invSlot int, stack protocol.ItemStack) bool {
	item, ok := registry.StackEquippable(stack)
	if !ok || !item.AllowsEntity("minecraft:player") {
		return false
	}
	worn, ok := player.EquipmentSlotOf(item.Slot)
	return ok && worn == invSlot
}

func armorSlotFor(stack protocol.ItemStack) (int32, bool) {
	item, ok := registry.StackEquippable(stack)
	if !ok {
		return 0, false
	}
	worn, ok := player.EquipmentSlotOf(item.Slot)
	return int32(worn), ok
}

func (v View) gridOf(inv *player.Inventory) (cells []protocol.ItemStack, width int32, ok bool) {
	switch v.Kind {
	case KindPlayer:
		return inv.Slots[playerCraftingGrid : playerCraftingGrid+playerGridSlots], playerGridWidth, true
	case KindCrafting:
		return v.Grid, craftingGridWidth, true
	case KindCrafter:
		return v.Grid, craftingGridWidth, true
	}
	return nil, 0, false
}

func (v View) Stack(inv *player.Inventory, slot int32) protocol.ItemStack {
	loc, index := v.resolve(slot)
	switch loc {
	case slotInv:
		return inv.Slots[index]
	case slotGrid:
		return v.Grid[index]
	case slotMenu:
		return v.Menu[index]
	case slotEntity:
		if v.Entity != nil {
			return v.Entity.Slot(index)
		}
	case slotResult:
		return craftResultOf(v, inv)
	case slotAnvilResult:
		return v.Menu[AnvilResultSlot]
	case slotStonecutterResult:
		return v.Menu[StonecutterResultSlot]
	case slotSmithingResult:
		return v.Menu[SmithingResultSlot]
	case slotGrindstoneResult:
		return v.Menu[GrindstoneResultSlot]
	case slotCartographyResult:
		return v.Menu[CartographyResultSlot]
	case slotLoomResult:
		return v.Menu[LoomResultSlot]
	case slotMerchantResult:
		return v.Menu[MerchantResultSlot]
	case slotAbsent:
		if v.Kind == KindLectern && slot == 0 && len(v.Menu) > 0 {
			return v.Menu[0]
		}
	}
	return protocol.ItemStack{}
}

func (v View) placeable(slot int32, stack protocol.ItemStack) bool {
	if stack.Empty() {
		return true
	}
	switch v.Kind {
	case KindPlayer:
		loc, index := v.resolve(slot)
		if loc != slotInv {
			return false
		}
		if index >= player.ArmorSlot && index < player.ArmorSlot+player.ArmorSlots {
			return armorFits(index, stack)
		}
		return true
	case KindFurnace, KindBlastFurnace, KindSmoker:
		loc, index := v.resolve(slot)
		if loc != slotEntity {
			return true
		}
		switch index {
		case 0:
			return true
		case 1:
			return IsCookingFuel(stack) || isEmptyBucket(stack)
		}
		return false
	case KindMenu:
		return !v.slotDisabled(slot)
	case KindCrafting:
		loc, _ := v.resolve(slot)
		return loc != slotResult
	case KindCrafter:
		loc, _ := v.resolve(slot)
		return loc != slotResult && !v.slotDisabled(slot)
	case KindBrewingStand:
		loc, index := v.resolve(slot)
		if loc != slotEntity {
			return true
		}
		switch index {
		case 0, 1, 2:
			return isPotionBottle(stack)
		case 3:
			return isBrewingIngredient(registry.Item(stack.ItemID))
		case 4:
			return IsBrewingFuel(stack)
		}
		return false
	case KindShulker:
		loc, _ := v.resolve(slot)
		if loc != slotEntity {
			return true
		}
		return !isShulkerBoxItem(stack)
	case KindEnchant:
		loc, index := v.resolve(slot)
		if loc != slotMenu {
			return true
		}
		if index == 0 {
			return true
		}
		return isLapis(stack)
	case KindAnvil:
		loc, _ := v.resolve(slot)
		return loc != slotAnvilResult
	case KindStonecutter:
		loc, _ := v.resolve(slot)
		return loc != slotStonecutterResult
	case KindSmithing:
		loc, index := v.resolve(slot)
		if loc == slotSmithingResult {
			return false
		}
		if loc != slotMenu {
			return true
		}
		switch index {
		case 0:
			return registry.ItemInPropertySet(smithingTemplateSet, stack.ItemID)
		case 1:
			return registry.ItemInPropertySet(smithingBaseSet, stack.ItemID)
		case 2:
			return registry.ItemInPropertySet(smithingAdditionSet, stack.ItemID)
		}
		return false
	case KindGrindstone:
		loc, _ := v.resolve(slot)
		if loc == slotGrindstoneResult {
			return false
		}
		if loc != slotMenu {
			return true
		}
		return grindable(stack)
	case KindCartography:
		loc, index := v.resolve(slot)
		if loc == slotCartographyResult {
			return false
		}
		if loc != slotMenu {
			return true
		}
		if index == 0 {
			return isCartographyMap(stack)
		}
		return isCartographyAddition(stack)
	case KindLoom:
		loc, index := v.resolve(slot)
		if loc == slotLoomResult {
			return false
		}
		if loc != slotMenu {
			return true
		}
		switch index {
		case 0:
			return isLoomBanner(stack)
		case 1:
			return isLoomDye(stack)
		}
		return isLoomPatternItem(stack)
	case KindHorse:
		if loc, index := v.resolve(slot); loc == slotEntity && index < HorseBaseSlots {
			fits, ok := v.Entity.(Fitter)
			return equippableSlot(stack) == HorseSlotNames[index] && (!ok || fits.Fits(index, stack))
		}
		return true

	case KindMerchant:
		loc, _ := v.resolve(slot)
		return loc != slotMerchantResult
	case KindBeacon:
		loc, _ := v.resolve(slot)
		return loc != slotMenu || isBeaconPayment(stack)
	}
	return true
}

func (v View) slotLimit(slot int32, stack protocol.ItemStack) int32 {
	switch v.Kind {
	case KindPlayer:
		if loc, index := v.resolve(slot); loc == slotInv &&
			index >= player.ArmorSlot && index < player.ArmorSlot+player.ArmorSlots {
			return 1
		}
	case KindEnchant:
		if loc, index := v.resolve(slot); loc == slotMenu && index == 0 {
			return 1
		}
	case KindHorse:
		if loc, index := v.resolve(slot); loc == slotEntity && index < HorseBaseSlots {
			return 1
		}
	case KindBeacon:
		if loc, _ := v.resolve(slot); loc == slotMenu {
			return 1
		}
	case KindFurnace, KindBlastFurnace, KindSmoker:
		if loc, index := v.resolve(slot); loc == slotEntity && index == 1 && isEmptyBucket(stack) {
			return 1
		}
	case KindBrewingStand:
		if loc, index := v.resolve(slot); loc == slotEntity && index <= 2 {
			return 1
		}
	}
	return stackMax(stack)
}

func (v View) slotDisabled(slot int32) bool {
	d, ok := v.Entity.(disabledContainer)
	if !ok {
		return false
	}
	loc, index := v.resolve(slot)
	return loc == slotEntity && d.SlotDisabled(index)
}

type disabledContainer interface {
	SlotDisabled(slot int) bool
}

func isEmptyBucket(stack protocol.ItemStack) bool {
	return registry.Item(stack.ItemID) == registry.ItemBucket
}

func isLapis(stack protocol.ItemStack) bool {
	return registry.Item(stack.ItemID) == registry.ItemLapisLazuli
}

func equippableSlot(stack protocol.ItemStack) string {
	item, _ := registry.StackEquippable(stack)
	return item.Slot
}

func isBeaconPayment(stack protocol.ItemStack) bool {
	return registry.Item(stack.ItemID).InTag(registry.ItemTagIDBeaconPaymentItems)
}

const (
	smithingTemplateSet = "minecraft:smithing_template"
	smithingBaseSet     = "minecraft:smithing_base"
	smithingAdditionSet = "minecraft:smithing_addition"
)

func isShulkerBoxItem(stack protocol.ItemStack) bool {
	return registry.Item(stack.ItemID).IsShulkerBox()
}

func (v View) GridOf(inv *player.Inventory) (cells []protocol.ItemStack, width int32, ok bool) {
	return v.gridOf(inv)
}
