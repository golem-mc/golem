package protocol

import "slices"

// maxHiddenComponents bounds a tooltip_display list; one entry per data
// component type is the most a codec that rejects duplicates can carry.
const maxHiddenComponents = 256

// SetItemName lays minecraft:item_name on the stack, the name an item shows
// when it has no custom name.
func (s *ItemStack) SetItemName(name Text) {
	s.setRaw(DataComponentItemName, func(value *Buffer) {
		value.PutText(name)
	})
}

// SetRarity lays minecraft:rarity on the stack, a Rarity ordinal.
func (s *ItemStack) SetRarity(rarity int32) {
	s.setRaw(DataComponentRarity, func(value *Buffer) {
		value.PutVarInt(rarity)
	})
}

// RarityOf returns the stack's minecraft:rarity ordinal, if present.
func (s ItemStack) RarityOf() (int32, bool) {
	r, ok := s.rawReader(DataComponentRarity)
	if !ok {
		return 0, false
	}
	rarity := r.ReadVarInt()
	return rarity, r.Err() == nil && r.Remaining() == 0
}

// SetHiddenTooltipComponents lays minecraft:tooltip_display on the stack,
// hiding the named data components from the tooltip.
func (s *ItemStack) SetHiddenTooltipComponents(components ...int32) {
	s.SetTooltipDisplay(false, components)
}

// readTooltipDisplay reads a hide flag and a list of component type IDs.
// vanilla: TooltipDisplay.STREAM_CODEC
func readTooltipDisplay(r *Reader) bool {
	r.ReadBool()
	n := r.ReadVarInt()
	if r.Err() != nil || n < 0 || n > maxHiddenComponents {
		return false
	}
	for range n {
		r.ReadVarInt()
	}
	return r.Err() == nil
}

// ItemNameOf returns the item name component, if present.
func (s ItemStack) ItemNameOf() (Text, bool) {
	r, ok := s.rawReader(DataComponentItemName)
	if !ok {
		return Text{}, false
	}
	text, ok := ReadText(r)
	return text, ok && r.Remaining() == 0
}

// SetItemModel lays minecraft:item_model on the stack.
func (s *ItemStack) SetItemModel(model string) { s.setIdentifier(DataComponentItemModel, model) }

// ItemModelOf returns the stack's minecraft:item_model, if present.
func (s ItemStack) ItemModelOf() (string, bool) { return s.identifierOf(DataComponentItemModel) }

// SetTooltipStyle lays minecraft:tooltip_style on the stack.
func (s *ItemStack) SetTooltipStyle(style string) { s.setIdentifier(DataComponentTooltipStyle, style) }

// TooltipStyleOf returns the stack's minecraft:tooltip_style, if present.
func (s ItemStack) TooltipStyleOf() (string, bool) { return s.identifierOf(DataComponentTooltipStyle) }

func (s *ItemStack) setIdentifier(component int32, id string) {
	s.setRaw(component, func(value *Buffer) {
		value.PutString(id)
	})
}

func (s ItemStack) identifierOf(component int32) (string, bool) {
	r, ok := s.rawReader(component)
	if !ok {
		return "", false
	}
	id := r.ReadString(32767)
	return id, r.Err() == nil && r.Remaining() == 0
}

// BreakSoundOf returns the stack's minecraft:break_sound, if present.
func (s ItemStack) BreakSoundOf() (SoundHolder, bool) {
	r, ok := s.rawReader(DataComponentBreakSound)
	if !ok {
		return SoundHolder{}, false
	}
	h, ok := readSoundHolder(r)
	return h, ok && r.Remaining() == 0
}

// readDyedColor reads minecraft:dyed_color: the colour as one four-byte int.
// vanilla: DyedItemColor.STREAM_CODEC
func readDyedColor(r *Reader) bool {
	r.ReadI32()
	return r.Err() == nil
}

func (s *ItemStack) SetDyedColor(rgb int32) {
	s.setRaw(DataComponentDyedColor, func(value *Buffer) {
		value.PutI32(rgb)
	})
}

func (s ItemStack) HasDyedColor() bool {
	_, ok := s.rawReader(DataComponentDyedColor)
	return ok
}

func (s *ItemStack) RemoveDyedColor() { s.dropRaw(DataComponentDyedColor) }

// RemoveLastBannerPattern drops the top layer of the stack's
// minecraft:banner_patterns, keeping the other layers byte for byte (inline
// patterns included, which SetBannerPatterns cannot write). It reports false
// for a stack with no layer to drop or a value that does not read.
// vanilla: BannerPatternLayers.removeLast
func (s *ItemStack) RemoveLastBannerPattern() bool {
	r, ok := s.rawReader(DataComponentBannerPatterns)
	if !ok {
		return false
	}
	count := r.ReadVarInt()
	if r.Err() != nil || count <= 0 {
		return false
	}
	layersStart, lastStart := len(r.data)-r.Remaining(), 0
	for range count {
		lastStart = len(r.data) - r.Remaining()
		if pattern := r.ReadVarInt(); pattern == 0 {
			readIdentifier(r)
			r.ReadString(32767)
		}
		r.ReadVarInt()
		if r.Err() != nil {
			return false
		}
	}
	if count == 1 {
		// An empty list is the banner's default, which the patch leaves out.
		s.dropRaw(DataComponentBannerPatterns)
		return true
	}
	var out Buffer
	out.PutVarInt(count - 1)
	out.PutRaw(r.data[layersStart:lastStart])
	s.Raw = slices.Clone(s.Raw)
	i := slices.IndexFunc(s.Raw, func(c RawComponent) bool { return c.Type == DataComponentBannerPatterns })
	s.Raw[i].Data = out.Bytes()
	return true
}

func (s ItemStack) DyedColorOf() (int32, bool) {
	r, ok := s.rawReader(DataComponentDyedColor)
	if !ok {
		return 0, false
	}
	rgb := r.ReadI32()
	if r.Err() != nil || r.Remaining() != 0 {
		return 0, false
	}
	return rgb, true
}

// CustomModelData is minecraft:custom_model_data, the values a resource
// pack's item model selects on.
// vanilla: CustomModelData
type CustomModelData struct {
	Floats  []float32
	Flags   []bool
	Strings []string
	Colors  []int32 // RGB
}

// SetCustomModelData lays minecraft:custom_model_data on the stack.
// vanilla: CustomModelData.STREAM_CODEC
func (s *ItemStack) SetCustomModelData(d CustomModelData) {
	s.setRaw(DataComponentCustomModelData, func(b *Buffer) {
		b.PutVarInt(int32(len(d.Floats)))
		for _, f := range d.Floats {
			b.PutF32(f)
		}
		b.PutVarInt(int32(len(d.Flags)))
		for _, f := range d.Flags {
			b.PutBool(f)
		}
		b.PutVarInt(int32(len(d.Strings)))
		for _, str := range d.Strings {
			b.PutString(str)
		}
		b.PutVarInt(int32(len(d.Colors)))
		for _, c := range d.Colors {
			b.PutI32(c)
		}
	})
}

func (s ItemStack) CustomModelDataOf() (CustomModelData, bool) {
	r, ok := s.rawReader(DataComponentCustomModelData)
	if !ok {
		return CustomModelData{}, false
	}
	return readCustomModelData(r)
}

// readCustomModelData reads the four counted lists: floats, flags, strings
// of at most 32767 code units and int colours.
// vanilla: CustomModelData.STREAM_CODEC
func readCustomModelData(r *Reader) (CustomModelData, bool) {
	var d CustomModelData
	count := func() int {
		n := r.ReadVarInt()
		if r.Err() != nil || n < 0 || int(n) > r.Remaining() {
			return -1
		}
		return int(n)
	}
	n := count()
	for range n {
		d.Floats = append(d.Floats, r.ReadF32())
	}
	if n < 0 {
		return CustomModelData{}, false
	}
	n = count()
	for range n {
		d.Flags = append(d.Flags, r.ReadBool())
	}
	if n < 0 {
		return CustomModelData{}, false
	}
	n = count()
	for range n {
		d.Strings = append(d.Strings, r.ReadString(32767))
	}
	if n < 0 {
		return CustomModelData{}, false
	}
	n = count()
	for range n {
		d.Colors = append(d.Colors, r.ReadI32())
	}
	if n < 0 || r.Err() != nil {
		return CustomModelData{}, false
	}
	return d, true
}

// ContainerLoot is minecraft:container_loot, the table a placed container
// rolls into its slots on first open; the zero value is absence. It has no
// network codec, so it lives only in the server's slots and saved files.
// vanilla: DataComponents.CONTAINER_LOOT, SeededContainerLoot
type ContainerLoot struct {
	Table string
	Seed  int64
}
