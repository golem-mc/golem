package entity

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

// The mannequin's numbers.
// vanilla: EntityTypes.MANNEQUIN sized(0.6F, 1.8F), clientTrackingRange(32), updateInterval(2)
const (
	MannequinWidth         = 0.6
	MannequinHeight        = 1.8
	MannequinTrackingRange = 32
	MannequinInterval      = 2
	// MannequinHealth is the LivingEntity default max health.
	MannequinHealth = 20
	// MannequinAllLayers is every PlayerModelPart bit, the layers a fresh
	// mannequin shows.
	MannequinAllLayers = 0x7F
)

// Mannequin is a living body with no AI, held by its immovable flag.
// vanilla: Mannequin
type Mannequin struct {
	ID int32
	LivingEffects
	LivingState
	Age, FireTicks, AirSupply, TicksFrozen int
	Attributes                             *player.Attributes
	attrWorn                               [8]protocol.ItemStack
	StandBody
	Yaw   float32
	Pitch float32
	// Health is written through SetHealth.
	Health float64
	// HealthWrites counts the writes that changed Health's synched float, so
	// a hit healed back within one tick still reaches the clients.
	// vanilla: SynchedEntityData.set
	HealthWrites      uint64
	MainHand, OffHand protocol.ItemStack
	Worn              [4]protocol.ItemStack // feet, legs, chest, head
	// Saddle is the saddle slot; only a command or data write fills it.
	Saddle protocol.ItemStack
	// Body is the body slot; only a command or data write fills it.
	Body protocol.ItemStack
	// Dead is the mannequin removed; a dying one has Health 0 and counts
	// DeathTime up until it is.
	Dead bool
	// InvulnerableTime counts down from 20 after a landed hit; above 10 a
	// hit lands only what it adds to LastHurt.
	InvulnerableTime int
	LastHurt         float64
	ArrowCount       int
	removeArrowTime  int
	// Pose is the protocol pose id; only standing, sneaking, swimming,
	// fall flying and sleeping are valid.
	Pose int32
	// LeftHanded is the main hand being the left.
	LeftHanded bool
	// Layers is the shown PlayerModelPart mask.
	Layers byte
	// Profile is the minecraft:profile wire form; empty bytes for none.
	Profile   []byte
	Immovable bool
	NoGravity bool
	// Invulnerable is the Invulnerable tag; see InvulnerableTo.
	Invulnerable bool
	// Label is the custom label, nil for the default; HideLabel drops it.
	Label     *protocol.Text
	HideLabel bool
	// Combust is asked before the body catches fire for ticks and answers the
	// ticks it burns, 0 when cancelled.
	Combust func(ticks int, src CombustSource) int
}

// NewMannequin is a mannequin standing at the given feet position.
func NewMannequin(id int32, x, y, z float64) *Mannequin {
	return &Mannequin{ID: id, X: x, Y: y, Z: z, Health: MannequinHealth, Layers: MannequinAllLayers, AirSupply: rules.MaxAirSupply, Attributes: player.NewAttributes(mannequinAttributeSupplier)}
}

// MannequinDimensions is the hit box width and height of a pose.
// vanilla: Avatar.POSES, LivingEntity.SLEEPING_DIMENSIONS
func MannequinDimensions(pose int32) (width, height float64) {
	switch pose {
	case protocol.PoseSneaking:
		return MannequinWidth, 1.5
	case protocol.PoseSwimming, protocol.PoseFallFlying:
		return MannequinWidth, 0.6
	case protocol.PoseSleeping, protocol.PoseDying:
		return 0.2, 0.2
	}
	return MannequinWidth, MannequinHeight
}

// EyeHeight is the eyes' height above the feet in the current pose.
// vanilla: Avatar.POSES, LivingEntity.SLEEPING_DIMENSIONS
func (m *Mannequin) EyeHeight() float64 {
	switch m.Pose {
	case protocol.PoseSneaking:
		return float64(float32(1.27))
	case protocol.PoseSwimming, protocol.PoseFallFlying, protocol.PoseSpinAttack:
		return float64(float32(0.4))
	case protocol.PoseSleeping:
		return float64(float32(0.2))
	}
	return float64(float32(1.62))
}

// Dimensions is the hit box width and height of the current pose under the
// scale attribute.
// vanilla: LivingEntity.getDimensions, getScale
func (m *Mannequin) Dimensions() (width, height float64) {
	width, height = MannequinDimensions(m.Pose)
	if m.Pose == protocol.PoseSleeping || m.Pose == protocol.PoseDying {
		// fixed dimensions: EntityDimensions.scale returns itself
		return width, height
	}
	scale := float32(m.Attributes.Value(registry.AttributeScale))
	return float64(float32(width) * scale), float64(float32(height) * scale)
}

// VehicleAttachmentY is the height of the mannequin's anchor below a vehicle's passenger point.
// vanilla: EntityTypes.MANNEQUIN, Avatar.DEFAULT_VEHICLE_ATTACHMENT
func (m *Mannequin) VehicleAttachmentY() float64 {
	return playerVehicleY * m.Attributes.Value(registry.AttributeScale)
}

// CapFall is Entity.checkFallDistanceAccumulation.
func (m *Mannequin) CapFall() { CapFallAccumulation(m.VY, &m.FallDistance) }

// BlastBox is the hit box of the current pose.
func (m *Mannequin) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	width, height := m.Dimensions()
	half := width / 2
	return m.X - half, m.Y, m.Z - half, m.X + half, m.Y + height, m.Z + half
}

// SetHealth writes Health and counts the write when it changes the float the
// clients are sent.
func (m *Mannequin) SetHealth(h float64) {
	if float32(h) != float32(m.Health) {
		m.HealthWrites++
	}
	m.Health = h
}

// Dying is Health run out: the body stays for its death animation.
func (m *Mannequin) Dying() bool { return m.Health <= 0 }

// ArrowKnockback applies a full hit's shove and Punch's extra push.
// vanilla: LivingEntity.dealDefaultKnockback, AbstractArrow.doKnockback
func (m *Mannequin) ArrowKnockback(vx, vz, punch float64, full bool, rng *rand.Rand) {
	scale := rules.KnockbackScale(m.Attributes)
	if scale == 0 {
		return
	}
	if full {
		kx, ky, kz := rules.ArrowDefaultKnockback(vx, vz, scale, m.OnGround, rng)
		m.VX, m.VZ = m.VX/2+kx, m.VZ/2+kz
		if m.OnGround {
			m.VY = math.Min(0.4, m.VY/2+ky)
		}
	}
	px, py, pz := rules.ArrowPunch(vx, vz, punch, scale)
	m.Push(px, py, pz)
}

// InvulnerableTo reports whether the Invulnerable tag refuses a hurt of
// damageType: all but a creative player's and bypasses_invulnerability.
// vanilla: Entity.isInvulnerableToBase
func (m *Mannequin) InvulnerableTo(damageType registry.DamageType, creative bool) bool {
	return m.Invulnerable && !creative && !rules.InvulnerabilityBypassed(damageType)
}

// Hurt lands a hit of amount through the hurt window. landed is false when
// nothing landed; softened when only the excess over the last hit did,
// which tells no damage event and no hurt sound; died when Health reached 0.
// vanilla: LivingEntity.hurtServer, actuallyHurt
func (m *Mannequin) Hurt(amount float64, bypassesCooldown bool) (landed, softened, died bool) {
	hurt := m.HurtBy(amount, registry.DamageTypeGeneric, bypassesCooldown)
	return hurt.Landed, hurt.Softened, hurt.Died
}

// MannequinHurt records a hit's effect on health before death protection.
type MannequinHurt struct {
	Landed, Softened, Died bool
	Taken                  float64
	Protection             *MannequinDeathProtection
}

// MannequinDeathProtection identifies the spent equipment slot and its world effects.
type MannequinDeathProtection struct {
	Slot         int
	WorldActions []registry.ConsumeEffect
}

// HurtBy lands typed damage after the hurt window, armor, resistance and absorption.
func (m *Mannequin) HurtBy(amount float64, typ registry.DamageType, bypassesCooldown bool) (out MannequinHurt) {
	if m.Dead || m.Dying() || m.RefusesEffectDamage(typ) {
		return out
	}
	amount = max(amount, 0)
	if m.InvulnerableTime > hurtCooldown && !bypassesCooldown {
		if amount <= m.LastHurt {
			return out
		}
		amount, m.LastHurt = amount-m.LastHurt, amount
		out.Softened = true
	} else {
		m.LastHurt = amount
		m.InvulnerableTime = invulnerableTime
		m.HurtTime = 10 // vanilla: LivingEntity.hurtServer
	}
	// Armor absorbs the excess after the window has compared the raw hits.
	// vanilla: LivingEntity.getDamageAfterArmorAbsorb
	if !rules.ArmourBypassed(typ) {
		points, toughness := rules.ArmourValue(m.Attributes)
		amount = rules.DamageAfterArmour(amount, points, toughness)
	}
	amount = m.hurtAfterEffects(amount, typ)
	// LivingEntity's health and damage are floats, including successive hurts.
	health := float64(max(float32(m.Health)-float32(amount), 0))
	out.Landed, out.Taken = true, m.Health-health
	m.SetHealth(health)
	if !m.Dying() {
		return out
	}
	out.Protection = m.totemSave(typ)
	if out.Protection == nil {
		out.Died = true
		m.Pose = protocol.PoseDying // vanilla: LivingEntity.die
	}
	return out
}

// totemSave spends a held death-protection item, leaving one health and the
// item's death effects.
// vanilla: LivingEntity.checkTotemDeathProtection
func (m *Mannequin) totemSave(typ registry.DamageType) *MannequinDeathProtection {
	hand, death := rules.TotemHand(typ, m.MainHand, m.OffHand)
	if hand < 0 {
		return nil
	}
	slot := protocol.EquipMainHand
	held := &m.MainHand
	if hand != protocol.HandMain {
		slot = protocol.EquipOffHand
		held = &m.OffHand
	}
	if held.Count--; held.Count <= 0 {
		*held = protocol.ItemStack{}
	}
	m.SyncEquipmentModifiers()
	m.SetHealth(1)
	consumed := rules.ConsumeOn(&m.LivingEffects, death, rand.Float32)
	return &MannequinDeathProtection{Slot: slot, WorldActions: consumed.WorldActions}
}

// MannequinDeathTicks is how long a dead mannequin lies before it is
// removed. vanilla: LivingEntity.tickDeath
const MannequinDeathTicks = 20

// MannequinStep is the removal or hurt a mannequin's tick asks the server to apply.
type MannequinStep struct {
	Remove      bool
	Damage      float64
	DamageType  registry.DamageType
	PowderSound registry.Sound
	Powder      bool
}

// Step advances travel, the hurt window and the death animation.
// vanilla: LivingEntity.baseTick, aiStep, tickDeath; Mannequin.isEffectiveAi
func (m *Mannequin) Step(w World) (out MannequinStep) {
	return m.step(w, false)
}

// RideStep ticks the body in its seat without independent travel.
func (m *Mannequin) RideStep(w World) (out MannequinStep) {
	m.ResetRidingMotion()
	return m.step(w, true)
}

func (m *Mannequin) step(w World, riding bool) (out MannequinStep) {
	if m.Dead {
		return out
	}
	// vanilla: LivingEntity.aiStep, LivingEntity.removeFrost
	if !m.Attributes.Instantiated(registry.AttributeMovementSpeed) {
		m.Attributes.Instance(registry.AttributeMovementSpeed)
	}
	m.TickTimers()
	rules.StuckStep(&m.ArrowCount, &m.removeArrowTime)
	if m.InvulnerableTime > 0 {
		m.InvulnerableTime--
	}
	if m.Dying() {
		m.DeathTime++
		out.Remove = m.DeathTime >= MannequinDeathTicks
	}
	if m.Y < float64(w.MinY())-64 {
		out.Damage, out.DamageType = rules.VoidDamage, rules.DamageTypeOutOfWorld
	}
	if m.Immovable {
		return out
	}
	width, height := m.Dimensions()
	m.updateFluids(w, NewAABB(m.BlastBox()), height*0.85)
	if riding {
		return out
	}
	if m.water.height > 0 {
		m.FallDistance = 0
	}
	slowFalling, lift, levitating := m.travelEffects(&m.FallDistance)
	gravity := m.Attributes.Value(registry.AttributeGravity)
	if m.NoGravity {
		gravity = 0
	}
	from := player.Position{X: m.X, Y: m.Y, Z: m.Z}
	landed := m.travel(w, NewAABB(m.BlastBox()), width/2, gravity, slowFalling, lift, levitating)
	if rules.FallResetSweep(w, max(m.FallDistance, landed), from, player.Position{X: m.X, Y: m.Y, Z: m.Z}, false, false) {
		m.FallDistance, landed = 0, 0
	}
	if landed > 0 && out.Damage == 0 {
		block := rules.FallOn(rules.OnPosFall(w, m.X, m.Y, m.Z, width/2, landed))
		out.Damage = rules.FallDamage(landed*block.Scale+block.Offset, m.Attributes.Value(registry.AttributeSafeFallDistance), block.Modifier)
		out.DamageType = block.DamageType
		if block.Powder {
			out.PowderSound, out.Powder = rules.PowderFallSound(landed, rules.FallGeneric)
		}
	}
	return out
}

// SyncEquipmentModifiers applies changed equipment to the effective attribute map.
func (m *Mannequin) SyncEquipmentModifiers() {
	slots := livingEquipmentSlots(m.Worn, m.MainHand, m.OffHand)
	slots[6], slots[7] = equipmentSlot{m.Body, "body"}, equipmentSlot{m.Saddle, "saddle"}
	syncEquipmentModifiers(m.Attributes, slots, &m.attrWorn)
}

// EnchEquipment is the armor and hands whose enchantments act on the mannequin.
func (m *Mannequin) EnchEquipment() []rules.EnchPiece {
	return enchEquipment(m.Worn, m.MainHand, m.OffHand)
}

// WearEnchPiece wears an EnchEquipment piece and returns its break event, or zero.
func (m *Mannequin) WearEnchPiece(i int, n int32, rng *rand.Rand) uint8 {
	return wearEnchPiece(&m.Worn, &m.MainHand, &m.OffHand, i, n, rng)
}

// DispenserEquip puts one piece a dispenser fires at the mannequin in the
// slot its equippable component names, and reports whether it fit: an alive
// mannequin with that slot bare and the piece allowed on mannequins.
// vanilla: LivingEntity.canEquipWithDispenser
func (m *Mannequin) DispenserEquip(stack protocol.ItemStack) bool {
	return m.dispenserEquip(stack, true)
}

// CanDispenserEquip reports whether DispenserEquip would fit the piece, changing nothing.
func (m *Mannequin) CanDispenserEquip(stack protocol.ItemStack) bool {
	return m.dispenserEquip(stack, false)
}

func (m *Mannequin) dispenserEquip(stack protocol.ItemStack, commit bool) bool {
	item, ok := registry.StackEquippable(stack)
	if m.Dead || !ok || !item.Dispensable || !item.AllowsEntity("minecraft:mannequin") {
		return false
	}
	var slot *protocol.ItemStack
	switch item.Slot {
	case "feet":
		slot = &m.Worn[0]
	case "legs":
		slot = &m.Worn[1]
	case "chest":
		slot = &m.Worn[2]
	case "head":
		slot = &m.Worn[3]
	default:
		return false
	}
	if !slot.Empty() {
		return false
	}
	if commit {
		stack.Count = 1
		*slot = stack
		m.SyncEquipmentModifiers()
	}
	return true
}
