package world

import (
	"github.com/golem-mc/golem/internal/server/commandblock"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func IsCooking(kind BlockEntityKind) bool {
	return kind == KindFurnace || kind == KindBlastFurnace || kind == KindSmoker
}

const furnaceBurnTimeVersion = 4181

func fixFurnaceBurnTime(entry nbt.CompoundTag) {
	id, _ := nbt.Get[nbt.String](entry.Entries(), "id")
	if k, _ := BlockEntityKindByName(string(id)); !IsCooking(k) {
		return
	}
	renameBlockEntityField(entry, "CookTime", "cooking_time_spent")
	renameBlockEntityField(entry, "CookTimeTotal", "cooking_total_time")
	renameBlockEntityField(entry, "BurnTime", "lit_time_remaining")
	if remaining, ok := entry.Entries()["lit_time_remaining"]; ok {
		entry.Set("lit_total_time", remaining)
	}
}

func unfixFurnaceBurnTime(entry nbt.CompoundTag) {
	id, _ := nbt.Get[nbt.String](entry.Entries(), "id")
	if k, _ := BlockEntityKindByName(string(id)); !IsCooking(k) {
		return
	}
	renameBlockEntityField(entry, "cooking_time_spent", "CookTime")
	renameBlockEntityField(entry, "cooking_total_time", "CookTimeTotal")
	renameBlockEntityField(entry, "lit_time_remaining", "BurnTime")
	entry.Delete("lit_total_time")
}

func renameBlockEntityField(entry nbt.CompoundTag, from, to string) {
	if value, ok := entry.Entries()[from]; ok {
		entry.Delete(from)
		entry.Set(to, value)
	}
}

func ContainerSize(kind BlockEntityKind) int { return int(containerSize[kind]) }

func slotCount(kind BlockEntityKind) int {
	switch kind {
	case KindLectern:
		return 1
	case KindCampfire:
		return CampfireSlots
	}
	return int(containerSize[kind])
}

var containerSize = [len(kindNames)]uint8{
	KindChest:                 27,
	KindTrappedChest:          27,
	KindFurnace:               3,
	KindBlastFurnace:          3,
	KindSmoker:                3,
	KindBrewingStand:          5,
	KindCrafter:               9,
	KindBarrel:                27,
	KindShulkerBox:            27,
	KindEnderChest:            0,
	KindBell:                  0,
	KindConduit:               0,
	KindPotentSulfur:          0,
	KindCopperGolemStatue:     0,
	KindSculkSensor:           0,
	KindCalibratedSculkSensor: 0,
	KindSculkShrieker:         0,
	KindSculkCatalyst:         0,
	KindEnchantingTable:       0,
	KindDispenser:             9,
	KindDropper:               9,
	KindHopper:                5,
	KindJukebox:               1,
	KindDecoratedPot:          1,
	KindShelf:                 3,
	KindChiseledBookshelf:     6,
}

// Lock order: inventory, then block entity, then world (see World.mu).
type BlockEntity struct {
	Kind    BlockEntityKind
	X, Y, Z int32

	Cooldown int32

	TickedGameTime int64
	// tickOrder is immutable after registration.
	tickOrder   uint64
	hopperSlept bool

	// Atomic rather than under mu: unloads set this under the world lock.
	removed atomic.Bool

	// World writes wake without mu to preserve the entity-before-world lock order.
	ticker atomic.Uint64

	mu sync.Mutex

	pluginData nbt.Compound

	Components nbt.Compound

	// HopperTargets is guarded by mu.
	HopperTargets    *HopperTargets
	inventoryVersion atomic.Uint64
	useGen           atomic.Uint64

	// Use Put or PutKeepingCook when replacing a slot to keep the filled mask in sync.
	Slots  []protocol.ItemStack
	filled uint64
	Stored map[int]nbt.Compound

	CustomName *protocol.Text

	Lock nbt.CompoundTag

	LootTable     string
	LootTableSeed int64

	CookingSpent, CookingTotal int32
	CookCheck                  string
	cookReset                  atomic.Bool
	LitRemaining, LitTotal     int32
	SpeedMultiplier            float32

	CampfireProgress, CampfireTotals [CampfireSlots]int32

	RecipesUsed recipeHistory

	BrewTime, Fuel       int
	BrewTotal, FuelTotal int
	BrewingIngredient    int32
	BrewingBottles       *[3]bool

	DisabledSlots [9]bool
	Triggered     int
	CraftingTicks int

	Output int

	SculkFrequency int
	WarningLevel   int
	Countdown      int
	cursors        []chargeCursor
	// hasCursors lets idle catalyst adoption skip the entity lock.
	hasCursors     atomic.Bool
	listener       vibrationListener
	listenerLoaded atomic.Bool

	Openers int

	TicksSinceSongStarted int64

	Page int

	BeaconLevels                   int
	BeaconPrimary, BeaconSecondary int32

	BeaconScanCursor int32
	BeaconScanHas    bool
	BeaconBeamLive   bool

	Delay, MinSpawnDelay, MaxSpawnDelay int
	SpawnCount, MaxNearbyEntities       int
	RequiredPlayerRange, SpawnRange     int

	SpawnData nbt.CompoundTag

	SpawnPotentials nbt.List

	SignFront, SignBack SignText
	Waxed               bool
	AllowOpFeatures     bool

	Sherds        nbt.CompoundTag
	BottomAligned bool

	LastInteractedSlot int

	Editor uuid.UUID

	Target uuid.UUID

	ConduitActive bool

	Bell BellState

	ConduitNextAmbient int64

	Creaking        uuid.UUID
	CreakingTicker  int32
	CreakingEmitter int32
	CreakingExisted int64
	CreakingOutput  int
	CreakingTarget  [3]float64

	commandblock.State
	Powered      bool
	ConditionMet bool
	Automatic    bool
}

type SignText struct {
	Messages [4]string
	Color    string
	Glowing  bool

	raw      [4]nbt.Tag
	filtered *[4]nbt.Tag
}

func (t SignText) ClickEvents() [4]nbt.Compound {
	var events [4]nbt.Compound
	for i, raw := range t.raw {
		if list, ok := raw.(nbt.List); ok && len(list.Items) > 0 {
			raw = nbt.ListElement(list.Items[0])
		}
		if c, ok := raw.(nbt.CompoundTag); ok {
			events[i], _ = nbt.Get[nbt.Compound](c.Entries(), "click_event")
		}
	}
	return events
}

func (t *SignText) SetMessages(messages [4]string) {
	old := t.raw
	t.Messages = messages
	t.raw = [4]nbt.Tag{}
	t.filtered = nil
	for i, tag := range old {
		compound, ok := tag.(nbt.CompoundTag)
		if !ok {
			continue
		}
		if _, literal := signLiteral(compound); !literal {
			continue
		}
		styled := nbt.Compound{}
		for _, key := range signStyleKeys {
			if v, ok := compound.Entries()[key]; ok {
				styled[key] = v
			}
		}
		if len(styled) == 0 {
			continue
		}
		styled["text"] = nbt.String(messages[i])
		t.raw[i] = styled
	}
}

func (t SignText) Editable() bool {
	for _, raw := range t.raw {
		if raw == nil {
			continue
		}
		if _, plain := signLiteral(raw); !plain {
			return false
		}
	}
	return true
}

func signLine(component nbt.Tag) (string, bool) {
	text, plain := signLiteral(component)
	if !plain {
		return "", false
	}
	if c, ok := nbt.CompoundView(component); ok {
		return text, len(c) == 1
	}
	return text, true
}

var signStyleKeys = [...]string{
	"color", "font", "bold", "italic", "underlined", "strikethrough",
	"obfuscated", "shadow_color", "insertion", "click_event", "hover_event",
}

func signLiteral(component nbt.Tag) (string, bool) {
	switch v := component.(type) {
	case nbt.String:
		return string(v), true
	case nbt.CompoundTag:
		if text, ok := nbt.Get[nbt.String](v.Entries(), "text"); ok {
			return string(text), true
		}
		if text, ok := nbt.Get[nbt.String](v.Entries(), ""); ok {
			return string(text), true
		}
	}
	return "", false
}

func (t SignText) HasMessage() bool {
	for i := range t.Messages {
		if t.Messages[i] != "" {
			return true
		}
		if raw := t.raw[i]; raw != nil {
			if _, plain := signLiteral(raw); !plain {
				return true
			}
		}
	}
	return false
}

type LootFill func(w *World, x, y, z int32, table string, seed int64, slots []protocol.ItemStack) bool

// Set before sharing the world because readers take no lock.
func (w *World) SetLootFill(fill LootFill) { w.lootFill = fill }

// The caller holds b's lock.
func (w *World) UnpackLoot(b *BlockEntity) { w.UnpackLootWith(b, w.lootFill) }

func (w *World) UnpackLootWith(b *BlockEntity, fill LootFill) {
	if b.LootTable == "" || fill == nil {
		return
	}
	if !fill(w, b.X, b.Y, b.Z, b.LootTable, b.LootTableSeed, b.Slots) {
		return
	}
	b.recomputeFilled()
	b.LootTable, b.LootTableSeed = "", 0
	w.Touch(b.X, b.Y, b.Z)
}

type LootReads interface {
	Score(holder, objective string) (int32, bool)
	StorageNumber(storage, path string) (nbt.Tag, bool)
	Storage(id string) nbt.Compound
}

// Set before sharing the world because readers take no lock.
func (w *World) SetLootReads(r LootReads) { w.lootReads = r }

func (w *World) LootReads() LootReads { return w.lootReads }

func (w *World) UnpackBrushLoot(x, y, z int32, roll func(table string, seed int64) ([]protocol.ItemStack, bool)) (protocol.ItemStack, string) {
	tag, ok := w.BlockEntityTag(x, y, z)
	if !ok {
		return protocol.ItemStack{}, ""
	}
	if table, ok := nbt.Get[nbt.String](tag, "LootTable"); ok {
		seed, _ := nbt.LongValue(tag["LootTableSeed"])
		stacks, known := roll(string(table), seed)
		if !known {
			return protocol.ItemStack{}, ""
		}
		var item protocol.ItemStack
		if len(stacks) > 0 {
			item = stacks[0]
		}
		next := nbt.Compound{}
		for k, v := range tag {
			if k != "LootTable" && k != "LootTableSeed" {
				next[k] = v
			}
		}
		if !item.Empty() {
			next["item"] = registry.StackTag(item)
		}
		w.SetBlockEntityTag(x, y, z, KindBrushable.Name(), next)
		return item, string(table)
	}
	if entry, ok := nbt.Get[nbt.Compound](tag, "item"); ok {
		item, _ := registry.StoredStack(entry)
		return item, ""
	}
	return protocol.ItemStack{}, ""
}

func (b *BlockEntity) advanceUpdateTagGen() {
	if kindHasUpdateTag(b.Kind) {
		b.useGen.Add(1)
	}
}

func (b *BlockEntity) Use(fn func(*BlockEntity)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.advanceUpdateTagGen()
	b.Wake()
	fn(b)
}

func (b *BlockEntity) UseBeacon(fn func(*BlockEntity)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Wake()
	levels, primary, secondary := b.BeaconLevels, b.BeaconPrimary, b.BeaconSecondary
	fn(b)
	if b.BeaconLevels != levels || b.BeaconPrimary != primary || b.BeaconSecondary != secondary {
		b.advanceUpdateTagGen()
	}
}

func (b *BlockEntity) UseLive(fn func(*BlockEntity)) {
	b.UseLiveSlots(func(b *BlockEntity) {
		b.advanceUpdateTagGen()
		b.Wake()
		fn(b)
	})
}

// Callback writes must use helpers that wake the entity and invalidate its update tag.
func (b *BlockEntity) UseLiveSlots(fn func(*BlockEntity)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.removed.Load() {
		return
	}
	fn(b)
}

// Call only inside Tick or Use; callers must re-read slots afterwards.
func (b *BlockEntity) Unlocked(fn func()) {
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.advanceUpdateTagGen()
	}()
	fn()
}

func (b *BlockEntity) readUpdateTag() nbt.Compound {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.UpdateTag()
}

func (b *BlockEntity) Removed() bool { return b.removed.Load() }

func (b *BlockEntity) Put(slot int, stack protocol.ItemStack) {
	if slot < 0 || slot >= len(b.Slots) {
		return
	}
	if slot == 0 && IsCooking(b.Kind) && (stack.Empty() || !stack.SamePtr(&b.Slots[0])) {
		b.CookingTotal = b.CookTotalOf(registry.CookingMatchCached(b.Kind.Name(), stack, &b.CookCheck))
		b.CookingSpent = 0
	}
	if b.Kind == KindCrafter && b.SlotDisabled(slot) {
		b.SetCrafterSlotState(slot, true)
	}
	b.PutKeepingCook(slot, stack)
}

func (b *BlockEntity) PutKeepingCook(slot int, stack protocol.ItemStack) {
	if slot < 0 || slot >= len(b.Slots) {
		return
	}
	b.Wake()
	b.inventoryVersion.Add(1)
	b.advanceUpdateTagGen()
	b.Slots[slot] = stack
	if len(b.Stored) > 0 {
		delete(b.Stored, slot)
	}
	b.setFilled(slot, stack.Count > 0)
}

// The slot must stay occupied because AdjustCount leaves the filled mask untouched.
func (b *BlockEntity) AdjustCount(slot int, delta int32) {
	if slot < 0 || slot >= len(b.Slots) {
		return
	}
	if b.Kind == KindCrafter && b.SlotDisabled(slot) {
		b.SetCrafterSlotState(slot, true)
	}
	b.Wake()
	b.inventoryVersion.Add(1)
	b.advanceUpdateTagGen()
	b.Slots[slot].Count += delta
}

func (b *BlockEntity) FilledSlots() uint64 { return b.filled }

func (b *BlockEntity) setFilled(slot int, on bool) {
	if slot >= 64 {
		return
	}
	if on {
		b.filled |= 1 << slot
	} else {
		b.filled &^= 1 << slot
	}
}

func (b *BlockEntity) recomputeFilled() {
	b.Wake()
	b.inventoryVersion.Add(1)
	b.advanceUpdateTagGen()
	b.filled = 0
	for i := range min(len(b.Slots), 64) {
		if b.Slots[i].Count > 0 {
			b.filled |= 1 << i
		}
	}
}

func (b *BlockEntity) CookTotalOf(recipe *registry.CookingRecipe) int32 {
	if recipe == nil {
		return 200
	}
	return ScaledTicks(recipe.CookTime, b.SpeedMultiplier)
}

func ScaledTicks(ticks int32, speed float32) int32 {
	if speed <= 0 {
		return ticks
	}
	return int32(math.Ceil(float64(float32(ticks) / speed)))
}

func (b *BlockEntity) Len() int { return len(b.Slots) }

func (b *BlockEntity) ApplyItemStack(stack protocol.ItemStack) {
	for i, entry := range stack.Container {
		if i >= len(b.Slots) {
			break
		}
		b.Put(i, entry)
	}
	if stack.CustomName != nil || slices.Contains(implicitComponentNames(b.Kind), "minecraft:custom_name") {
		b.CustomName = stack.CustomName
	}
	if lockableKind(b.Kind) {
		b.Lock = nil
		if stack.Lock != nil {
			b.Lock = saveLock(stack.Lock)
		}
	}
	if stack.ContainerLoot.Table != "" && lootTableKind(b.Kind) && b.Kind != KindDecoratedPot {
		b.LootTable, b.LootTableSeed = stack.ContainerLoot.Table, stack.ContainerLoot.Seed
	}
	if b.Kind == KindDecoratedPot {
		sides, ok := stack.PotDecorationsOf()
		if !ok {
			sides = registry.PotAllBrick()
		}
		b.Sherds = blockRecord(registry.PotDecorationsTag(sides), "back", "left", "right", "front")
		if len(b.Sherds.Entries()) == 0 {
			b.Sherds = nil
		}
	}
}

func (b *BlockEntity) ApplyLeftoverComponents(stack protocol.ItemStack) {
	b.Components = leftoverComponents(b.Kind, stack)
}

func leftoverComponents(kind BlockEntityKind, stack protocol.ItemStack) nbt.Compound {
	var left nbt.Compound
	implicit := implicitComponentNames(kind)
	for name, value := range registry.StackComponents(stack) {
		if strings.HasPrefix(name, "!") || name == "minecraft:block_entity_data" || name == "minecraft:block_state" {
			continue
		}
		if kind == KindCopperGolemStatue && name == "minecraft:custom_name" {
			continue
		}
		if slices.Contains(implicit, name) {
			continue
		}
		if left == nil {
			left = nbt.Compound{}
		}
		left[name] = nbt.Copy(value)
	}
	return left
}

func implicitComponentNames(kind BlockEntityKind) []string {
	const (
		name      = "minecraft:custom_name"
		lock      = "minecraft:lock"
		container = "minecraft:container"
		loot      = "minecraft:container_loot"
	)
	switch kind {
	case KindFurnace, KindBlastFurnace, KindSmoker, KindBrewingStand:
		return []string{name, lock, container}
	case KindChest, KindTrappedChest, KindBarrel, KindShulkerBox, KindCrafter,
		KindHopper, KindDispenser, KindDropper:
		return []string{name, lock, container, loot}
	case KindBeacon:
		return []string{name, lock}
	case KindEnchantingTable:
		return []string{name}
	case KindSkull:
		return []string{"minecraft:profile", "minecraft:note_block_sound", name}
	case KindCampfire, KindShelf, KindChiseledBookshelf:
		return []string{container}
	case KindDecoratedPot:
		return []string{"minecraft:pot_decorations", container}
	case KindSign, KindHangingSign:
		return []string{"minecraft:sign_text_front", "minecraft:sign_text_back", "minecraft:waxed"}
	case KindBeehive:
		return []string{"minecraft:bees"}
	case KindBanner:
		return []string{"minecraft:banner_patterns", name}
	case KindCommandBlock:
		return []string{name}
	}
	return nil
}

func PotDecorationsPatch(sherds nbt.Compound) *[4]protocol.ItemStack {
	var sides [4]protocol.ItemStack
	if read, ok := registry.PotDecorationsOf(sherds); ok {
		sides = read
	}
	if registry.IsPotAllBrick(sides) {
		return nil
	}
	return &sides
}

func (b *BlockEntity) LoadBlockEntityData(typeID int32, tag nbt.Compound) {
	if b.TypeID() == typeID {
		b.loadFrom(tag)
	}
}

func OpOnlyKind(kind BlockEntityKind) bool {
	switch kind {
	case KindCommandBlock, KindSpawner, KindSign, KindHangingSign,
		KindLectern, KindTrialSpawner:
		return true
	}
	return false
}

func (b *BlockEntity) SlotDisabled(slot int) bool {
	return slot >= 0 && slot < len(b.DisabledSlots) && b.DisabledSlots[slot]
}

func (b *BlockEntity) SetCrafterSlotState(slot int, enabled bool) bool {
	if !b.crafterSlotCanBeDisabled(slot) {
		return false
	}
	b.DisabledSlots[slot] = !enabled
	b.Wake()
	b.inventoryVersion.Add(1)
	return true
}

func (b *BlockEntity) crafterSlotCanBeDisabled(slot int) bool {
	return slot >= 0 && slot < len(b.DisabledSlots) && slot < len(b.Slots) && b.Slots[slot].Count <= 0
}

// Call inside Use.
func (b *BlockEntity) UnlockedBy(hand protocol.ItemStack) bool {
	if b.Lock == nil {
		return true
	}
	return registry.DecodeItemPredicate(b.Lock.Entries()).Matches(hand)
}

func (b *BlockEntity) RecordRecipeUsed(id string) {
	b.RecipesUsed.add(id, 1)
}

func (b *BlockEntity) TakeRecipesUsed() map[string]int {
	used := b.RecipesUsed.counts
	b.RecipesUsed = recipeHistory{}
	return used
}

func (b *BlockEntity) JukeboxSong() (string, bool) {
	if b.Kind != KindJukebox || b.Slots[0].Empty() {
		return "", false
	}
	return registry.JukeboxSongForStack(b.Slots[0])
}

const jukeboxSongEndDelay int64 = 20

func (b *BlockEntity) JukeboxPlaying() bool {
	if _, ok := b.JukeboxSong(); !ok {
		return false
	}
	return b.TicksSinceSongStarted >= 0
}

func (b *BlockEntity) JukeboxFinished() bool {
	song, ok := b.JukeboxSong()
	if !ok {
		return true
	}
	entry, ok := registry.JukeboxSongOf(song)
	if !ok {
		return true
	}
	return b.TicksSinceSongStarted >= entry.LengthTicks+jukeboxSongEndDelay
}

func (b *BlockEntity) JukeboxComparatorOutput() int {
	song, ok := b.JukeboxSong()
	if !ok {
		return 0
	}
	entry, _ := registry.JukeboxSongOf(song)
	return entry.Comparator
}

func blockEntityID(kind BlockEntityKind) int32 {
	if int(kind) < len(blockEntityIDByKind) {
		return blockEntityIDByKind[kind]
	}
	return -1
}

var blockEntityIDByKind = func() [len(kindNames)]int32 {
	t := [len(kindNames)]int32{}
	for i := range t {
		t[i] = -1
	}
	t[KindChest] = protocol.BlockEntityChest
	t[KindTrappedChest] = protocol.BlockEntityTrappedChest
	t[KindFurnace] = protocol.BlockEntityFurnace
	t[KindBlastFurnace] = protocol.BlockEntityBlastFurnace
	t[KindSmoker] = protocol.BlockEntitySmoker
	t[KindBrewingStand] = protocol.BlockEntityBrewingStand
	t[KindCrafter] = protocol.BlockEntityCrafter
	t[KindBarrel] = protocol.BlockEntityBarrel
	t[KindShulkerBox] = protocol.BlockEntityShulkerBox
	t[KindEnderChest] = protocol.BlockEntityEnderChest
	t[KindDispenser] = protocol.BlockEntityDispenser
	t[KindDropper] = protocol.BlockEntityDropper
	t[KindHopper] = protocol.BlockEntityHopper
	t[KindComparator] = protocol.BlockEntityComparator
	t[KindPiston] = protocol.BlockEntityPiston
	t[KindSpawner] = protocol.BlockEntitySpawner
	t[KindCommandBlock] = protocol.BlockEntityCommandBlock
	t[KindBell] = protocol.BlockEntityBell
	t[KindJukebox] = protocol.BlockEntityJukebox
	t[KindLectern] = protocol.BlockEntityLectern
	t[KindDaylightDetector] = protocol.BlockEntityDaylightDetector
	t[KindBeacon] = protocol.BlockEntityBeacon
	t[KindSign] = protocol.BlockEntitySign
	t[KindHangingSign] = protocol.BlockEntityHangingSign
	t[KindDecoratedPot] = protocol.BlockEntityDecoratedPot
	t[KindShelf] = protocol.BlockEntityShelf
	t[KindChiseledBookshelf] = protocol.BlockEntityChiseledBookshelf
	t[KindConduit] = protocol.BlockEntityConduit
	t[KindPotentSulfur] = protocol.BlockEntityPotentSulfur
	t[KindCopperGolemStatue] = protocol.BlockEntityCopperGolemStatue
	t[KindEnchantingTable] = protocol.BlockEntityEnchantingTable
	t[KindCampfire] = protocol.BlockEntityCampfire
	t[KindCreakingHeart] = protocol.BlockEntityCreakingHeart
	t[KindSculkSensor] = protocol.BlockEntitySculkSensor
	t[KindCalibratedSculkSensor] = protocol.BlockEntityCalibratedSculkSensor
	t[KindSculkShrieker] = protocol.BlockEntitySculkShrieker
	t[KindSculkCatalyst] = protocol.BlockEntitySculkCatalyst
	return t
}()

var hasUpdateTag = func() [len(kindNames)]bool {
	var t [len(kindNames)]bool
	for k, name := range kindNames {
		if name != "" {
			t[k] = registry.UpdateTagBlockEntityTypes[name]
		}
	}
	return t
}()

func kindHasUpdateTag(kind BlockEntityKind) bool {
	return int(kind) < len(hasUpdateTag) && hasUpdateTag[kind]
}

func (b *BlockEntity) TypeID() int32 { return blockEntityID(b.Kind) }

func newBlockEntity(kind BlockEntityKind, x, y, z int32) *BlockEntity {
	be := &BlockEntity{
		Cooldown: -1,
		Kind:     kind,
		X:        x,
		Y:        y,
		Z:        z,
		Slots:    make([]protocol.ItemStack, slotCount(kind)),
	}
	if kind != KindHopper {
		be.Cooldown = 0
	}
	if IsCooking(kind) || kind == KindBrewingStand {
		be.SpeedMultiplier = 1
	}
	if kind == KindSpawner {
		be.Delay, be.MinSpawnDelay, be.MaxSpawnDelay = 20, 200, 800
		be.SpawnCount, be.MaxNearbyEntities = 4, 6
		be.RequiredPlayerRange, be.SpawnRange = 16, 4
	}
	if kind == KindSign || kind == KindHangingSign {
		be.SignFront.Color, be.SignBack.Color = "black", "black"
	}
	if kind == KindPotentSulfur {
		be.Countdown = -1
	}
	if kind == KindBeacon {
		be.BeaconPrimary, be.BeaconSecondary = -1, -1
	}
	if kind == KindCommandBlock {
		be.State = commandblock.New()
	}
	if kind == KindChiseledBookshelf {
		be.LastInteractedSlot = -1
	}
	return be
}

type posKey = [3]int32

func entityKey(x, y, z int32) int64 {
	return int64(y)<<8 | int64(z&15)<<4 | int64(x&15)
}

func (c *Chunk) setBlockEntity(b *BlockEntity) {
	if c.entities == nil {
		c.entities = make(map[int64]*BlockEntity)
	}
	key := entityKey(b.X, b.Y, b.Z)
	if _, replaced := c.entities[key]; replaced {
		c.dropEntityOrder(key)
	}
	c.entityOrder = append(c.entityOrder, key)
	c.entities[key] = b
	c.entityGen++
}

func (c *Chunk) dropEntityOrder(key int64) {
	for i, k := range c.entityOrder {
		if k == key {
			c.entityOrder = append(c.entityOrder[:i], c.entityOrder[i+1:]...)
			return
		}
	}
}

func (c *Chunk) blockEntity(x, y, z int32) *BlockEntity {
	return c.entities[entityKey(x, y, z)]
}

func carriedPos(entry nbt.Compound) (int32, int32, int32) {
	x, _ := nbt.Get[nbt.Int](entry, "x")
	y, _ := nbt.Get[nbt.Int](entry, "y")
	z, _ := nbt.Get[nbt.Int](entry, "z")
	return int32(x), int32(y), int32(z)
}

func (c *Chunk) setCarriedBlockEntity(entry nbt.Compound) {
	x, y, z := carriedPos(entry)
	key := entityKey(x, y, z)
	handle := c.carriedHandles[key]
	c.removeCarriedBlockEntity(x, y, z)
	if handle != nil && entry["id"] == nbt.String(handle.kind) {
		c.carriedHandles[key] = handle
	}
	c.carriedBlockEntities = nbt.List{Elem: nbt.TypeCompound, Items: append(c.carriedBlockEntities.Items, entry)}
	c.indexTicking(len(c.carriedBlockEntities.Items)-1, entry)
	c.entityGen++
}

type tickingKind uint8

const (
	tickingNone tickingKind = iota
	tickingTrialSpawner
	tickingVault
	tickingBeehive
	tickingEndGateway
)

type tickingEntry struct {
	kind    tickingKind
	x, y, z int32
	i       int
}

func tickingKindOf(id nbt.String) tickingKind {
	switch id {
	case "minecraft:trial_spawner":
		return tickingTrialSpawner
	case "minecraft:vault":
		return tickingVault
	case "minecraft:beehive":
		return tickingBeehive
	case "minecraft:end_gateway":
		return tickingEndGateway
	}
	return tickingNone
}

func (c *Chunk) indexTicking(i int, entry nbt.Compound) {
	id, _ := nbt.Get[nbt.String](entry, "id")
	kind := tickingKindOf(id)
	if kind == tickingNone {
		return
	}
	if x, y, z, ok := carriedPosInTag(entry); ok {
		c.ticking = append(c.ticking, tickingEntry{kind: kind, x: x, y: y, z: z, i: i})
	}
}

func (c *Chunk) reindexTicking() {
	c.ticking = c.ticking[:0]
	for i, item := range c.carriedBlockEntities.Items {
		if compound, ok := nbt.CompoundView(item); ok {
			c.indexTicking(i, compound)
		}
	}
}

func (c *Chunk) removeCarriedBlockEntity(x, y, z int32) int {
	delete(c.carriedHandles, entityKey(x, y, z))
	hivePos := [3]int32{x, y, z}
	_, hadHive := c.hiveTicks[hivePos]
	delete(c.hiveTicks, hivePos)
	kept := c.carriedBlockEntities.Items[:0]
	dropped := 0
	ticking, t := c.ticking, 0
	keptTicking := ticking[:0]
	for idx, item := range c.carriedBlockEntities.Items {
		isTicking := t < len(ticking) && ticking[t].i == idx
		cx, cy, cz, ok := int32(0), int32(0), int32(0), false
		if isTicking {
			cx, cy, cz, ok = ticking[t].x, ticking[t].y, ticking[t].z, true
		} else if compound, isCompound := nbt.CompoundView(item); isCompound {
			cx, cy, cz = carriedPos(compound)
			ok = true
		}
		if ok && cx == x && cy == y && cz == z {
			dropped++
		} else {
			if isTicking {
				entry := ticking[t]
				entry.i = len(kept)
				keptTicking = append(keptTicking, entry)
			}
			kept = append(kept, item)
		}
		if isTicking {
			t++
		}
	}
	c.ticking = keptTicking
	c.carriedBlockEntities.Items = kept
	if len(kept) == 0 {
		c.carriedBlockEntities = nbt.List{}
	}
	if dropped > 0 || hadHive {
		c.entityGen++
	}
	return dropped
}

func (c *Chunk) carriedBlockEntityAt(x, y, z int32) (nbt.Compound, bool) {
	for _, item := range c.carriedBlockEntities.Items {
		compound, ok := nbt.CompoundView(item)
		if !ok {
			continue
		}
		cx, cy, cz := carriedPos(compound)
		if cx == x && cy == y && cz == z {
			return c.foldHiveTicks(compound), true
		}
	}
	return nil, false
}

func (c *Chunk) foldHiveTicks(entry nbt.Compound) nbt.Compound {
	if len(c.hiveTicks) == 0 {
		return entry
	}
	x, y, z := carriedPos(entry)
	n := c.hiveTicks[[3]int32{x, y, z}]
	if n == 0 {
		return entry
	}
	list, _ := nbt.Get[nbt.List](entry, "bees")
	bees := make([]nbt.Tag, len(list.Items))
	for i, bee := range list.Items {
		occupant, ok := nbt.CompoundView(bee)
		if !ok {
			bees[i] = bee
			continue
		}
		var next nbt.CompoundTag
		if ordered, ok := bee.(*nbt.OrderedCompound); ok {
			next = ordered.Clone()
		} else {
			next = nbt.ShallowCopyCompound(bee.(nbt.CompoundTag))
		}
		ticks, _ := nbt.IntValue(occupant["ticks_in_hive"])
		next.Set("ticks_in_hive", nbt.Int(ticks+n))
		bees[i] = next
	}
	out := maps.Clone(entry)
	list.Items = bees
	out["bees"] = list
	return out
}

func (c *Chunk) carriedEntries() []nbt.Tag {
	items := c.carriedBlockEntities.Items
	if len(c.hiveTicks) == 0 {
		return items
	}
	out := slices.Clone(items)
	for i, item := range out {
		if entry, ok := nbt.CompoundView(item); ok {
			out[i] = c.foldHiveTicks(entry)
		}
	}
	return out
}

func (c *Chunk) savedCarriedEntries() []nbt.Tag {
	out := c.carriedEntries()
	cloned := false
	for i, item := range out {
		entry, ok := nbt.CompoundView(item)
		if !ok {
			continue
		}
		if next := withoutTransient(entry); len(next) != len(entry) {
			if !cloned {
				out, cloned = slices.Clone(out), true
			}
			out[i] = next
		}
	}
	return out
}

func (c *Chunk) removeBlockEntity(x, y, z int32) *BlockEntity {
	key := entityKey(x, y, z)
	b, ok := c.entities[key]
	if !ok {
		return nil
	}
	delete(c.entities, key)
	c.dropEntityOrder(key)
	c.entityGen++
	return b
}

func (c *Chunk) blockEntities() []*BlockEntity {
	return c.appendBlockEntities(nil)
}

func (c *Chunk) appendBlockEntities(out []*BlockEntity) []*BlockEntity {
	out = slices.Grow(out, len(c.entityOrder))
	for _, key := range c.entityOrder {
		if b := c.entities[key]; b != nil {
			out = append(out, b)
		}
	}
	return out
}

func (w *World) BlockEntity(x, y, z int32) *BlockEntity {
	pos := ChunkPos{X: x >> 4, Z: z >> 4}
	w.mu.RLock()
	defer w.mu.RUnlock()
	loaded, ok := w.loadedAt(pos)
	if !ok {
		return nil
	}
	return loaded.chunk.blockEntity(x, y, z)
}

func (w *World) EnsureBlockEntity(x, y, z int32, kind BlockEntityKind) *BlockEntity {
	pos := ChunkPos{X: x >> 4, Z: z >> 4}
	w.mu.Lock()
	defer w.mu.Unlock()
	loaded, ok := w.chunks[pos]
	if !ok {
		return nil
	}
	existing := loaded.chunk.blockEntity(x, y, z)
	if existing != nil && existing.Kind == kind {
		return existing
	}
	if existing != nil {
		w.removeBlockEntityOrder(existing)
	}
	created := newBlockEntity(kind, x, y, z)
	if kind == KindCrafter {
		created.Triggered = int(boolByte(registry.StateBool(loaded.chunk.BlockAt(x&15, y, z&15), registry.PropTriggered)))
	}
	loaded.chunk.removePistonRide(x, y, z)
	loaded.chunk.setBlockEntity(created)
	loaded.containerGen.Add(1)
	w.appendBlockEntityOrder(created)
	loaded.markDirty()
	return created
}

func (w *World) EnsureBlockEntityForBlock(x, y, z int32) {
	pos := ChunkPos{X: x >> 4, Z: z >> 4}
	w.mu.RLock()
	loaded, ok := w.chunks[pos]
	if !ok {
		w.mu.RUnlock()
		return
	}
	state := loaded.chunk.BlockAt(x&15, y, z&15)
	block := registry.BlockOf(state)
	id, has := registry.BlockEntityTypes[block.Name()]
	_, carried := loaded.chunk.carriedBlockEntityAt(x, y, z)
	_, ride := loaded.chunk.pistonRide(x, y, z)
	live := loaded.chunk.blockEntity(x, y, z) != nil || ride
	w.mu.RUnlock()
	if !has || carried || live {
		return
	}
	kind, _ := BlockEntityKindByName(id)
	switch {
	case kind == KindSpawner:
		w.EnsureBlockEntity(x, y, z, kind)
	case containerKind(kind) || kind == KindPiston:
	default:
		w.SetBlockEntityTag(x, y, z, id, freshCarriedTag(block, state))
	}
}

func sculkBlockEntityKind(kind BlockEntityKind) bool {
	return kind == KindSculkCatalyst || listenerKind(kind)
}

func blockEntityTicks(kind BlockEntityKind) bool {
	switch kind {
	case KindBrewingStand, KindHopper, KindCrafter, KindConduit, KindJukebox,
		KindDaylightDetector, KindCreakingHeart, KindCampfire, KindBeacon,
		KindSpawner, KindSign, KindHangingSign, KindSculkCatalyst, KindPotentSulfur, KindBell:
		return true
	}
	return IsCooking(kind) || listenerKind(kind)
}

// Call under mu.
func (w *World) appendBlockEntityOrder(bes ...*BlockEntity) {
	for _, be := range bes {
		w.nextEntityTickOrder++
		be.tickOrder = w.nextEntityTickOrder
		w.blockEntityOrder.add(be)
		if blockEntityTicks(be.Kind) {
			w.tickingBlockEntities.add(be)
		}
		if sculkBlockEntityKind(be.Kind) {
			w.sculkBlockEntities.add(be)
		}
	}
}

// Call under mu.
func (w *World) removeBlockEntityOrder(be *BlockEntity) {
	w.clearBlockEntitySlots(be)
	w.compactBlockEntityLists()
}

// Call under mu.
func (w *World) clearBlockEntitySlots(be *BlockEntity) {
	if be.removed.Swap(true) {
		return
	}
	w.blockEntityOrder.clear(be)
	if blockEntityTicks(be.Kind) {
		w.tickingBlockEntities.clear(be)
	}
	if sculkBlockEntityKind(be.Kind) {
		w.sculkBlockEntities.clear(be)
	}
	w.removedInLists++
}

// Call under mu.
func (w *World) compactBlockEntityLists() {
	if w.removedInLists*2 > len(w.blockEntityOrder.bes) {
		w.compactBlockEntityListsNow()
	}
}

// Call under mu.
func (w *World) compactBlockEntityListsNow() {
	w.blockEntityOrder.compact()
	w.tickingBlockEntities.compact()
	w.sculkBlockEntities.compact()
	w.removedInLists = 0
}

type blockEntityList struct {
	bes    []*BlockEntity
	orders []uint64
	hole   int
}

func (l *blockEntityList) add(be *BlockEntity) {
	l.bes = append(l.bes, be)
	l.orders = append(l.orders, be.tickOrder)
}

func (l *blockEntityList) clear(be *BlockEntity) {
	if i, ok := slices.BinarySearch(l.orders, be.tickOrder); ok && l.bes[i] == be {
		l.bes[i] = nil
		if l.hole == 0 || i < l.hole-1 {
			l.hole = i + 1
		}
	}
}

func (l *blockEntityList) compact() {
	if l.hole == 0 {
		return
	}
	n := l.hole - 1
	l.hole = 0
	for i := n; i < len(l.bes); {
		if l.bes[i] == nil {
			i++
			continue
		}
		j := i + 1
		for j < len(l.bes) && l.bes[j] != nil {
			j++
		}
		copy(l.bes[n:], l.bes[i:j])
		copy(l.orders[n:], l.orders[i:j])
		n, i = n+j-i, j
	}
	clear(l.bes[n:])
	l.bes, l.orders = l.bes[:n], l.orders[:n]
}

// Call under mu; removed is atomic, so no entity lock is taken.
func (w *World) removeChunkBlockEntities(c *Chunk) {
	for _, be := range c.blockEntities() {
		w.clearBlockEntitySlots(be)
	}
	w.compactBlockEntityLists()
}

func (w *World) RemoveBlockEntity(x, y, z int32) *BlockEntity {
	pos := ChunkPos{X: x >> 4, Z: z >> 4}
	w.mu.Lock()
	loaded, ok := w.chunks[pos]
	if !ok {
		w.mu.Unlock()
		return nil
	}
	b := loaded.chunk.removeBlockEntity(x, y, z)
	if b != nil {
		loaded.containerGen.Add(1)
	}
	ride := loaded.chunk.removePistonRide(x, y, z)
	carried := loaded.chunk.removeCarriedBlockEntity(x, y, z) > 0
	if carried {
		w.syncTickingChunk(pos, loaded.chunk)
	}
	if b != nil || ride || carried {
		loaded.markDirty()
	}
	if b != nil {
		w.removeBlockEntityOrder(b)
	}
	w.mu.Unlock()
	return b
}

// Call inside Use so the check and dirty mark stay under one lock.
func (w *World) TouchEntity(be *BlockEntity) bool {
	return w.touchEntity(be, true)
}

func (w *World) touchEntity(be *BlockEntity, wake bool) bool {
	var tick int64
	if wake {
		// Read the tick before mu so the two locks never nest.
		tick, _ = w.Time()
	}
	pos := ChunkPos{X: be.X >> 4, Z: be.Z >> 4}
	w.mu.Lock()
	defer w.mu.Unlock()
	loaded, ok := w.loadedAt(pos)
	if !ok || loaded.chunk.blockEntity(be.X, be.Y, be.Z) != be {
		return false
	}
	loaded.markDirty()
	if wake {
		w.containerChanges = append(w.containerChanges, containerChange{pos: posKey{be.X, be.Y, be.Z}, tick: tick})
	}
	return true
}

func (w *World) SetBlockEntityTag(x, y, z int32, entityType string, data nbt.CompoundTag) (BlockEntityKind, bool) {
	kind, modelled := w.setBlockEntityTag(x, y, z, entityType, data)
	if kind == KindLectern && w.bookResolver != nil {
		w.ResolveLecternBook(x, y, z)
	}
	return kind, modelled
}

func (w *World) setBlockEntityTag(x, y, z int32, entityType string, data nbt.CompoundTag) (BlockEntityKind, bool) {
	tag, _ := nbt.CompoundView(data)
	if kind, ok := BlockEntityKindByName(entityType); ok && IsSignKind(kind) {
		tag = w.ResolveSignTag(x, y, z, tag)
	}
	entry := make(nbt.Compound, len(tag)+4)
	maps.Copy(entry, tag)
	entry["id"] = nbt.String(entityType)
	if bees, ok := nbt.Get[nbt.List](entry, "bees"); ok && entityType == "minecraft:beehive" {
		entry["bees"] = qualifiedOccupants(bees)
	}
	entry["x"] = nbt.Int(x)
	entry["y"] = nbt.Int(y)
	entry["z"] = nbt.Int(z)
	pos := ChunkPos{X: x >> 4, Z: z >> 4}

	// Entity lock before world lock (see mu).
	w.mu.RLock()
	loaded, ok := w.chunks[pos]
	var existing *BlockEntity
	if ok {
		if be := loaded.chunk.blockEntity(x, y, z); be != nil && be.Kind.Name() == entityType {
			existing = be
		}
	}
	w.mu.RUnlock()
	if existing != nil {
		took := false
		existing.UseLive(func(b *BlockEntity) {
			b.loadFrom(entry)
			took = w.touchEntity(b, false)
		})
		if took {
			return existing.Kind, true
		}
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	loaded, ok = w.chunks[pos]
	if !ok {
		return KindNone, false
	}
	if entityType == KindPiston.Name() {
		if r, ok := loaded.chunk.pistonRide(x, y, z); ok {
			r.loadFrom(entry)
			loaded.chunk.setPistonRide(r)
			loaded.markDirty()
			return KindPiston, true
		}
		return KindNone, false
	}
	if be, ok := decodeBlockEntity(entry); ok {
		if old := loaded.chunk.blockEntity(x, y, z); old != nil {
			w.removeBlockEntityOrder(old)
		}
		loaded.chunk.removePistonRide(x, y, z)
		loaded.chunk.setBlockEntity(be)
		loaded.containerGen.Add(1)
		w.appendBlockEntityOrder(be)
		loaded.markDirty()
		return be.Kind, true
	}
	if BlockEntityTypeID(entityType) >= 0 {
		readCarried(loaded.chunk, entry)
		entry = asSaved(entry)
	}
	loaded.chunk.setCarriedBlockEntity(entry)
	w.syncTickingChunk(pos, loaded.chunk)
	loaded.markDirty()
	return KindNone, false
}

func (w *World) BlockEntityTag(x, y, z int32) (nbt.Compound, bool) {
	tag, _, ok := w.savedBlockEntity(x, y, z)
	if !ok {
		return nil, false
	}
	return tag.Entries(), true
}

func (w *World) BlockEntityData(x, y, z int32) (nbt.CompoundTag, bool) {
	tag, carried, ok := w.savedBlockEntity(x, y, z)
	if carried {
		return orderedCarried(tag.Entries()), true
	}
	return tag, ok
}

func (w *World) savedBlockEntity(x, y, z int32) (tag nbt.CompoundTag, carried, ok bool) {
	pos := ChunkPos{X: x >> 4, Z: z >> 4}
	w.mu.RLock()
	loaded, ok := w.chunks[pos]
	if !ok {
		w.mu.RUnlock()
		return nil, false, false
	}
	be := loaded.chunk.blockEntity(x, y, z)
	if be == nil {
		if r, found := loaded.chunk.pistonRide(x, y, z); found {
			w.mu.RUnlock()
			tag := r.saveTag()
			tag.Set("progress", nbt.Float(r.rideProgress))
			return tag, false, true
		}
		compound, found := loaded.chunk.carriedBlockEntityAt(x, y, z)
		w.mu.RUnlock()
		return compound, found, found
	}
	w.mu.RUnlock()
	// Read under the entity lock with the world lock released (entity before world).
	var compound nbt.CompoundTag
	be.Use(func(b *BlockEntity) { compound = b.SaveTag() })
	return compound, false, true
}

type ItemComponents struct {
	Container       []protocol.ItemStack
	CustomName      *protocol.Text
	BannerPatterns  []protocol.BannerPatternLayer
	Profile         *protocol.Profile
	NoteBlockSound  string
	Bees            []protocol.Bee
	PotDecorations  *[4]protocol.ItemStack
	SignFront       *protocol.SignText
	SignBack        *protocol.SignText
	Waxed           bool
	Lock            nbt.CompoundTag
	ContainerLoot   protocol.ContainerLoot
	BlockEntityType int32
	BlockEntityData nbt.Compound
	Extra           nbt.Compound
}

func (c ItemComponents) ApplyTo(stack *protocol.ItemStack) {
	for name, value := range c.Extra {
		registry.ReadComponent(stack, name, value)
	}
	if c.Container != nil {
		stack.Container = c.Container
	}
	if c.CustomName != nil {
		stack.CustomName = c.CustomName
	}
	if c.BannerPatterns != nil {
		stack.SetBannerPatterns(c.BannerPatterns)
	}
	if c.Profile != nil {
		stack.SetProfile(*c.Profile)
	}
	if c.NoteBlockSound != "" {
		stack.SetNoteBlockSound(c.NoteBlockSound)
	}
	if c.Bees != nil {
		stack.SetBees(c.Bees)
	}
	if c.PotDecorations != nil {
		stack.SetPotDecorations(*c.PotDecorations)
	}
	if c.SignFront != nil {
		stack.SetSignText(true, *c.SignFront)
	}
	if c.SignBack != nil {
		stack.SetSignText(false, *c.SignBack)
	}
	if c.Waxed {
		stack.SetWaxed()
	}
	stack.Lock = c.Lock
	stack.ContainerLoot = c.ContainerLoot
}

func (w *World) ItemComponentsAt(x, y, z int32) (ItemComponents, bool) {
	components, _, ok := w.itemComponentsAt(x, y, z)
	return components, ok
}

func (w *World) BlockEntityComponents(x, y, z int32) (protocol.ItemStack, bool) {
	components, kind, ok := w.itemComponentsAt(x, y, z)
	if !ok {
		return protocol.ItemStack{}, false
	}
	stack := protocol.ItemStack{ItemID: -1, Count: 1}
	components.ApplyTo(&stack)
	if stack.Container == nil && itemContainerKey(kind) == "Items" {
		stack.Container = []protocol.ItemStack{}
	}
	return stack, true
}

func (w *World) itemComponentsAt(x, y, z int32) (ItemComponents, BlockEntityKind, bool) {
	tag, ok := w.BlockEntityTag(x, y, z)
	if !ok {
		return ItemComponents{}, 0, false
	}
	tag = withoutTransient(tag)
	kind, _ := nbt.Get[nbt.String](tag, "id")
	typeID := BlockEntityTypeID(registry.Qualify(string(kind)))
	if typeID < 0 {
		return ItemComponents{}, 0, false
	}
	beKind := kindOfID(string(kind))
	components, drop := collectImplicitComponents(beKind, tag)
	drop["id"] = true
	drop["x"] = true
	drop["y"] = true
	drop["z"] = true
	drop["plugins"] = true
	drop["components"] = true
	if extra, ok := nbt.Get[nbt.Compound](tag, "components"); ok && len(extra) > 0 {
		components.Extra = extra
	}
	rest := make(nbt.Compound, len(tag))
	for name, value := range tag {
		if drop[name] {
			continue
		}
		rest[name] = value
	}
	if len(rest) > 0 {
		rest["id"] = nbt.String(kind)
		components.BlockEntityType = typeID
		components.BlockEntityData = rest
	}
	return components, beKind, true
}

func ImplicitComponentsOf(tag nbt.Compound) ItemComponents {
	kind, _ := nbt.Get[nbt.String](tag, "id")
	components, _ := collectImplicitComponents(kindOfID(string(kind)), tag)
	return components
}

func collectImplicitComponents(kind BlockEntityKind, tag nbt.Compound) (ItemComponents, map[string]bool) {
	drop := make(map[string]bool)
	components := ItemComponents{}
	if containerKey := itemContainerKey(kind); containerKey != "" {
		if container := containerFromItemTag(containerKey, tag); container != nil {
			components.Container = container
			drop[containerKey] = true
		}
	}
	if name, key := customNameOf(tag); name != nil {
		components.CustomName = name
		drop[key] = true
	}
	if lockableKind(kind) {
		if lock, ok := nbt.Get[nbt.CompoundTag](tag, "lock"); ok {
			components.Lock = saveLock(lock)
			drop["lock"] = true
		}
	}
	if lootTableKind(kind) && kind != KindDecoratedPot {
		if table, ok := nbt.Get[nbt.String](tag, "LootTable"); ok && table != "" {
			seed, _ := nbt.LongValue(tag["LootTableSeed"])
			components.ContainerLoot = protocol.ContainerLoot{Table: string(table), Seed: seed}
		}
		drop["LootTable"] = true
		drop["LootTableSeed"] = true
	}
	switch kind {
	case KindBanner:
		if layers, ok := bannerPatternsFromTag(tag); ok {
			components.BannerPatterns = layers
			drop["patterns"] = true
		}
	case KindSkull:
		if profile, ok := profileFromTag(tag); ok {
			components.Profile = profile
			drop["profile"] = true
		}
		if sound, ok := nbt.Get[nbt.String](tag, "note_block_sound"); ok {
			components.NoteBlockSound = string(sound)
			drop["note_block_sound"] = true
		}
	case KindBeehive:
		if list, ok := nbt.Get[nbt.List](tag, "bees"); ok {
			if bees, ok := registry.BeesOf(list); ok {
				components.Bees = bees
				drop["bees"] = true
			}
		}
	case KindDecoratedPot:
		sherds, _ := nbt.Get[nbt.Compound](tag, "sherds")
		components.PotDecorations = PotDecorationsPatch(sherds)
		drop["sherds"] = true
	case KindSign, KindHangingSign:
		components.SignFront = signTextComponentOf(tag, "front_text")
		components.SignBack = signTextComponentOf(tag, "back_text")
		components.Waxed = nbt.BoolField(tag, "is_waxed")
		drop["front_text"] = true
		drop["back_text"] = true
		drop["is_waxed"] = true
	case KindCommandBlock:
		drop["conditionMet"] = true
		drop["powered"] = true
	}
	return components, drop
}

func signTextComponentOf(tag nbt.Compound, key string) *protocol.SignText {
	side, ok := nbt.Get[nbt.Compound](tag, key)
	if !ok {
		return nil
	}
	text, ok := registry.SignTextOf(side)
	if !ok {
		return nil
	}
	empty := text.Filtered == nil && !text.Glowing && registry.DyeNames[text.Dye] == "black"
	for _, line := range text.Messages {
		if plain, ok := line.(nbt.String); !ok || plain != "" {
			empty = false
		}
	}
	if empty {
		return nil
	}
	return &text
}

func (b *BlockEntity) ApplySignComponents(stack protocol.ItemStack) {
	b.SignFront = signTextFromStack(stack, true)
	b.SignBack = signTextFromStack(stack, false)
	b.Waxed = stack.Waxed()
}

func signTextFromStack(stack protocol.ItemStack, front bool) SignText {
	if text, ok := stack.SignTextOf(front); ok {
		return decodeSignText(registry.SignTextTag(text).Entries())
	}
	return SignText{Color: "black"}
}

func carriedComponentKind(kind BlockEntityKind) bool {
	switch kind {
	case KindBanner, KindSkull, KindBeehive:
		return true
	}
	return false
}

func (w *World) PlaceBlockEntityComponents(x, y, z int32, kind BlockEntityKind, stack protocol.ItemStack) (nbt.Compound, bool) {
	if !carriedComponentKind(kind) {
		return nil, false
	}
	tag := nbt.Compound{}
	if typeID, data, ok := stack.BlockEntityDataOf(); ok && typeID == BlockEntityTypeID(kind.Name()) {
		maps.Copy(tag, data)
	}
	for _, key := range implicitComponentKeys(kind) {
		delete(tag, key)
	}
	if components, ok := implicitComponentsTag(kind, stack); ok {
		maps.Copy(tag, components)
	}
	if len(tag) == 0 && len(leftoverComponents(kind, stack)) == 0 {
		return nil, false
	}
	w.SetBlockEntityTag(x, y, z, kind.Name(), tag)
	return tag, true
}

func implicitComponentKeys(kind BlockEntityKind) []string {
	switch kind {
	case KindBanner:
		return []string{"patterns", "CustomName"}
	case KindSkull:
		return []string{"profile", "note_block_sound", "custom_name"}
	case KindBeehive:
		return []string{"bees"}
	}
	return nil
}

func implicitComponentsTag(kind BlockEntityKind, stack protocol.ItemStack) (nbt.Compound, bool) {
	tag := nbt.Compound{}
	switch kind {
	case KindBanner:
		if layers, ok := stack.BannerPatternsOf(); ok {
			tag["patterns"] = registry.BannerPatternsTag(layers)
		}
		if stack.CustomName != nil {
			tag["CustomName"] = protocol.TextTag(*stack.CustomName)
		}
	case KindSkull:
		if profile, ok := stack.ProfileTag(); ok {
			tag["profile"] = profile
		}
		if sound, ok := stack.NoteBlockSoundOf(); ok {
			tag["note_block_sound"] = nbt.String(sound)
		}
		if stack.CustomName != nil {
			tag["custom_name"] = protocol.TextTag(*stack.CustomName)
		}
	case KindBeehive:
		if bees, ok := stack.BeesOf(); ok {
			tag["bees"] = registry.BeesTag(bees)
		}
	}
	if len(tag) == 0 {
		return nil, false
	}
	return tag, true
}

func bannerPatternsFromTag(tag nbt.Compound) ([]protocol.BannerPatternLayer, bool) {
	patterns, ok := nbt.Get[nbt.List](tag, "patterns")
	if !ok {
		return nil, false
	}
	return registry.BannerPatternsOf(patterns)
}

func profileFromTag(tag nbt.Compound) (*protocol.Profile, bool) {
	if name, ok := nbt.Get[nbt.String](tag, "profile"); ok {
		return &protocol.Profile{Name: string(name), HasName: true}, true
	}
	raw, ok := nbt.Get[nbt.Compound](tag, "profile")
	if !ok {
		return nil, false
	}
	profile := &protocol.Profile{}
	if name, ok := nbt.Get[nbt.String](raw, "name"); ok {
		profile.Name = string(name)
		profile.HasName = true
	}
	if ids, ok := nbt.Get[nbt.IntArray](raw, "id"); ok {
		if id, ok := nbt.UUIDFromIntArray(ids); ok {
			profile.UUID = id
			profile.HasUUID = true
		}
	}
	if properties, ok := nbt.Get[nbt.List](raw, "properties"); ok {
		for _, item := range properties.Items {
			entry, ok := nbt.CompoundView(item)
			if !ok {
				continue
			}
			name, _ := nbt.Get[nbt.String](entry, "name")
			value, _ := nbt.Get[nbt.String](entry, "value")
			property := protocol.ProfileProperty{Name: string(name), Value: string(value)}
			if signature, ok := nbt.Get[nbt.String](entry, "signature"); ok {
				property.Signature = string(signature)
				property.Signed = true
			}
			profile.Properties = append(profile.Properties, property)
		}
	}
	if texture, ok := nbt.Get[nbt.String](raw, "texture"); ok {
		profile.Skin.Body = string(texture)
	}
	if cape, ok := nbt.Get[nbt.String](raw, "cape"); ok {
		profile.Skin.Cape = string(cape)
	}
	if elytra, ok := nbt.Get[nbt.String](raw, "elytra"); ok {
		profile.Skin.Elytra = string(elytra)
	}
	if model, ok := nbt.Get[nbt.String](raw, "model"); ok && (model == "slim" || model == "wide") {
		profile.Skin.Model = string(model)
	}
	return profile, true
}

func itemContainerKey(kind BlockEntityKind) string {
	switch kind {
	case KindChest, KindTrappedChest, KindBarrel, KindShulkerBox, KindDispenser,
		KindDropper, KindHopper, KindFurnace, KindBlastFurnace, KindSmoker,
		KindBrewingStand, KindCrafter, KindShelf, KindChiseledBookshelf,
		KindCampfire:
		return "Items"
	case KindDecoratedPot:
		return "item"
	}
	return ""
}

func containerFromItemTag(key string, tag nbt.Compound) []protocol.ItemStack {
	switch key {
	case "":
		return nil
	case "Items":
		return itemsFromTag(tag)
	default:
		if item, ok := nbt.Get[nbt.Compound](tag, "item"); ok {
			if stack, ok := registry.StoredStack(item); ok && !stack.Empty() {
				return []protocol.ItemStack{stack}
			}
		}
		return nil
	}
}

func itemsFromTag(tag nbt.Compound) []protocol.ItemStack {
	items, ok := nbt.Get[nbt.List](tag, "Items")
	if !ok {
		return nil
	}
	var slots []protocol.ItemStack
	for _, entry := range items.Items {
		item, ok := nbt.CompoundView(entry)
		if !ok {
			continue
		}
		slot, ok := nbt.IntValue(item["Slot"])
		if !ok {
			continue
		}
		stack, ok := registry.StoredStack(item)
		if !ok {
			continue
		}
		for len(slots) <= int(slot) {
			slots = append(slots, protocol.ItemStack{})
		}
		slots[slot] = stack
	}
	for len(slots) > 0 && slots[len(slots)-1].Empty() {
		slots = slots[:len(slots)-1]
	}
	return slots
}

func customNameOf(tag nbt.Compound) (*protocol.Text, string) {
	for _, key := range []string{"CustomName", "custom_name"} {
		if value, ok := tag[key]; ok {
			if name, ok := protocol.StyledTextOf(value); ok {
				return &name, key
			}
		}
	}
	return nil, ""
}

func BlockEntityTypeID(kind string) int32 {
	if id, ok := protocol.BlockEntityTypeID(kind); ok {
		return id
	}
	return -1
}

func (w *World) TickingBlockEntities() []*BlockEntity {
	return w.AppendTickingBlockEntities(nil)
}

func (w *World) AppendTickingBlockEntities(dst []*BlockEntity) []*BlockEntity {
	w.mu.RLock()
	if w.removedInLists == 0 {
		defer w.mu.RUnlock()
		return append(dst, w.tickingBlockEntities.bes...)
	}
	w.mu.RUnlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.compactBlockEntityListsNow()
	return append(dst, w.tickingBlockEntities.bes...)
}

func (w *World) BlockEntitiesOfKind(kind BlockEntityKind) []*BlockEntity {
	w.mu.RLock()
	defer w.mu.RUnlock()
	var out []*BlockEntity
	for _, be := range w.blockEntityOrder.bes {
		if be != nil && be.Kind == kind {
			out = append(out, be)
		}
	}
	return out
}

func (w *World) AppendChunkBlockEntities(dst []*BlockEntity, pos ChunkPos, kinds ...BlockEntityKind) []*BlockEntity {
	w.mu.RLock()
	defer w.mu.RUnlock()
	loaded, ok := w.loadedAt(pos)
	if !ok {
		return dst
	}
	c := loaded.chunk
	for _, key := range c.entityOrder {
		if b := c.entities[key]; b != nil && slices.Contains(kinds, b.Kind) {
			dst = append(dst, b)
		}
	}
	return dst
}

func (w *World) SculkCatalystEntities() []*BlockEntity {
	w.mu.RLock()
	defer w.mu.RUnlock()
	var out []*BlockEntity
	for _, be := range w.sculkBlockEntities.bes {
		if be != nil && be.Kind == KindSculkCatalyst {
			out = append(out, be)
		}
	}
	return out
}

func storedStack(entry nbt.Compound) (stack protocol.ItemStack, stored nbt.Compound, ok bool) {
	if stack, ok := registry.StoredContainerStack(entry); ok {
		return stack, nil, true
	}
	return protocol.ItemStack{}, entry, true
}

func decodeBlockEntity(entry nbt.Compound) (*BlockEntity, bool) {
	id, _ := nbt.Get[nbt.String](entry, "id")
	kind, _ := BlockEntityKindByName(string(id))
	if !containerKind(kind) {
		return nil, false
	}
	x, y, z := carriedPos(entry)
	be := newBlockEntity(kind, x, y, z)
	be.loadFrom(entry)
	return be, true
}

// Called with the entity's lock held.
func (b *BlockEntity) loadFrom(entry nbt.Compound) {
	b.Wake()
	b.inventoryVersion.Add(1)
	b.HopperTargets = nil
	b.Slots = make([]protocol.ItemStack, slotCount(b.Kind))
	b.filled = 0
	b.Stored = nil
	b.BrewingIngredient, b.BrewingBottles = 0, nil
	b.TickedGameTime, b.Openers = 0, 0
	b.hopperSlept = false
	b.ConduitActive, b.ConduitNextAmbient, b.CreakingTicker = false, 0, 0
	b.Bell = BellState{}
	b.CreakingEmitter, b.CreakingExisted, b.CreakingOutput = 0, 0, 0
	b.CreakingTarget = [3]float64{}
	c := beCodec{load: true, in: entry}
	b.codec(&c)
}

func containerKind(kind BlockEntityKind) bool {
	switch kind {
	case KindChest, KindTrappedChest, KindFurnace, KindBlastFurnace, KindSmoker,
		KindBrewingStand, KindCrafter, KindBarrel, KindShulkerBox, KindEnderChest,
		KindDispenser, KindDropper, KindHopper, KindComparator,
		KindSpawner, KindCommandBlock, KindBell, KindSign, KindHangingSign,
		KindJukebox, KindDaylightDetector, KindBeacon, KindDecoratedPot, KindShelf,
		KindChiseledBookshelf, KindConduit, KindCreakingHeart, KindLectern,
		KindCampfire, KindSculkSensor, KindCalibratedSculkSensor, KindSculkShrieker,
		KindSculkCatalyst, KindPotentSulfur, KindCopperGolemStatue, KindEnchantingTable:
		return true
	}
	return false
}

func lootTableKind(kind BlockEntityKind) bool {
	switch kind {
	case KindChest, KindTrappedChest, KindBarrel, KindShulkerBox,
		KindCrafter, KindHopper, KindDispenser, KindDropper, KindDecoratedPot:
		return true
	}
	return false
}

func lockableKind(kind BlockEntityKind) bool {
	switch kind {
	case KindChest, KindTrappedChest, KindFurnace, KindBlastFurnace,
		KindSmoker, KindBrewingStand, KindCrafter, KindBarrel, KindShulkerBox,
		KindDispenser, KindDropper, KindHopper, KindBeacon:
		return true
	}
	return false
}

func nameableKind(kind BlockEntityKind) bool {
	switch kind {
	case KindEnchantingTable, KindCommandBlock:
		return true
	}
	return lockableKind(kind)
}

func decodeSignText(entry nbt.Compound) SignText {
	fresh := SignText{Color: "black"}
	text := fresh
	messages, ok := nbt.Get[nbt.List](entry, "messages")
	if !ok || len(messages.Items) < 4 {
		return fresh
	}
	for i, item := range messages.Items[:4] {
		item = protocol.CleanStyle(nbt.ListElement(item))
		if !componentShaped(item) {
			return fresh
		}
		if line, bare := signLine(item); bare {
			text.Messages[i] = line
			continue
		}
		text.raw[i] = item
		text.Messages[i], _ = signLiteral(item)
	}
	if filtered, ok := nbt.Get[nbt.List](entry, "filtered_messages"); ok && len(filtered.Items) == 4 {
		var lines [4]nbt.Tag
		valid := true
		for i, item := range filtered.Items {
			item = protocol.CleanStyle(nbt.ListElement(item))
			if !componentShaped(item) {
				valid = false
				break
			}
			if line, bare := signLine(item); bare {
				item = nbt.String(line)
			}
			lines[i] = item
		}
		if valid {
			text.filtered = &lines
		}
	}
	if tag, ok := entry["color"]; ok {
		if color, ok := tag.(nbt.String); ok && slices.Contains(registry.DyeNames, string(color)) {
			text.Color = string(color)
		}
	}
	if tag, ok := entry["has_glowing_text"]; ok {
		if _, ok := nbt.LongValue(tag); ok {
			text.Glowing = nbt.DoubleFieldOr(entry, "has_glowing_text", 0) != 0
		}
	}
	return text
}

func componentShaped(tag nbt.Tag) bool {
	switch v := tag.(type) {
	case nbt.String:
		return true
	case nbt.List:
		for _, item := range v.Items {
			if !componentShaped(item) {
				return false
			}
		}
		return len(v.Items) > 0
	case nbt.CompoundTag:
		if inner, ok := v.Entries()[""]; ok && len(v.Entries()) == 1 {
			return componentShaped(inner)
		}
		return true
	}
	return false
}

func (t SignText) encode() nbt.CompoundTag {
	styled := false
	for _, raw := range t.raw {
		if raw != nil {
			styled = true
			break
		}
	}
	elem := nbt.TypeString
	if styled {
		elem = nbt.TypeCompound
	}
	lines := make([]nbt.Tag, 4)
	for i, m := range t.Messages {
		_, compound := t.raw[i].(nbt.CompoundTag)
		switch {
		case compound:
			lines[i] = t.raw[i]
		case t.raw[i] != nil:
			lines[i] = nbt.Compound{"": t.raw[i]}
		case styled:
			lines[i] = nbt.Compound{"": nbt.String(m)}
		default:
			lines[i] = nbt.String(m)
		}
	}
	var glow nbt.Byte
	if t.Glowing {
		glow = 1
	}
	tag := nbt.NewOrderedCompound(4)
	tag.Set("messages", nbt.List{Elem: elem, Items: lines})
	if t.filtered != nil {
		var messages [4]nbt.Tag
		for i, line := range lines {
			messages[i] = nbt.ListElement(line)
		}
		if !reflect.DeepEqual(messages, *t.filtered) {
			tag.Set("filtered_messages", nbt.NewList(t.filtered[:]))
		}
	}
	tag.Set("color", nbt.String(t.Color))
	tag.Set("has_glowing_text", glow)
	return tag
}

func (b *BlockEntity) SpawnEntityID() string {
	if b.SpawnData == nil {
		return ""
	}
	entity, _ := nbt.Get[nbt.Compound](b.SpawnData.Entries(), "entity")
	id, _ := nbt.Get[nbt.String](entity, "id")
	return string(id)
}

func (b *BlockEntity) SetSpawnEntityID(id string) {
	if b.SpawnData == nil {
		b.SpawnData = &nbt.OrderedCompound{}
	}
	if entity, ok := nbt.Get[nbt.CompoundTag](b.SpawnData.Entries(), "entity"); ok {
		entity.Set("id", nbt.String(id))
		return
	}
	entity := &nbt.OrderedCompound{}
	entity.Set("id", nbt.String(id))
	b.SpawnData.Set("entity", entity)
}

func (b *BlockEntity) RollSpawnPotential(intn func(int) int) bool {
	total := 0
	for _, item := range b.SpawnPotentials.Items {
		total += spawnPotentialWeight(item)
	}
	if total <= 0 {
		return false
	}
	pick := intn(total)
	for _, item := range b.SpawnPotentials.Items {
		pick -= spawnPotentialWeight(item)
		if pick < 0 {
			if data, ok := nbt.Get[nbt.CompoundTag](item.(nbt.CompoundTag).Entries(), "data"); ok {
				b.SpawnData = data
			}
			return true
		}
	}
	return false
}

func spawnPotentialWeight(item nbt.Tag) int {
	entry, ok := item.(nbt.CompoundTag)
	if !ok {
		return 0
	}
	weight, _ := nbt.Get[nbt.Int](entry.Entries(), "weight")
	return max(int(weight), 0)
}

// Hold b.mu when calling EncodeNBT, SaveTag or UpdateTag on a shared entity.
func (b *BlockEntity) EncodeNBT() nbt.Compound { return b.SaveTag().Entries() }

func (b *BlockEntity) SaveTag() *nbt.OrderedCompound {
	tag := nbt.NewOrderedCompound(8)
	c := beCodec{out: tag}
	b.codec(&c)
	if b.Kind == KindCopperGolemStatue && len(b.Components) > 0 {
		merged := nbt.Compound{}
		if named, ok := nbt.Get[nbt.Compound](tag.Entries(), "components"); ok {
			maps.Copy(merged, named)
		}
		maps.Copy(merged, nbt.Copy(b.Components).(nbt.Compound))
		tag.Set("components", merged)
	}
	if _, ok := tag.Entries()["components"]; !ok {
		tag.Set("components", nbt.Compound{})
	}
	tag.Set("id", nbt.String(b.Kind.Name()))
	tag.Set("x", nbt.Int(b.X))
	tag.Set("y", nbt.Int(b.Y))
	tag.Set("z", nbt.Int(b.Z))
	return tag
}

func NewSpawnerState() *BlockEntity { return newBlockEntity(KindSpawner, 0, 0, 0) }

func (b *BlockEntity) LoadSpawnerTag(tag nbt.Compound) {
	b.Use(func(b *BlockEntity) { b.loadFrom(tag) })
}

func (b *BlockEntity) SaveSpawnerTo(tag nbt.CompoundTag) {
	b.Use(func(b *BlockEntity) { b.codec(&beCodec{out: tag}) })
}

func (b *BlockEntity) SpawnerTag() nbt.Compound {
	var c nbt.Compound
	b.Use(func(b *BlockEntity) { c = b.EncodeNBT() })
	for _, k := range []string{"id", "x", "y", "z", "components"} {
		delete(c, k)
	}
	return c
}

func (b *BlockEntity) UpdateTag() nbt.Compound {
	c := nbt.Compound{}
	b.codec(&beCodec{out: c, updateTag: true})
	delete(c, "components")
	if b.Kind == KindSpawner {
		delete(c, "SpawnPotentials")
	}
	if b.Kind == KindCampfire {
		delete(c, "CookingTimes")
		delete(c, "CookingTotalTimes")
	}
	return c
}

// own and carried were collected under World.mu; entity locks are taken with World.mu released.
func putBlockEntities(b *protocol.Buffer, own []*BlockEntity, rides []pistonRide, carried []nbt.Tag, active map[posKey]bool) {
	type entry struct {
		packed uint8
		y      int16
		typeID int32
		tag    nbt.Compound
	}
	var entryBuf [16]entry
	entries := entryBuf[:0]
	if n := len(own) + len(rides) + len(carried); n > len(entryBuf) {
		entries = make([]entry, 0, n)
	}
	for _, be := range own {
		id := blockEntityID(be.Kind)
		if id < 0 {
			continue
		}
		e := entry{packed: uint8(be.X&0xF)<<4 | uint8(be.Z&0xF), y: int16(be.Y), typeID: id}
		if kindHasUpdateTag(be.Kind) {
			e.tag = be.readUpdateTag()
		}
		entries = append(entries, e)
	}
	for i := range rides {
		r := &rides[i]
		entries = append(entries, entry{
			packed: uint8(r.x&0xF)<<4 | uint8(r.z&0xF),
			y:      int16(r.y),
			typeID: protocol.BlockEntityPiston,
			tag:    r.updateTag(),
		})
	}
	for _, item := range carried {
		compound, ok := nbt.CompoundView(item)
		if !ok {
			continue
		}
		x, y, z, ok := carriedPosInTag(compound)
		if !ok {
			continue
		}
		id, _ := nbt.Get[nbt.String](compound, "id")
		typeID := BlockEntityTypeID(registry.Qualify(string(id)))
		if typeID < 0 {
			continue
		}
		e := entry{packed: uint8(x&0xF)<<4 | uint8(z&0xF), y: int16(y), typeID: typeID}
		e.tag = CarriedUpdateTag(string(id), compound, active[posKey{x, y, z}])
		entries = append(entries, e)
	}

	b.PutVarInt(int32(len(entries)))
	for _, e := range entries {
		b.PutU8(e.packed)
		b.PutI16(e.y)
		b.PutVarInt(e.typeID)
		putUpdateTag(b, e.tag)
	}
}

func CarriedUpdateTag(kind string, stored nbt.Compound, active bool) nbt.Compound {
	tag := nbt.Compound{}
	if !registry.UpdateTagBlockEntityTypes[kind] {
		return tag
	}
	switch k := kindOfID(kind); k {
	case KindBanner:
		copyTagExcept(tag, stored, "id", "x", "y", "z", "keepPacked")
	case KindVault:
		copyTagKey(tag, stored, "shared_data")
	case KindTrialSpawner:
		copyTagKey(tag, stored, "spawn_data")
		if active {
			copyTagKey(tag, stored, "next_mob_spawns_at")
		}
	case KindBrushable:
		copyTagKey(tag, stored, "hit_direction")
		copyTagKey(tag, stored, "item")
	default:
		copyTagExcept(tag, stored, "id", "x", "y", "z", "keepPacked", "components")
	}
	delete(tag, "plugins")
	return tag
}

func copyTagExcept(dst, src nbt.Compound, drop ...string) {
	maps.Copy(dst, src)
	for _, name := range drop {
		delete(dst, name)
	}
}

func copyTagKey(dst, src nbt.Compound, name string) {
	if value, ok := src[name]; ok {
		dst[name] = value
	}
}

func TrialSpawnerActive(state uint16) bool {
	return registry.BlockOf(state) == registry.BlockTrialSpawner &&
		registry.StateValue(state, registry.PropTrialState) == "active"
}

func trialSpawnerBlock(state uint16) (string, bool, bool) {
	if registry.BlockOf(state) != registry.BlockTrialSpawner {
		return "", false, false
	}
	return registry.StateValue(state, registry.PropTrialState), registry.StateBool(state, registry.PropOminous), true
}

// The caller holds the world's read lock.
func (c *Chunk) activeTrialSpawners(carried []nbt.Tag) map[posKey]bool {
	var active map[posKey]bool
	for _, item := range carried {
		compound, ok := nbt.CompoundView(item)
		if !ok {
			continue
		}
		id, _ := nbt.Get[nbt.String](compound, "id")
		if id != "minecraft:trial_spawner" {
			continue
		}
		x, y, z, ok := carriedPosInTag(compound)
		if !ok {
			continue
		}
		if TrialSpawnerActive(c.BlockAt(x&0xF, y, z&0xF)) {
			if active == nil {
				active = make(map[posKey]bool)
			}
			active[posKey{x, y, z}] = true
		}
	}
	return active
}

func carriedPosInTag(entry nbt.Compound) (int32, int32, int32, bool) {
	x, xok := nbt.Get[nbt.Int](entry, "x")
	y, yok := nbt.Get[nbt.Int](entry, "y")
	z, zok := nbt.Get[nbt.Int](entry, "z")
	return int32(x), int32(y), int32(z), xok && yok && zok
}

func putUpdateTag(b *protocol.Buffer, tag nbt.Compound) {
	if len(tag) == 0 {
		b.PutU8(0)
		return
	}
	data, err := nbt.EncodeNetwork(tag)
	if err != nil {
		b.PutU8(0)
		return
	}
	b.PutRaw(data)
}

// Reads each entity under its own lock with no world lock held.
func encodeBlockEntities(own []*BlockEntity) []nbt.Tag {
	out := make([]nbt.Tag, len(own))
	for i, be := range own {
		be.Use(func(b *BlockEntity) { out[i] = b.SaveTag() })
	}
	return out
}

func (b *BlockEntity) HasBook() bool {
	if b.Kind != KindLectern {
		return false
	}
	_, ok := b.book()
	return ok
}

func (b *BlockEntity) book() (int, bool) {
	if stored, ok := b.Stored[0]; ok {
		if n, ok := bookPagesOf(stored); ok {
			return n, true
		}
		id, _ := nbt.Get[nbt.String](stored, "id")
		return 0, string(id) == "minecraft:writable_book"
	}
	if n, ok := b.Slots[0].BookPages(); ok {
		return n, true
	}
	return 0, !b.Slots[0].Empty() && b.Slots[0].ItemID == int32(registry.ItemWritableBook)
}

func (b *BlockEntity) BookPages() int {
	if b.Kind != KindLectern {
		return 0
	}
	n, _ := b.book()
	return n
}

func (b *BlockEntity) LecternSignal() int {
	pages := b.BookPages()
	progress := float32(1)
	if pages > 1 {
		progress = float32(b.Page) / float32(pages-1)
	}
	signal := int(progress * 14)
	if b.HasBook() {
		signal++
	}
	return signal
}

func (b *BlockEntity) SetLecternPage(page int) bool {
	page = clampPage(page, b.BookPages())
	if page == b.Page {
		return false
	}
	b.Page = page
	return true
}

func clampPage(page, pages int) int {
	return max(0, min(page, pages-1))
}

func bookPagesOf(stack nbt.Compound) (int, bool) {
	components, _ := nbt.Get[nbt.Compound](stack, "components")
	for _, name := range []string{"minecraft:written_book_content", "minecraft:writable_book_content"} {
		content, ok := nbt.Get[nbt.Compound](components, name)
		if !ok {
			continue
		}
		pages, _ := nbt.Get[nbt.List](content, "pages")
		return len(pages.Items), true
	}
	return 0, false
}

func kindOfID(id string) BlockEntityKind {
	k, _ := BlockEntityKindByName(id)
	return k
}

type BellState struct {
	Ticks           int
	Shaking         bool
	Resonating      bool
	ResonationTicks int
	NearbyMobs      []uuid.UUID // Use a fresh slice on refresh because tick readers retain the backing array after unlocking.
	SearchedAt      int64
}

func qualifiedOccupants(bees nbt.List) nbt.List {
	items := make([]nbt.Tag, len(bees.Items))
	for i, item := range bees.Items {
		items[i] = item
		occupant, ok := nbt.CompoundView(item)
		if !ok {
			continue
		}
		data, ok := nbt.Get[nbt.Compound](occupant, "entity_data")
		if !ok {
			continue
		}
		if id, ok := nbt.Get[nbt.String](data, "id"); ok && registry.Qualify(string(id)) != string(id) {
			nextData := nbt.ShallowCopyCompound(occupant["entity_data"].(nbt.CompoundTag))
			next := nbt.ShallowCopyCompound(item.(nbt.CompoundTag))
			nextData.Set("id", nbt.String(registry.Qualify(string(id))))
			next.Set("entity_data", nextData)
			items[i] = next
		}
	}
	bees.Items = items
	return bees
}
