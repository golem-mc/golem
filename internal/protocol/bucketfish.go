package protocol

import (
	"github.com/golem-mc/golem/nbt"
)

// SetBucketEntityData lays minecraft:bucket_entity_data on the stack: the
// compound a mob bucket spawns its mob from.
// vanilla: Bucketable.saveDefaultDataToBucketTag
func (s *ItemStack) SetBucketEntityData(tag nbt.CompoundTag) {
	if tag == nil {
		tag = nbt.Compound{}
	}
	data, err := nbt.EncodeNetwork(tag)
	if err != nil {
		return
	}
	s.SetRaw(RawComponent{Type: DataComponentBucketEntityData, Data: data})
}

// BucketEntityData is the stack's minecraft:bucket_entity_data, nil when it
// carries none or one that does not read.
func (s ItemStack) BucketEntityData() nbt.Compound {
	tag, _ := nbt.CompoundView(s.BucketEntityDataTag())
	return tag
}

// BucketEntityDataTag reads bucket data retaining compound insertion history.
func (s ItemStack) BucketEntityDataTag() nbt.CompoundTag {
	r, ok := s.rawReader(DataComponentBucketEntityData)
	if !ok {
		return nil
	}
	tag, _, err := nbt.DecodeNetworkOrdered(r.data)
	if c, ok := tag.(nbt.CompoundTag); ok && err == nil {
		return c
	}
	return nil
}

// EnumOf is an enum component's wire id (minecraft:salmon/size,
// minecraft:rabbit/variant and the like) and whether the stack carries one.
func (s ItemStack) EnumOf(component int32) (int32, bool) {
	r, ok := s.rawReader(component)
	if !ok {
		return 0, false
	}
	id := r.ReadVarInt()
	return id, r.Err() == nil
}

// SetEnum lays an enum component on the stack by its wire id.
// vanilla: ByteBufCodecs.idMapper
func (s *ItemStack) SetEnum(component, id int32) {
	s.setRaw(component, func(value *Buffer) {
		value.PutVarInt(id)
	})
}

// SetSalmonSize lays minecraft:salmon/size on the stack, a Salmon.Variant id.
func (s *ItemStack) SetSalmonSize(size int32) { s.SetEnum(DataComponentSalmonSize, size) }

// SalmonSize is the stack's minecraft:salmon/size and whether it carries one.
func (s ItemStack) SalmonSize() (int32, bool) { return s.EnumOf(DataComponentSalmonSize) }

// SetAxolotlVariant lays minecraft:axolotl/variant on the bucket.
// vanilla: Axolotl.saveToBucketTag, Variant.STREAM_CODEC
func (s *ItemStack) SetAxolotlVariant(variant int32) { s.SetEnum(DataComponentAxolotlVariant, variant) }

// AxolotlVariant is the bucket's minecraft:axolotl/variant component.
func (s ItemStack) AxolotlVariant() (int32, bool) { return s.EnumOf(DataComponentAxolotlVariant) }

// SetTropicalFishVariant writes the packed variant as three bucket components.
// vanilla: TropicalFish.saveToBucketTag, Pattern.STREAM_CODEC, DyeColor.STREAM_CODEC
func (s *ItemStack) SetTropicalFishVariant(variant int32) {
	for _, part := range []struct{ typ, value int32 }{
		{DataComponentTropicalFishPattern, variant & 0xffff},
		{DataComponentTropicalFishBaseColor, variant >> 16 & 0xff},
		{DataComponentTropicalFishPatternColor, variant >> 24 & 0xff},
	} {
		s.SetEnum(part.typ, part.value)
	}
}

// TropicalFishVariant applies the bucket's variant components to fallback.
func (s ItemStack) TropicalFishVariant(fallback int32) int32 {
	for _, part := range [...]struct{ typ, mask, shift int32 }{
		{DataComponentTropicalFishPattern, 0xffff, 0},
		{DataComponentTropicalFishBaseColor, 0xff, 16},
		{DataComponentTropicalFishPatternColor, 0xff, 24},
	} {
		mask, shift := part.mask, part.shift
		r, ok := s.rawReader(part.typ)
		if !ok {
			continue
		}
		value := r.ReadVarInt()
		if r.Err() == nil {
			// The stream codecs map unknown ids to kob or white.
			if (shift == 0 && (value < 0 || value&0xff > 1 || value>>8 > 5)) || (shift != 0 && (value < 0 || value > 15)) {
				value = 0
			}
			fallback = fallback & ^(mask<<shift) | (value&mask)<<shift
		}
	}
	return fallback
}
