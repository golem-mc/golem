package protocol

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math/bits"
	"reflect"
	"slices"

	"github.com/golem-mc/golem/nbt"
)

type ItemStack struct {
	ItemID int32
	Count  int32

	Damage int32

	Enchantments map[int32]int32

	StoredEnchantments                       map[int32]int32
	enchantmentOrder, storedEnchantmentOrder []int32

	CustomName *Text

	RepairCost int32

	GlintOverride int8

	Unbreakable bool

	Intangible bool

	Removed Removals

	Container []ItemStack

	Lock nbt.CompoundTag

	intangibleLoaded []bool

	DebugStick      map[string]string
	debugStickOrder []string

	Recipes []string

	ContainerLoot ContainerLoot

	MapDecorations     map[string]MapDecoration
	mapDecorationOrder []string

	Raw []RawComponent

	patchOrder []int32

	kept uint8

	stackIdentity uint64
}

type RawComponent struct {
	Type int32

	Data []byte

	damage     *damageComponents
	blockState *nbt.OrderedCompound
}

func (s ItemStack) Equal(other ItemStack) bool {
	return s.Count == other.Count && s.Same(other)
}

func (s ItemStack) Empty() bool { return s.Count <= 0 }

func (s ItemStack) WithStackIdentity(id uint64) ItemStack {
	s.stackIdentity = id
	return s
}

func (s ItemStack) StackIdentity() uint64 { return s.stackIdentity }

func (s ItemStack) Enchanted() bool { return len(s.Enchantments) > 0 }

func (s ItemStack) Same(other ItemStack) bool {
	return s.SamePtr(&other)
}

func (s *ItemStack) SamePtr(other *ItemStack) bool {
	if s.ItemID != other.ItemID {
		return false
	}
	if !s.sameKeptEmpty(other) || s.Damage != other.Damage || s.RepairCost != other.RepairCost ||
		s.GlintOverride != other.GlintOverride || s.Unbreakable != other.Unbreakable ||
		s.Intangible != other.Intangible || !slices.Equal(s.intangibleLoaded, other.intangibleLoaded) ||
		s.Removed != other.Removed {
		return false
	}
	if s.CustomName != other.CustomName {
		if s.CustomName == nil || other.CustomName == nil || !namesEqual(*s.CustomName, *other.CustomName) {
			return false
		}
	}
	if len(s.Enchantments) != 0 || len(other.Enchantments) != 0 {
		if !sameEnchantments(s.Enchantments, other.Enchantments) {
			return false
		}
	}
	if len(s.Raw) != 0 || len(other.Raw) != 0 {
		if !sameRaw(s.Raw, other.Raw) {
			return false
		}
	}
	if s.Lock != nil || other.Lock != nil {
		if !nbt.Equal(s.Lock, other.Lock) {
			return false
		}
	}
	if len(s.DebugStick) != 0 || len(other.DebugStick) != 0 {
		if !reflect.DeepEqual(s.DebugStick, other.DebugStick) {
			return false
		}
	}
	if len(s.MapDecorations) != 0 || len(other.MapDecorations) != 0 {
		if !maps.Equal(s.MapDecorations, other.MapDecorations) {
			return false
		}
	}
	if s.ContainerLoot != other.ContainerLoot || !slices.Equal(s.Recipes, other.Recipes) {
		return false
	}
	if (s.Container != nil) != (other.Container != nil) {
		return false
	}
	if len(s.Container) != 0 || len(other.Container) != 0 {
		if !sameContainer(s.Container, other.Container) {
			return false
		}
	}
	if len(s.StoredEnchantments) != 0 || len(other.StoredEnchantments) != 0 {
		return sameEnchantments(s.StoredEnchantments, other.StoredEnchantments)
	}
	return true
}

func sameRaw(a, b []RawComponent) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 || &a[0] == &b[0] {
		return true
	}
	aligned := true
	for i := range a {
		if a[i].Type != b[i].Type || !bytes.Equal(a[i].Data, b[i].Data) {
			aligned = false
			break
		}
	}
	if aligned {
		return true
	}
	for _, ra := range a {
		found := false
		for _, rb := range b {
			if ra.Type == rb.Type && (bytes.Equal(ra.Data, rb.Data) || sameBlockStateProperties(ra, rb)) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func sameContainer(a, b []ItemStack) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !a[i].Equal(b[i]) {
			return false
		}
	}
	return true
}

func sameEnchantments(a, b map[int32]int32) bool {
	if len(a) != len(b) {
		return false
	}
	for id, level := range a {
		if other, ok := b[id]; !ok || other != level {
			return false
		}
	}
	return true
}

func TextEqual(a, b Text) bool { return namesEqual(a, b) }

func namesEqual(a, b Text) bool {
	if a.Raw != nil || b.Raw != nil {
		return a.Raw != nil && b.Raw != nil && nbt.Equal(a.Raw, b.Raw)
	}
	if a.Text != b.Text || a.Translate != b.Translate || a.Color != b.Color ||
		a.Bold != b.Bold || a.Italic != b.Italic || a.Underline != b.Underline ||
		a.Insertion != b.Insertion || a.ClickCommand != b.ClickCommand || a.ClickCopy != b.ClickCopy || a.ClickURL != b.ClickURL ||
		a.ClickRun != b.ClickRun || a.ClickPage != b.ClickPage ||
		len(a.With) != len(b.With) || len(a.Extra) != len(b.Extra) {
		return false
	}
	for i := range a.With {
		if !namesEqual(a.With[i], b.With[i]) {
			return false
		}
	}
	for i := range a.Extra {
		if !namesEqual(a.Extra[i], b.Extra[i]) {
			return false
		}
	}
	if (a.HoverEntity == nil) != (b.HoverEntity == nil) ||
		(a.HoverItem == nil) != (b.HoverItem == nil) ||
		(a.HoverText == nil) != (b.HoverText == nil) {
		return false
	}
	if a.HoverText != nil && !namesEqual(*a.HoverText, *b.HoverText) {
		return false
	}
	if a.Number == nil || b.Number == nil {
		if (a.Number == nil) != (b.Number == nil) {
			return false
		}
	} else if *a.Number != *b.Number {
		return false
	}
	if a.Float == nil || b.Float == nil {
		if (a.Float == nil) != (b.Float == nil) {
			return false
		}
	} else if *a.Float != *b.Float {
		return false
	}
	if a.HoverEntity != nil && !namesEqual(a.HoverEntity.Name, b.HoverEntity.Name) {
		return false
	}
	if a.HoverEntity != nil &&
		(a.HoverEntity.ID != b.HoverEntity.ID || a.HoverEntity.UUID != b.HoverEntity.UUID) {
		return false
	}
	if a.HoverItem != nil &&
		(a.HoverItem.ID != b.HoverItem.ID || a.HoverItem.Count != b.HoverItem.Count ||
			len(a.HoverItem.Components) != len(b.HoverItem.Components)) {
		return false
	}
	return true
}

func (b *Buffer) PutComponentData(s ItemStack, component int32) {
	for _, raw := range s.Raw {
		if raw.Type == component {
			b.PutRaw(raw.Data)
			return
		}
	}
	switch component {
	case DataComponentMapDecorations:
		data, _ := nbt.EncodeNetwork(s.MapDecorationsTag())
		b.PutRaw(data)
	case DataComponentDamage:
		b.PutVarInt(s.Damage)
	case DataComponentUnbreakable:
	case DataComponentCustomName:
		b.PutText(*s.CustomName)
	case DataComponentEnchantments, DataComponentStoredEnchantments:
		levels := s.Enchantments
		if component == DataComponentStoredEnchantments {
			levels = s.StoredEnchantments
		}
		ids := s.EnchantmentIDs(component == DataComponentStoredEnchantments)
		b.PutVarInt(int32(len(ids)))
		for _, id := range ids {
			b.PutVarInt(id)
			b.PutVarInt(levels[id])
		}
	case DataComponentRepairCost:
		b.PutVarInt(s.RepairCost)
	case DataComponentEnchantmentGlintOverride:
		b.PutBool(s.GlintOverride == GlintShown)
	case DataComponentContainer:
		length := 0
		for i, entry := range s.Container {
			if !entry.Empty() {
				length = i + 1
			}
		}
		b.PutVarInt(int32(length))
		for i := range length {
			entry := ItemStack{}
			if i < len(s.Container) {
				entry = s.Container[i]
			}
			if entry.Empty() {
				b.PutBool(false)
				continue
			}
			b.PutBool(true)
			b.PutVarInt(entry.ItemID)
			b.PutVarInt(entry.Count)
			components := componentsOf(entry)
			entry.orderPatch(components)
			b.PutVarInt(int32(len(components)))
			b.PutVarInt(entry.Removed.count())
			for _, component := range components {
				b.PutVarInt(component)
				b.PutComponentData(entry, component)
			}
			b.putRemovedComponents(entry)
		}
	}
}

func componentsOf(s ItemStack) []int32 {
	var ids []int32
	if len(s.MapDecorations) > 0 || s.KeptEmpty(DataComponentMapDecorations) {
		ids = append(ids, DataComponentMapDecorations)
	}
	if s.Damage > 0 || s.KeptEmpty(DataComponentDamage) {
		ids = append(ids, DataComponentDamage)
	}
	if s.Unbreakable {
		ids = append(ids, DataComponentUnbreakable)
	}
	if s.CustomName != nil {
		ids = append(ids, DataComponentCustomName)
	}
	if len(s.Enchantments) > 0 {
		ids = append(ids, DataComponentEnchantments)
	}
	if s.RepairCost > 0 {
		ids = append(ids, DataComponentRepairCost)
	}
	if s.GlintOverride != GlintUnset {
		ids = append(ids, DataComponentEnchantmentGlintOverride)
	}
	if len(s.StoredEnchantments) > 0 || s.KeptEmpty(DataComponentStoredEnchantments) {
		ids = append(ids, DataComponentStoredEnchantments)
	}
	if s.Container != nil {
		ids = append(ids, DataComponentContainer)
	}
	for _, raw := range s.Raw {
		ids = append(ids, raw.Type)
	}
	return ids
}

func (b *Buffer) putRemovedComponents(s ItemStack) {
	if s.Removed == (Removals{}) {
		return
	}
	if w0, w1 := s.Removed[0], s.Removed[1]; w1 == 0 && w0&(w0-1) == 0 {
		b.PutVarInt(removable[bits.TrailingZeros64(w0)].Type)
		return
	} else if w0 == 0 && w1&(w1-1) == 0 {
		b.PutVarInt(removable[64+bits.TrailingZeros64(w1)].Type)
		return
	}
	var buf [len(removable)]int32
	types := buf[:0]
	for i, word := range s.Removed {
		for word != 0 {
			types = append(types, removable[i*64+bits.TrailingZeros64(word)].Type)
			word &= word - 1
		}
	}
	s.orderPatch(types)
	for _, t := range types {
		b.PutVarInt(t)
	}
}

func (b *Buffer) PutExactPredicate(s ItemStack, ids []int32) {
	if len(ids) == 0 {
		b.PutVarInt(0)
		return
	}
	ordered := slices.Clone(ids)
	s.orderPatch(ordered)
	b.PutVarInt(int32(len(ordered)))
	for _, component := range ordered {
		b.PutVarInt(component)
		b.PutComponentData(s, component)
	}
}

func (r *Reader) ReadExactPredicate() (ItemStack, []int32, bool) {
	count := r.ReadVarInt()
	if r.Err() != nil || count < 0 {
		return ItemStack{}, nil, false
	}
	var stack ItemStack
	var ids []int32
	for range count {
		id := r.ReadVarInt()
		if !readComponentData(r, &stack, id, 0) {
			return ItemStack{}, nil, false
		}
		ids = append(ids, id)
	}
	return stack, ids, r.Err() == nil
}

func (b *Buffer) PutSlot(s ItemStack) {
	if s.Empty() {
		b.PutVarInt(0)
		return
	}
	b.PutVarInt(s.Count)
	b.PutVarInt(s.ItemID)
	components := componentsOf(s)
	s.orderPatch(components)
	b.PutVarInt(int32(len(components)))
	b.PutVarInt(s.Removed.count())
	for _, component := range components {
		b.PutVarInt(component)
		b.PutComponentData(s, component)
	}
	b.putRemovedComponents(s)
}

func (b *Buffer) PutUntrustedSlot(s ItemStack) {
	if s.Empty() {
		b.PutVarInt(0)
		return
	}
	b.PutVarInt(s.Count)
	b.PutVarInt(s.ItemID)
	components := componentsOf(s)
	s.orderPatch(components)
	b.PutVarInt(int32(len(components)))
	b.PutVarInt(s.Removed.count())
	for _, component := range components {
		var value Buffer
		value.PutComponentData(s, component)
		b.PutVarInt(component)
		b.PutVarInt(int32(value.Len()))
		b.PutRaw(value.Bytes())
	}
	b.putRemovedComponents(s)
}

func (r *Reader) ReadSlot() (ItemStack, bool) {
	count := r.ReadVarInt()
	if r.Err() != nil {
		return ItemStack{}, false
	}
	if count <= 0 {
		return ItemStack{}, true
	}
	return readSlotBody(r, count, 0)
}

const maxComponentDepth = 512

var ErrSlotTooDeep = errors.New("item components nested deeper than the limit")

func readSlotBody(r *Reader, count int32, depth int) (ItemStack, bool) {
	stack := ItemStack{Count: count, ItemID: r.ReadVarInt()}
	return readSlotPatch(r, stack, depth)
}

func readSlotPatch(r *Reader, stack ItemStack, depth int) (ItemStack, bool) {
	if depth > maxComponentDepth {
		r.fail(ErrSlotTooDeep)
		return ItemStack{}, false
	}
	add, remove := r.ReadVarInt(), r.ReadVarInt()
	for range add {
		component := r.ReadVarInt()
		if r.Err() != nil {
			return ItemStack{}, false
		}
		if !readComponentData(r, &stack, component, depth) {
			return ItemStack{}, false
		}
		if r.Err() != nil {
			return ItemStack{}, false
		}
		stack.NotePatch(component)
	}
	if !readRemovedComponents(r, &stack, remove) {
		return ItemStack{}, false
	}
	if r.Err() != nil {
		return ItemStack{}, false
	}
	return stack, true
}

func (r *Reader) ReadUntrustedSlot() (ItemStack, bool) {
	count := r.ReadVarInt()
	if r.Err() != nil {
		return ItemStack{}, false
	}
	if count <= 0 {
		return ItemStack{}, true
	}

	stack := ItemStack{Count: count, ItemID: r.ReadVarInt()}
	add, remove := r.ReadVarInt(), r.ReadVarInt()
	refused := false
	for range add {
		component := r.ReadVarInt()
		if r.Err() != nil {
			return ItemStack{}, false
		}
		if readLengthPrefixedComponent(r, &stack, component, 0) {
			stack.NotePatch(component)
		} else {
			if r.Err() != nil {
				return ItemStack{}, false
			}
			refused = true
		}
	}
	if !readRemovedComponents(r, &stack, remove) {
		return ItemStack{}, false
	}
	if r.Err() != nil || refused {
		return ItemStack{}, false
	}
	return stack, true
}

func readLengthPrefixedComponent(r *Reader, stack *ItemStack, component int32, depth int) bool {
	length := r.ReadVarInt()
	if r.Err() != nil {
		return false
	}
	if length < 0 {
		r.fail(errors.New("component value length is negative"))
		return false
	}
	value := r.take(int(length))
	if r.Err() != nil {
		return false
	}
	inner := NewReader(value)
	if ok := readComponentData(inner, stack, component, depth); !ok {
		if errors.Is(inner.Err(), ErrSlotTooDeep) {
			r.fail(ErrSlotTooDeep)
		}
		return false
	}
	return true
}

func readRemovedComponents(r *Reader, stack *ItemStack, remove int32) bool {
	for range remove {
		component := r.ReadVarInt()
		if r.Err() != nil || component < 0 || component >= DataComponentTypeCount {
			return false
		}
		if stack.Remove(component) {
			continue
		}
		switch component {
		case DataComponentUnbreakable:
			stack.Unbreakable = false
		case DataComponentCustomName:
			stack.CustomName = nil
		default:
			stack.clearRaw(component)
		}
		stack.NotePatch(component)
	}
	return true
}

func (s *ItemStack) dropRaw(component int32) {
	s.ForgetPatch(component)
	s.clearRaw(component)
}

func (s *ItemStack) clearRaw(component int32) {
	if component == DataComponentChargedProjectiles {
		s.intangibleLoaded = nil
	}
	kept := s.Raw[:0:0]
	for _, raw := range s.Raw {
		if raw.Type != component {
			kept = append(kept, raw)
		}
	}
	s.Raw = kept
}

func (s ItemStack) rawReader(component int32) (*Reader, bool) {
	raw, ok := s.rawComponent(component)
	if !ok {
		return nil, false
	}
	return NewReader(raw.Data), true
}

func (s ItemStack) rawComponent(component int32) (RawComponent, bool) {
	for _, raw := range s.Raw {
		if raw.Type == component {
			return raw, true
		}
	}
	return RawComponent{}, false
}

func (s *ItemStack) setRaw(component int32, write func(*Buffer)) {
	var b Buffer
	write(&b)
	s.SetRaw(RawComponent{Type: component, Data: b.Bytes()})
}

func (s *ItemStack) SetRaw(raw RawComponent) {
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(raw)
}

func (s *ItemStack) putRaw(raw RawComponent) {
	raw.decodeDamageComponents()
	raw.decodeBlockStateProperties()
	s.clearRemoval(raw.Type)
	s.NotePatch(raw.Type)
	for i := range s.Raw {
		if s.Raw[i].Type == raw.Type {
			s.Raw[i] = raw
			return
		}
	}
	s.Raw = append(s.Raw, raw)
}

func readComponentData(r *Reader, stack *ItemStack, component int32, depth int) bool {
	switch component {
	case DataComponentMapDecorations:
		if r.err != nil {
			return false
		}
		tag, n, err := nbt.DecodeNetworkOrderedQuota(r.data[r.pos:], nbt.NetworkQuota)
		if err != nil {
			r.fail(err)
			return false
		}
		r.pos += n
		if !stack.SetMapDecorations(tag) {
			return false
		}
	case DataComponentDamage:
		damage := r.ReadVarInt()
		if damage < 0 {
			return false
		}
		stack.SetDamage(damage)
	case DataComponentUnbreakable:
		stack.Unbreakable = true
	case DataComponentCustomName:
		name, ok := ReadText(r)
		if !ok {
			return false
		}
		stack.CustomName = &name
	case DataComponentEnchantments, DataComponentStoredEnchantments:
		levels, ids, ok := readEnchantments(r)
		if !ok {
			return false
		}
		stack.SetEnchantments(component == DataComponentStoredEnchantments, levels, ids...)
	case DataComponentRepairCost:
		cost := r.ReadVarInt()
		if cost < 0 {
			return false
		}
		stack.SetRepairCost(cost)
	case DataComponentEnchantmentGlintOverride:
		switch r.ReadBool() {
		case true:
			stack.GlintOverride = GlintShown
		default:
			stack.GlintOverride = GlintHidden
		}
	case DataComponentContainer:
		contents, ok := readContainerContents(r, depth)
		if !ok {
			return false
		}
		stack.Container = contents
	default:
		return readRawComponent(r, stack, component, depth)
	}
	return true
}

func readContainerContents(r *Reader, depth int) ([]ItemStack, bool) {
	length := r.ReadVarInt()
	if r.Err() != nil || length < 0 || length > 256 {
		return nil, false
	}
	if length == 0 {
		return []ItemStack{}, true
	}
	contents := make([]ItemStack, length)
	for i := range length {
		if !r.ReadBool() {
			continue
		}
		item, count := r.ReadVarInt(), r.ReadVarInt()
		if count < 1 {
			return nil, false
		}
		entry, ok := readSlotPatch(r, ItemStack{ItemID: item, Count: count}, depth+1)
		if !ok {
			return nil, false
		}
		contents[i] = entry
	}
	return contents, true
}

func readEnchantments(r *Reader) (map[int32]int32, []int32, bool) {
	count := r.ReadVarInt()
	if r.Err() != nil || count < 0 {
		return nil, nil, false
	}
	if count == 0 {
		return nil, nil, true
	}
	levels := make(map[int32]int32, min(count, int32(r.Remaining()/2)))
	ids := make([]int32, 0, len(levels))
	for range count {
		id, level := r.ReadVarInt(), r.ReadVarInt()
		if r.Err() != nil || id < 0 || level < 1 || level > 255 {
			return nil, nil, false
		}
		if _, present := levels[id]; !present {
			ids = append(ids, id)
		}
		levels[id] = level
	}
	return levels, ids, true
}

func ReadText(r *Reader) (Text, bool) {
	return readText(r, false)
}

func ReadComponentText(r *Reader) (Text, bool) {
	return readText(r, true)
}

func readText(r *Reader, whole bool) (Text, bool) {
	if r.err != nil {
		return Text{}, false
	}
	tag, n, err := nbt.DecodeNetworkQuota(r.data[r.pos:], nbt.NetworkQuota)
	if err != nil {
		r.fail(err)
		return Text{}, false
	}
	r.pos += n
	if whole {
		return ComponentTextOf(tag)
	}
	return StyledTextOf(tag)
}

type HashedSlot struct {
	Stack ItemStack

	hashes map[int32]int32
}

func (h HashedSlot) Matches(stack ItemStack) bool {
	if h.Stack.ItemID != stack.ItemID || h.Stack.Count != stack.Count {
		return false
	}
	components := componentsOf(stack)
	if len(components) != len(h.hashes) {
		return false
	}
	for _, component := range components {
		checksum, computable := componentChecksumOf(stack, component)
		if !computable || int32Le(checksum) != h.hashes[component] {
			return false
		}
	}
	return true
}

func (r *Reader) ReadHashedSlot() (HashedSlot, bool) {
	hasItem := r.ReadBool()
	if r.Err() != nil || !hasItem {
		return HashedSlot{}, true
	}
	claim := HashedSlot{Stack: ItemStack{ItemID: r.ReadVarInt(), Count: r.ReadVarInt()}}
	comparable := true
	added := r.ReadVarInt()
	if r.Err() != nil {
		return HashedSlot{}, false
	}
	if added < 0 || added > HashedPatchLimit {
		r.fail(fmt.Errorf("hashed slot adds %d components, at most %d", added, HashedPatchLimit))
		return HashedSlot{}, false
	}
	for range added { // the added components' checksums
		component, hash := r.ReadVarInt(), r.ReadI32()
		if r.Err() != nil {
			return HashedSlot{}, false
		}
		switch component {
		case DataComponentDamage, DataComponentUnbreakable, DataComponentCustomName,
			DataComponentEnchantments, DataComponentRepairCost,
			DataComponentEnchantmentGlintOverride, DataComponentStoredEnchantments,
			DataComponentContainer:
			if claim.hashes == nil {
				claim.hashes = map[int32]int32{}
			}
			claim.hashes[component] = hash
		default:
			comparable = false
		}
	}
	removed := r.ReadVarInt()
	if r.Err() != nil {
		return HashedSlot{}, false
	}
	if removed < 0 || removed > HashedPatchLimit {
		r.fail(fmt.Errorf("hashed slot removes %d components, at most %d", removed, HashedPatchLimit))
		return HashedSlot{}, false
	}
	for range removed { // the removed components' types
		component := r.ReadVarInt()
		if r.Err() != nil {
			return HashedSlot{}, false
		}
		switch component {
		case DataComponentDamage, DataComponentUnbreakable, DataComponentCustomName,
			DataComponentEnchantments, DataComponentRepairCost,
			DataComponentEnchantmentGlintOverride, DataComponentStoredEnchantments,
			DataComponentContainer:
		default:
			comparable = false
		}
	}
	if r.Err() != nil || !comparable {
		return HashedSlot{}, false
	}
	return claim, true
}

func (s ItemStack) HasPatch() bool {
	return s.Damage != 0 || s.kept != 0 || len(s.Enchantments) > 0 || len(s.StoredEnchantments) > 0 ||
		s.CustomName != nil || s.RepairCost != 0 || s.GlintOverride != 0 ||
		s.Unbreakable || s.Intangible || s.Removed != (Removals{}) ||
		s.Container != nil || s.Lock != nil || len(s.DebugStick) > 0 ||
		len(s.Recipes) > 0 || s.ContainerLoot != (ContainerLoot{}) ||
		len(s.MapDecorations) > 0 || len(s.Raw) > 0
}
