package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	ArmorStandWidth   = 0.5
	ArmorStandHeight  = float64(float32(1.975))
	ArmorStandHealth  = 20
	ArmorStandGravity = 0.08
	ArmorStandDrag    = 0.98
	ArmorStandAirDrag = 0.91
	punchWindowTicks  = 5
	burnDamage        = 4.0
	ignitingDamage    = 0.15
	lavaShallowDepth  = 0.4
)

const (
	StandMainHand = 0
	StandOffHand  = 1
	StandFeet     = 2
	StandLegs     = 3
	StandChest    = 4
	StandHead     = 5
)

var standSlotNames = [...]string{"mainhand", "offhand", "feet", "legs", "chest", "head"}

type ArmorStand struct {
	LivingState
	LivingEffects
	ID int32
	StandBody
	Yaw float32

	Small, ShowArms, NoBasePlate, Marker, Invisible bool
	DisabledSlots                                   int32
	Pose                                            [6][3]float32

	NoGravity bool

	MainHand, OffHand protocol.ItemStack
	Worn              [4]protocol.ItemStack

	attrs    *player.Attributes
	attrWorn [8]protocol.ItemStack
	scale    float64
	located  locatedTrack
	Age      int32

	Health      float64
	FireTicks   int
	TicksFrozen int
	Burning     bool
	Dead        bool

	Invulnerable bool

	LastHit int64
}

func NewArmorStand(id int32, x, y, z float64) *ArmorStand {
	s := &ArmorStand{ID: id, X: x, Y: y, Z: z, Health: ArmorStandHealth, scale: 1, attrs: player.NewAttributes(armorStandAttributeSupplier)}
	s.Pose[2] = [3]float32{-10, 0, -10}
	s.Pose[3] = [3]float32{-15, 0, 10}
	s.Pose[4] = [3]float32{-1, 0, -1}
	s.Pose[5] = [3]float32{1, 0, 1}
	return s
}

type ArmorStandEventKind uint8

const (
	ArmorStandBroke ArmorStandEventKind = iota
	ArmorStandVoided
	ArmorStandLocated
	ArmorStandDousedCauldron
	ArmorStandMeltedSnow
	ArmorStandSlid
)

type ArmorStandEvent struct {
	Kind       ArmorStandEventKind
	X, Y, Z    float64
	VX, VY, VZ float64
	Level      int32
	OnGround   bool
}

func (s *ArmorStand) HalfWidth() float64 { return ArmorStandWidth / 2 * s.dimensionScale() }

func (s *ArmorStand) dimensionScale() float64 {
	if s.Small {
		return s.scale * 0.5
	}
	return s.scale
}

func (s *ArmorStand) boxHeight() float64 {
	return ArmorStandHeight * s.dimensionScale()
}

func (s *ArmorStand) Box() AABB {
	if s.Marker {
		return AABB{minX: s.X, minY: s.Y, minZ: s.Z, maxX: s.X, maxY: s.Y, maxZ: s.Z}
	}
	return s.boxAtScale(s.dimensionScale())
}

func (s *ArmorStand) boxAtScale(scale float64) AABB {
	hw := ArmorStandWidth / 2 * scale
	return AABB{
		minX: s.X - hw, minY: s.Y, minZ: s.Z - hw,
		maxX: s.X + hw, maxY: s.Y + ArmorStandHeight*scale, maxZ: s.Z + hw,
	}
}

func (s *ArmorStand) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	b := s.Box()
	return b.minX, b.minY, b.minZ, b.maxX, b.maxY, b.maxZ
}

func (s *ArmorStand) eyeHeight(scale float64) float64 {
	if s.Small {
		return ArmorStandHeight * scale
	}
	return ArmorStandHeight * 0.9 * scale
}

func (s *ArmorStand) EyePosition() (x, y, z float64) {
	return s.X, s.Y + s.eyeHeight(s.dimensionScale()), s.Z
}

func (s *ArmorStand) Step(w World) []ArmorStandEvent {
	return s.step(w, false)
}

func (s *ArmorStand) RideStep(w World) []ArmorStandEvent {
	s.ResetRidingMotion()
	return s.step(w, true)
}

func (s *ArmorStand) step(w World, riding bool) []ArmorStandEvent {
	if s.Dead {
		return nil
	}
	var events []ArmorStandEvent
	if mask := s.locatedStep(); mask != 0 {
		events = append(events, ArmorStandEvent{Kind: ArmorStandLocated, X: s.X, Y: s.Y, Z: s.Z, VX: s.VX, VY: s.VY, VZ: s.VZ, Level: mask, OnGround: s.OnGround})
	}
	s.TickTimers()
	if s.Y < float64(w.MinY())-64 {
		s.Dead = true
		return append(events, ArmorStandEvent{Kind: ArmorStandVoided})
	}
	s.tickEffects()
	if s.Marker {
		if s.FireTicks > 0 {
			s.FireTicks--
		}
		s.Burning = s.FireTicks > 0
		return events
	}

	scale := s.dimensionScale()
	box := s.boxAtScale(scale)
	s.updateFluids(w, box, s.eyeHeight(scale))
	inLava := s.lava.height > 0

	if s.FireTicks > 0 {
		if s.FireTicks%20 == 0 && !inLava && !s.Invisible && s.Health > 0.5 &&
			!s.InvulnerableTo(rules.DamageTypeOnFire, false) && s.causeDamage(burnDamage) {
			return append(events, ArmorStandEvent{Kind: ArmorStandBroke})
		}
		s.FireTicks--
	}
	s.Burning = s.FireTicks > 0

	fx, fy, fz, ax, az := s.X, s.Y, s.Z, s.VX, s.VZ
	if riding || s.NoGravity {
		if riding && !s.NoGravity {
			s.VY = -s.attrs.Value(registry.AttributeGravity) * 0.98
		}
		s.settleVelocity()
	} else {
		slowFalling, lift, levitating := s.travelEffects(&s.FallDistance)
		wasOnGround, fell := s.OnGround, s.FallDistance
		gravity := s.attrs.Value(registry.AttributeGravity)
		s.LandedFall = s.travel(w, box, ArmorStandWidth/2*scale, gravity, slowFalling, lift, levitating)
		s.stuck = stuckIn(w, s.boxAtScale(scale), s.X, s.Y, s.Z, contactMove{s.FallDistance, fx, fy, fz}, true, false, false, false)
		if s.stuck != (stuckFactor{}) {
			s.FallDistance = 0
		}
		if !wasOnGround && fell > 0 && s.OnGround && s.locatedActive() {
			events = append(events, ArmorStandEvent{Kind: ArmorStandLocated, X: s.X, Y: s.Y, Z: s.Z,
				VX: s.VX, VY: s.VY, VZ: s.VZ, Level: LocatedMoved | LocatedLanded, OnGround: true})
		}
	}

	if !s.NoGravity {
		var spots []bubbleSpot
		rel := s.boxAtScale(scale).moved(-s.X, -s.Y, -s.Z)
		walkInside(w, []bodyMove{{fx, fy, fz, s.X, s.Y, s.Z, ax, az, true}}, rel,
			func(x, y, z int32, state uint16, _ int, from AABB, dx, dy, dz float64) bool {
				s.VY, _ = projectileBubblePush(w, x, y, z, state, from, dx, dy, dz, s.VY, true, &spots)
				return true
			})
		var broke bool
		var cauldrons, snows [][3]int32
		extinguish := false
		s.Box().insideCells(func(x, y, z int32) {
			switch {
			case rules.IsFire(w.BlockAt(x, y, z)):
				s.igniteFor(fireTicksFire)
				if s.FireTicks > 0 && !s.Invisible && !s.InvulnerableTo(rules.DamageTypeInFire, false) &&
					s.causeDamage(ignitingDamage) {
					broke = true
				}
			case isLitCampfire(w.BlockAt(x, y, z)):
				if s.FireTicks > 0 {
					if !s.Invisible && !s.InvulnerableTo(rules.DamageTypeCampfire, false) &&
						s.causeDamage(ignitingDamage) {
						broke = true
					}
				} else if !s.Invisible && !s.InvulnerableTo(rules.DamageTypeCampfire, false) {
					s.igniteFor(fireTicksCampfire)
				}
			case registry.BlockOf(w.BlockAt(x, y, z)) == registry.BlockLava, registry.BlockOf(w.BlockAt(x, y, z)) == registry.BlockLavaCauldron:
				s.igniteFor(fireTicksLava)
			case registry.BlockOf(w.BlockAt(x, y, z)) == registry.BlockPowderSnow:
				snows = append(snows, [3]int32{x, y, z})
				extinguish = true
			case rules.IsLayeredCauldron(w.BlockAt(x, y, z)):
				cauldrons = append(cauldrons, [3]int32{x, y, z})
				extinguish = true
			case honeySlideCell(w.BlockAt(x, y, z), x, y, z, s.X, s.Y, s.Z, 2*s.HalfWidth(), s.OnGround, &s.VX, &s.VY, &s.VZ, &s.FallDistance):
				events = append(events, ArmorStandEvent{Kind: ArmorStandSlid})
			}
		})
		if broke {
			return []ArmorStandEvent{{Kind: ArmorStandBroke}}
		}

		if extinguish {
			if s.FireTicks > 0 {
				for _, c := range cauldrons {
					events = append(events, ArmorStandEvent{Kind: ArmorStandDousedCauldron, X: float64(c[0]), Y: float64(c[1]), Z: float64(c[2])})
				}
				for _, c := range snows {
					events = append(events, ArmorStandEvent{Kind: ArmorStandMeltedSnow, X: float64(c[0]), Y: float64(c[1]), Z: float64(c[2])})
				}
			}
			s.FireTicks = 0
		}
		if s.inRain(w) || rules.IsWater(w.BlockAt(int32(math.Floor(s.X)), int32(math.Floor(s.Y)), int32(math.Floor(s.Z)))) {
			s.FireTicks = 0
		}
	}
	var scan contactScan
	inSnow := scan.touches(w, s.boxAtScale(scale), contactPowderSnow)
	s.TicksFrozen = rules.FreezeTicksStep(s.TicksFrozen, inSnow, inSnow && !rules.FreezeImmuneWearables(s.Worn[:]...))
	return events
}

func (s *ArmorStand) inRain(w World) bool {
	return rainLandsOn(w, s.X, s.Y, s.Z, s.boxHeight())
}

func (s *ArmorStand) igniteFor(ticks int) {
	if attrs := s.Attributes(); attrs != nil {
		ticks = rules.ScaledIgniteTicks(ticks, attrs.Value(rules.BurningTimeAttribute))
	}
	if s.FireTicks < ticks {
		s.FireTicks = ticks
	}
}

type PunchOutcome uint8

const (
	PunchShaken PunchOutcome = iota
	PunchBroke
	PunchRefused
)

func (s *ArmorStand) InvulnerableTo(damageType registry.DamageType, creative bool) bool {
	return s.Invulnerable && !creative && !rules.InvulnerabilityBypassed(damageType)
}

func (s *ArmorStand) Punch(now int64, creative bool) PunchOutcome {
	if s.InvulnerableTo(rules.DamageTypePlayerAttack, creative) {
		return PunchRefused
	}
	if creative {
		s.Dead = true
		return PunchBroke
	}
	if now-s.LastHit <= punchWindowTicks {
		s.Dead = true
		return PunchBroke
	}
	s.LastHit = now
	return PunchShaken
}

type StandHurt struct {
	Landed, Shake, Item, Equipment, Particles bool
}

func (s *ArmorStand) HurtByCommand(now int64, damageType registry.DamageType, creative, noBuild, griefingOff bool) (hit StandHurt) {
	if s.Dead || griefingOff {
		return hit
	}
	if rules.InvulnerabilityBypassed(damageType) {
		s.Dead = true
		return hit
	}
	if s.InvulnerableTo(damageType, creative) || s.Invisible || s.Marker {
		return hit
	}
	switch {
	case damageType.InTag(registry.DamageTypeTagIDIsExplosion):
		s.Dead, hit.Equipment = true, true
		return hit
	case damageType.InTag(registry.DamageTypeTagIDIgnitesArmorStands):
		if s.FireTicks > 0 {
			hit.Equipment = s.causeDamage(ignitingDamage)
		} else {
			s.igniteFor(100)
		}
		return hit
	case damageType.InTag(registry.DamageTypeTagIDBurnsArmorStands) && s.Health > 0.5:
		hit.Equipment = s.causeDamage(burnDamage)
		return hit
	}
	alwaysKills := damageType.InTag(registry.DamageTypeTagIDAlwaysKillsArmorStands)
	if noBuild || (!alwaysKills && !damageType.InTag(registry.DamageTypeTagIDCanBreakArmorStand)) {
		return hit
	}
	hit.Landed = true
	if creative || alwaysKills {
		s.Dead = true
	} else {
		s.Punch(now, false)
	}
	if s.Dead {
		hit.Particles, hit.Item, hit.Equipment = true, !creative, !creative
	} else {
		hit.Shake = true
	}
	return hit
}

func (s *ArmorStand) causeDamage(dmg float64) bool {
	health := s.Health - dmg
	if health <= 0.5 {
		s.Dead = true
		return true
	}
	s.Health = health
	return false
}

func standFilterBit(slot int) uint {
	switch slot {
	case StandMainHand:
		return 0
	case StandFeet:
		return 1
	case StandLegs:
		return 2
	case StandChest:
		return 3
	case StandHead:
		return 4
	case StandOffHand:
		return 5
	}
	return 0
}

func (s *ArmorStand) SlotLocked(slot int) bool {
	return s.DisabledSlots&(int32(1)<<standFilterBit(slot)) != 0 || (s.handSlot(slot) && !s.ShowArms)
}

func (s *ArmorStand) takeLocked(slot int) bool {
	return s.DisabledSlots&(int32(1)<<(standFilterBit(slot)+8)) != 0
}

func (s *ArmorStand) putLocked(slot int) bool {
	return s.DisabledSlots&(int32(1)<<(standFilterBit(slot)+16)) != 0
}

func (s *ArmorStand) handSlot(slot int) bool {
	return slot == StandMainHand || slot == StandOffHand
}

func (s *ArmorStand) HasItemInSlot(slot int) bool {
	return !s.StackOf(slot).Empty()
}

func (s *ArmorStand) SlotForItem(stack protocol.ItemStack) int {
	item, ok := registry.StackEquippable(stack)
	if !ok {
		return StandMainHand
	}
	slot := StandMainHand
	switch item.Slot {
	case "head":
		slot = StandHead
	case "chest":
		slot = StandChest
	case "legs":
		slot = StandLegs
	case "feet":
		slot = StandFeet
	case "offhand":
		slot = StandOffHand
	}
	if s.SlotLocked(slot) {
		return StandMainHand
	}
	return slot
}

func (s *ArmorStand) SwapItem(slot int, held protocol.ItemStack, creative bool) (protocol.ItemStack, bool) {
	onStand := s.StackOf(slot)
	if !onStand.Empty() && s.takeLocked(slot) {
		return held, false
	}
	if onStand.Empty() && s.putLocked(slot) {
		return held, false
	}
	if creative && onStand.Empty() && !held.Empty() {
		one := held
		one.Count = 1
		s.SetStack(slot, one)
		return held, true
	}
	if !held.Empty() && held.Count > 1 {
		if !onStand.Empty() {
			return held, false
		}
		one := held
		one.Count = 1
		s.SetStack(slot, one)
		held.Count--
		return held, true
	}
	s.SetStack(slot, held)
	return onStand, true
}

func (s *ArmorStand) ClickedSlot(ox, oy, oz float64) int {
	y := oy / s.dimensionScale()
	if y >= 0.1 {
		d := 0.45
		if s.Small {
			d = 0.8
		}
		if y < 0.1+d && s.HasItemInSlot(StandFeet) {
			return StandFeet
		}
	}
	d := 0.0
	if s.Small {
		d = 0.3
	}
	if y >= 0.9+d {
		d2 := 0.7
		if s.Small {
			d2 = 1.0
		}
		if y < 0.9+d2 && s.HasItemInSlot(StandChest) {
			return StandChest
		}
	}
	if y >= 0.4 {
		d3 := 0.8
		if s.Small {
			d3 = 1.0
		}
		if y < 0.4+d3 && s.HasItemInSlot(StandLegs) {
			return StandLegs
		}
	}
	if y >= 1.6 && s.HasItemInSlot(StandHead) {
		return StandHead
	}
	if s.HasItemInSlot(StandMainHand) {
		return StandMainHand
	}
	if !s.HasItemInSlot(StandOffHand) {
		return StandMainHand
	}
	return StandOffHand
}

func (s *ArmorStand) StackOf(slot int) protocol.ItemStack {
	switch slot {
	case StandMainHand:
		return s.MainHand
	case StandOffHand:
		return s.OffHand
	case StandFeet, StandLegs, StandChest, StandHead:
		return s.Worn[slot-StandFeet]
	}
	return protocol.ItemStack{}
}

func (s *ArmorStand) SetStack(slot int, stack protocol.ItemStack) {
	switch slot {
	case StandMainHand:
		s.MainHand = stack
	case StandOffHand:
		s.OffHand = stack
	case StandFeet, StandLegs, StandChest, StandHead:
		s.Worn[slot-StandFeet] = stack
	default:
		return
	}
	s.SyncEquipmentModifiers()
}

func (s *ArmorStand) SyncEquipmentModifiers() {
	syncEquipmentModifiers(s.attrs, livingEquipmentSlots(s.Worn, s.MainHand, s.OffHand), &s.attrWorn)
}

func StandSlotNames() [6]string { return standSlotNames }

func ArmorStandItem() (int32, bool) {
	return int32(registry.ItemArmorStand), true
}

func ArmorStandPlacementYaw(yaw float32) float32 {
	wrapped := world.WrapDegrees(yaw + 180)
	step := math.Floor(float64(wrapped)*8/360 + 0.5)
	return float32(step * 45)
}

func ArmorStandPlacementBox(x, y, z int32) AABB {
	half := ArmorStandWidth / 2
	minX, minY, minZ := float64(x)+0.5-half, float64(y), float64(z)+0.5-half
	return AABB{minX, minY, minZ, minX + ArmorStandWidth, minY + ArmorStandHeight, minZ + ArmorStandWidth}
}

func (s *ArmorStand) IgnoresPunch(adventure bool) bool {
	return s.Invisible || s.Marker || adventure
}

func (s *ArmorStand) RefusesProjectile(damageType registry.DamageType, creative, noBuild, griefingOff bool) bool {
	return s.Invisible || noBuild || griefingOff || s.InvulnerableTo(damageType, creative)
}

type StandUse uint8

const (
	StandUsePass StandUse = iota
	StandUseRefused
	StandUseSwap
)

func (s *ArmorStand) UseSlot(held protocol.ItemStack, ox, oy, oz float64) (int, StandUse) {
	if s.Marker || registry.Item(held.ItemID) == registry.ItemNameTag {
		return 0, StandUsePass
	}
	heldSlot := s.SlotForItem(held)
	if held.Empty() {
		slot := s.ClickedSlot(ox, oy, oz)
		if s.SlotLocked(slot) {
			slot = heldSlot
		}
		if !s.HasItemInSlot(slot) {
			return 0, StandUsePass
		}
		return slot, StandUseSwap
	}
	if s.SlotLocked(heldSlot) {
		return 0, StandUseRefused
	}
	return heldSlot, StandUseSwap
}

func (s *ArmorStand) EquipmentDrops() []protocol.ItemStack {
	stacks := make([]protocol.ItemStack, 0, 6)
	for _, slot := range [...]int{
		StandMainHand, StandOffHand,
		StandFeet, StandLegs, StandChest, StandHead,
	} {
		stack := s.StackOf(slot)
		if stack.Empty() || rules.PreventsEquipmentDrop(stack) {
			continue
		}
		stacks = append(stacks, stack)
	}
	return stacks
}

func (s *ArmorStand) BreakingParticles() (x, y, z float64, dx, dy, dz float32) {
	minX, minY, _, maxX, maxY, _ := s.BlastBox()
	width, height := maxX-minX, maxY-minY
	return s.X, s.Y + height*2.0/3.0, s.Z, float32(width / 4), float32(height / 4), float32(width / 4)
}

func (s *ArmorStand) DispenserEquip(stack protocol.ItemStack) bool {
	return s.dispenserEquip(stack, true)
}

func (s *ArmorStand) CanDispenserEquip(stack protocol.ItemStack) bool {
	return s.dispenserEquip(stack, false)
}

func (s *ArmorStand) dispenserEquip(stack protocol.ItemStack, commit bool) bool {
	if s.Dead {
		return false
	}
	item, ok := registry.StackEquippable(stack)
	if !ok || !item.AllowsEntity("minecraft:armor_stand") {
		return false
	}
	slot := -1
	for i, slotName := range standSlotNames {
		if slotName == item.Slot {
			slot = i
		}
	}
	if slot < 0 || s.SlotLocked(slot) || s.HasItemInSlot(slot) {
		return false
	}
	if commit {
		stack.Count = 1
		s.SetStack(slot, stack)
	}
	return true
}

func (s *ArmorStand) CapFall() { CapFallAccumulation(s.VY, &s.FallDistance) }

func isLitCampfire(state uint16) bool {
	_, lit := rules.CampfireDamage(state)
	return lit
}
