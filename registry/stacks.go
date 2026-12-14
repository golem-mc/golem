package registry

import (
	"slices"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

// StackTag writes one stack as a file stores it.
func StackTag(stack protocol.ItemStack) *nbt.OrderedCompound {
	entry := nbt.NewOrderedCompound(3)
	putStackTag(entry, stack)
	return entry
}

func templateTag(stack protocol.ItemStack) *nbt.OrderedCompound {
	entry := nbt.NewOrderedCompound(3)
	name, _ := ItemName(stack.ItemID)
	entry.Set("id", nbt.String(name))
	if stack.Count != 1 {
		entry.Set("count", nbt.Int(stack.Count))
	}
	if components := stackComponentsTag(stack); components != nil {
		entry.Set("components", components)
	}
	return entry
}

// SlottedStackTag writes ItemStackWithSlot.CODEC, inserting Slot before the stack fields.
func SlottedStackTag(slot int, stack protocol.ItemStack) *nbt.OrderedCompound {
	entry := nbt.NewOrderedCompound(4)
	entry.Set("Slot", nbt.Byte(slot))
	putStackTag(entry, stack)
	return entry
}

func putStackTag(entry nbt.CompoundTag, stack protocol.ItemStack) {
	name, _ := ItemName(stack.ItemID)
	entry.Set("id", nbt.String(name))
	entry.Set("count", nbt.Int(stack.Count))
	if components := stackComponentsTag(stack); components != nil {
		entry.Set("components", components)
	}
}

// PutSlottedItems writes a container's filled slots under tag's "Items", each stack with its Slot.
func PutSlottedItems(tag nbt.CompoundTag, slots []protocol.ItemStack, alsoWhenEmpty bool) {
	items := make([]nbt.Tag, 0, len(slots))
	for slot, stack := range slots {
		if stack.Empty() {
			continue
		}
		items = append(items, SlottedStackTag(slot, stack))
	}
	if len(items) > 0 || alsoWhenEmpty {
		tag.Set("Items", nbt.List{Elem: nbt.TypeCompound, Items: items})
	}
}

// LoadSlottedItems fills slots from tag's "Items", skipping an entry whose Slot is past the slots or whose stack does not read; a missing Slot is 0.
func LoadSlottedItems(tag nbt.Compound, slots []protocol.ItemStack) {
	items, _ := nbt.Get[nbt.List](tag, "Items")
	for _, entry := range items.Items {
		item, ok := nbt.CompoundView(entry)
		if !ok {
			continue
		}
		slot, _ := nbt.ByteValue(item["Slot"])
		if int(uint8(slot)) >= len(slots) {
			continue
		}
		if stack, ok := StoredContainerStack(item); ok {
			slots[uint8(slot)] = stack
		}
	}
}

// StackComponents is stackComponentsTag's entries, for callers that index them by name; nil when there are none, the key then left out.
func StackComponents(stack protocol.ItemStack) nbt.Compound {
	if tag := stackComponentsTag(stack); tag != nil {
		return tag.Entries()
	}
	return nil
}

func stackComponentsTag(stack protocol.ItemStack) *nbt.OrderedCompound {
	if !stack.HasPatch() {
		return nil
	}
	components := stackComponentsMap(stack)
	if components == nil {
		return nil
	}
	byID := make(map[int32]string, len(components))
	var ids []int32
	var unnamed []string
	for _, name := range nbt.HashOrderedKeys(components) {
		id, ok := ComponentID(strings.TrimPrefix(name, "!"))
		if !ok {
			unnamed = append(unnamed, name)
			continue
		}
		byID[id] = name
		ids = append(ids, id)
	}
	tag := nbt.NewOrderedCompound(len(components))
	for _, id := range stack.PatchOrdered(ids) {
		tag.Set(byID[id], components[byID[id]])
	}
	for _, name := range unnamed {
		tag.Set(name, components[name])
	}
	return tag
}

func stackComponentsMap(stack protocol.ItemStack) nbt.Compound {
	components := nbt.Compound{}
	if stack.Damage > 0 || stack.KeptEmpty(protocol.DataComponentDamage) {
		components["minecraft:damage"] = nbt.Int(stack.Damage)
	}
	putUnit(components, "minecraft:unbreakable", stack.Unbreakable)
	putUnit(components, "minecraft:intangible_projectile", stack.Intangible)
	if name, ok := stack.ItemNameOf(); ok {
		components["minecraft:item_name"] = protocol.TextTag(name)
	}
	if stack.CustomName != nil {
		components["minecraft:custom_name"] = protocol.TextTag(*stack.CustomName)
	}
	if len(stack.Enchantments) > 0 {
		components["minecraft:enchantments"] = enchantmentsTag(stack, false)
	}
	if stack.RepairCost > 0 {
		components["minecraft:repair_cost"] = nbt.Int(stack.RepairCost)
	}
	switch stack.GlintOverride {
	case protocol.GlintShown, protocol.GlintHidden:
		components["minecraft:enchantment_glint_override"] = protocol.BoolTag(stack.GlintOverride == protocol.GlintShown)
	}
	if lock := LockTag(stack.Lock); lock != nil {
		components["minecraft:lock"] = lock
	}
	if len(stack.DebugStick) > 0 || stack.KeptEmpty(protocol.DataComponentDebugStickState) {
		components["minecraft:debug_stick_state"] = stack.DebugStickTag()
	}
	if len(stack.Recipes) > 0 || stack.KeptEmpty(protocol.DataComponentRecipes) {
		names := make([]nbt.Tag, len(stack.Recipes))
		for i, name := range stack.Recipes {
			names[i] = nbt.String(name)
		}
		components["minecraft:recipes"] = nbt.List{Elem: nbt.TypeString, Items: names}
	}
	if len(stack.StoredEnchantments) > 0 || stack.KeptEmpty(protocol.DataComponentStoredEnchantments) {
		components["minecraft:stored_enchantments"] = enchantmentsTag(stack, true)
	}
	if stack.Container != nil {
		components["minecraft:container"] = containerTag(stack.Container)
	}
	if lines := stack.LoreOf(); lines != nil {
		components["minecraft:lore"] = loreTag(lines)
	}
	if entries, ok := stack.AttributeModifiersOf(); ok {
		if tag, ok := attributeModifiersTag(entries); ok {
			components["minecraft:attribute_modifiers"] = tag
		}
	}
	if tag := stack.CustomDataTag(); tag != nil {
		components["minecraft:custom_data"] = tag
	}
	if tag := stack.BucketEntityDataTag(); tag != nil {
		components["minecraft:bucket_entity_data"] = tag
	}
	if content, ok := stack.SulfurCubeContent(); ok {
		components["minecraft:sulfur_cube_content"] = templateTag(content)
	}
	if contents, ok := stack.BundleContentsOf(); ok {
		components["minecraft:bundle_contents"] = bundleContentsTag(contents)
	}
	if loaded, ok := stack.ChargedProjectilesOf(); ok {
		components["minecraft:charged_projectiles"] = bundleContentsTag(loaded)
	}
	if tag, ok := potionContentsTag(stack); ok {
		components["minecraft:potion_contents"] = tag
	}
	if rgb, ok := stack.DyedColorOf(); ok {
		components["minecraft:dyed_color"] = nbt.Int(rgb)
	}
	if effects := stack.SuspiciousStewEffectsOf(); len(effects) > 0 || keptEmptyRaw(stack, protocol.DataComponentSuspiciousStew) {
		entries := make([]nbt.Tag, 0, len(effects))
		for _, effect := range effects {
			name := MobEffectName(effect.Effect)
			if name == "" {
				continue
			}
			entry := &nbt.OrderedCompound{}
			entry.Set("id", nbt.String(name))
			entry.Set("duration", nbt.Int(effect.Duration))
			entries = append(entries, entry)
		}
		components["minecraft:suspicious_stew_effects"] = nbt.List{Elem: nbt.TypeCompound, Items: entries}
	}
	if tracker, ok := stack.LodestoneTrackerOf(); ok {
		components["minecraft:lodestone_tracker"] = lodestoneTrackerTag(tracker)
	}
	if props, ok := stack.BlockStatePropertiesTag(); ok {
		components["minecraft:block_state"] = props
	}
	if layers, ok := stack.BannerPatternsOf(); ok && (len(layers) > 0 || itemPrototypeValue(stack.ItemID, protocol.DataComponentBannerPatterns) == nil) {
		components["minecraft:banner_patterns"] = BannerPatternsTag(layers)
	}
	if dye, ok := stack.BaseColorOf(); ok {
		components["minecraft:base_color"] = nbt.String(DyeNames[dye])
	}
	if profile, ok := stack.ProfileTag(); ok {
		components["minecraft:profile"] = profile
	}
	withJukeboxPlayableTag(components, stack)
	withBlockTransformerTag(components, stack)
	if sound, ok := stack.NoteBlockSoundOf(); ok {
		components["minecraft:note_block_sound"] = nbt.String(sound)
	}
	if sides, ok := stack.PotDecorationsOf(); ok {
		components["minecraft:pot_decorations"] = PotDecorationsTag(sides)
	}
	if bees, ok := stack.BeesOf(); ok {
		components["minecraft:bees"] = BeesTag(bees)
	}
	for _, side := range [...]struct {
		front bool
		name  string
	}{{true, "minecraft:sign_text_front"}, {false, "minecraft:sign_text_back"}} {
		if text, ok := stack.SignTextOf(side.front); ok {
			components[side.name] = SignTextTag(text)
		}
	}
	putUnit(components, "minecraft:waxed", stack.Waxed())
	if len(stack.MapDecorations) > 0 || stack.KeptEmpty(protocol.DataComponentMapDecorations) {
		components["minecraft:map_decorations"] = stack.MapDecorationsTag()
	}
	if id, ok := stack.MapIDOf(); ok {
		components["minecraft:map_id"] = nbt.Int(id)
	}
	if amplifier, ok := stack.OminousBottleAmplifier(); ok && slices.ContainsFunc(stack.Raw, func(raw protocol.RawComponent) bool {
		return raw.Type == protocol.DataComponentOminousBottleAmplifier
	}) {
		components["minecraft:ominous_bottle_amplifier"] = nbt.Int(amplifier)
	}
	if d, ok := stack.CustomModelDataOf(); ok {
		components["minecraft:custom_model_data"] = customModelDataTag(d)
	}
	if stack.ContainerLoot.Table != "" {
		components["minecraft:container_loot"] = containerLootTag(stack.ContainerLoot)
	}
	if book, ok := stack.WritableBookOf(); ok {
		components["minecraft:writable_book_content"] = writableBookTag(book)
	}
	if book, ok := stack.WrittenBookOf(); ok {
		components["minecraft:written_book_content"] = writtenBookTag(book)
	}
	if e, ok := stack.EquippableOf(); ok {
		components["minecraft:equippable"] = equippableTag(e)
	}
	if tool, ok := stack.ToolOf(); ok {
		components["minecraft:tool"] = toolTag(tool)
	}
	withConsumableTags(components, stack)
	withCompostableTag(components, stack)
	withFuelTags(components, stack)
	withRecordTags(components, stack)
	withMaxStackSizeTag(components, stack)
	withPropTags(components, stack)
	withBlocksAndWeaponTags(components, stack)
	withAttackRangeTag(components, stack)
	withProtectionTags(components, stack)
	for _, name := range stack.RemovedNames() {
		components["!"+name] = nbt.Compound{}
	}
	if tag, ok := fireworksTag(stack); ok {
		components["minecraft:fireworks"] = tag
	}
	if e, ok := stack.FireworkExplosionOf(); ok {
		components["minecraft:firework_explosion"] = fireworkExplosionTag(e)
	}
	putVariantComponents(stack, components)
	putAdventureAndEntityData(stack, components)
	addDisplayComponents(stack, components)
	if len(components) == 0 {
		return nil
	}
	return components
}

func putUnit(components nbt.Compound, name string, set bool) {
	if !set {
		return
	}
	components[name] = nbt.Compound{}
}

func bundleContentsTag(contents []protocol.ItemStack) nbt.List {
	items := make([]nbt.Tag, 0, len(contents))
	for _, entry := range contents {
		items = append(items, templateTag(entry))
	}
	return nbt.List{Elem: tagElem(items), Items: items}
}

func potionContentsTag(stack protocol.ItemStack) (*nbt.OrderedCompound, bool) {
	contents, ok := stack.PotionContentsOf()
	if !ok {
		return nil, false
	}
	return PotionContentsTag(contents)
}

// PotionContentsTag writes potion contents in their NBT codec shape; false when they name a potion or effect this version's registry lacks.
func PotionContentsTag(contents protocol.PotionContents) (*nbt.OrderedCompound, bool) {
	tag := &nbt.OrderedCompound{}
	if contents.Potion != protocol.NoPotion {
		name, ok := PotionName(contents.Potion)
		if !ok {
			return nil, false
		}
		tag.Set("potion", nbt.String(name))
	}
	if contents.CustomColor != nil {
		tag.Set("custom_color", nbt.Int(*contents.CustomColor))
	}
	if len(contents.CustomEffects) > 0 {
		visible := make([]protocol.PotionEffectSpec, len(contents.CustomEffects))
		copy(visible, contents.CustomEffects)
		for i := range visible {
			visible[i].Hidden = nil
		}
		effects, ok := potionEffectsTag(visible)
		if !ok {
			return nil, false
		}
		tag.Set("custom_effects", effects)
	}
	if contents.CustomName != nil {
		tag.Set("custom_name", nbt.String(*contents.CustomName))
	}
	return tag, true
}

func potionEffectsTag(specs []protocol.PotionEffectSpec) (nbt.List, bool) {
	items := make([]nbt.Tag, 0, len(specs))
	for i := range specs {
		entry, ok := potionEffectTag(&specs[i])
		if !ok {
			return nbt.List{}, false
		}
		items = append(items, entry)
	}
	return nbt.List{Elem: nbt.TypeCompound, Items: items}, true
}

func lodestoneTrackerTag(tracker protocol.LodestoneTracker) *nbt.OrderedCompound {
	tag := &nbt.OrderedCompound{}
	if tracker.Target != nil {
		target := &nbt.OrderedCompound{}
		target.Set("dimension", nbt.String(tracker.Target.Dimension))
		target.Set("pos", nbt.IntArray{tracker.Target.X, tracker.Target.Y, tracker.Target.Z})
		tag.Set("target", target)
	}
	if !tracker.Tracked {
		tag.Set("tracked", nbt.Byte(0))
	}
	return tag
}

func potionEffectTag(spec *protocol.PotionEffectSpec) (*nbt.OrderedCompound, bool) {
	name := MobEffectName(spec.ID)
	if name == "" {
		return nil, false
	}
	tag := &nbt.OrderedCompound{}
	tag.Set("id", nbt.String(name))
	if !putPotionEffectDetails(tag, spec) {
		return nil, false
	}
	return tag, true
}

func putPotionEffectDetails(tag nbt.CompoundTag, spec *protocol.PotionEffectSpec) bool {
	if spec.Amplifier != 0 {
		if spec.Amplifier < 0 || spec.Amplifier > 255 {
			return false
		}
		tag.Set("amplifier", nbt.Byte(spec.Amplifier))
	}
	if spec.Duration != 0 {
		tag.Set("duration", nbt.Int(spec.Duration))
	}
	if spec.Ambient {
		tag.Set("ambient", nbt.Byte(1))
	}
	if !spec.ShowParticles {
		tag.Set("show_particles", nbt.Byte(0))
	}
	icon := nbt.Byte(0)
	if spec.ShowIcon {
		icon = 1
	}
	tag.Set("show_icon", icon)
	if spec.Hidden != nil {
		hidden := &nbt.OrderedCompound{}
		if !putPotionEffectDetails(hidden, spec.Hidden) {
			return false
		}
		tag.Set("hidden_effect", hidden)
	}
	return true
}

func containerTag(contents []protocol.ItemStack) nbt.List {
	var slots []nbt.Tag
	for i, entry := range contents {
		if entry.Empty() {
			continue
		}
		slot := &nbt.OrderedCompound{}
		slot.Set("slot", nbt.Int(i))
		slot.Set("item", templateTag(entry))
		slots = append(slots, slot)
	}
	if slots == nil {
		slots = []nbt.Tag{}
	}
	return nbt.List{Elem: nbt.TypeCompound, Items: slots}
}

func recipeKeysOf(value nbt.Tag) ([]string, bool) {
	list, ok := value.(nbt.List)
	if !ok {
		return nil, false
	}
	keys := make([]string, 0, len(list.Items))
	for _, item := range list.Items {
		name, ok := item.(nbt.String)
		if !ok || !protocol.ValidIdentifier(string(name)) {
			return nil, false
		}
		key := string(name)
		if i := strings.IndexByte(key, ':'); i < 0 {
			key = "minecraft:" + key
		} else if i == 0 {
			key = "minecraft" + key
		}
		keys = append(keys, key)
	}
	return keys, true
}

func enchantmentsTag(stack protocol.ItemStack, stored bool) *nbt.OrderedCompound {
	levels := stack.Enchantments
	if stored {
		levels = stack.StoredEnchantments
	}
	tag := nbt.NewOrderedCompound(len(levels))
	for _, id := range stack.EnchantmentIDs(stored) {
		if name, ok := EnchantmentName(id); ok {
			tag.Set(name, nbt.Int(levels[id]))
		}
	}
	return tag
}

// StoredStack reads one stack out of a file's compound.
func StoredStack(entry nbt.CompoundTag) (protocol.ItemStack, bool) {
	return CurrentTagLookup().storedStack(entry, false)
}

// StoredContainerStack reads a container's stack, accepting safe partial written book pages while leaving unsupported components to the caller.
func StoredContainerStack(entry nbt.CompoundTag) (protocol.ItemStack, bool) {
	return CurrentTagLookup().readStoredStack(entry, true, false, false)
}

// StoredStackPartial reads one stack as TagValueInput.read(..., ItemStack.CODEC) does: it keeps the stack and every valid component, dropping any component whose codec refuses its value.
func StoredStackPartial(entry nbt.CompoundTag) (protocol.ItemStack, bool) {
	return CurrentTagLookup().readStoredStack(entry, false, false, true)
}

func (lookup *TagLookup) storedStack(tag nbt.CompoundTag, partial bool) (protocol.ItemStack, bool) {
	return lookup.readStoredStack(tag, partial, false, false)
}

func (lookup *TagLookup) storedStackStrict(tag nbt.CompoundTag) (protocol.ItemStack, bool) {
	return lookup.readStoredStack(tag, false, true, false)
}

func (lookup *TagLookup) readStoredStack(tag nbt.CompoundTag, partialBook, strict, dropBad bool) (protocol.ItemStack, bool) {
	entry := tag.Entries()
	var components nbt.CompoundTag
	hasComponents := false
	if raw, present := entry["components"]; present {
		if c, ok := raw.(nbt.CompoundTag); ok {
			components, hasComponents = c, len(c.Entries()) > 0
		} else if strict {
			return protocol.ItemStack{}, false
		}
	}
	stack, ok := storedStackSans(entry, strict)
	if !ok {
		return protocol.ItemStack{}, false
	}
	if hasComponents {
		for _, name := range nbt.HashOrderedKeys(components) {
			value := components.Entries()[name]
			candidate := stack
			if lookup.readStoredComponent(&candidate, name, value) {
				stack = candidate
				continue
			}
			if partialBook && Qualify(name) == "minecraft:written_book_content" {
				book, ok := lookup.readWrittenBook(value, true)
				if ok && stack.SetWrittenBook(book) {
					continue
				}
			}
			if dropBad {
				continue
			}
			return protocol.ItemStack{}, false
		}
		if !StackComponentsValid(stack) {
			return protocol.ItemStack{}, false
		}
	}
	return stack, true
}

// ReadComponent reads one component in its codec's NBT shape onto the stack; false when it is not modelled or the value is refused.
func ReadComponent(stack *protocol.ItemStack, name string, value nbt.Tag) bool {
	return CurrentTagLookup().ReadComponent(stack, name, value)
}

// ReadComponent decodes a component against this tag snapshot.
func (lookup *TagLookup) ReadComponent(stack *protocol.ItemStack, name string, value nbt.Tag) bool {
	if id, named := ComponentID(Qualify(strings.TrimPrefix(name, "!"))); named {
		stack.NotePatch(id)
	}
	ok, _ := lookup.readComponentKnown(stack, name, value, false)
	return ok
}

// ReadExactComponent decodes one exact component value onto stack without eliding item defaults.
func ReadExactComponent(stack *protocol.ItemStack, name string, value nbt.Tag) bool {
	return CurrentTagLookup().ReadExactComponent(stack, name, value)
}

// ReadExactComponent decodes one exact component value against this tag snapshot without eliding item defaults.
func (lookup *TagLookup) ReadExactComponent(stack *protocol.ItemStack, name string, value nbt.Tag) bool {
	if strings.HasPrefix(name, "!") {
		return false
	}
	if id, named := ComponentID(Qualify(name)); named {
		stack.NotePatch(id)
	}
	ok, _ := lookup.readComponentKnown(stack, name, value, true)
	return ok
}

var storedTextComponentReaders = map[string]func(*protocol.ItemStack, nbt.Tag, func(nbt.Tag) (protocol.Text, bool)) bool{
	"minecraft:item_name":   readItemName,
	"minecraft:custom_name": readCustomName,
	"minecraft:lore":        readLore,
}

func (lookup *TagLookup) readStoredComponent(stack *protocol.ItemStack, name string, value nbt.Tag) bool {
	if !strings.HasPrefix(name, "!") {
		qualified := Qualify(name)
		if read, ok := storedTextComponentReaders[qualified]; ok {
			if id, named := ComponentID(qualified); named {
				stack.NotePatch(id)
			}
			return read(stack, value, lookup.lenientTextOf)
		}
	}
	return lookup.ReadComponent(stack, name, value)
}

func readItemName(stack *protocol.ItemStack, value nbt.Tag, textOf func(nbt.Tag) (protocol.Text, bool)) bool {
	text, ok := textOf(value)
	if !ok {
		return false
	}
	stack.SetItemName(text)
	return true
}

func readCustomName(stack *protocol.ItemStack, value nbt.Tag, textOf func(nbt.Tag) (protocol.Text, bool)) bool {
	text, ok := textOf(value)
	if !ok {
		return false
	}
	stack.CustomName = &text
	return true
}

func readLore(stack *protocol.ItemStack, value nbt.Tag, textOf func(nbt.Tag) (protocol.Text, bool)) bool {
	return readLoreValue(stack, value, textOf, false)
}

func readLoreValue(stack *protocol.ItemStack, value nbt.Tag, textOf func(nbt.Tag) (protocol.Text, bool), exact bool) bool {
	list, ok := value.(nbt.List)
	if !ok || len(list.Items) > 256 {
		return false
	}
	lines := make([]protocol.Text, 0, len(list.Items))
	for _, item := range list.Items {
		line, ok := textOf(nbt.ListElement(item))
		if !ok {
			return false
		}
		lines = append(lines, line)
	}
	if exact || !resetDefaultComponent(stack, protocol.DataComponentLore, loreTag(lines)) {
		stack.SetLore(lines)
	}
	return true
}

func loreTag(lines []protocol.Text) nbt.List {
	tags := make([]nbt.Tag, len(lines))
	for i, line := range lines {
		tags[i] = protocol.TextTag(line)
	}
	return nbt.List{Elem: tagElem(tags), Items: tags}
}

// ComponentRefused reports whether the stored-stack reader models the named component and refuses the value, so /give and a saved stack agree; an unmodelled component is never refused.
func ComponentRefused(name string, value nbt.Tag) bool {
	return CurrentTagLookup().componentRefused(name, value)
}

func (lookup *TagLookup) componentRefused(name string, value nbt.Tag) bool {
	var scratch protocol.ItemStack
	ok, modeled := lookup.readComponentKnown(&scratch, name, value, false)
	return modeled && !ok
}

func (lookup *TagLookup) readComponentKnown(stack *protocol.ItemStack, name string, value nbt.Tag, exact bool) (ok, modeled bool) {
	if removed, isRemoval := strings.CutPrefix(name, "!"); isRemoval {
		if component, kept := protocol.RemovableType(Qualify(removed)); kept {
			if entry, isMap := nbt.CompoundView(value); !isMap || len(entry) != 0 {
				return false, true
			}
			stack.Remove(component)
			return true, true
		}
	}
	name = Qualify(name)
	switch name {
	case "minecraft:damage":
		wear, ok := value.(nbt.Int)
		if !ok || wear < 0 {
			return false, true
		}
		stack.SetDamage(int32(wear))
		if wear == 0 {
			KeepEmptyComponent(stack, protocol.DataComponentDamage)
		}
	case "minecraft:unbreakable", "minecraft:intangible_projectile":
		if unit, ok := nbt.CompoundView(value); !ok || len(unit) != 0 {
			return false, true
		}
		stack.Unbreakable = stack.Unbreakable || name == "minecraft:unbreakable"
		stack.Intangible = stack.Intangible || name == "minecraft:intangible_projectile"
	case "minecraft:item_name":
		return readItemName(stack, value, lookup.styledTextOf), true
	case "minecraft:custom_name":
		return readCustomName(stack, value, lookup.styledTextOf), true
	case "minecraft:lock":
		lock, ok := value.(nbt.CompoundTag)
		if !ok {
			return false, true
		}
		stack.Lock = nbt.Copy(lock).(nbt.CompoundTag)
	case "minecraft:debug_stick_state":
		compound, ok := nbt.CompoundView(value)
		if !ok {
			return false, true
		}
		state := make(map[string]string, len(compound))
		for block, tag := range compound {
			prop, ok := tag.(nbt.String)
			if _, has := BlockPropertyOrder(block, string(prop)); !ok || !has {
				return false, true
			}
			state[block] = string(prop)
		}
		stack.SetDebugStickState(state, nbt.HashOrderedKeys(value.(nbt.CompoundTag)))
		if len(state) == 0 {
			KeepEmptyComponent(stack, protocol.DataComponentDebugStickState)
		}
	case "minecraft:recipes":
		recipes, ok := recipeKeysOf(value)
		if !ok {
			return false, true
		}
		stack.SetRecipes(recipes)
		if len(recipes) == 0 {
			KeepEmptyComponent(stack, protocol.DataComponentRecipes)
		}
	case "minecraft:enchantments", "minecraft:stored_enchantments":
		levels, ok := enchantmentsOf(value)
		if !ok {
			return false, true
		}
		ids := make([]int32, 0, len(levels))
		for _, key := range nbt.HashOrderedKeys(value.(nbt.CompoundTag)) {
			id, _ := EnchantmentID(key)
			ids = append(ids, id)
		}
		stack.SetEnchantments(name == "minecraft:stored_enchantments", levels, ids...)
		if len(levels) == 0 && name == "minecraft:stored_enchantments" {
			KeepEmptyComponent(stack, protocol.DataComponentStoredEnchantments)
		}
	case "minecraft:repair_cost":
		cost, ok := value.(nbt.Int)
		if !ok || cost < 0 {
			return false, true
		}
		stack.SetRepairCost(int32(cost))
	case "minecraft:enchantment_glint_override":
		glint, ok := nbt.NumberValue(value)
		if !ok {
			return false, true
		}
		if b, isByte := value.(nbt.Byte); glint != 0 && (!isByte || b != 2) {
			stack.SetGlintOverride(protocol.GlintShown)
		} else {
			stack.SetGlintOverride(protocol.GlintHidden)
		}
	case "minecraft:container":
		contents, ok := lookup.containerOf(value)
		if !ok {
			return false, true
		}
		stack.SetContainerPatch(contents, exact || !ItemHasComponentDefault(stack.ItemID, "minecraft:container"))
	case "minecraft:bundle_contents":
		return lookup.readBundleContentsComponent(stack, value, exact), true
	case "minecraft:lore":
		return readLoreValue(stack, value, lookup.styledTextOf, exact), true
	case "minecraft:attribute_modifiers":
		entries, ok := attributeModifiersOf(value)
		if !ok {
			return false, true
		}
		tag, _ := attributeModifiersTag(entries)
		if exact || !resetDefaultComponent(stack, protocol.DataComponentAttributeModifiers, tag) {
			stack.SetAttributeModifiers(entries)
		}
	case "minecraft:custom_data":
		tag, ok := value.(nbt.CompoundTag)
		if !ok {
			return false, true
		}
		stack.SetCustomDataTag(tag)
	case "minecraft:bucket_entity_data":
		tag, ok := compoundTagOrSNBT(value)
		if !ok {
			return false, true
		}
		if exact || !resetDefaultComponent(stack, protocol.DataComponentBucketEntityData, tag) {
			stack.SetBucketEntityData(tag)
		}
	case "minecraft:sulfur_cube_content":
		tag, ok := nbt.CompoundView(value)
		if !ok {
			return false, true
		}
		content, ok := lookup.storedStackStrict(tag)
		if !ok {
			return false, true
		}
		stack.SetSulfurCubeContent(content)
	case "minecraft:charged_projectiles":
		loaded, ok := lookup.bundleContentsOf(value)
		if !ok {
			return false, true
		}
		stack.SetChargedProjectilesPatch(loaded, exact || !ItemHasComponentDefault(stack.ItemID, "minecraft:charged_projectiles"))
	case "minecraft:potion_contents":
		contents, ok := PotionContentsOf(value)
		if !ok {
			return false, true
		}
		stack.SetPotionContents(contents)
	case "minecraft:dyed_color":
		rgb, ok := dyedColorOf(value)
		if !ok {
			return false, true
		}
		stack.SetDyedColor(rgb)
	case "minecraft:suspicious_stew_effects":
		effects, ok := stewEffectsOf(value)
		if !ok {
			return false, true
		}
		stack.SetSuspiciousStewEffects(effects)
	case "minecraft:lodestone_tracker":
		tracker, ok := lodestoneTrackerOf(value)
		if !ok {
			return false, true
		}
		stack.SetLodestoneTracker(tracker)
	case "minecraft:block_state":
		props, ok := value.(nbt.CompoundTag)
		if exact {
			return ok && stack.SetBlockStatePropertiesTag(props), true
		}
		return ok && SetStackBlockState(stack, props), true
	case "minecraft:banner_patterns":
		list, ok := value.(nbt.List)
		if !ok {
			return false, true
		}
		layers, ok := BannerPatternsOf(list)
		if !ok || !stack.SetBannerPatterns(layers) {
			return false, true
		}
	case "minecraft:base_color":
		name, ok := value.(nbt.String)
		if !ok {
			return false, true
		}
		dye, ok := dyeColorIDs[string(name)]
		if !ok || !stack.SetBaseColor(dye) {
			return false, true
		}
	case "minecraft:profile":
		var profile nbt.Compound
		switch v := value.(type) {
		case nbt.CompoundTag:
			profile = v.Entries()
		case nbt.String:
			profile = nbt.Compound{"name": v}
		default:
			return false, true
		}
		bytes, ok := protocol.ProfileFromTag(profile)
		if !ok {
			return false, true
		}
		stack.Raw = append(slices.Clone(stack.Raw), protocol.RawComponent{Type: protocol.DataComponentProfile, Data: bytes})
	case "minecraft:jukebox_playable":
		return readJukeboxPlayable(stack, value, exact), true
	case "minecraft:note_block_sound":
		name, ok := value.(nbt.String)
		if !ok || !stack.SetNoteBlockSound(string(name)) {
			return false, true
		}
	case "minecraft:pot_decorations":
		tag, ok := nbt.CompoundView(value)
		if !ok {
			return false, true
		}
		sides, ok := lookup.potDecorationsOf(tag)
		if !ok || !stack.SetPotDecorations(sides) {
			return false, true
		}
	case "minecraft:bees":
		list, ok := value.(nbt.List)
		if !ok {
			return false, true
		}
		bees, ok := BeesOf(list)
		return ok && ((!exact && resetDefaultComponent(stack, protocol.DataComponentBees, BeesTag(bees))) || stack.SetBees(bees)), true
	case "minecraft:sign_text_front", "minecraft:sign_text_back":
		tag, _ := nbt.CompoundView(value)
		text, ok := SignTextOf(tag)
		if !ok {
			return false, true
		}
		stack.SetSignText(name == "minecraft:sign_text_front", text)
	case "minecraft:waxed":
		if _, ok := nbt.CompoundView(value); !ok {
			return false, true
		}
		stack.SetWaxed()
	case "minecraft:map_decorations":
		if !stack.SetMapDecorations(value) {
			return false, true
		}
		if len(stack.MapDecorations) == 0 {
			KeepEmptyComponent(stack, protocol.DataComponentMapDecorations)
		}
	case "minecraft:map_id":
		id, ok := nbt.IntValue(value)
		if !ok {
			return false, true
		}
		stack.SetMapID(id)
	case "minecraft:ominous_bottle_amplifier":
		amplifier, ok := nbt.IntValue(value)
		if !ok || amplifier < 0 || amplifier > 4 {
			return false, true
		}
		stack.SetOminousBottleAmplifier(amplifier)
	case "minecraft:writable_book_content":
		book, ok := writableBookOf(value)
		if !ok || !stack.SetWritableBook(book) {
			return false, true
		}
	case "minecraft:written_book_content":
		book, ok := lookup.writtenBookOf(value)
		if !ok || !stack.SetWrittenBook(book) {
			return false, true
		}
	case "minecraft:tool", "minecraft:blocks_attacks", "minecraft:weapon", "minecraft:attack_range":
		return lookup.readCombatComponent(stack, name, value), true
	case "minecraft:equippable":
		raw, ok := lookup.equippableOf(value)
		if !ok {
			return false, true
		}
		stack.SetRaw(raw)
	case "minecraft:fireworks":
		flight, explosions, ok := fireworksOf(value)
		if !ok {
			return false, true
		}
		stack.SetRaw(protocol.FireworksRawComponent(flight, explosions))
	case "minecraft:firework_explosion":
		e, ok := fireworkExplosionOf(value)
		if !ok {
			return false, true
		}
		stack.SetRaw(e.RawComponent())
	default:
		return lookup.readVariantComponent(stack, name, value, exact)
	}
	return true, true
}

func (lookup *TagLookup) containerOf(value nbt.Tag) ([]protocol.ItemStack, bool) {
	list, ok := value.(nbt.List)
	if !ok {
		return nil, false
	}
	if len(list.Items) == 0 {
		return nil, true
	}
	if list.Elem != nbt.TypeCompound || len(list.Items) > 256 {
		return nil, false
	}
	length := 0
	contents := make([]protocol.ItemStack, 0, len(list.Items))
	for _, item := range list.Items {
		entry, ok := nbt.CompoundView(item)
		if !ok {
			return nil, false
		}
		slot, ok := nbt.Get[nbt.Int](entry, "slot")
		if !ok || slot < 0 || slot > 255 {
			return nil, false
		}
		inner, ok := nbt.Get[nbt.Compound](entry, "item")
		if !ok {
			return nil, false
		}
		stack, ok := lookup.storedStackStrict(inner)
		if !ok {
			return nil, false
		}
		for len(contents) <= int(slot) {
			contents = append(contents, protocol.ItemStack{})
		}
		contents[slot] = stack
		if int(slot)+1 > length {
			length = int(slot) + 1
		}
	}
	return contents[:length], true
}

func (lookup *TagLookup) readBundleContentsComponent(stack *protocol.ItemStack, value nbt.Tag, exact bool) bool {
	contents, ok := lookup.bundleContentsOf(value)
	if !ok {
		return false
	}
	if !exact && len(contents) == 0 && ItemHasComponentDefault(stack.ItemID, "minecraft:bundle_contents") {
		stack.ResetComponent(protocol.DataComponentBundleContents)
	} else {
		stack.SetExplicitBundleContents(contents)
	}
	return true
}

func (lookup *TagLookup) bundleContentsOf(value nbt.Tag) ([]protocol.ItemStack, bool) {
	list, ok := value.(nbt.List)
	if !ok {
		return nil, false
	}
	if len(list.Items) == 0 {
		return nil, true
	}
	if list.Elem != nbt.TypeCompound {
		return nil, false
	}
	contents := make([]protocol.ItemStack, 0, len(list.Items))
	for _, item := range list.Items {
		entry, ok := nbt.CompoundView(item)
		if !ok {
			return nil, false
		}
		stack, ok := lookup.storedStackStrict(entry)
		if !ok {
			return nil, false
		}
		contents = append(contents, stack)
	}
	return contents, true
}

// PotionContentsOf reads a potion_contents component: the full compound or, as the codec's alternative, a potion name alone.
func PotionContentsOf(value nbt.Tag) (protocol.PotionContents, bool) {
	if text, ok := value.(nbt.String); ok {
		id, ok := PotionID(string(text))
		if !ok {
			return protocol.PotionContents{}, false
		}
		return protocol.PotionContents{Potion: id}, true
	}
	entry, ok := nbt.CompoundView(value)
	if !ok {
		return protocol.PotionContents{}, false
	}
	contents := protocol.PotionContents{Potion: protocol.NoPotion}
	for name, field := range entry {
		switch name {
		case "potion":
			text, ok := field.(nbt.String)
			if !ok {
				return protocol.PotionContents{}, false
			}
			id, ok := PotionID(string(text))
			if !ok {
				return protocol.PotionContents{}, false
			}
			contents.Potion = id
		case "custom_color":
			c, ok := nbt.IntValue(field)
			if !ok {
				return protocol.PotionContents{}, false
			}
			contents.CustomColor = &c
		case "custom_effects":
			effects, ok := potionEffectsOf(field)
			if !ok {
				return protocol.PotionContents{}, false
			}
			contents.CustomEffects = effects
		case "custom_name":
			text, ok := field.(nbt.String)
			if !ok {
				return protocol.PotionContents{}, false
			}
			custom := string(text)
			contents.CustomName = &custom
		default:
		}
	}
	return contents, true
}

func lodestoneTrackerOf(value nbt.Tag) (protocol.LodestoneTracker, bool) {
	entry, ok := nbt.CompoundView(value)
	if !ok {
		return protocol.LodestoneTracker{}, false
	}
	tracker := protocol.LodestoneTracker{Tracked: true}
	for name, field := range entry {
		switch name {
		case "target":
			target, ok := lodestoneTargetOf(field)
			if !ok {
				return protocol.LodestoneTracker{}, false
			}
			tracker.Target = target
		case "tracked":
			tracked, ok := nbt.IntValue(field)
			if !ok {
				return protocol.LodestoneTracker{}, false
			}
			tracker.Tracked = tracked != 0
		default:
			return protocol.LodestoneTracker{}, false
		}
	}
	return tracker, true
}

func lodestoneTargetOf(value nbt.Tag) (*protocol.LodestoneTarget, bool) {
	entry, ok := nbt.CompoundView(value)
	if !ok {
		return nil, false
	}
	var ints []int32
	dimension, named := "", false
	for name, field := range entry {
		switch name {
		case "dimension":
			text, ok := field.(nbt.String)
			if !ok || !protocol.ValidIdentifier(string(text)) {
				return nil, false
			}
			dimension, named = Qualify(string(text)), true
		case "pos":
			values, ok := intArrayOf3(field)
			if !ok {
				return nil, false
			}
			ints = values
		default:
			return nil, false
		}
	}
	if !named || ints == nil {
		return nil, false
	}
	return &protocol.LodestoneTarget{Dimension: dimension, X: ints[0], Y: ints[1], Z: ints[2]}, true
}

func intArrayOf3(value nbt.Tag) ([]int32, bool) {
	switch v := value.(type) {
	case nbt.IntArray:
		if len(v) != 3 {
			return nil, false
		}
		return v, true
	case nbt.List:
		if len(v.Items) != 3 {
			return nil, false
		}
		ints := make([]int32, 3)
		for i, item := range v.Items {
			n, ok := nbt.IntValue(item)
			if !ok {
				return nil, false
			}
			ints[i] = n
		}
		return ints, true
	default:
		return nil, false
	}
}

func potionEffectsOf(value nbt.Tag) ([]protocol.PotionEffectSpec, bool) {
	list, ok := value.(nbt.List)
	if !ok || (list.Elem != nbt.TypeCompound && len(list.Items) > 0) {
		return nil, false
	}
	specs := make([]protocol.PotionEffectSpec, 0, len(list.Items))
	for _, item := range list.Items {
		entry, ok := nbt.CompoundView(item)
		if !ok {
			return nil, false
		}
		spec, ok := potionEffectOf(entry)
		if !ok {
			return nil, false
		}
		specs = append(specs, spec)
	}
	return specs, true
}

func potionEffectOf(entry nbt.Compound) (protocol.PotionEffectSpec, bool) {
	name, ok := nbt.Get[nbt.String](entry, "id")
	if !ok {
		return protocol.PotionEffectSpec{}, false
	}
	id, ok := MobEffectID(string(name))
	if !ok {
		return protocol.PotionEffectSpec{}, false
	}
	return potionEffectDetails(entry, id)
}

func potionEffectDetails(entry nbt.Compound, id int32) (protocol.PotionEffectSpec, bool) {
	spec := protocol.PotionEffectSpec{ID: id, ShowParticles: true}
	icon := false
	for name, field := range entry {
		switch name {
		case "id":
		case "amplifier":
			n, ok := unsignedByteOf(field)
			if !ok {
				return protocol.PotionEffectSpec{}, false
			}
			spec.Amplifier = int32(n)
		case "duration":
			n, ok := nbt.IntValue(field)
			if !ok {
				return protocol.PotionEffectSpec{}, false
			}
			spec.Duration = n
		case "ambient":
			b, ok := boolValue(field)
			if !ok {
				return protocol.PotionEffectSpec{}, false
			}
			spec.Ambient = b
		case "show_particles":
			b, ok := boolValue(field)
			if !ok {
				return protocol.PotionEffectSpec{}, false
			}
			spec.ShowParticles = b
		case "show_icon":
			b, ok := boolValue(field)
			if !ok {
				return protocol.PotionEffectSpec{}, false
			}
			spec.ShowIcon = b
			icon = true
		case "hidden_effect":
			hiddenEntry, ok := nbt.CompoundView(field)
			if !ok {
				return protocol.PotionEffectSpec{}, false
			}
			hidden, ok := potionEffectDetails(hiddenEntry, id)
			if !ok {
				return protocol.PotionEffectSpec{}, false
			}
			spec.Hidden = &hidden
		default:
			return protocol.PotionEffectSpec{}, false
		}
	}
	if !icon {
		spec.ShowIcon = spec.ShowParticles
	}
	return spec, true
}

func unsignedByteOf(field nbt.Tag) (uint8, bool) {
	n, ok := nbt.IntValue(field)
	return uint8(n), ok
}

func enchantmentsOf(value nbt.Tag) (map[int32]int32, bool) {
	entries, ok := nbt.CompoundView(value)
	if !ok {
		return nil, false
	}
	if len(entries) == 0 {
		return nil, true
	}
	levels := make(map[int32]int32, len(entries))
	for name, level := range entries {
		id, ok := EnchantmentID(string(name))
		if !ok {
			return nil, false
		}
		n, ok := nbt.IntValue(level)
		if !ok || n < 1 || n > 255 {
			return nil, false
		}
		levels[id] = int32(n)
	}
	return levels, true
}

// BlockStatePropertiesTag reads a block_state component, property name to string value.
func BlockStatePropertiesTag(value nbt.Tag) (map[string]string, bool) {
	entries, ok := nbt.CompoundView(value)
	if !ok {
		return nil, false
	}
	if len(entries) == 0 {
		return nil, true
	}
	props := make(map[string]string, len(entries))
	for name, field := range entries {
		text, ok := field.(nbt.String)
		if !ok {
			return nil, false
		}
		props[name] = string(text)
	}
	return props, true
}

// StoredStackBase reads a stored stack's item and count alone, so a caller keeping the whole compound (a jukebox's disc, ejected even with an unshowable component) still knows the item.
func StoredStackBase(entry nbt.Compound) (protocol.ItemStack, bool) {
	return storedStackSans(entry, false)
}

func storedStackSans(entry nbt.Compound, strict bool) (protocol.ItemStack, bool) {
	name, ok := nbt.Get[nbt.String](entry, "id")
	if !ok {
		return protocol.ItemStack{}, false
	}
	id, ok := ItemID(Qualify(string(name)))
	if !ok {
		return protocol.ItemStack{}, false
	}
	count := int32(1)
	tag, present := entry["count"]
	if _, legacy := entry["Count"]; legacy && !present {
		return protocol.ItemStack{}, false
	}
	if present {
		if count, ok = nbt.IntValue(tag); !ok {
			return protocol.ItemStack{}, false
		}
		if count < 1 || count > 99 {
			if strict {
				return protocol.ItemStack{}, false
			}
			count = 1
		}
	}
	if Item(id) == ItemAir {
		if strict {
			return protocol.ItemStack{}, false
		}
		return protocol.ItemStack{}, true
	}
	return protocol.ItemStack{ItemID: id, Count: count}, true
}

// EnchantmentID returns an enchantment's ID in minecraft:enchantment, which the wire names it by; a name this version lacks reads as absent.
func EnchantmentID(name string) (int32, bool) {
	r, ok := Get("minecraft:enchantment")
	if !ok {
		return -1, false
	}
	if id := r.ID(Qualify(name)); id >= 0 {
		return id, true
	}
	return -1, false
}

// EnchantmentName returns the name an enchantment ID travels under in a file, or false for an ID the registry lacks.
func EnchantmentName(id int32) (string, bool) {
	r, ok := Get("minecraft:enchantment")
	if !ok || id < 0 || int(id) >= len(r.Entries) {
		return "", false
	}
	return r.Entries[id], true
}

func init() {
	protocol.EnchantmentName = EnchantmentName
	protocol.ItemName = ItemName
	protocol.ItemOminousBottleAmplifier = func(item int32) (int32, bool) {
		return 0, Item(item) == ItemOminousBottle
	}
	protocol.BlockTagKnown = BlockTagKnown
	protocol.DamageTypeTagIndex = func(name string) uint16 { return uint16(DamageTypeTagOf(name)) }
	protocol.RegistryLen = func(name string) (int, bool) {
		r, ok := Get(name)
		return len(r.Entries), ok
	}
}

var dyeColorIDs = func() map[string]int32 {
	ids := make(map[string]int32, len(DyeNames))
	for id, name := range DyeNames {
		ids[name] = int32(id)
	}
	return ids
}()

// BannerPatternsTag writes a banner_patterns list in application order: a registry pattern as its name, an inline one as its asset and translation key, each with a dye name.
func BannerPatternsTag(layers []protocol.BannerPatternLayer) nbt.List {
	reg, _ := Get("minecraft:banner_pattern")
	items := make([]nbt.Tag, 0, len(layers))
	for _, layer := range layers {
		if layer.Dye < 0 || int(layer.Dye) >= len(DyeNames) {
			continue
		}
		var pattern nbt.Tag
		switch {
		case layer.Pattern < 0:
			inline := &nbt.OrderedCompound{}
			inline.Set("asset_id", nbt.String(layer.AssetID))
			inline.Set("translation_key", nbt.String(layer.TranslationKey))
			pattern = inline
		case int(layer.Pattern) < len(reg.Entries):
			pattern = nbt.String(reg.Entries[layer.Pattern])
		default:
			continue
		}
		entry := &nbt.OrderedCompound{}
		entry.Set("pattern", pattern)
		entry.Set("color", nbt.String(DyeNames[layer.Dye]))
		items = append(items, entry)
	}
	return nbt.List{Elem: nbt.TypeCompound, Items: items}
}

// BannerPatternsOf reads a banner_patterns list as the layers it holds, reporting false for an entry naming a pattern or dye this version lacks.
func BannerPatternsOf(patterns nbt.List) ([]protocol.BannerPatternLayer, bool) {
	reg, ok := Get("minecraft:banner_pattern")
	if !ok {
		return nil, false
	}
	layers := make([]protocol.BannerPatternLayer, 0, len(patterns.Items))
	for _, item := range patterns.Items {
		entry, ok := nbt.CompoundView(item)
		if !ok {
			return nil, false
		}
		colorName, ok := nbt.Get[nbt.String](entry, "color")
		if !ok {
			return nil, false
		}
		dye, ok := dyeColorIDs[string(colorName)]
		if !ok {
			return nil, false
		}
		layer := protocol.BannerPatternLayer{Dye: dye}
		switch pattern := entry["pattern"].(type) {
		case nbt.String:
			layer.Pattern = reg.ID(Qualify(string(pattern)))
			if layer.Pattern < 0 {
				return nil, false
			}
		case nbt.CompoundTag:
			asset, ok := nbt.Get[nbt.String](pattern.Entries(), "asset_id")
			if !ok {
				return nil, false
			}
			key, ok := nbt.Get[nbt.String](pattern.Entries(), "translation_key")
			if !ok {
				return nil, false
			}
			layer.Pattern = -1
			layer.AssetID = string(asset)
			layer.TranslationKey = string(key)
		default:
			return nil, false
		}
		layers = append(layers, layer)
	}
	return layers, true
}

var potSides = [4]string{"back", "left", "right", "front"}

// PotAllBrick is the decorated pot item's default minecraft:pot_decorations, a brick on every side.
func PotAllBrick() [4]protocol.ItemStack {
	brick := protocol.ItemStack{ItemID: int32(ItemBrick), Count: 1}
	return [4]protocol.ItemStack{brick, brick, brick, brick}
}

// IsPotAllBrick reports whether sides are PotAllBrick.
func IsPotAllBrick(sides [4]protocol.ItemStack) bool {
	brick := PotAllBrick()
	for i := range sides {
		if !sides[i].Equal(brick[i]) {
			return false
		}
	}
	return true
}

// PotDecorationsTag writes the sides' item templates under their names; an absent (empty) side is left out.
func PotDecorationsTag(sides [4]protocol.ItemStack) *nbt.OrderedCompound {
	tag := &nbt.OrderedCompound{}
	for i, side := range sides {
		if !side.Empty() {
			tag.Set(potSides[i], templateTag(side))
		}
	}
	return tag
}

// PotDecorationsOf reads the four optional item templates of a pot, an empty stack for an absent side; false for a side that is not a stored stack.
func PotDecorationsOf(tag nbt.Compound) ([4]protocol.ItemStack, bool) {
	return CurrentTagLookup().potDecorationsOf(tag)
}

func (lookup *TagLookup) potDecorationsOf(tag nbt.Compound) ([4]protocol.ItemStack, bool) {
	var sides [4]protocol.ItemStack
	for i, key := range potSides {
		value, present := tag[key]
		if !present {
			continue
		}
		entry, ok := nbt.CompoundView(value)
		if !ok {
			return sides, false
		}
		side, ok := lookup.storedStackStrict(entry)
		if !ok {
			return sides, false
		}
		sides[i] = side
	}
	return sides, true
}

// BeesTag writes a bees list: each occupant's network NBT with its entity type restored as "id", and the two tick counts.
func BeesTag(bees []protocol.Bee) nbt.List {
	items := make([]nbt.Tag, 0, len(bees))
	for _, bee := range bees {
		if bee.EntityType < 0 || int(bee.EntityType) >= len(EntityTypes) {
			continue
		}
		data := typedEntityDataTag(EntityTypes[bee.EntityType], bee.Data)
		entry := &nbt.OrderedCompound{}
		entry.Set("entity_data", data)
		entry.Set("ticks_in_hive", nbt.Int(bee.TicksInHive))
		entry.Set("min_ticks_in_hive", nbt.Int(bee.MinTicksInHive))
		items = append(items, entry)
	}
	return nbt.List{Elem: nbt.TypeCompound, Items: items}
}

// BeesOf reads a bees list as the occupants a bees component holds, dropping each occupant's "id".
func BeesOf(list nbt.List) ([]protocol.Bee, bool) {
	out := make([]protocol.Bee, 0, len(list.Items))
	for _, item := range list.Items {
		entry, ok := nbt.CompoundView(item)
		if !ok {
			return nil, false
		}
		entityType, stripped, ok := typedEntityDataOf(entry["entity_data"], EntityTypeID)
		if !ok {
			return nil, false
		}
		ticks, _ := nbt.IntValue(entry["ticks_in_hive"])
		minTicks, _ := nbt.IntValue(entry["min_ticks_in_hive"])
		out = append(out, protocol.Bee{
			EntityType:     entityType,
			Data:           stripped,
			TicksInHive:    ticks,
			MinTicksInHive: minTicks,
		})
	}
	return out, true
}

func stewEffectsOf(value nbt.Tag) ([]protocol.StewEffect, bool) {
	list, ok := value.(nbt.List)
	if !ok {
		return nil, false
	}
	effects := make([]protocol.StewEffect, 0, len(list.Items))
	for _, v := range list.Items {
		e, ok := nbt.CompoundView(v)
		if !ok {
			return nil, false
		}
		name, ok := nbt.Get[nbt.String](e, "id")
		if !ok {
			return nil, false
		}
		id, ok := MobEffectID(Qualify(string(name)))
		if !ok {
			return nil, false
		}
		duration, ok := nbt.IntValue(e["duration"])
		if !ok {
			duration = 160
		}
		effects = append(effects, protocol.StewEffect{Effect: id, Duration: duration})
	}
	return effects, true
}

func dyedColorOf(value nbt.Tag) (int32, bool) {
	if rgb, ok := nbt.IntValue(value); ok {
		return rgb, true
	}
	list, ok := value.(nbt.List)
	if !ok || len(list.Items) != 3 {
		return 0, false
	}
	var rgb int32
	for _, v := range list.Items {
		f, ok := nbt.FloatField(nbt.Compound{"v": v}, "v")
		if !ok {
			return 0, false
		}
		channel, _ := nbt.IntElement(nbt.Float(f * 255))
		rgb = rgb<<8 | channel
	}
	return rgb | -16777216, true
}

func tagElem(tags []nbt.Tag) nbt.Type {
	if len(tags) == 0 {
		return nbt.TypeEnd
	}
	elem := tags[0].Type()
	for _, t := range tags[1:] {
		if t.Type() != elem {
			return nbt.TypeCompound
		}
	}
	return elem
}

func attributeModifiersTag(entries []protocol.AttributeModifierEntry) (nbt.List, bool) {
	items := make([]nbt.Tag, 0, len(entries))
	for _, e := range entries {
		if e.Operation < 0 || int(e.Operation) >= len(attributeOperationNames) ||
			e.Slot < 0 || int(e.Slot) >= len(slotGroupNames) {
			return nbt.List{}, false
		}
		name := ""
		for _, a := range Attributes {
			if a.ID == e.Attribute {
				name = a.Name
				break
			}
		}
		if name == "" {
			return nbt.List{}, false
		}
		entry := &nbt.OrderedCompound{}
		entry.Set("type", nbt.String(name))
		entry.Set("id", nbt.String(e.ID))
		entry.Set("amount", nbt.Double(e.Amount))
		entry.Set("operation", nbt.String(attributeOperationNames[e.Operation]))
		if e.Slot != 0 {
			entry.Set("slot", nbt.String(slotGroupNames[e.Slot]))
		}
		if e.Display == 1 {
			display := &nbt.OrderedCompound{}
			display.Set("type", nbt.String("hidden"))
			entry.Set("display", display)
		}
		items = append(items, entry)
	}
	return nbt.List{Elem: nbt.TypeCompound, Items: items}, true
}

func attributeModifiersOf(value nbt.Tag) ([]protocol.AttributeModifierEntry, bool) {
	list, ok := value.(nbt.List)
	if !ok {
		return nil, false
	}
	entries := make([]protocol.AttributeModifierEntry, 0, len(list.Items))
	for _, item := range list.Items {
		tag, ok := nbt.CompoundView(item)
		if !ok {
			return nil, false
		}
		typeName, _ := nbt.Get[nbt.String](tag, "type")
		attr, ok := AttributeByName(Qualify(string(typeName)))
		if !ok {
			return nil, false
		}
		id, ok := nbt.Get[nbt.String](tag, "id")
		if !ok {
			return nil, false
		}
		amount, ok := nbt.NumberValue(tag["amount"])
		if !ok {
			return nil, false
		}
		opName, _ := nbt.Get[nbt.String](tag, "operation")
		op, ok := AttributeOperationByName(string(opName))
		if !ok {
			return nil, false
		}
		e := protocol.AttributeModifierEntry{Attribute: attr.ID, ID: Qualify(string(id)), Amount: amount, Operation: int32(op)}
		if slot, has := nbt.Get[nbt.String](tag, "slot"); has {
			if e.Slot, ok = SlotGroupID(string(slot)); !ok {
				return nil, false
			}
		}
		if display, has := tag["display"]; has {
			d, isCompound := nbt.CompoundView(display)
			kind, _ := nbt.Get[nbt.String](d, "type")
			switch {
			case !isCompound:
				return nil, false
			case kind == "default":
			case kind == "hidden":
				e.Display = 1
			default:
				return nil, false
			}
		}
		entries = append(entries, e)
	}
	return entries, true
}

// CodecStackTag returns a stack compound as ItemStack.CODEC writes it: a stack this server models is read and written back whole (count always, components in codec form); any other with a string id keeps its fields with the id namespaced; anything else comes back as is.
func CodecStackTag(tag nbt.Tag) nbt.Tag {
	stack, ok := tag.(nbt.CompoundTag)
	if !ok {
		return tag
	}
	if item, ok := StoredStack(stack); ok {
		return StackTag(item)
	}
	id, ok := nbt.Get[nbt.String](stack.Entries(), "id")
	if !ok {
		return tag
	}
	var out nbt.CompoundTag
	if _, plain := tag.(nbt.Compound); plain {
		out = nbt.Copy(stack).(nbt.CompoundTag)
	} else {
		out = nbt.OrderedCopy(stack).(nbt.CompoundTag)
	}
	out.Set("id", nbt.String(Qualify(string(id))))
	return out
}

// ItemCostTag returns an item cost with its id namespaced and its count written, as ItemCost.CODEC does even for the default of 1; a cost that has both is returned as is.
func ItemCostTag(tag nbt.Tag) nbt.Tag {
	cost, ok := tag.(nbt.CompoundTag)
	if !ok {
		return tag
	}
	count := nbt.Int(1)
	if v, ok := nbt.IntValue(cost.Entries()["count"]); ok {
		count = nbt.Int(v)
	}
	id, hasID := nbt.Get[nbt.String](cost.Entries(), "id")
	qualified := nbt.String(Qualify(string(id)))
	if cost.Entries()["count"] == count && (!hasID || id == qualified) {
		return tag
	}
	out := nbt.ShallowCopyCompound(cost)
	out.Set("count", count)
	if hasID {
		out.Set("id", qualified)
	}
	return out
}

func keptEmptyRaw(stack protocol.ItemStack, component int32) bool {
	return slices.ContainsFunc(stack.Raw, func(raw protocol.RawComponent) bool { return raw.Type == component }) && itemPrototypeValue(stack.ItemID, component) == nil
}
