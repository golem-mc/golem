package player

import (
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

type Modifier struct {
	ID        string
	Amount    float64
	Operation registry.AttributeOperation

	Persistent bool
}

type AttributeInstance struct {
	Attribute registry.Attribute
	Base      float64
	Modifiers []Modifier
}

func (in *AttributeInstance) Value() float64 {
	base := in.Base
	for _, m := range in.Modifiers {
		if m.Operation == registry.AttributeAddValue {
			base += m.Amount
		}
	}
	value := base
	for _, m := range in.Modifiers {
		if m.Operation == registry.AttributeAddMultipliedBase {
			value += base * m.Amount
		}
	}
	for _, m := range in.Modifiers {
		if m.Operation == registry.AttributeAddMultipliedTotal {
			value *= 1 + m.Amount
		}
	}
	return in.Attribute.Sanitize(value)
}

var EquipmentSlots = [...]string{"mainhand", "offhand", "feet", "legs", "chest", "head"}

type Equipment [len(EquipmentSlots)]protocol.ItemStack

func (inv *Inventory) EquipmentWindowSlots() [len(EquipmentSlots)]int {
	return [...]int{
		HotbarSlot + int(inv.Selected),
		OffHandSlot,
		ArmorSlot + 3,
		ArmorSlot + 2,
		ArmorSlot + 1,
		ArmorSlot,
	}
}

func (inv *Inventory) Equipment() Equipment {
	slots := inv.EquipmentWindowSlots()
	var eq Equipment
	for i := range eq {
		eq[i] = inv.Slots[slots[i]]
	}
	return eq
}

func (inv *Inventory) HasEquipmentPtr(f func(*protocol.ItemStack) bool) bool {
	for _, slot := range inv.EquipmentWindowSlots() {
		if f(&inv.Slots[slot]) {
			return true
		}
	}
	return false
}

var playerBases = func() *[registry.NumAttributes]float64 {
	var b [registry.NumAttributes]float64
	for i, attr := range registry.Attributes {
		b[i] = attr.Default
	}
	b[registry.AttributeAttackDamage] = 1
	b[registry.AttributeMovementSpeed] = float64(float32(0.1))
	b[registry.AttributeWaypointTransmitRange] = 6e7
	b[registry.AttributeWaypointReceiveRange] = 6e7
	return &b
}()

var startingAttributes = []registry.AttributeID{
	registry.AttributeMovementSpeed,
	registry.AttributeBlockInteractionRange,
	registry.AttributeEntityInteractionRange,
}

type attributeSet uint64

func (s attributeSet) has(id registry.AttributeID) bool { return s&(1<<id) != 0 }

type Attributes struct {
	instances      [registry.NumAttributes]*AttributeInstance
	insertionOrder [registry.NumAttributes]uint8
	instanceCount  uint8
	dirty          attributeSet
	initialized    bool
	introduced     bool
	scaleChanged   func()
	synthetic      attributeSet

	supplier *Supplier
	has      attributeSet
	bases    *[registry.NumAttributes]float64

	Worn Equipment
}

type Supplier struct {
	Names map[string]bool
	Bases map[string]float64
}

func NewAttributes(s *Supplier) *Attributes {
	a := &Attributes{supplier: s}
	a.init()
	a.introduced = true
	return a
}

func (a *Attributes) init() {
	if a.initialized {
		return
	}
	a.initBases()
	if a.supplier == nil {
		a.initStartingAttributes()
	}
}

func (a *Attributes) initStartingAttributes() {
	for _, id := range startingAttributes {
		a.Instance(id)
	}
}

func (a *Attributes) initBases() {
	a.initialized = true
	if a.supplier == nil {
		a.has, a.bases = playerAttributes, playerBases
		return
	}
	bases := new([registry.NumAttributes]float64)
	for i, attr := range registry.Attributes {
		bases[i] = attr.Default
		if base, ok := a.supplier.Bases[attr.Name]; ok {
			bases[i] = base
		}
		if a.supplier.Names[attr.Name] {
			a.has |= 1 << i
		}
	}
	a.bases = bases
}

func (a *Attributes) withBasesOnly() Attributes {
	var out Attributes
	out.initBases()
	for _, id := range packedAttributeOrder(a.insertionOrder[:a.instanceCount]) {
		out.Instance(id).Base = a.instances[id].Base
	}
	out.initStartingAttributes()
	return out
}

func (a *Attributes) Instance(id registry.AttributeID) *AttributeInstance {
	a.init()
	if in := a.instances[id]; in != nil {
		if a.synthetic.has(id) {
			a.synthetic &^= 1 << id
			order := a.insertionOrder[:a.instanceCount]
			i := slices.Index(order, uint8(id))
			copy(order[i:], order[i+1:])
			order[len(order)-1] = uint8(id)
		}
		return in
	}
	in := &AttributeInstance{Attribute: id.Attribute(), Base: a.bases[id]}
	a.instances[id] = in
	a.insertionOrder[a.instanceCount] = uint8(id)
	a.instanceCount++
	return in
}

func (a *Attributes) Instantiated(id registry.AttributeID) bool { return a.lookup(id) != nil }

func (a *Attributes) MarkSynthetic(id registry.AttributeID) {
	if a.lookup(id) != nil {
		a.synthetic |= 1 << id
	}
}

func (a *Attributes) lookup(id registry.AttributeID) *AttributeInstance {
	a.init()
	return a.instances[id]
}

func (a *Attributes) Value(id registry.AttributeID) float64 {
	if in := a.lookup(id); in != nil {
		return in.Value()
	}
	return id.Attribute().Sanitize(a.bases[id])
}

func (a *Attributes) AddModifier(id registry.AttributeID, m Modifier) {
	in := a.Instance(id)
	if i := slices.IndexFunc(in.Modifiers, func(o Modifier) bool { return o.ID == m.ID }); i >= 0 {
		if in.Modifiers[i] == m {
			return
		}
		in.Modifiers[i] = m
	} else {
		in.Modifiers = append(in.Modifiers, m)
	}
	a.markDirty(in)
}

func (a *Attributes) ReplaceModifier(id registry.AttributeID, m Modifier) {
	in := a.Instance(id)
	if i := slices.IndexFunc(in.Modifiers, func(o Modifier) bool { return o.ID == m.ID }); i >= 0 {
		if in.Modifiers[i] == m {
			return
		}
		in.Modifiers = slices.Delete(in.Modifiers, i, i+1)
	}
	in.Modifiers = append(in.Modifiers, m)
	a.markDirty(in)
}

func (a *Attributes) RemoveModifier(id registry.AttributeID, modID string) bool {
	in := a.lookup(id)
	if in == nil {
		return false
	}
	i := slices.IndexFunc(in.Modifiers, func(o Modifier) bool { return o.ID == modID })
	if i < 0 {
		return false
	}
	in.Modifiers = slices.Delete(in.Modifiers, i, i+1)
	a.markDirty(in)
	return true
}

func (a *Attributes) markDirty(in *AttributeInstance) {
	if in.Attribute.Syncable {
		a.dirty |= 1 << in.Attribute.ID
	}
	if registry.AttributeID(in.Attribute.ID) == registry.AttributeScale && a.scaleChanged != nil {
		a.scaleChanged()
	}
}

func (a *Attributes) SetScaleChangeHook(hook func()) { a.scaleChanged = hook }

func (a *Attributes) Introduce() []AttributeInstance {
	a.init()
	a.introduced = true
	a.dirty = 0
	return a.Syncable()
}

func (a *Attributes) TakeDirty() []AttributeInstance {
	a.init()
	if !a.introduced {
		return nil
	}
	dirty := a.dirty
	if dirty == 0 {
		return nil
	}
	a.dirty = 0
	return a.snapshot(func(in *AttributeInstance) bool { return dirty.has(registry.AttributeID(in.Attribute.ID)) })
}

func (a *Attributes) Syncable() []AttributeInstance {
	a.init()
	return a.snapshot(func(in *AttributeInstance) bool { return in.Attribute.Syncable })
}

func (a *Attributes) snapshot(keep func(*AttributeInstance) bool) []AttributeInstance {
	var out []AttributeInstance
	for _, in := range a.instances {
		if in != nil && keep(in) {
			out = append(out, AttributeInstance{Attribute: in.Attribute, Base: in.Base, Modifiers: slices.Clone(in.Modifiers)})
		}
	}
	return out
}

var playerAttributes = func() attributeSet {
	var s attributeSet
	for _, id := range []registry.AttributeID{
		registry.AttributeMaxHealth,
		registry.AttributeKnockbackResistance,
		registry.AttributeMovementSpeed,
		registry.AttributeArmor,
		registry.AttributeArmorToughness,
		registry.AttributeMaxAbsorption,
		registry.AttributeStepHeight,
		registry.AttributeScale,
		registry.AttributeGravity,
		registry.AttributeSafeFallDistance,
		registry.AttributeFallDamageMultiplier,
		registry.AttributeJumpStrength,
		registry.AttributeEntityInteractionRange,
		registry.AttributeOxygenBonus,
		registry.AttributeBurningTime,
		registry.AttributeExplosionKnockbackResistance,
		registry.AttributeWaterMovementEfficiency,
		registry.AttributeMovementEfficiency,
		registry.AttributeAttackKnockback,
		registry.AttributeCameraDistance,
		registry.AttributeWaypointTransmitRange,
		registry.AttributeWaypointReceiveRange,
		registry.AttributeBounciness,
		registry.AttributeAirDragModifier,
		registry.AttributeFrictionModifier,
		registry.AttributeNameTagDistance,
		registry.AttributeBelowNameDistance,
		registry.AttributeAttackDamage,
		registry.AttributeAttackSpeed,
		registry.AttributeLuck,
		registry.AttributeBlockInteractionRange,
		registry.AttributeBlockBreakSpeed,
		registry.AttributeSubmergedMiningSpeed,
		registry.AttributeSneakingSpeed,
		registry.AttributeMiningEfficiency,
		registry.AttributeSweepingDamageRatio,
	} {
		s |= 1 << id
	}
	return s
}()

func (a *Attributes) Has(id registry.AttributeID) bool {
	a.init()
	return a.has.has(id)
}

func (a *Attributes) Base(id registry.AttributeID) float64 {
	if in := a.lookup(id); in != nil {
		return in.Base
	}
	return a.bases[id]
}

func (a *Attributes) SetBase(id registry.AttributeID, value float64) {
	if !a.Has(id) {
		return
	}
	in := a.Instance(id)
	if in.Base == value {
		return
	}
	in.Base = value
	a.markDirty(in)
}

func (a *Attributes) ResetBase(id registry.AttributeID) bool {
	if !a.Has(id) {
		return false
	}
	if in := a.lookup(id); in != nil {
		a.SetBase(id, a.bases[id])
	}
	return true
}

func (a *Attributes) Modifier(id registry.AttributeID, modID string) (Modifier, bool) {
	in := a.lookup(id)
	if in == nil {
		return Modifier{}, false
	}
	i := slices.IndexFunc(in.Modifiers, func(m Modifier) bool { return m.ID == modID })
	if i < 0 {
		return Modifier{}, false
	}
	return in.Modifiers[i], true
}

func (a *Attributes) Modifiers(id registry.AttributeID) []string {
	in := a.lookup(id)
	if in == nil {
		return nil
	}
	ids := make([]string, len(in.Modifiers))
	for i, m := range in.Modifiers {
		ids[i] = m.ID
	}
	return ids
}
