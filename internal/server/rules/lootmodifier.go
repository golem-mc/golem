package rules

import (
	"maps"
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type ComponentPatch func(stack *protocol.ItemStack, name, value string, remove bool) bool

var componentPatch ComponentPatch

func SetComponentPatch(p ComponentPatch) { componentPatch = p }

type CustomDataCopy func(source nbt.Compound, ops []registry.LootCopyOp, stack *protocol.ItemStack)

var customDataCopy CustomDataCopy

func SetCustomDataCopy(c CustomDataCopy) { customDataCopy = c }

func ApplyItemModifierIn(fn registry.LootFunction, stack protocol.ItemStack, rng LootRand, patch ComponentPatch, ctx *LootContext) protocol.ItemStack {
	if ctx == nil {
		ctx = &LootContext{}
	}
	r := &lootRoller{ctx: ctx, rng: rng}
	stack = r.modify(fn, stack, patch)
	if stack.Empty() {
		return protocol.ItemStack{}
	}
	if max := registry.StackMaxStackSize(stack); stack.Count > max {
		stack.Count = max
	}
	return stack
}

func ApplyTradeModifiers(functions []registry.LootFunction, stack protocol.ItemStack, rng LootRand, ctx *LootContext) (protocol.ItemStack, int32) {
	var cost int32
	if ctx == nil {
		ctx = &LootContext{}
	}
	r := &lootRoller{ctx: ctx, rng: rng, additionalCost: &cost}
	for _, fn := range functions {
		stack = r.modify(fn, stack, nil)
		if stack.Empty() {
			break
		}
	}
	return stack, cost
}

func (r *lootRoller) modify(fn registry.LootFunction, s protocol.ItemStack, patch ComponentPatch) protocol.ItemStack {
	if seq, ok := fn.(registry.LootFunctionSequence); ok {
		for _, f := range seq.Functions {
			s = r.modify(f, s, patch)
		}
		return s
	}
	if s.Empty() || !r.conditions(functionConditions(fn)) {
		return s
	}
	return r.apply(fn, s, patch)
}

func (r *lootRoller) apply(fn registry.LootFunction, s protocol.ItemStack, patch ComponentPatch) protocol.ItemStack {
	switch k := fn.(type) {
	case registry.LootExplorationMap:

		if r.ctx.ExplorationMap != nil {
			r.ctx.ExplorationMap(k, &s)
		}
	case registry.LootSetPotion:
		if id, ok := registry.PotionID(k.Potion); ok {
			setLootPotion(&s, id)
		}
	case registry.LootSetRandomPotion:
		options := k.Options
		if options == nil {
			for id := int32(0); ; id++ {
				name, ok := registry.PotionName(id)
				if !ok {
					break
				}
				options = append(options, name)
			}
		}
		if len(options) > 0 {
			if id, ok := registry.PotionID(options[r.rng.Intn(len(options))]); ok {
				setLootPotion(&s, id)
			}
		}
	case registry.LootSetRandomDyes:
		count := r.numInt(k.Count)
		if count <= 0 {
			return s
		}
		dyes := make([]int, count)
		for i := range dyes {
			dyes[i] = r.rng.Intn(len(registry.DyeNames))
		}
		s = registry.ApplyDyes(s, dyes)
	case registry.LootSetStewEffect:
		if registry.Item(s.ItemID) != registry.ItemSuspiciousStew || len(k.Effects) == 0 {
			return s
		}
		e := k.Effects[r.rng.Int31n(int32(len(k.Effects)))]
		if id, ok := registry.MobEffectID(e.Effect); ok {
			duration := r.numInt(e.Duration)
			if !registry.MobEffectOf(id).Instant {
				duration *= 20
			}
			s.SetSuspiciousStewEffects(append(s.SuspiciousStewEffectsOf(), protocol.StewEffect{Effect: id, Duration: duration}))
		}
	case registry.LootSetInstrument:
		if id, ok := r.pickInstrument(k); ok {
			s.SetInstrument(id)
		}
	case registry.LootSetCount:
		base := int32(0)
		if k.Add {
			base = s.Count
		}
		s.Count = base + r.numInt(k.Count)
	case registry.LootLimitCount:
		s.Count = r.limitCount(s.Count, k.Min, k.Max)
	case registry.LootSetDamage:

		if !registry.StackDamageable(s) {
			return s
		}
		maxDamage := registry.StackMaxDamage(s)
		base := float32(0)
		if k.Add {
			base = 1 - float32(s.Damage)/float32(maxDamage)
		}
		left := min(max(float32(r.numFloat(k.Damage))+base, 0), 1)
		s.Damage = min(max(int32(math.Floor(float64((1-left)*float32(maxDamage)))), 0), maxDamage)
	case registry.LootSetName:
		if k.ItemName {
			s.SetItemName(r.resolveText(k.Entity, k.Name))
			break
		}
		name := r.resolveText(k.Entity, k.Name)
		s.CustomName = &name
	case registry.LootSetLore:
		s = r.setLore(k, s)
	case registry.LootSetCustomData:
		s = setCustomData(k, s)
	case registry.LootToggleTooltips:
		s = toggleTooltips(k, s)
	case registry.LootSetAttributes:
		s = r.setAttributes(k, s)
	case registry.LootSetOminousBottleAmplifier:
		s.SetOminousBottleAmplifier(r.ominousAmplifier(k))
	case registry.LootCopyComponents:
		var ls lootStack
		ls.fold(s)
		ls = r.copyComponents(k, ls)
		s = ls.lift()
		s.Raw = append(slices.Clone(ls.components), ls.modified...)
	case registry.LootCopyName:

		if name, ok := r.ctx.copiedName(k.Source); ok {
			s.CustomName = name
		}
	case registry.LootSetEnchantments:
		s = transmuteBook(s)
		if !canStoreEnchantments(s) {
			return s
		}
		levels := enchantLevels(&s)
		for _, enchName := range slices.Sorted(maps.Keys(k.Enchantments)) {
			id, ok := registry.EnchantmentID(enchName)
			if !ok {
				continue
			}
			level := r.numInt(k.Enchantments[enchName])
			if k.Add {
				level += levels[id]
			}
			level = min(max(level, 0), 255)
			if level == 0 {
				delete(levels, id)
				continue
			}
			levels[id] = level
		}
		setEnchantTarget(&s, levels)
	case registry.LootEnchantRandomly:
		s = r.enchantRandomly(k, s)
	case registry.LootEnchantWithLevels:
		s = r.enchantWithLevels(k, s)
	case registry.LootSetItem:
		if id, ok := registry.ItemID(k.Item); ok {
			s.ItemID = id
		}
	case registry.LootSetComponents:
		if patch == nil {
			patch = componentPatch
		}
		if patch == nil {
			return s
		}
		for _, name := range k.Remove {
			patch(&s, name, "", true)
		}
		for _, name := range slices.Sorted(maps.Keys(k.Set)) {
			patch(&s, name, k.Set[name], false)
		}
	case registry.LootCopyCustomData:
		if source := r.ctx.nbtSource(k.Source); source != nil && customDataCopy != nil {
			customDataCopy(source, k.Ops, &s)
		}
	case registry.LootSetContents:
		s = r.setContents(k, s)
	case registry.LootModifyContents:
		s = r.modifyContents(k, s, patch)
	case registry.LootFunctionReference:
		r.referencedModifier(k.Name, func(fn registry.LootFunction) { s = r.modify(fn, s, patch) })
	case registry.LootSetBannerPattern:
		s = setBannerPattern(k, s)
	case registry.LootSetBookCover:
		s = setBookCover(k, s)
	case registry.LootSetCustomModelData:
		s = r.setCustomModelData(k, s)
	case registry.LootSetFireworkExplosion:
		s = setFireworkExplosion(k, s)
	case registry.LootSetFireworks:
		s = setFireworks(k, s)
	case registry.LootSetContainerLoot:

		s.ContainerLoot = protocol.ContainerLoot{Table: k.Table, Seed: k.Seed}
	case registry.LootSetWritableBookPages:
		s = setWritableBookPages(k, s)
	case registry.LootSetWrittenBookPages:
		s = setWrittenBookPages(k, s)
	case registry.LootFillPlayerHead:
		s = r.fillPlayerHead(k, s)
	case registry.LootFiltered:
		branch := k.OnFail
		if itemPredicate(k.Predicate, ToolOf(s)) {
			branch = k.OnPass
		}
		if branch != nil {
			s = r.modify(branch, s, patch)
		}
	case registry.LootFurnaceSmelt:
		if smelted := furnaceSmelt(k, s.ItemID, s.Count); !smelted.Empty() {
			s = smelted
		}
	case registry.LootDiscard:
		return protocol.ItemStack{}
	}
	return s
}

func furnaceSmelt(k registry.LootFurnaceSmelt, item, count int32) protocol.ItemStack {
	smelted := registry.SmeltingResult(protocol.ItemStack{ItemID: item, Count: count})
	if smelted.Empty() {
		return smelted
	}
	n := smelted.Count
	if k.UseInputCount {
		n *= count
	}
	smelted.Count = min(n, registry.StackMaxStackSize(smelted))
	return smelted
}

func (r *lootRoller) setContents(k registry.LootSetContents, s protocol.ItemStack) protocol.ItemStack {
	var contents []protocol.ItemStack
	var functions [8][]registry.LootFunction
	out := lootOutput{functions: functions[:0], stacks: &contents}
	var small [4]lootCandidate
	for _, entry := range k.Entries {
		_, candidates := r.expand(entry, small[:0])
		for _, c := range candidates {
			r.create(c, out)
		}
	}
	switch k.Component {
	case "minecraft:container":
		s.SetContainer(contents)
	case "minecraft:bundle_contents":
		s.SetBundleContents(contents)
	case "minecraft:charged_projectiles":
		s.SetChargedProjectiles(contents)
	}
	return s
}

func (r *lootRoller) enchantRandomly(k registry.LootEnchantRandomly, s protocol.ItemStack) protocol.ItemStack {
	book := isPlainBook(s)
	var pool []int32
	for _, id := range enchantmentOptions(k.Options, k.OptionsTag) {
		def, ok := registry.EnchantmentEffectsByID(id)
		if !ok {
			continue
		}
		if !book && k.OnlyCompatible && !def.Supports(registry.Item(s.ItemID)) {
			continue
		}
		pool = append(pool, id)
	}
	if len(pool) == 0 {
		return s
	}
	id := pool[r.rng.Intn(len(pool))]
	def, _ := registry.EnchantmentEffectsByID(id)
	level := int32(1)
	if def.MaxLevel > 1 {
		level += r.rng.Int31n(def.MaxLevel)
	}
	if book {
		s = freshEnchantedBook()
	}
	upgradeEnchantment(&s, id, level)
	if k.IncludeAdditionalCost && r.additionalCost != nil {
		*r.additionalCost = 2 + int32(r.rng.Intn(5+int(level)*10)) + 3*level
	}
	return s
}

func (r *lootRoller) enchantWithLevels(k registry.LootEnchantWithLevels, s protocol.ItemStack) protocol.ItemStack {
	cost := int(r.numInt(k.Levels))
	s = EnchantWithLevels(lootEnchantRand{r.rng}, s, cost, enchantmentOptions(k.Options, k.OptionsTag))
	if k.IncludeAdditionalCost && r.additionalCost != nil && !s.Empty() && cost > 0 {
		*r.additionalCost = int32(cost)
	}
	return s
}

func EnchantWithLevels(r EnchantRandom, s protocol.ItemStack, cost int, candidates []int32) protocol.ItemStack {
	offers := SelectEnchantment(r, s, cost, candidates)
	if isPlainBook(s) {
		s = freshEnchantedBook()
	}
	for _, o := range offers {
		upgradeEnchantment(&s, o.Enchantment, o.Level)
	}
	return s
}

func enchantmentOptions(names []string, tag string) []int32 {
	if tag != "" {
		return registry.EnchantmentTagIDs(tag)
	}
	var ids []int32
	if names == nil {
		for id := int32(0); ; id++ {
			if _, ok := registry.EnchantmentName(id); !ok {
				return ids
			}
			ids = append(ids, id)
		}
	}
	for _, name := range names {
		if id, ok := registry.EnchantmentID(name); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

func transmuteBook(s protocol.ItemStack) protocol.ItemStack {
	if isPlainBook(s) {
		s.ItemID = int32(registry.ItemEnchantedBook)
	}
	return s
}

func freshEnchantedBook() protocol.ItemStack {
	return protocol.ItemStack{ItemID: int32(registry.ItemEnchantedBook), Count: 1}
}

func enchantLevels(s *protocol.ItemStack) map[int32]int32 {
	levels := maps.Clone(enchantTarget(s))
	if levels == nil {
		levels = map[int32]int32{}
	}
	return levels
}

func enchantTarget(s *protocol.ItemStack) map[int32]int32 {
	if isEnchantedBook(*s) {
		return s.StoredEnchantments
	}
	return s.Enchantments
}

func setEnchantTarget(s *protocol.ItemStack, levels map[int32]int32) {
	if len(levels) == 0 {
		levels = nil
	}
	if isEnchantedBook(*s) {
		s.SetEnchantments(true, levels)
		return
	}
	s.SetEnchantments(false, levels)
}

func upgradeEnchantment(s *protocol.ItemStack, id, level int32) {
	if level <= 0 || !canStoreEnchantments(*s) {
		return
	}
	levels := enchantLevels(s)
	levels[id] = max(levels[id], min(level, 255))
	setEnchantTarget(s, levels)
}

func setLootPotion(s *protocol.ItemStack, id int32) {
	contents, _ := s.PotionContentsOf()
	contents.Potion = id
	s.SetPotionContents(contents)
}
