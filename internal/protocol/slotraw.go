package protocol

import (
	"maps"
	"slices"
	"strings"

	"github.com/golem-mc/golem/nbt"
)

func readRawComponent(r *Reader, stack *ItemStack, component int32, depth int) bool {
	start := r.pos
	if !readRawValue(r, component, depth) || r.Err() != nil {
		return false
	}
	stack.putRaw(RawComponent{Type: component,
		Data: append([]byte(nil), r.data[start:r.pos]...)})
	return true
}

func RawComponentHeld(component int32) bool {
	switch component {
	case DataComponentCustomData, DataComponentBundleContents, DataComponentChargedProjectiles, DataComponentPotionContents,
		DataComponentPotionDurationScale, DataComponentWritableBookContent, DataComponentWrittenBookContent,
		DataComponentProfile, DataComponentBannerPatterns, DataComponentBaseColor, DataComponentPaintingVariant, DataComponentRabbitVariant,
		DataComponentTrim, DataComponentEntityData, DataComponentFireworks,
		DataComponentInstrument, DataComponentJukeboxPlayable, DataComponentBlockTransformer, DataComponentSuspiciousStew, DataComponentOminousBottleAmplifier,
		DataComponentFireworkExplosion, DataComponentCustomModelData,
		DataComponentLodestoneTracker, DataComponentBlockState,
		DataComponentMapID,
		DataComponentMapPostProcessing, DataComponentBlockEntityData,
		DataComponentNoteBlockSound, DataComponentPotDecorations, DataComponentBees,
		DataComponentSignTextFront, DataComponentSignTextBack, DataComponentWaxed,
		DataComponentCanPlaceOn, DataComponentCanBreak, DataComponentDyedColor, DataComponentTool, DataComponentEquippable,
		DataComponentWeapon, DataComponentBlocksAttacks, DataComponentAttackRange,
		DataComponentDamageResistant, DataComponentGlider, DataComponentDeathProtection,
		DataComponentFood, DataComponentConsumable, DataComponentUseRemainder, DataComponentUseCooldown, DataComponentCompostable, DataComponentCookingFuel, DataComponentBrewingFuel, DataComponentMaxStackSize,
		DataComponentMaxDamage, DataComponentMinimumAttackCharge, DataComponentDamageType, DataComponentEnchantable, DataComponentRepairable,
		DataComponentDye, DataComponentProvidesTrimMaterial, DataComponentProvidesBannerPatterns, DataComponentProvidesPotteryPattern,
		DataComponentTropicalFishPattern, DataComponentTropicalFishBaseColor, DataComponentTropicalFishPatternColor,
		DataComponentBucketEntityData, DataComponentSalmonSize, DataComponentSulfurCubeContent, DataComponentAxolotlVariant,
		DataComponentVillagerVariant, DataComponentWolfVariant, DataComponentWolfSoundVariant, DataComponentWolfCollar,
		DataComponentFoxVariant, DataComponentParrotVariant, DataComponentMooshroomVariant, DataComponentPigVariant,
		DataComponentPigSoundVariant, DataComponentCowVariant, DataComponentCowSoundVariant, DataComponentChickenVariant,
		DataComponentChickenSoundVariant, DataComponentZombieNautilusVariant, DataComponentFrogVariant, DataComponentHorseVariant,
		DataComponentLlamaVariant, DataComponentCatVariant, DataComponentCatSoundVariant, DataComponentCatCollar,
		DataComponentSheepColor, DataComponentShulkerColor, DataComponentCushionColor,
		DataComponentItemName, DataComponentRarity, DataComponentTooltipDisplay,
		DataComponentItemModel, DataComponentTooltipStyle, DataComponentBreakSound,
		DataComponentLore, DataComponentAttributeModifiers:
		return true
	default:
		_, record := RecordComponents[component]
		return record
	}
}

func readRawValue(r *Reader, component int32, depth int) bool {
	if !RawComponentHeld(component) {
		return false
	}
	switch component {
	case DataComponentAttackRange:
		_, ok := readAttackRange(r)
		return ok
	case DataComponentBundleContents, DataComponentChargedProjectiles:
		_, ok := readBundleContents(r, depth)
		return ok
	case DataComponentSulfurCubeContent, DataComponentUseRemainder:
		_, ok := readItemTemplate(r, depth)
		return ok
	case DataComponentPotionContents:
		_, ok := readPotionContents(r)
		return ok
	case DataComponentSuspiciousStew:
		return readSuspiciousStew(r)
	case DataComponentRabbitVariant:
		r.ReadVarInt()
		return r.Err() == nil
	case DataComponentOminousBottleAmplifier:
		r.ReadVarInt()
		return r.Err() == nil
	case DataComponentWritableBookContent:
		return readWritableBookContent(r)
	case DataComponentWrittenBookContent:
		return readWrittenBookContent(r)
	case DataComponentProfile:
		return readProfile(r)
	case DataComponentCustomModelData:
		_, ok := readCustomModelData(r)
		return ok
	case DataComponentBannerPatterns:
		return readBannerPatterns(r)
	case DataComponentDyedColor:
		return readDyedColor(r)
	case DataComponentPotionDurationScale:
		r.ReadF32()
		return r.Err() == nil
	case DataComponentBaseColor:
		return readBaseColor(r)
	case DataComponentTrim:
		return readTrim(r)
	case DataComponentInstrument:
		return readInstrument(r)
	case DataComponentBlockTransformer:
		id := r.ReadVarInt()
		return r.Err() == nil && id >= 0 && id < RegistrySizeBlockTransformer
	case DataComponentJukeboxPlayable:
		switch id := r.ReadVarInt(); {
		case id == 0:
			if _, ok := readSoundHolder(r); !ok {
				return false
			}
			if _, ok := ReadText(r); !ok {
				return false
			}
			r.ReadF32()
			r.ReadVarInt()
		case id < 0 || id > sizeJukeboxSong():
			return false
		}
		return r.Err() == nil
	case DataComponentEntityData:
		return readEntityData(r)
	case DataComponentBlockEntityData:
		return readBlockEntityData(r)
	case DataComponentLore:
		return readLore(r)
	case DataComponentAttributeModifiers:
		return readAttributeModifiers(r)
	case DataComponentCustomData, DataComponentBucketEntityData:
		return readNetworkNBT(r)
	case DataComponentItemName:
		_, ok := ReadText(r)
		return ok
	case DataComponentRarity:
		r.ReadVarInt()
		return r.Err() == nil
	case DataComponentTooltipDisplay:
		return readTooltipDisplay(r)
	case DataComponentItemModel, DataComponentTooltipStyle:
		return readIdentifier(r)
	case DataComponentBreakSound:
		_, ok := readSoundHolder(r)
		return ok
	case DataComponentAxolotlVariant:
		r.ReadVarInt()
		return r.Err() == nil
	case DataComponentWolfCollar, DataComponentFoxVariant, DataComponentParrotVariant, DataComponentMooshroomVariant,
		DataComponentHorseVariant, DataComponentLlamaVariant, DataComponentCatCollar, DataComponentSheepColor,
		DataComponentShulkerColor, DataComponentCushionColor:
		r.ReadVarInt()
		return r.Err() == nil
	case DataComponentVillagerVariant, DataComponentWolfVariant, DataComponentWolfSoundVariant, DataComponentPigVariant,
		DataComponentPigSoundVariant, DataComponentCowVariant, DataComponentCowSoundVariant, DataComponentChickenVariant,
		DataComponentChickenSoundVariant, DataComponentZombieNautilusVariant, DataComponentFrogVariant, DataComponentCatVariant,
		DataComponentCatSoundVariant:
		name, builtin := holderVariantRegistry(component)
		id := r.ReadVarInt()
		return r.Err() == nil && id >= 0 && id < registrySize(name, builtin)
	case DataComponentSalmonSize, DataComponentTropicalFishPattern, DataComponentTropicalFishBaseColor, DataComponentTropicalFishPatternColor, DataComponentDye:
		r.ReadVarInt()
		return r.Err() == nil
	case DataComponentNoteBlockSound:
		return readNoteBlockSound(r)
	case DataComponentPotDecorations:
		return readPotDecorations(r, depth)
	case DataComponentBees:
		return readBees(r)
	case DataComponentSignTextFront, DataComponentSignTextBack:
		return readSignText(r)
	case DataComponentWaxed, DataComponentGlider:
		return true
	case DataComponentDamageResistant:
		_, ok := readDamageTypes(r)
		return ok
	case DataComponentDeathProtection:
		_, ok := readDeathProtection(r)
		return ok
	case DataComponentFireworks:
		return readFireworks(r)
	case DataComponentFireworkExplosion:
		_, ok := readFireworkExplosion(r)
		return ok
	case DataComponentLodestoneTracker:
		return readLodestoneTracker(r)
	case DataComponentBlockState:
		return readBlockStateProperties(r)
	case DataComponentMapID:
		return readMapID(r)
	case DataComponentMapPostProcessing:
		return readMapPostProcessing(r)
	case DataComponentCanPlaceOn, DataComponentCanBreak:
		_, ok := readBlockPredicates(r)
		return ok
	case DataComponentEquippable:
		_, ok := readEquippable(r)
		return ok
	case DataComponentTool:
		_, ok := readTool(r)
		return ok
	case DataComponentWeapon:
		_, ok := readWeapon(r)
		return ok
	case DataComponentBlocksAttacks:
		_, ok := readBlocksAttacks(r)
		return ok
	case DataComponentMaxStackSize:
		_, ok := readMaxStackSize(r)
		return ok
	case DataComponentCookingFuel, DataComponentBrewingFuel:
		_, ok := readFuel(r)
		return ok
	case DataComponentMaxDamage, DataComponentEnchantable:
		return readPositiveVarInt(r)
	case DataComponentMinimumAttackCharge:
		r.ReadF32()
		return r.Err() == nil
	case DataComponentDamageType:
		return readRegistryRef(r, "minecraft:damage_type")
	case DataComponentProvidesPotteryPattern:
		return readRegistryRef(r, "minecraft:decorated_pot_pattern")
	case DataComponentRepairable:
		return readHolderSet(r, "minecraft:item")
	case DataComponentProvidesBannerPatterns:
		return readHolderSet(r, "minecraft:banner_pattern")
	case DataComponentProvidesTrimMaterial:
		return readTrimMaterial(r)
	case DataComponentCompostable:
		_, ok := readCompostable(r)
		return ok
	case DataComponentFood:
		_, ok := readFood(r)
		return ok
	case DataComponentConsumable:
		_, ok := readConsumable(r)
		return ok
	case DataComponentUseCooldown:
		_, ok := readUseCooldown(r)
		return ok
	default:
		if fields, ok := RecordComponents[component]; ok {
			_, ok = ReadRecord(r, fields)
			return ok
		}
		return readPaintingVariant(r)
	}
}

func readSuspiciousStew(r *Reader) bool {
	n := r.ReadVarInt()
	if r.Err() != nil || n < 0 {
		return false
	}
	for range n {
		id := r.ReadVarInt()
		r.ReadVarInt()
		if r.Err() != nil || id < 0 || id >= RegistrySizeMobEffect {
			return false
		}
	}
	return true
}

func readFireworks(r *Reader) bool {
	_, _, ok := readFireworksValue(r)
	return ok
}

func readFireworksValue(r *Reader) (int32, []FireworkExplosion, bool) {
	flight := r.ReadVarInt()
	count := r.ReadVarInt()
	if r.Err() != nil || count < 0 || count > 256 {
		return 0, nil, false
	}
	explosions := make([]FireworkExplosion, 0, count)
	for range count {
		e, ok := readFireworkExplosion(r)
		if !ok {
			return 0, nil, false
		}
		explosions = append(explosions, e)
	}
	return flight, explosions, r.Err() == nil
}

func readBlockStateProperties(r *Reader) bool {
	_, ok := readBlockStateMap(r)
	return ok
}

func readBlockStateMap(r *Reader) (map[string]string, bool) {
	count := r.ReadVarInt()
	if r.Err() != nil || count < 0 {
		return nil, false
	}
	props := make(map[string]string, min(count, int32(r.Remaining()/2)))
	for range count {
		key, value := r.ReadString(32767), r.ReadString(32767)
		if r.Err() != nil {
			return nil, false
		}
		props[key] = value
	}
	return props, true
}

func readEntityData(r *Reader) bool {
	return readTypedEntityData(r, RegistrySizeEntityType)
}

func readBlockEntityData(r *Reader) bool {
	return readTypedEntityData(r, RegistrySizeBlockEntityType)
}

func readNetworkNBT(r *Reader) bool {
	if r.err != nil {
		return false
	}
	_, n, err := nbt.DecodeNetworkQuota(r.data[r.pos:], nbt.NetworkQuota)
	if err != nil {
		r.fail(err)
		return false
	}
	r.pos += n
	return true
}

func readTypedEntityData(r *Reader, registrySize int32) bool {
	if r.err != nil {
		return false
	}
	if id := r.ReadVarInt(); r.err != nil || id < 0 || id >= registrySize {
		return false
	}
	_, n, err := nbt.DecodeNetworkQuota(r.data[r.pos:], nbt.NetworkQuota)
	if err != nil {
		r.fail(err)
		return false
	}
	r.pos += n
	return true
}

func readPotionContents(r *Reader) (PotionContents, bool) {
	var contents PotionContents
	contents.Potion = NoPotion
	if r.ReadBool() {
		id := r.ReadVarInt()
		if id < 0 || id >= RegistrySizePotion {
			return contents, false
		}
		contents.Potion = id
	}
	if r.ReadBool() {
		color := r.ReadI32()
		contents.CustomColor = &color
	}
	effects := r.ReadVarInt()
	if r.Err() != nil || effects < 0 {
		return contents, false
	}
	for range effects {
		id := r.ReadVarInt()
		if id < 0 || id >= RegistrySizeMobEffect {
			return contents, false
		}
		spec, ok := readPotionEffect(r, id, 0)
		if !ok {
			return contents, false
		}
		contents.CustomEffects = append(contents.CustomEffects, spec)
	}
	if r.ReadBool() {
		name := r.ReadString(32767)
		contents.CustomName = &name
	}
	return contents, r.Err() == nil
}

func (b *Buffer) PutPotionContents(contents PotionContents) {
	b.PutBool(contents.Potion != NoPotion)
	if contents.Potion != NoPotion {
		b.PutVarInt(contents.Potion)
	}
	b.PutBool(contents.CustomColor != nil)
	if contents.CustomColor != nil {
		b.PutI32(*contents.CustomColor)
	}
	b.PutVarInt(int32(len(contents.CustomEffects)))
	for i := range contents.CustomEffects {
		b.PutVarInt(contents.CustomEffects[i].ID)
		visible := contents.CustomEffects[i]
		visible.Hidden = nil
		putPotionEffectChain(b, &visible)
	}
	b.PutBool(contents.CustomName != nil)
	if contents.CustomName != nil {
		b.PutString(*contents.CustomName)
	}
}

func putPotionEffectChain(b *Buffer, spec *PotionEffectSpec) {
	b.PutVarInt(spec.Amplifier)
	b.PutVarInt(spec.Duration)
	b.PutBool(spec.Ambient)
	b.PutBool(spec.ShowParticles)
	b.PutBool(spec.ShowIcon)
	b.PutBool(spec.Hidden != nil)
	if spec.Hidden != nil {
		putPotionEffectChain(b, spec.Hidden)
	}
}

func readPotionEffect(r *Reader, id, chain int32) (PotionEffectSpec, bool) {
	if chain > maxComponentDepth {
		r.fail(ErrSlotTooDeep)
		return PotionEffectSpec{}, false
	}
	spec := PotionEffectSpec{
		ID:            id,
		Amplifier:     r.ReadVarInt(),
		Duration:      r.ReadVarInt(),
		Ambient:       r.ReadBool(),
		ShowParticles: r.ReadBool(),
		ShowIcon:      r.ReadBool(),
	}
	if r.ReadBool() {
		hidden, ok := readPotionEffect(r, id, chain+1)
		if !ok {
			return spec, false
		}
		spec.Hidden = &hidden
	}
	return spec, r.Err() == nil
}

func readBundleContents(r *Reader, depth int) ([]ItemStack, bool) {
	count := r.ReadVarInt()
	if r.Err() != nil || count < 0 {
		return nil, false
	}
	var items []ItemStack
	for range count {
		entry, ok := readItemTemplate(r, depth)
		if !ok {
			return nil, false
		}
		items = append(items, entry)
	}
	return items, r.Err() == nil
}

func readWritableBookContent(r *Reader) bool {
	_, ok := writableBookValue(r)
	return ok
}

func readWrittenBookContent(r *Reader) bool {
	_, ok := writtenBookValue(r, ReadText)
	return ok
}

func readProfile(r *Reader) bool {
	_, ok := profileValue(r)
	return ok
}

func readBannerPatterns(r *Reader) bool {
	_, ok := bannerPatternsValue(r)
	return ok
}

func readPaintingVariant(r *Reader) bool {
	switch variant := r.ReadVarInt(); {
	case variant == 0:
		r.ReadVarInt()
		r.ReadVarInt()
		if !readIdentifier(r) {
			return false
		}
		for range 2 {
			if r.ReadBool() {
				if _, ok := ReadText(r); !ok {
					return false
				}
			}
		}
	case variant > 0 && variant <= sizePaintingVariant():
	default:
		return false
	}
	return r.Err() == nil
}

func (s ItemStack) PaintingVariantOf() (int32, bool) {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentPaintingVariant {
			continue
		}
		r := NewReader(raw.Data)
		v := r.ReadVarInt()
		if r.Err() != nil || v < 1 || v > sizePaintingVariant() {
			return 0, false
		}
		return v - 1, true
	}
	return 0, false
}

func (s *ItemStack) SetPaintingVariant(id int32) {
	var value Buffer
	value.PutVarInt(id + 1)
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: DataComponentPaintingVariant, Data: value.Bytes()})
}

func readInstrument(r *Reader) bool {
	id := r.ReadVarInt()
	return r.Err() == nil && id >= 1 && id <= sizeInstrument()
}

func (s ItemStack) InstrumentOf() (int32, bool) {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentInstrument {
			continue
		}
		r := NewReader(raw.Data)
		id := r.ReadVarInt()
		if r.Err() != nil || r.Remaining() != 0 || id < 1 || id > sizeInstrument() {
			return 0, false
		}
		return id - 1, true
	}
	return 0, false
}

func (s *ItemStack) SetInstrument(id int32) {
	var value Buffer
	value.PutVarInt(id + 1)
	s.putRaw(RawComponent{Type: DataComponentInstrument, Data: value.Bytes()})
}

func readTrim(r *Reader) bool {
	if !readTrimMaterial(r) {
		return false
	}
	switch pattern := r.ReadVarInt(); {
	case pattern == 0:
		if !readIdentifier(r) {
			return false
		}
		if _, ok := ReadText(r); !ok {
			return false
		}
		r.ReadBool()
	case pattern < 0 || pattern > sizeTrimPattern():
		return false
	}
	return r.Err() == nil
}

func readTrimMaterial(r *Reader) bool {
	switch material := r.ReadVarInt(); {
	case material == 0:
		if !readIdentifier(r) {
			return false
		}
		if _, ok := ReadText(r); !ok {
			return false
		}
	case material < 0 || material > sizeTrimMaterial():
		return false
	}
	return r.Err() == nil
}

func (s *ItemStack) SetTrim(material, pattern int32) {
	var value Buffer
	value.PutVarInt(material + 1)
	value.PutVarInt(pattern + 1)
	s.putRaw(RawComponent{Type: DataComponentTrim, Data: value.Bytes()})
}

func (s ItemStack) TrimOf() (material, pattern int32, ok bool) {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentTrim {
			continue
		}
		r := NewReader(raw.Data)
		m, p := r.ReadVarInt(), r.ReadVarInt()
		if r.Err() != nil || r.Remaining() != 0 ||
			m < 1 || m > sizeTrimMaterial() ||
			p < 1 || p > sizeTrimPattern() {
			return 0, 0, false
		}
		return m - 1, p - 1, true
	}
	return 0, 0, false
}

func (s ItemStack) BlockStatePropertiesOf() (map[string]string, bool) {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentBlockState {
			continue
		}
		r := NewReader(raw.Data)
		props, ok := readBlockStateMap(r)
		if !ok || r.Remaining() != 0 {
			return nil, false
		}
		return props, true
	}
	return nil, false
}

var BlockTagKnown func(tag string) bool

type BlockPredicate struct {
	Blocks BlockPredicateSet
	Props  []BlockPredicateProp
	NBT    nbt.Compound
}

type BlockPredicateSet struct {
	Present bool
	Inline  []int32
	Tag     string
}

type BlockPredicateProp struct {
	Name     string
	Value    string
	Ranged   bool
	Min, Max string
}

func (s ItemStack) CanPlaceOn() ([]BlockPredicate, bool) {
	return s.blockPredicates(DataComponentCanPlaceOn)
}

func (s ItemStack) CanBreak() ([]BlockPredicate, bool) {
	return s.blockPredicates(DataComponentCanBreak)
}

func (s ItemStack) blockPredicates(component int32) ([]BlockPredicate, bool) {
	for _, raw := range s.Raw {
		if raw.Type == component {
			return readBlockPredicates(NewReader(raw.Data))
		}
	}
	return nil, false
}

func (s *ItemStack) SetBlockPredicates(component int32, predicates []BlockPredicate) bool {
	var value Buffer
	value.PutVarInt(int32(len(predicates)))
	for _, p := range predicates {
		value.PutBool(p.Blocks.Present)
		if p.Blocks.Present {
			putBlockSet(&value, p.Blocks)
		}
		value.PutBool(p.Props != nil)
		if p.Props != nil {
			value.PutVarInt(int32(len(p.Props)))
			for _, m := range p.Props {
				value.PutString(m.Name)
				value.PutBool(!m.Ranged)
				if !m.Ranged {
					value.PutString(m.Value)
					continue
				}
				for _, end := range [...]string{m.Min, m.Max} {
					value.PutBool(end != "")
					if end != "" {
						value.PutString(end)
					}
				}
			}
		}
		value.PutBool(p.NBT != nil)
		if p.NBT != nil {
			encoded, err := nbt.EncodeNetwork(p.NBT)
			if err != nil {
				return false
			}
			value.PutRaw(encoded)
		}
		value.PutVarInt(0)
		value.PutVarInt(0)
	}
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: component, Data: value.Bytes()})
	return true
}

func (s *ItemStack) SetBlockStateProperties(props map[string]string) {
	tag := nbt.NewOrderedCompound(len(props))
	for _, key := range slices.Sorted(maps.Keys(props)) {
		tag.Set(key, nbt.String(props[key]))
	}
	s.SetBlockStatePropertiesTag(tag)
}

func readBlockSet(r *Reader) (BlockPredicateSet, bool) {
	set := BlockPredicateSet{Present: true}
	n := r.ReadVarInt()
	if r.Err() != nil || n < 0 {
		return set, false
	}
	if n == 0 {
		tag := r.ReadString(32767)
		if r.Err() != nil || !ValidIdentifier(tag) ||
			(BlockTagKnown != nil && !BlockTagKnown(tag)) {
			return set, false
		}
		set.Tag = tag
		return set, true
	}
	ids := make([]int32, 0, min(n-1, int32(r.Remaining())))
	for range n - 1 {
		id := r.ReadVarInt()
		if r.Err() != nil || id < 0 || id >= RegistrySizeBlock {
			return set, false
		}
		ids = append(ids, id)
	}
	set.Inline = ids
	return set, true
}

func readBlockPredicates(r *Reader) ([]BlockPredicate, bool) {
	count := r.ReadVarInt()
	if r.Err() != nil || count < 0 {
		return nil, false
	}
	predicates := make([]BlockPredicate, 0, min(count, int32(r.Remaining()/5)))
	for range count {
		p := BlockPredicate{}
		if r.ReadBool() {
			set, ok := readBlockSet(r)
			if !ok {
				return nil, false
			}
			p.Blocks = set
		}
		if r.ReadBool() {
			props := r.ReadVarInt()
			if r.Err() != nil || props < 0 {
				return nil, false
			}
			p.Props = []BlockPredicateProp{}
			for range props {
				m := BlockPredicateProp{Name: r.ReadString(32767)}
				if r.Err() != nil {
					return nil, false
				}
				if r.ReadBool() {
					m.Value = r.ReadString(32767)
					if r.Err() != nil {
						return nil, false
					}
				} else {
					m.Ranged = true
					if r.ReadBool() {
						m.Min = r.ReadString(32767)
					}
					if r.ReadBool() {
						m.Max = r.ReadString(32767)
					}
					if r.Err() != nil {
						return nil, false
					}
				}
				p.Props = append(p.Props, m)
			}
		}
		if r.ReadBool() {
			if r.Err() != nil {
				return nil, false
			}
			tag, n, err := nbt.DecodeNetworkQuota(r.data[r.pos:], nbt.NetworkQuota)
			if err != nil {
				r.fail(err)
				return nil, false
			}
			r.pos += n
			compound, ok := tag.(nbt.Compound)
			if !ok {
				return nil, false
			}
			p.NBT = compound
		}
		if exact := r.ReadVarInt(); r.Err() != nil || exact != 0 {
			return nil, false
		}
		if partial := r.ReadVarInt(); r.Err() != nil || partial != 0 {
			return nil, false
		}
		predicates = append(predicates, p)
	}
	if r.Err() != nil {
		return nil, false
	}
	return predicates, true
}

func readIdentifier(r *Reader) bool {
	id := r.ReadString(32767)
	return r.Err() == nil && ValidIdentifier(id)
}

func ValidIdentifier(id string) bool {
	namespace, path := "minecraft", id
	if i := strings.IndexByte(id, ':'); i >= 0 {
		path = id[i+1:]
		if i > 0 {
			namespace = id[:i]
		}
	}
	return validIdentifierPart(namespace, "_.-") &&
		namespace != ".." && validIdentifierPart(path, "_./-")
}

func IdentifierError(id string) string {
	if ValidIdentifier(id) {
		return ""
	}
	namespace, path := "minecraft", id
	if i := strings.IndexByte(id, ':'); i >= 0 {
		path = id[i+1:]
		if i > 0 {
			namespace = id[:i]
		}
	}
	location := namespace + ":" + path
	if !validIdentifierPart(namespace, "_.-") || namespace == ".." {
		return "Not a valid resource location: " + id +
			" Non [a-z0-9_.-] character in namespace of identifier: " + location
	}
	return "Not a valid resource location: " + id +
		" Non [a-z0-9/._-] character in path of location: " + location
}

func validIdentifierPart(s, punctuation string) bool {
	for _, c := range s {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			continue
		}
		if !strings.ContainsRune(punctuation, c) {
			return false
		}
	}
	return true
}
