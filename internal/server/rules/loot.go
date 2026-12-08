package rules

import (
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type LootTool struct {
	Item  string
	Count int32

	Enchantments       map[string]int32
	StoredEnchantments map[string]int32
	HasDyedColor       bool
	HasMapID           bool

	Stack protocol.ItemStack
}

func ToolOf(stack protocol.ItemStack) LootTool {
	if stack.Empty() {
		return LootTool{}
	}
	if stack.ItemID < 0 || int(stack.ItemID) >= len(registry.Items) {
		return LootTool{}
	}
	name := registry.Item(stack.ItemID).Name()
	_, hasMapID := stack.MapIDOf()
	tool := LootTool{Stack: stack, HasMapID: hasMapID, Item: name, Count: stack.Count, HasDyedColor: stack.HasDyedColor(), Enchantments: map[string]int32{}}
	for id, level := range stack.Enchantments {
		if ench, ok := registry.EnchantmentName(id); ok {
			tool.Enchantments[ench] = level
		}
	}
	if len(stack.StoredEnchantments) > 0 {
		tool.StoredEnchantments = make(map[string]int32, len(stack.StoredEnchantments))
		for id, level := range stack.StoredEnchantments {
			if name, ok := registry.EnchantmentName(id); ok {
				tool.StoredEnchantments[name] = level
			}
		}
	}
	return tool
}

type LootGear struct {
	Mainhand, Head, Chest, Legs, Feet, Body, Offhand LootTool
}

func (e *LootEntity) Equip() *LootGear {
	if e.Gear == nil {
		e.Gear = new(LootGear)
	}
	return e.Gear
}

func (e *LootEntity) Held() LootTool {
	if e.Gear == nil {
		return LootTool{}
	}
	return e.Gear.Mainhand
}

type LootEntity struct {
	Type           string
	OnFire         bool
	Baby           bool
	Vehicle        string
	Sheep          bool
	SheepColour    string
	Sheared        bool
	Raider         bool
	Captain        bool
	HasRaid        bool
	Mooshroom      string
	ChickenVariant string
	FrogVariant    string
	CubeSize       int
	Name           *protocol.Text

	ScoreHolder string

	Profile *protocol.Profile

	NBT func() nbt.Compound

	Facts func() LootFacts

	Gear *LootGear

	Tags []string
	Team string

	VehicleOf  func() (LootEntity, bool)
	Passengers func() []LootEntity
	TargetOf   func() (LootEntity, bool)

	Player *LootPlayer

	Lightning   *LootLightning
	FishingHook *LootFishingHook

	Component func(name string) (string, bool)

	Place *LootPlace

	Slot func(name string) ([]LootTool, bool)

	SlotAccess func(name string) []SlotAccess
}

type LootPlace struct {
	X, Y, Z float64

	OnPos, AffectingPos [3]int32
	OnGround            bool
}

type LootEntityFlags struct {
	OnGround, Sneaking, Sprinting, Swimming, Flying, InWater, FallFlying bool
}

func (e *LootEntity) Freeze() { e.freeze(map[string]bool{}, 0) }

const lootFreezeDepth = 4

func (e *LootEntity) freeze(path map[string]bool, depth int) {
	if e.Facts != nil {
		facts := e.Facts()
		e.Facts = func() LootFacts { return facts }
	}
	if e.ScoreHolder != "" {
		if path[e.ScoreHolder] {
			e.VehicleOf, e.Passengers, e.TargetOf = nil, nil, nil
			return
		}
		path[e.ScoreHolder] = true
		defer delete(path, e.ScoreHolder)
	} else if depth >= lootFreezeDepth {
		e.VehicleOf, e.Passengers, e.TargetOf = nil, nil, nil
		return
	}
	if e.VehicleOf != nil {
		vehicle, ok := e.VehicleOf()
		vehicle.freeze(path, depth+1)
		e.VehicleOf = func() (LootEntity, bool) { return vehicle, ok }
	}
	if e.Passengers != nil {
		riders := e.Passengers()
		for i := range riders {
			riders[i].freeze(path, depth+1)
		}
		e.Passengers = func() []LootEntity { return riders }
	}
	if e.TargetOf != nil {
		target, ok := e.TargetOf()
		target.freeze(path, depth+1)
		e.TargetOf = func() (LootEntity, bool) { return target, ok }
	}
}

type LootFacts struct {
	Flags     LootEntityFlags
	Effects   []LootEffect
	TickCount int64

	Movement     [3]float64
	FallDistance float64
}

type LootEffect struct {
	Name                string
	Amplifier, Duration int32
	Ambient, Visible    bool
}

type LootLevel interface {
	IsRaining() bool
	IsThundering() bool

	ClockTicks(clock string) (int64, bool)

	Score(holder, objective string) (int32, bool)

	EnvironmentFloat(attribute string) float32
	EnvironmentColor(attribute string) registry.EnvColor

	StorageNumber(storage, path string) (nbt.Tag, bool)

	Storage(id string) nbt.Compound
}

type LocationReader interface {
	DimensionName() string

	LoadedAt(x, y, z int32) bool

	MaxLocalRawLightAt(x, y, z int32) uint8
	CanSeeSky(x, y, z int32) bool

	FluidAt(x, y, z int32) (id string, amount int, falling bool)
	SmokeyAt(x, y, z int32) bool
	StructureHasPieceAt(x, y, z int32, ids []string) bool

	BlockEntityData(x, y, z int32) (nbt.CompoundTag, bool)
	BlockEntityComponents(x, y, z int32) (protocol.ItemStack, bool)
}

type LevelWorld interface {
	IsRaining() bool
	IsThundering() bool
	ClockTime(clock string) (worldAge, total int64, ok bool)
	EnvironmentFloat(attribute string, x, y, z float64) float32
	EnvironmentColor(attribute string, x, y, z float64) registry.EnvColor
}

type LevelReads interface {
	Score(holder, objective string) (int32, bool)

	StorageNumber(storage, path string) (nbt.Tag, bool)

	Storage(id string) nbt.Compound
}

func LevelAt(w LevelWorld, reads LevelReads, x, y, z float64) LootLevel {
	return &lootLevelAt{w: w, reads: reads, x: x, y: y, z: z, origin: true}
}

func LevelWithoutOrigin(w LevelWorld, reads LevelReads) LootLevel {
	return &lootLevelAt{w: w, reads: reads}
}

type lootLevelAt struct {
	w       LevelWorld
	reads   LevelReads
	x, y, z float64
	origin  bool
}

func (l lootLevelAt) Location() LocationReader {
	r, _ := l.w.(LocationReader)
	return r
}

func (l lootLevelAt) IsRaining() bool    { return l.w.IsRaining() }
func (l lootLevelAt) IsThundering() bool { return l.w.IsThundering() }

func (l lootLevelAt) ClockTicks(clock string) (int64, bool) {
	_, total, ok := l.w.ClockTime(clock)
	return total, ok
}

func (l lootLevelAt) Score(holder, objective string) (int32, bool) {
	if l.reads == nil {
		return 0, false
	}
	return l.reads.Score(holder, objective)
}

func (l lootLevelAt) EnvironmentFloat(attribute string) float32 {
	if a, ok := registry.EnvAttributeByName(attribute); ok && a.Positional && !l.origin {
		return a.Default
	}
	return l.w.EnvironmentFloat(attribute, l.x, l.y, l.z)
}

func (l lootLevelAt) EnvironmentColor(attribute string) registry.EnvColor {
	if a, ok := registry.EnvAttributeByName(attribute); ok && a.Positional && !l.origin {
		return a.DefaultColor
	}
	return l.w.EnvironmentColor(attribute, l.x, l.y, l.z)
}

func (l lootLevelAt) StorageNumber(storage, path string) (nbt.Tag, bool) {
	if l.reads == nil {
		return nil, false
	}
	return l.reads.StorageNumber(storage, path)
}

func (l lootLevelAt) Storage(id string) nbt.Compound {
	if l.reads == nil {
		return nil
	}
	return l.reads.Storage(id)
}

type LootContext struct {
	Random LootRand

	ExplorationMap func(registry.LootExplorationMap, *protocol.ItemStack) bool

	BlockState uint16
	HasBlock   bool

	Tool LootTool

	Radius float64

	This, Attacker, DirectAttacker LootEntity

	Indirect bool

	AttackingPlayer LootEntity

	Target, Interacting LootEntity

	DamageType registry.DamageType

	EnchantmentActive *bool

	Dimension string

	EnchantmentLevel int32

	KilledByPlayer bool

	Container []protocol.ItemStack

	ContainerSlots func(name string) []SlotAccess

	CustomName *protocol.Text

	Lock          nbt.CompoundTag
	ContainerLoot protocol.ContainerLoot

	Components []protocol.RawComponent

	Extra nbt.Compound

	Dynamic map[string][]protocol.ItemStack

	BlockAt func(dx, dy, dz int32) uint16

	Origin    [3]float64
	HasOrigin bool

	BiomeAt func(dx, dy, dz int32) string

	BlockEntity func() nbt.Compound

	ResolveText func(entity string, t protocol.Text) protocol.Text

	Level LootLevel

	Luck float32
}

func (c *LootContext) SetBlockOrigin(x, y, z int32) {
	c.Origin = [3]float64{float64(x) + 0.5, float64(y) + 0.5, float64(z) + 0.5}
	c.HasOrigin = true
	if level, ok := c.Level.(*lootLevelAt); ok {
		level.x, level.y, level.z = c.Origin[0], c.Origin[1], c.Origin[2]
		level.origin = true
	}
}

type lootStack struct {
	ready *protocol.ItemStack
	item  registry.Item
	count int32

	container []protocol.ItemStack

	customName *protocol.Text

	itemName *protocol.Text

	components []protocol.RawComponent

	modified       []protocol.RawComponent
	mapDecorations map[string]protocol.MapDecoration

	ominous    int32
	hasOminous bool

	instrument    int32
	hasInstrument bool

	damage       int32
	enchantments map[int32]int32
	stored       map[int32]int32

	trimMaterial, trimPattern int32
	hasTrim                   bool

	containerLoot protocol.ContainerLoot

	rest protocol.ItemStack
}

func (s lootStack) lift() protocol.ItemStack {
	st := s.rest
	st.ItemID, st.Count, st.Damage, st.Raw, st.MapDecorations = int32(s.item), s.count, s.damage, s.modified, s.mapDecorations
	st.Enchantments, st.StoredEnchantments, st.Container, st.ContainerLoot = s.enchantments, s.stored, s.container, s.containerLoot
	st.CustomName = s.customName
	return st
}

func (s *lootStack) fold(st protocol.ItemStack) {
	s.item = registry.Item(st.ItemID)
	s.damage, s.enchantments, s.stored = st.Damage, st.Enchantments, st.StoredEnchantments
	s.count, s.modified, s.mapDecorations = st.Count, st.Raw, st.MapDecorations
	s.container, s.containerLoot, s.customName = st.Container, st.ContainerLoot, st.CustomName
	s.rest = st
}

type LootKiller struct {
	Weapon LootTool

	AttackerPieces, CreditedPieces []EnchPiece

	Player bool

	Melee bool

	AttackerType    registry.EntityType
	AttackerVariant string

	CreditedPlayer LootEntity

	Luck float32

	Profile *protocol.Profile

	ThisFill func(*LootEntity)

	AttackerFill func(*LootEntity)

	PlayerNBT func() nbt.Compound

	ThisNBT func() nbt.Compound

	ThisHasRaid bool
}

type lootRoller struct {
	ctx     *LootContext
	rng     LootRand
	root    string
	visited map[string]bool

	predicates map[string]bool

	modifiers map[string]bool

	additionalCost *int32

	refDepth int
}

func TestLootCondition(c registry.LootCondition, ctx *LootContext, rng LootRand) bool {
	r := lootRoller{ctx: ctx, rng: rng}
	return r.condition(c)
}

func RollLoot(name string, ctx *LootContext, rng LootRand) []protocol.ItemStack {
	return RollLootInto(nil, name, ctx, rng)
}

func RollLootInto(dst []protocol.ItemStack, name string, ctx *LootContext, rng LootRand) []protocol.ItemStack {
	table, ok := registry.FindLootTable(name)
	if !ok {
		return dst
	}
	return rollLootTable(dst, name, table, ctx, ctx.RandomFor(table.RandomSequence, rng))
}

func RollLootTable(name string, table registry.LootTable, ctx *LootContext, rng LootRand) []protocol.ItemStack {
	return rollLootTable(nil, name, table, ctx, ctx.RandomFor(table.RandomSequence, rng))
}

func (ctx *LootContext) RandomFor(sequence string, fallback LootRand) LootRand {
	if ctx.Random != nil {
		return ctx.Random
	}
	if level, ok := ctx.Level.(*lootLevelAt); ok {
		if reads, ok := level.reads.(interface{ LootRandom(string) LootRand }); ok {
			return reads.LootRandom(sequence)
		}
	}
	return fallback
}

func rollLootTable(dst []protocol.ItemStack, name string, table registry.LootTable, ctx *LootContext, rng LootRand) []protocol.ItemStack {
	r := lootRoller{ctx: ctx, rng: rng, root: name}
	var small [8][]registry.LootFunction
	r.rollTable(&table, lootOutput{functions: small[:0], stacks: &dst})
	return dst
}

type lootOutput struct {
	functions [][]registry.LootFunction
	stacks    *[]protocol.ItemStack
}

func (out lootOutput) withFunctions(funcs []registry.LootFunction) lootOutput {
	if len(funcs) > 0 {
		out.functions = append(out.functions, funcs)
	}
	return out
}

func (r *lootRoller) emit(s lootStack, out lootOutput) {
	for _, functions := range slices.Backward(out.functions) {
		for _, f := range functions {
			s = r.function(f, s)
		}
	}
	if s.count > 0 {
		*out.stacks = appendSplitLootStack(*out.stacks, s)
	}
}

func appendSplitLootStack(out []protocol.ItemStack, s lootStack) []protocol.ItemStack {
	if s.ready != nil {
		return append(out, *s.ready)
	}
	id := int32(s.item)
	max := int32(registry.MaxStackSize(id))
	if max <= 0 {
		max = 64
	}
	for count := s.count; count > 0; {
		n := min(count, max)

		stack := s.rest
		stack.ItemID, stack.Count, stack.Container, stack.CustomName = id, n, slices.Clone(s.container), s.customName
		stack.Raw, stack.Damage, stack.MapDecorations = append(slices.Clone(s.components), s.modified...), s.damage, s.mapDecorations
		stack.Enchantments, stack.StoredEnchantments, stack.ContainerLoot = s.enchantments, s.stored, s.containerLoot
		if s.hasTrim {
			stack.SetTrim(s.trimMaterial, s.trimPattern)
		}
		if s.hasOminous {
			stack.SetOminousBottleAmplifier(s.ominous)
		}
		if s.hasInstrument {
			stack.SetInstrument(s.instrument)
		}
		if s.itemName != nil {
			stack.SetItemName(*s.itemName)
		}
		out = append(out, stack)
		count -= n
	}
	return out
}

func (r *lootRoller) pool(p *registry.LootPool, out lootOutput) {
	if !r.conditions(p.Conditions) {
		return
	}
	out = out.withFunctions(p.Functions)

	rolls := r.numInt(p.Rolls) + int32(math.Floor(float64(float32(r.numFloat(p.BonusRolls))*r.ctx.Luck)))
	for range rolls {
		r.pickOne(p.Entries, out)
	}
}

type lootCandidate struct {
	entry  registry.LootEntry
	item   registry.Item
	weight int32

	wraps [][]registry.LootFunction
}

func (r *lootRoller) pickOne(entries []registry.LootEntry, out lootOutput) {
	var small [4]lootCandidate
	valid := small[:0]
	for _, entry := range entries {
		_, valid = r.expand(entry, valid)
	}
	positive := valid[:0]
	total := int32(0)
	for _, c := range valid {
		if c.weight > 0 {
			positive = append(positive, c)
			total += c.weight
		}
	}
	if len(positive) == 0 || total == 0 {
		return
	}
	if len(positive) == 1 {
		r.create(positive[0], out)
		return
	}
	index := r.rng.Int31n(total)
	for _, c := range positive {
		index -= c.weight
		if index < 0 {
			r.create(c, out)
			return
		}
	}
}

func (r *lootRoller) weight(weight, quality int32) int32 {
	return max(int32(math.Floor(float64(float32(weight)+float32(quality)*r.ctx.Luck))), 0)
}

func (r *lootRoller) expandSingle(dst []lootCandidate, entry registry.LootEntry, conditions []registry.LootCondition, weight, quality int32) (bool, []lootCandidate) {
	if !r.conditions(conditions) {
		return false, dst
	}
	return true, append(dst, lootCandidate{entry: entry, weight: r.weight(weight, quality)})
}

func (r *lootRoller) expand(entry registry.LootEntry, dst []lootCandidate) (bool, []lootCandidate) {
	var funcs []registry.LootFunction
	switch k := entry.(type) {
	case registry.LootAlternatives:
		funcs = k.Functions
	case registry.LootGroup:
		funcs = k.Functions
	case registry.LootSequence:
		funcs = k.Functions
	}
	if len(funcs) == 0 {
		return r.expandRaw(entry, dst)
	}

	start := len(dst)
	ok, dst := r.expandRaw(entry, dst)
	for i := start; i < len(dst); i++ {
		dst[i].wraps = append([][]registry.LootFunction{funcs}, dst[i].wraps...)
	}
	return ok, dst
}

func (r *lootRoller) expandRaw(entry registry.LootEntry, dst []lootCandidate) (bool, []lootCandidate) {
	switch k := entry.(type) {
	case registry.LootItemEntry:
		return r.expandSingle(dst, entry, k.Conditions, k.Weight, k.Quality)
	case registry.LootEmpty:
		return r.expandSingle(dst, entry, k.Conditions, k.Weight, k.Quality)
	case registry.LootTag:
		if !k.Expand {
			return r.expandSingle(dst, entry, k.Conditions, k.Weight, k.Quality)
		}
		if !r.conditions(k.Conditions) {
			return false, dst
		}
		weight := r.weight(k.Weight, k.Quality)
		for _, item := range k.Items {
			dst = append(dst, lootCandidate{item: item, weight: weight})
		}
		return true, dst
	case registry.LootReference:
		return r.expandSingle(dst, entry, k.Conditions, k.Weight, k.Quality)
	case registry.LootSlots:
		return r.expandSingle(dst, entry, k.Conditions, k.Weight, k.Quality)
	case registry.LootDynamic:
		return r.expandSingle(dst, entry, k.Conditions, k.Weight, k.Quality)
	case registry.LootAlternatives:
		if !r.conditions(k.Conditions) {
			return false, dst
		}
		for _, child := range k.Children {
			var ok bool
			ok, dst = r.expand(child, dst)
			if ok {
				return true, dst
			}
		}
	case registry.LootSequence:
		if !r.conditions(k.Conditions) {
			return false, dst
		}
		for _, child := range k.Children {
			var ok bool
			ok, dst = r.expand(child, dst)
			if !ok {
				return false, dst
			}
		}
		return true, dst
	case registry.LootGroup:
		if !r.conditions(k.Conditions) {
			return false, dst
		}

		if len(k.Children) == 1 {
			return r.expand(k.Children[0], dst)
		}
		for _, child := range k.Children {
			_, dst = r.expand(child, dst)
		}
		return true, dst
	}
	return false, dst
}

func (r *lootRoller) create(c lootCandidate, out lootOutput) {
	for _, w := range c.wraps {
		out = out.withFunctions(w)
	}
	switch k := c.entry.(type) {
	case nil:
		r.emit(lootStack{item: c.item, count: 1}, out)
	case registry.LootItemEntry:
		out = out.withFunctions(k.Functions)
		r.emit(lootStack{item: k.Item, count: 1}, out)
	case registry.LootTag:
		out = out.withFunctions(k.Functions)
		for _, item := range k.Items {
			r.emit(lootStack{item: item, count: 1}, out)
		}
	case registry.LootReference:
		out = out.withFunctions(k.Functions)
		if k.Inline != nil {
			r.rollTable(k.Inline, out)
		} else {
			r.subTable(k.Table, out)
		}
	case registry.LootSlots:
		out = out.withFunctions(k.Functions)
		for _, stack := range SlotSourceStacks(k.Source, r.ctx) {
			if !stack.Empty() {
				r.emit(lootStack{ready: &stack, count: stack.Count}, out)
			}
		}
	case registry.LootDynamic:
		for _, supply := range r.ctx.Dynamic[k.Name] {
			r.emit(lootStack{item: registry.Item(supply.ItemID), count: supply.Count}, out)
		}
	}
}

func (r *lootRoller) subTable(name string, out lootOutput) {
	if name == r.root || r.visited[name] {
		return
	}
	sub, ok := registry.FindLootTable(name)
	if !ok {
		return
	}
	if r.visited == nil {
		r.visited = map[string]bool{}
	}
	r.visited[name] = true
	defer delete(r.visited, name)
	r.rollTable(&sub, out)
}

func (r *lootRoller) rollTable(table *registry.LootTable, out lootOutput) {
	out = out.withFunctions(table.Functions)
	for i := range table.Pools {
		r.pool(&table.Pools[i], out)
	}
}

func (r *lootRoller) conditions(cs []registry.LootCondition) bool {
	for _, c := range cs {
		if !r.condition(c) {
			return false
		}
	}
	return true
}

func (r *lootRoller) condition(c registry.LootCondition) bool {
	switch k := c.(type) {
	case registry.LootMatchTool:
		return r.ctx.Tool.Item != "" && itemPredicate(k.Predicate, r.ctx.Tool)
	case registry.LootSurvivesExplosion:
		if r.ctx.Radius <= 0 {
			return true
		}
		return float64(r.rng.Float32()) <= float64(float32(1/r.ctx.Radius))
	case registry.LootRandomChance:
		chance := r.numFloat(k.Chance)
		return float64(r.rng.Float32()) < float64(float32(chance))
	case registry.LootEnchantedChance:

		level := r.entityLevel(r.ctx.Attacker, k.Enchantment)
		chance := k.Unenchanted
		if level > 0 {
			chance = k.Base + k.PerLevel*float64(level-1)
			if k.Chance != nil {
				chance = enchLevelValue(k.Chance, level)
			}
		}
		return float64(r.rng.Float32()) < float64(float32(chance))
	case registry.LootTableBonus:

		level := r.ctx.Tool.Enchantments[k.Enchantment]
		chance := k.Chances[min(int(level), len(k.Chances)-1)]
		return float64(r.rng.Float32()) < float64(float32(chance))
	case registry.LootKilledByPlayer:
		return r.ctx.KilledByPlayer
	case registry.LootBlockState:
		return r.blockMatches(k.Block, k.Properties)
	case registry.LootMatchBlock:
		if !r.ctx.HasBlock {
			return false
		}
		return (k.Blocks == nil || slices.Contains(k.Blocks, registry.BlockOf(r.ctx.BlockState).Name())) &&
			propertiesMatch(r.ctx.BlockState, k.Properties)
	case registry.LootLocationCheck:
		return r.locationMatches(k)
	case registry.LootEntityProperties:
		e := r.entity(k.Entity)
		return e.Type != "" && entityPredicate(k.Predicate, e, r.ctx)
	case registry.LootDamageSource:
		return r.damageSource(k)
	case registry.LootReferenceCondition:

		cond, ok := registry.FindPredicate(k.Name)
		if !ok || r.predicates[k.Name] {
			return false
		}
		if r.predicates == nil {
			r.predicates = map[string]bool{}
		}
		r.predicates[k.Name] = true
		defer delete(r.predicates, k.Name)
		return r.condition(cond)
	case registry.LootTimeCheck:
		if r.ctx.Level == nil {
			return false
		}
		ticks, ok := r.ctx.Level.ClockTicks(k.Clock)
		if !ok {
			return false
		}
		if k.Period != 0 {
			ticks %= k.Period
		}
		return r.intInRange(k.Value, int32(ticks))
	case registry.LootWeatherCheck:
		if r.ctx.Level == nil {
			return false
		}
		return (k.Raining == nil || *k.Raining == r.ctx.Level.IsRaining()) &&
			(k.Thundering == nil || *k.Thundering == r.ctx.Level.IsThundering())
	case registry.LootEntityScores:
		e := r.entity(k.Entity)
		if e.ScoreHolder == "" || r.ctx.Level == nil {
			return false
		}
		for _, s := range k.Scores {
			score, ok := r.ctx.Level.Score(e.ScoreHolder, s.Objective)
			if !ok || !r.intInRange(s.Range, score) {
				return false
			}
		}
		return true
	case registry.LootEnchantmentActive:
		return r.ctx.EnchantmentActive != nil && *r.ctx.EnchantmentActive == k.Active
	case registry.LootEnvironmentCheck:
		if r.ctx.Level == nil {
			return false
		}
		if k.Color != nil {
			return r.ctx.Level.EnvironmentColor(k.Attribute) == *k.Color
		}
		return r.ctx.Level.EnvironmentFloat(k.Attribute) == k.Value
	case registry.LootValueCheck:
		if k.Float {
			return r.floatInRange(k.Range, float32(r.numFloat(k.Value)))
		}
		return r.intInRange(k.Range, r.numInt(k.Value))
	case registry.LootInverted:
		return !r.condition(k.Term)
	case registry.LootAnyOf:
		return slices.ContainsFunc(k.Terms, r.condition)
	case registry.LootAllOf:
		for _, t := range k.Terms {
			if !r.condition(t) {
				return false
			}
		}
		return true
	}
	return false
}

func (r *lootRoller) intInRange(rg registry.LootRange, v int32) bool {
	if rg.Exact != nil {
		return r.numInt(rg.Exact) == v
	}
	return (rg.Min == nil || v >= r.numInt(rg.Min)) && (rg.Max == nil || v <= r.numInt(rg.Max))
}

func (r *lootRoller) floatInRange(rg registry.LootRange, v float32) bool {
	if rg.Exact != nil {
		return float32(r.numFloat(rg.Exact)) == v
	}
	return (rg.Min == nil || v >= float32(r.numFloat(rg.Min))) && (rg.Max == nil || v <= float32(r.numFloat(rg.Max)))
}

func locationBlockStateMatches(state uint16, k registry.LootLocationCheck) bool {
	if k.Block != "" {
		if tag, ok := strings.CutPrefix(k.Block, "#"); ok {
			if !registry.BlockOf(state).InTag(registry.BlockTagOf(tag)) {
				return false
			}
		} else if registry.BlockOf(state).Name() != k.Block {
			return false
		}
	}
	if k.Blocks != nil && !slices.Contains(k.Blocks, registry.BlockOf(state).Name()) {
		return false
	}
	return propertiesMatch(state, k.Properties)
}

func (r *lootRoller) locationMatches(k registry.LootLocationCheck) bool {
	o := r.ctx.Origin
	if !r.ctx.HasOrigin {
		o = [3]float64{}
	}
	inPlay := r.ctx.HasBlock && k.OffsetX == 0 && k.OffsetY == 0 && k.OffsetZ == 0
	return locationAt(k, r.ctx, o[0]+float64(k.OffsetX), o[1]+float64(k.OffsetY), o[2]+float64(k.OffsetZ),
		[3]int32{k.OffsetX, k.OffsetY, k.OffsetZ}, inPlay)
}

func (r *lootRoller) entity(target string) LootEntity {
	e, _ := r.ctx.entity(target)
	return e
}

func (r *lootRoller) blockMatches(block string, props []registry.LootStateProperty) bool {
	return r.ctx.HasBlock && stateMatches(r.ctx.BlockState, block, props)
}

func stateMatches(state uint16, block string, props []registry.LootStateProperty) bool {
	if tag, ok := strings.CutPrefix(block, "#"); ok {
		return registry.BlockOf(state).InTag(registry.BlockTagOf(tag)) && propertiesMatch(state, props)
	}
	return registry.BlockOf(state).Name() == block && propertiesMatch(state, props)
}

func propertiesMatch(state uint16, props []registry.LootStateProperty) bool {
	for _, p := range props {
		prop, ok := registry.PropNamed(p.Key)
		if !ok || !registry.StateHas(state, prop) || registry.StateValue(state, prop) != p.Value {
			return false
		}
	}
	return true
}

func itemPredicate(p registry.LootItemPredicate, stack LootTool) bool {
	if p.Full != nil && !p.Full.Matches(stack.Stack) {
		return false
	}
	if p.HasMapID && !stack.HasMapID {
		return false
	}
	if p.HasDyedColor && !stack.HasDyedColor {
		return false
	}
	if len(p.Items) > 0 {
		item := stack.Item
		if stack.Stack.Empty() {
			item = "minecraft:air"
		}
		if !slices.Contains(p.Items, item) {
			return false
		}
	}
	for _, e := range p.Enchantments {
		if !enchantmentsContain(e, stack.Enchantments) {
			return false
		}
	}
	for _, e := range p.StoredEnchantments {
		if !enchantmentsContain(e, stack.StoredEnchantments) {
			return false
		}
	}
	return true
}

func enchantmentsContain(e registry.LootEnchantments, ench map[string]int32) bool {
	if len(e.Enchantments) > 0 {
		for _, name := range e.Enchantments {
			if level := ench[name]; level > 0 && levelInRange(e, level) {
				return true
			}
		}
		return false
	}
	for _, level := range ench {
		if level > 0 && levelInRange(e, level) {
			return true
		}
	}
	return false
}

func levelInRange(e registry.LootEnchantments, level int32) bool {
	if level < e.Min {
		return false
	}
	return e.Max == 0 || level <= e.Max
}

func entityPredicate(p registry.LootEntityPredicate, e LootEntity, ctx *LootContext) bool {
	if p.Type != "" && p.Type != e.Type {
		return false
	}
	if p.Types != nil && !slices.Contains(p.Types, e.Type) {
		return false
	}
	if p.OnFire != nil && *p.OnFire != e.OnFire {
		return false
	}
	if p.Baby != nil && *p.Baby != e.Baby {
		return false
	}
	if p.Vehicle != "" && p.Vehicle != e.Vehicle {
		return false
	}
	var facts LootFacts
	if e.Facts != nil && (len(p.Effects) > 0 || p.Period > 0 || p.HasFlagTests() || p.Movement != nil) {
		facts = e.Facts()
	}
	if !entityPlaceMatch(p, e, facts, ctx) {
		return false
	}
	if !entityFlagsMatch(p, facts.Flags) || !entityEquipmentMatch(p, e) || !entityRelatedMatch(p, e, ctx) {
		return false
	}
	if len(p.Effects) > 0 && !EffectsMatch(p.Effects, facts.Effects) {
		return false
	}
	if p.NBT != nil {
		var data nbt.Compound
		if e.NBT != nil {
			data = e.NBT()
		}
		if data == nil || !nbt.Matches(p.NBT, data) {
			return false
		}
	}
	if p.HasTeam && (e.Team == "" || e.Team != p.Team) {
		return false
	}
	if p.HasTags && !tagsMatch(p, e.Tags) {
		return false
	}
	if p.Period > 0 && facts.TickCount%int64(p.Period) != 0 {
		return false
	}
	if p.SheepColour != "" && (!e.Sheep || e.SheepColour != p.SheepColour) {
		return false
	}
	if p.Sheared != nil && (!e.Sheep || *p.Sheared != e.Sheared) {
		return false
	}

	if p.Captain != nil || p.HasRaid != nil {
		captain := p.Captain != nil && *p.Captain
		hasRaid := p.HasRaid != nil && *p.HasRaid
		if !e.Raider || captain != e.Captain || hasRaid != e.HasRaid {
			return false
		}
	}
	if p.Mooshroom != "" && e.Mooshroom != p.Mooshroom {
		return false
	}
	if p.ChickenVariant != "" && e.ChickenVariant != p.ChickenVariant {
		return false
	}
	if p.Mainhand != nil && !itemPredicate(*p.Mainhand, e.Held()) {
		return false
	}
	if !entityTypeSpecificMatch(p, e, ctx) || !entityComponentsMatch(p, e) {
		return false
	}
	if p.CubeSizeMin != nil && (e.CubeSize == 0 || float64(e.CubeSize) < *p.CubeSizeMin) {
		return false
	}
	if p.CubeSizeMax != nil && (e.CubeSize == 0 || float64(e.CubeSize) > *p.CubeSizeMax) {
		return false
	}
	return true
}

func entityFlagsMatch(p registry.LootEntityPredicate, f LootEntityFlags) bool {
	for _, c := range [...]struct {
		want *bool
		got  bool
	}{
		{p.OnGround, f.OnGround}, {p.Sneaking, f.Sneaking}, {p.Sprinting, f.Sprinting},
		{p.Swimming, f.Swimming}, {p.Flying, f.Flying}, {p.InWater, f.InWater},
		{p.FallFlying, f.FallFlying},
	} {
		if c.want != nil && *c.want != c.got {
			return false
		}
	}
	return true
}

func entityEquipmentMatch(p registry.LootEntityPredicate, e LootEntity) bool {
	var g LootGear
	if e.Gear != nil {
		g = *e.Gear
	}
	for _, c := range [...]struct {
		want *registry.LootItemPredicate
		got  LootTool
	}{{p.Head, g.Head}, {p.Chest, g.Chest}, {p.Legs, g.Legs}, {p.Feet, g.Feet}, {p.Body, g.Body}, {p.Offhand, g.Offhand}} {
		if c.want != nil && !itemPredicate(*c.want, c.got) {
			return false
		}
	}
	return true
}

func EffectsMatch(want map[string]registry.LootEffectPredicate, have []LootEffect) bool {
	inRange := func(v int32, lo, hi *float64) bool {
		return (lo == nil || float64(v) >= *lo) && (hi == nil || float64(v) <= *hi)
	}
	for name, w := range want {
		i := slices.IndexFunc(have, func(f LootEffect) bool { return f.Name == name })
		if i < 0 {
			return false
		}
		f := have[i]
		if !inRange(f.Amplifier, w.AmplifierMin, w.AmplifierMax) || !inRange(f.Duration, w.DurationMin, w.DurationMax) ||
			w.Ambient != nil && *w.Ambient != f.Ambient || w.Visible != nil && *w.Visible != f.Visible {
			return false
		}
	}
	return true
}

func tagsMatch(p registry.LootEntityPredicate, tags []string) bool {
	if p.TagsAny != nil && !slices.ContainsFunc(p.TagsAny, func(t string) bool { return slices.Contains(tags, t) }) {
		return false
	}
	if p.TagsNone != nil && slices.ContainsFunc(p.TagsNone, func(t string) bool { return slices.Contains(tags, t) }) {
		return false
	}
	for _, t := range p.TagsAll {
		if !slices.Contains(tags, t) {
			return false
		}
	}
	return true
}

func entityRelatedMatch(p registry.LootEntityPredicate, e LootEntity, ctx *LootContext) bool {
	if p.VehiclePredicate != nil {
		var vehicle LootEntity
		var ok bool
		switch {
		case e.VehicleOf != nil:
			vehicle, ok = e.VehicleOf()
		case e.Vehicle != "":
			vehicle, ok = LootEntity{Type: e.Vehicle}, true
		}
		if !ok || !entityPredicate(*p.VehiclePredicate, vehicle, ctx) {
			return false
		}
	}
	if p.Passenger != nil {
		if e.Passengers == nil || !slices.ContainsFunc(e.Passengers(), func(r LootEntity) bool { return entityPredicate(*p.Passenger, r, ctx) }) {
			return false
		}
	}
	if p.Targeted != nil {
		if e.TargetOf == nil {
			return false
		}
		target, ok := e.TargetOf()
		if !ok || !entityPredicate(*p.Targeted, target, ctx) {
			return false
		}
	}
	return true
}

func (r *lootRoller) entityLevel(e LootEntity, enchantment string) int32 {
	if e.Type == "" {
		return 0
	}
	return e.Held().Enchantments[enchantment]
}

func roundInt(v float64) int32 {
	return int32(math.Floor(v + 0.5))
}

func (r *lootRoller) limitCount(count int32, lo, hi registry.LootNumber) int32 {
	if lo != nil {
		count = max(count, r.numInt(lo))
	}
	if hi != nil {
		count = min(count, r.numInt(hi))
	}
	return count
}

func (r *lootRoller) function(f registry.LootFunction, s lootStack) lootStack {
	if !r.conditions(functionConditions(f)) {
		return s
	}
	switch k := f.(type) {
	case registry.LootSetCount:
		base := int32(0)
		if k.Add {
			base = s.count
		}
		s.count = base + r.numInt(k.Count)
	case registry.LootApplyBonus:

		if !r.ctx.HasBlock && r.ctx.Tool.Item == "" {
			return s
		}
		level := r.ctx.Tool.Enchantments[k.Enchantment]
		switch formula := k.Formula.(type) {
		case registry.LootOreDrops:
			if level > 0 {
				bonus := max(r.rng.Int31n(level+2)-1, 0)
				s.count *= bonus + 1
			}
		case registry.LootUniformBonus:
			s.count += r.rng.Int31n(formula.Multiplier*level + 1)
		case registry.LootBinomialBonus:
			for i := int32(0); i < level+formula.Extra; i++ {
				if float64(r.rng.Float32()) < float64(float32(formula.Probability)) {
					s.count++
				}
			}
		}
	case registry.LootExplosionDecay:
		if r.ctx.Radius > 0 {
			probability := 1 / r.ctx.Radius
			kept := int32(0)
			for i := int32(0); i < s.count; i++ {
				if float64(r.rng.Float32()) <= float64(float32(probability)) {
					kept++
				}
			}
			s.count = kept
		}
	case registry.LootLimitCount:
		s.count = r.limitCount(s.count, k.Min, k.Max)
	case registry.LootEnchantedCount:
		level := r.entityLevel(r.ctx.Attacker, k.Enchantment)
		if level == 0 {
			return s
		}
		addition := math.Round(float64(level) * r.numFloat(k.Count))
		s.count += int32(addition)
		if k.Limit > 0 && s.count > k.Limit {
			s.count = k.Limit
		}
	case registry.LootFurnaceSmelt:
		if smelted := furnaceSmelt(k, int32(s.item), s.count); !smelted.Empty() {
			s.item = registry.Item(smelted.ItemID)
			s.count = smelted.Count
		}
	case registry.LootCopyComponents:
		s = r.copyComponents(k, s)
	case registry.LootCopyState:
		if !r.ctx.HasBlock {
			return s
		}
		stack := s.lift()
		props := registry.StackBlockState(stack)
		for _, name := range k.Properties {
			if p, ok := registry.PropNamed(name); ok && registry.StateHas(r.ctx.BlockState, p) {
				props.Set(name, nbt.String(registry.StateValue(r.ctx.BlockState, p)))
			}
		}
		registry.SetStackBlockState(&stack, props)
		s.fold(stack)
	case registry.LootFiltered:
		if s.count <= 0 {
			return s
		}
		id := int32(s.item)
		branch := k.OnFail
		if itemPredicate(k.Predicate, ToolOf(protocol.ItemStack{ItemID: id, Count: s.count,
			Enchantments: s.enchantments, StoredEnchantments: s.stored, Raw: s.modified})) {
			branch = k.OnPass
		}
		if branch != nil {
			return r.function(branch, s)
		}
	case registry.LootDiscard:
		s.count = 0
	case registry.LootFunctionSequence:
		for _, f := range k.Functions {
			s = r.function(f, s)
		}
	case registry.LootFunctionReference:
		r.referencedModifier(k.Name, func(fn registry.LootFunction) { s = r.function(fn, s) })
	case registry.LootSetDamage, registry.LootSetEnchantments,
		registry.LootEnchantRandomly, registry.LootEnchantWithLevels,
		registry.LootSetPotion, registry.LootSetRandomPotion, registry.LootSetRandomDyes, registry.LootSetStewEffect, registry.LootExplorationMap,
		registry.LootSetLore, registry.LootSetCustomData, registry.LootToggleTooltips, registry.LootSetAttributes,
		registry.LootSetContents, registry.LootModifyContents, registry.LootSetBannerPattern, registry.LootSetBookCover, registry.LootSetCustomModelData,
		registry.LootSetFireworkExplosion, registry.LootSetFireworks, registry.LootSetContainerLoot,
		registry.LootSetWritableBookPages, registry.LootSetWrittenBookPages, registry.LootFillPlayerHead,
		registry.LootSetItem, registry.LootCopyCustomData:

		if s.count <= 0 {
			return s
		}
		s.fold(r.apply(f, s.lift(), nil))
	case registry.LootSetComponents:

		if text, ok := k.Set["minecraft:trim"]; ok {
			s.trimMaterial, s.trimPattern, s.hasTrim = parseTrim(text)
		}
		if slices.Contains(k.Remove, "minecraft:trim") {
			s.hasTrim = false
		}
		rest := registry.LootSetComponents{Set: maps.Clone(k.Set), Remove: slices.DeleteFunc(slices.Clone(k.Remove), func(name string) bool {
			return name == "minecraft:trim"
		})}
		delete(rest.Set, "minecraft:trim")
		if s.count > 0 && (len(rest.Set) > 0 || len(rest.Remove) > 0) {
			s.fold(r.apply(rest, s.lift(), nil))
		}
	case registry.LootSetOminousBottleAmplifier:

		s.ominous, s.hasOminous = r.ominousAmplifier(k), true
	case registry.LootSetName:
		name := k.Name
		if k.ItemName {
			s.itemName = &name
		} else {
			s.customName = &name
		}
	case registry.LootCopyName:

		if name, ok := r.ctx.copiedName(k.Source); ok {
			s.customName = name
		}
	case registry.LootSetInstrument:
		if id, ok := r.pickInstrument(k); ok {
			s.instrument, s.hasInstrument = id, true
		}
	}
	return s
}

func (r *lootRoller) ominousAmplifier(k registry.LootSetOminousBottleAmplifier) int32 {
	return min(max(r.numInt(k.Amplifier), 0), 4)
}

func (r *lootRoller) pickInstrument(k registry.LootSetInstrument) (int32, bool) {
	if len(k.Options) == 0 {
		return 0, false
	}
	return registry.InstrumentID(k.Options[r.rng.Int31n(int32(len(k.Options)))])
}

func (r *lootRoller) copyComponents(k registry.LootCopyComponents, s lootStack) lootStack {
	if k.Source != "" && k.Source != "block_entity" {
		return r.copyComponentsFrom(k, s)
	}
	for _, name := range k.Include {
		switch name {
		case "minecraft:container":
			if len(r.ctx.Container) > 0 {
				s.container = r.ctx.Container
			}
		case "minecraft:custom_name":
			if r.ctx.CustomName != nil {
				s.customName = r.ctx.CustomName
			}
		case "minecraft:lock":
			if r.ctx.Lock != nil {
				s.rest.Lock = r.ctx.Lock
			}
		case "minecraft:container_loot":
			if r.ctx.ContainerLoot.Table != "" {
				s.containerLoot = r.ctx.ContainerLoot
			}
		case "minecraft:profile", "minecraft:note_block_sound",
			"minecraft:bees", "minecraft:banner_patterns", "minecraft:pot_decorations":
			if raw, ok := r.ctx.rawComponent(name); ok {
				s.components = append(s.components, raw)
			}
		default:
			if value, ok := r.ctx.Extra[name]; ok {
				var scratch protocol.ItemStack
				if registry.ReadComponent(&scratch, name, value) {
					s.components = append(s.components, scratch.Raw...)
				}
			}
		}
	}
	return s
}

func (r *lootRoller) copyComponentsFrom(k registry.LootCopyComponents, s lootStack) lootStack {
	var entity LootEntity
	switch k.Source {
	case "tool":
		if r.ctx.Tool.Item == "" {
			return s
		}
	case "this":
		entity = r.ctx.This
	case "attacker":
		entity = r.ctx.Attacker
	case "direct_attacker":
		entity = r.ctx.DirectAttacker
	case "attacking_player":
		entity = r.ctx.AttackingPlayer
	case "target_entity":
		entity = r.ctx.Target
	case "interacting_entity":
		entity = r.ctx.Interacting
	}
	if k.Source != "tool" && entity.Type == "" {
		return s
	}
	var held nbt.Compound
	if k.Source == "tool" {
		held = registry.StackComponents(r.ctx.Tool.Stack)
	}
	include := k.Include
	if include == nil {

		if k.Source == "tool" {
			include = slices.Sorted(maps.Keys(held))
		} else {
			include = slices.Sorted(maps.Keys(registry.LootEntityTagComponents))
		}
	}
	for _, name := range include {
		name = registry.Qualify(name)
		if slices.ContainsFunc(k.Exclude, func(x string) bool { return registry.Qualify(x) == name }) {
			continue
		}
		var tag nbt.Tag
		if k.Source == "tool" {
			tag = held[name]
		} else if name == "minecraft:custom_name" && entity.Name != nil {
			tag = protocol.TextTag(*entity.Name)
		} else {
			if entity.Component != nil {
				if value, ok := entity.Component(name); ok {
					tag = nbt.String(value)
				}
			}
			if tag == nil {
				tag, _ = entityTagComponent(entity, name)
			}
		}
		if tag == nil {
			continue
		}
		var scratch protocol.ItemStack
		if !registry.ReadComponent(&scratch, name, tag) {
			continue
		}
		switch name {
		case "minecraft:custom_name":
			s.customName = scratch.CustomName
		case "minecraft:container":
			s.container = scratch.Container
		case "minecraft:enchantments":
			s.enchantments = scratch.Enchantments
		case "minecraft:stored_enchantments":
			s.stored = scratch.StoredEnchantments
		case "minecraft:damage":
			s.damage = scratch.Damage
		default:
			s.components = append(s.components, scratch.Raw...)
		}
	}
	return s
}

func (c *LootContext) rawComponent(name string) (protocol.RawComponent, bool) {
	var id int32
	switch name {
	case "minecraft:profile":
		id = protocol.DataComponentProfile
	case "minecraft:note_block_sound":
		id = protocol.DataComponentNoteBlockSound
	case "minecraft:bees":
		id = protocol.DataComponentBees
	case "minecraft:banner_patterns":
		id = protocol.DataComponentBannerPatterns
	case "minecraft:pot_decorations":
		id = protocol.DataComponentPotDecorations
	default:
		return protocol.RawComponent{}, false
	}
	for _, raw := range c.Components {
		if raw.Type == id {
			return raw, true
		}
	}
	return protocol.RawComponent{}, false
}

func functionConditions(f registry.LootFunction) []registry.LootCondition {
	switch k := f.(type) {
	case registry.LootSetCount:
		return k.Conditions
	case registry.LootApplyBonus:
		return k.Conditions
	case registry.LootExplosionDecay:
		return k.Conditions
	case registry.LootLimitCount:
		return k.Conditions
	case registry.LootEnchantedCount:
		return k.Conditions
	case registry.LootFurnaceSmelt:
		return k.Conditions
	case registry.LootCopyComponents:
		return k.Conditions
	case registry.LootCopyState:
		return k.Conditions
	case registry.LootSetRandomPotion:
		return k.Conditions
	case registry.LootSetRandomDyes:
		return k.Conditions
	case registry.LootSetPotion:
		return k.Conditions
	case registry.LootSetOminousBottleAmplifier:
		return k.Conditions
	case registry.LootSetStewEffect:
		return k.Conditions
	case registry.LootSetInstrument:
		return k.Conditions
	case registry.LootSetDamage:
		return k.Conditions
	case registry.LootSetName:
		return k.Conditions
	case registry.LootSetLore:
		return k.Conditions
	case registry.LootSetCustomData:
		return k.Conditions
	case registry.LootToggleTooltips:
		return k.Conditions
	case registry.LootCopyName:
		return k.Conditions
	case registry.LootSetAttributes:
		return k.Conditions
	case registry.LootExplorationMap:
		return k.Conditions
	case registry.LootSetEnchantments:
		return k.Conditions
	case registry.LootEnchantRandomly:
		return k.Conditions
	case registry.LootEnchantWithLevels:
		return k.Conditions
	case registry.LootSetItem:
		return k.Conditions
	case registry.LootSetComponents:
		return k.Conditions
	case registry.LootCopyCustomData:
		return k.Conditions
	case registry.LootSetContents:
		return k.Conditions
	case registry.LootFiltered:
		return k.Conditions
	case registry.LootDiscard:
		return k.Conditions
	case registry.LootModifyContents:
		return k.Conditions
	case registry.LootSetBannerPattern:
		return k.Conditions
	case registry.LootSetBookCover:
		return k.Conditions
	case registry.LootSetCustomModelData:
		return k.Conditions
	case registry.LootSetFireworkExplosion:
		return k.Conditions
	case registry.LootSetFireworks:
		return k.Conditions
	case registry.LootSetContainerLoot:
		return k.Conditions
	case registry.LootSetWritableBookPages:
		return k.Conditions
	case registry.LootSetWrittenBookPages:
		return k.Conditions
	case registry.LootFillPlayerHead:
		return k.Conditions
	case registry.LootFunctionReference:
		return k.Conditions
	}
	return nil
}

func (r *lootRoller) referencedModifier(name string, run func(registry.LootFunction)) {
	fn, ok := registry.FindItemModifier(name)
	if !ok || r.modifiers[name] {
		return
	}
	if r.modifiers == nil {
		r.modifiers = map[string]bool{}
	}
	r.modifiers[name] = true
	defer delete(r.modifiers, name)
	run(fn)
}

var blockLootTables = func() (t [registry.BlockCount]string) {
	for b := range registry.Block(registry.BlockCount) {
		name := b.Name()
		if standing, ok := registry.StandingVariant(name); ok {
			name = standing
		}
		t[b] = "minecraft:blocks/" + strings.TrimPrefix(name, "minecraft:")
	}
	return
}()

func BlockLootTable(b registry.Block) string {
	if b >= registry.BlockCount {
		return ""
	}
	return blockLootTables[b]
}

func EntityLootTable(entityType string) string {
	return "minecraft:entities/" + strings.TrimPrefix(entityType, "minecraft:")
}

func parseTrim(text string) (material, pattern int32, ok bool) {
	tag, _, err := nbt.ParseValueTag(text)
	if err != nil {
		return 0, 0, false
	}
	value, isMap := tag.(nbt.Compound)
	if !isMap {
		return 0, 0, false
	}
	m, _ := nbt.Get[nbt.String](value, "material")
	p, _ := nbt.Get[nbt.String](value, "pattern")
	material, okM := registryEntryID("minecraft:trim_material", registry.Qualify(string(m)))
	pattern, okP := registryEntryID("minecraft:trim_pattern", registry.Qualify(string(p)))
	return material, pattern, okM && okP
}

func registryEntryID(reg, name string) (int32, bool) {
	r, _ := registry.Get(reg)
	if i := r.ID(name); i >= 0 {
		return i, true
	}
	return 0, false
}

func (c *LootContext) copiedName(source string) (*protocol.Text, bool) {
	if source == "block_entity" {
		return c.CustomName, c.HasBlock
	}
	e, ok := c.entity(source)
	return e.Name, ok
}

func (c *LootContext) nbtSource(source registry.LootNBTSource) nbt.Compound {
	read := c.BlockEntity
	switch {
	case source.Storage != "":
		if c.Level == nil {
			return nil
		}
		return c.Level.Storage(source.Storage)
	case source.Target != "block_entity":
		e, _ := c.entity(source.Target)
		read = e.NBT
	}
	if read == nil {
		return nil
	}
	return read()
}

func (c *LootContext) entity(target string) (LootEntity, bool) {
	var e LootEntity
	switch target {
	case "this":
		e = c.This
	case "attacker":
		e = c.Attacker
	case "attacking_player":
		e = c.AttackingPlayer
		if e.Type == "" && c.Attacker.Type == "minecraft:player" {
			e = c.Attacker
		}
	case "direct_attacker":
		e = c.DirectAttacker
	case "target_entity":
		e = c.Target
	case "interacting_entity":
		e = c.Interacting
	}
	return e, e.Type != ""
}

func entityPlaceMatch(p registry.LootEntityPredicate, e LootEntity, facts LootFacts, ctx *LootContext) bool {
	if p.Location != nil || p.SteppingOn != nil || p.MovementAffectedBy != nil || p.Distance != nil {
		pl := e.Place
		if pl == nil {
			return false
		}
		if p.Location != nil && !locationAtBlock(*p.Location, ctx, pl.X, pl.Y, pl.Z) {
			return false
		}
		if p.SteppingOn != nil && (!pl.OnGround || !locationAtBlock(*p.SteppingOn, ctx, float64(pl.OnPos[0]), float64(pl.OnPos[1]), float64(pl.OnPos[2]))) {
			return false
		}
		if p.MovementAffectedBy != nil && !locationAtBlock(*p.MovementAffectedBy, ctx, float64(pl.AffectingPos[0]), float64(pl.AffectingPos[1]), float64(pl.AffectingPos[2])) {
			return false
		}
		if p.Distance != nil {
			if ctx == nil || !ctx.HasOrigin {
				return false
			}
			if !p.Distance.Matches(float32(ctx.Origin[0]-pl.X), float32(ctx.Origin[1]-pl.Y), float32(ctx.Origin[2]-pl.Z)) {
				return false
			}
		}
	}
	if m := p.Movement; m != nil {
		x, y, z := facts.Movement[0]*20, facts.Movement[1]*20, facts.Movement[2]*20
		if !m.X.Matches(x) || !m.Y.Matches(y) || !m.Z.Matches(z) || !m.Speed.MatchesSqr(x*x+y*y+z*z) ||
			!m.HorizontalSpeed.MatchesSqr(x*x+z*z) || !m.VerticalSpeed.Matches(math.Abs(y)) || !m.FallDistance.Matches(facts.FallDistance) {
			return false
		}
	}
	for _, s := range p.Slots {
		if e.Slot == nil {
			return false
		}
		stacks, _ := e.Slot(s.Slots)
		if !slices.ContainsFunc(stacks, func(t LootTool) bool { return itemPredicate(s.Item, t) }) {
			return false
		}
	}
	return true
}

func locationAt(k registry.LootLocationCheck, ctx *LootContext, x, y, z float64, off [3]int32, inPlay bool) bool {
	if ctx == nil {
		return false
	}
	if k.Position != nil && !(k.Position[0].Matches(x) && k.Position[1].Matches(y) && k.Position[2].Matches(z)) {
		return false
	}
	var loc LocationReader
	if at, ok := ctx.Level.(interface{ Location() LocationReader }); ok {
		loc = at.Location()
	}
	if k.Dimension != "" && (loc == nil || loc.DimensionName() != k.Dimension) {
		return false
	}
	bx, by, bz := BlockOf(x), BlockOf(y), BlockOf(z)

	loaded := loc != nil && loc.LoadedAt(bx, by, bz)
	if len(k.Biomes) > 0 && (ctx.BiomeAt == nil || !slices.Contains(k.Biomes, ctx.BiomeAt(off[0], off[1], off[2]))) {
		return false
	}
	if k.Structures != nil && (!loaded || !loc.StructureHasPieceAt(bx, by, bz, k.Structures)) {
		return false
	}
	if k.Smokey != nil && (!loaded || loc.SmokeyAt(bx, by, bz) != *k.Smokey) {
		return false
	}
	if k.Light != nil && !(loaded && k.Light.Matches(float64(loc.MaxLocalRawLightAt(bx, by, bz)))) {
		return false
	}
	if hasBlockPredicate(k) && !blockPartMatches(k, ctx, loc, loaded, [3]int32{bx, by, bz}, off, inPlay) {
		return false
	}
	if k.Fluid != nil && (!loaded || !fluidMatches(*k.Fluid, loc, bx, by, bz)) {
		return false
	}
	return k.CanSeeSky == nil || (loc != nil && loc.CanSeeSky(bx, by, bz) == *k.CanSeeSky)
}

func hasBlockPredicate(k registry.LootLocationCheck) bool {
	return k.Block != "" || k.Blocks != nil || k.Properties != nil || k.BlockNBT != nil || k.BlockComponents != nil
}

func blockPartMatches(k registry.LootLocationCheck, ctx *LootContext, loc LocationReader, loaded bool, pos, off [3]int32, inPlay bool) bool {
	if loc != nil && !loaded {
		return false
	}
	if k.Block != "" || k.Blocks != nil || len(k.Properties) > 0 {
		if inPlay {
			if !locationBlockStateMatches(ctx.BlockState, k) {
				return false
			}
		} else if ctx.BlockAt == nil || !locationBlockStateMatches(ctx.BlockAt(off[0], off[1], off[2]), k) {
			return false
		}
	}
	if k.BlockNBT != nil {
		if loc == nil {
			return false
		}
		data, ok := loc.BlockEntityData(pos[0], pos[1], pos[2])
		if !ok || !nbt.Matches(k.BlockNBT, data) {
			return false
		}
	}
	if k.BlockComponents != nil {
		if loc == nil {
			return false
		}
		stack, ok := loc.BlockEntityComponents(pos[0], pos[1], pos[2])
		if !ok || !k.BlockComponents.Matches(stack) {
			return false
		}
	}
	return true
}

func fluidMatches(k registry.LootFluidCheck, loc LocationReader, x, y, z int32) bool {
	id, amount, falling := loc.FluidAt(x, y, z)
	if k.Fluids != nil && !slices.Contains(k.Fluids, id) {
		return false
	}
	for _, p := range k.Properties {
		switch p.Key {
		case "falling":
			if p.Value != strconv.FormatBool(falling) {
				return false
			}
		case "level":
			if id == "minecraft:empty" || id == "minecraft:water" || id == "minecraft:lava" || p.Value != strconv.Itoa(amount) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func locationAtBlock(k registry.LootLocationCheck, ctx *LootContext, x, y, z float64) bool {
	if ctx == nil {
		return false
	}
	off := [3]int32{BlockOf(x) - BlockOf(ctx.Origin[0]), BlockOf(y) - BlockOf(ctx.Origin[1]), BlockOf(z) - BlockOf(ctx.Origin[2])}
	if !ctx.HasOrigin && (k.Block != "" || k.Blocks != nil || len(k.Properties) > 0 || len(k.Biomes) > 0) {
		return false
	}
	return locationAt(k, ctx, x, y, z, off, false)
}

func (r *lootRoller) damageSource(k registry.LootDamageSource) bool {
	level, _ := r.ctx.Level.(*lootLevelAt)
	if r.ctx.DamageType == 0 || !r.ctx.HasOrigin && (level == nil || !level.origin) {
		return false
	}
	if k.DamageTypes != nil {
		if !k.DamageTypes.Contains(r.ctx.DamageType) || k.DirectType != "" && r.ctx.DirectAttacker.Type != k.DirectType {
			return false
		}
	} else if k.SourceType != "" &&
		(r.ctx.Attacker.Type != k.SourceType || k.FrogVariant != "" && r.ctx.Attacker.FrogVariant != k.FrogVariant) {
		return false
	}
	for _, t := range k.Tags {
		if t.Set.Contains(r.ctx.DamageType) != t.Expected {
			return false
		}
	}
	if k.IsDirect != nil && *k.IsDirect != !r.ctx.Indirect {
		return false
	}
	for _, t := range []struct {
		p *registry.LootEntityPredicate
		e LootEntity
	}{{k.Direct, r.ctx.DirectAttacker}, {k.Source, r.ctx.Attacker}} {
		if t.p != nil && (t.e.Type == "" || !entityPredicate(*t.p, t.e, r.ctx)) {
			return false
		}
	}
	return true
}
