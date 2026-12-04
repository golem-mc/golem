package protocol

import (
	"encoding/binary"
	"hash/crc32"
	"math"
	"sort"
	"unicode/utf16"

	"github.com/golem-mc/golem/nbt"
)

var crc32cTable = crc32.MakeTable(crc32.Castagnoli)

const (
	hashTagEmpty      = 0x01
	hashTagMapStart   = 0x02
	hashTagMapEnd     = 0x03
	hashTagListStart  = 0x04
	hashTagListEnd    = 0x05
	hashTagByte       = 0x06
	hashTagShort      = 0x07
	hashTagInt        = 0x08
	hashTagLong       = 0x09
	hashTagFloat      = 0x0A
	hashTagDouble     = 0x0B
	hashTagString     = 0x0C
	hashTagBoolean    = 0x0D
	hashByteArrayTags = 0x0E
)

var EnchantmentName func(id int32) (string, bool)

var ItemName func(id int32) (string, bool)

var componentNames = map[int32]string{
	DataComponentDamage:                   "minecraft:damage",
	DataComponentUnbreakable:              "minecraft:unbreakable",
	DataComponentCustomName:               "minecraft:custom_name",
	DataComponentEnchantments:             "minecraft:enchantments",
	DataComponentRepairCost:               "minecraft:repair_cost",
	DataComponentEnchantmentGlintOverride: "minecraft:enchantment_glint_override",
	DataComponentStoredEnchantments:       "minecraft:stored_enchantments",
	DataComponentContainer:                "minecraft:container",
}

type hashBuilder struct {
	buf []byte
}

func (h *hashBuilder) putByte(b byte)    { h.buf = append(h.buf, b) }
func (h *hashBuilder) putRaw(raw []byte) { h.buf = append(h.buf, raw...) }

func (h *hashBuilder) putIntLE(v int32) {
	h.buf = binary.LittleEndian.AppendUint32(h.buf, uint32(v))
}

func (h *hashBuilder) putLongLE(v int64) {
	h.buf = binary.LittleEndian.AppendUint64(h.buf, uint64(v))
}

func (h *hashBuilder) putF32LE(v float32) {
	h.buf = binary.LittleEndian.AppendUint32(h.buf, math.Float32bits(v))
}

func (h *hashBuilder) putF64LE(v float64) {
	h.buf = binary.LittleEndian.AppendUint64(h.buf, math.Float64bits(v))
}

func (h *hashBuilder) putString(s string) {
	units := utf16.Encode([]rune(s))
	h.putIntLE(int32(len(units)))
	for _, unit := range units {
		h.buf = binary.LittleEndian.AppendUint16(h.buf, unit)
	}
}

func (h *hashBuilder) sum() [4]byte {
	var d [4]byte
	binary.LittleEndian.PutUint32(d[:], crc32Checksum(h.buf))
	return d
}

func crc32Checksum(data []byte) uint32 {
	return crc32.Checksum(data, crc32cTable)
}

func hashEmptyMap() [4]byte {
	var h hashBuilder
	h.putByte(hashTagMapStart)
	h.putByte(hashTagMapEnd)
	return h.sum()
}

func hashBool(v bool) [4]byte {
	var h hashBuilder
	h.putByte(hashTagBoolean)
	if v {
		h.putByte(1)
	} else {
		h.putByte(0)
	}
	return h.sum()
}

func hashInt(v int32) [4]byte {
	var h hashBuilder
	h.putByte(hashTagInt)
	h.putIntLE(v)
	return h.sum()
}

func hashString(s string) [4]byte {
	var h hashBuilder
	h.putByte(hashTagString)
	h.putString(s)
	return h.sum()
}

type hashTag struct {
	key   string
	value [4]byte
}

func hashCompound(fields []hashTag) [4]byte {
	keys := make([][4]byte, len(fields))
	order := make([]int, len(fields))
	for i, field := range fields {
		keys[i] = hashString(field.key)
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if ka, kb := uint32(int32Le(keys[a])), uint32(int32Le(keys[b])); ka != kb {
			return ka < kb
		}
		return uint32(int32Le(fields[a].value)) < uint32(int32Le(fields[b].value))
	})
	var h hashBuilder
	h.putByte(hashTagMapStart)
	for _, i := range order {
		h.putRaw(keys[i][:])
		h.putRaw(fields[i].value[:])
	}
	h.putByte(hashTagMapEnd)
	return h.sum()
}

func int32Le(d [4]byte) int32 {
	return int32(binary.LittleEndian.Uint32(d[:]))
}

func hashNBT(tag nbt.Tag) [4]byte {
	if v, ok := nbt.CompoundView(tag); ok {
		fields := make([]hashTag, 0, len(v))
		for name, value := range v {
			fields = append(fields, hashTag{key: name, value: hashNBT(value)})
		}
		return hashCompound(fields)
	}
	var h hashBuilder
	hashNBTInto(&h, tag)
	return h.sum()
}

func hashNBTInto(h *hashBuilder, tag nbt.Tag) {
	switch v := tag.(type) {
	case nbt.Byte:
		if v <= 1 {
			h.putByte(hashTagBoolean)
			h.putByte(byte(v))
			return
		}
		h.putByte(hashTagByte)
		h.putByte(byte(v))
	case nbt.Short:
		h.putByte(hashTagShort)
		h.buf = binary.LittleEndian.AppendUint16(h.buf, uint16(v))
	case nbt.Int:
		h.putByte(hashTagInt)
		h.putIntLE(int32(v))
	case nbt.Long:
		h.putByte(hashTagLong)
		h.putLongLE(int64(v))
	case nbt.Float:
		h.putByte(hashTagFloat)
		h.putF32LE(float32(v))
	case nbt.Double:
		h.putByte(hashTagDouble)
		h.putF64LE(float64(v))
	case nbt.String:
		h.putByte(hashTagString)
		h.putString(string(v))
	case nbt.ByteArray:
		h.putByte(hashByteArrayTags)
		h.putRaw(v)
		h.putByte(hashByteArrayTags + 1)
	case nbt.IntArray:
		h.putByte(hashByteArrayTags + 2)
		for _, value := range v {
			h.putIntLE(value)
		}
		h.putByte(hashByteArrayTags + 3)
	case nbt.LongArray:
		h.putByte(hashByteArrayTags + 4)
		for _, value := range v {
			h.putLongLE(value)
		}
		h.putByte(hashByteArrayTags + 5)
	case nbt.List:
		h.putByte(hashTagListStart)
		for _, item := range v.Items {
			digest := hashNBT(item)
			h.putRaw(digest[:])
		}
		h.putByte(hashTagListEnd)
	}
}

func componentChecksumOf(s ItemStack, component int32) ([4]byte, bool) {
	switch component {
	case DataComponentDamage:
		return hashInt(s.Damage), true
	case DataComponentUnbreakable:
		return hashEmptyMap(), true
	case DataComponentCustomName:
		return hashNBT(TextTag(*s.CustomName)), true
	case DataComponentEnchantments, DataComponentStoredEnchantments:
		levels := s.Enchantments
		if component == DataComponentStoredEnchantments {
			levels = s.StoredEnchantments
		}
		if len(levels) == 0 {
			return hashEmptyMap(), true
		}
		fields := make([]hashTag, 0, len(levels))
		for id, level := range levels {
			name, ok := enchantmentNameOf(id)
			if !ok {
				return [4]byte{}, false
			}
			fields = append(fields, hashTag{key: name, value: hashInt(level)})
		}
		return hashCompound(fields), true
	case DataComponentRepairCost:
		return hashInt(s.RepairCost), true
	case DataComponentEnchantmentGlintOverride:
		return hashBool(s.GlintOverride == GlintShown), true
	case DataComponentContainer:
		return hashContainer(s.Container)
	default:
		return [4]byte{}, false
	}
}

func hashContainer(contents []ItemStack) ([4]byte, bool) {
	var h hashBuilder
	h.putByte(hashTagListStart)
	for i, entry := range contents {
		if entry.Empty() {
			continue
		}
		template, ok := hashItemTemplate(entry)
		if !ok {
			return [4]byte{}, false
		}
		digest := hashCompound([]hashTag{
			{key: "slot", value: hashInt(int32(i))},
			{key: "item", value: template},
		})
		h.putRaw(digest[:])
	}
	h.putByte(hashTagListEnd)
	return h.sum(), true
}

func hashItemTemplate(entry ItemStack) ([4]byte, bool) {
	if ItemName == nil {
		return [4]byte{}, false
	}
	name, ok := ItemName(entry.ItemID)
	if !ok {
		return [4]byte{}, false
	}
	fields := []hashTag{{key: "id", value: hashString(name)}}
	if entry.Count != 1 {
		fields = append(fields, hashTag{key: "count", value: hashInt(entry.Count)})
	}
	components := componentsOf(entry)
	if len(components) > 0 {
		componentFields := make([]hashTag, 0, len(components))
		for _, component := range components {
			componentName, ok := componentNames[component]
			if !ok {
				return [4]byte{}, false
			}
			digest, ok := componentChecksumOf(entry, component)
			if !ok {
				return [4]byte{}, false
			}
			componentFields = append(componentFields, hashTag{key: componentName, value: digest})
		}
		fields = append(fields, hashTag{key: "components", value: hashCompound(componentFields)})
	}
	return hashCompound(fields), true
}

func enchantmentNameOf(id int32) (string, bool) {
	if EnchantmentName == nil {
		return "", false
	}
	return EnchantmentName(id)
}
