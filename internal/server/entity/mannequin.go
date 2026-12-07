package entity

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const (
	MannequinWidth     = 0.6
	MannequinHeight    = 1.8
	MannequinHealth    = 20
	MannequinAllLayers = 0x7F
)

type Mannequin struct {
	ID int32
	LivingEffects
	LivingState
	Age, FireTicks, AirSupply, TicksFrozen int
	Attributes                             *player.Attributes
	attrWorn                               [8]protocol.ItemStack
	StandBody
	Yaw               float32
	Pitch             float32
	Health            float64
	HealthWrites      uint64
	MainHand, OffHand protocol.ItemStack
	Worn              [4]protocol.ItemStack
	Saddle            protocol.ItemStack
	Body              protocol.ItemStack
	Dead              bool
	InvulnerableTime  int
	LastHurt          float64
	ArrowCount        int
	removeArrowTime   int
	Pose              int32
	LeftHanded        bool
	Layers            byte
	Profile           []byte
	Immovable         bool
	NoGravity         bool
	Invulnerable      bool
	Label             *protocol.Text
	HideLabel         bool
	Combust           func(ticks int, src CombustSource) int
	located           locatedTrack
}

func NewMannequin(id int32, x, y, z float64) *Mannequin {
	return &Mannequin{ID: id, X: x, Y: y, Z: z, Health: MannequinHealth, Layers: MannequinAllLayers, AirSupply: rules.MaxAirSupply, Attributes: player.NewAttributes(mannequinAttributeSupplier)}
}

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

func (m *Mannequin) EyeHeight() float64 {
	switch m.Pose {
	case protocol.PoseSleeping:
		return float64(float32(0.2))
	case protocol.PoseDying:
		return float64(float32(1.62))
	case protocol.PoseSneaking:
		return m.scaledEye(1.27)
	case protocol.PoseSwimming, protocol.PoseFallFlying, protocol.PoseSpinAttack:
		return m.scaledEye(0.4)
	}
	return m.scaledEye(1.62)
}

func (m *Mannequin) scaledEye(eye float32) float64 {
	return float64(eye * float32(m.Attributes.Value(registry.AttributeScale)))
}

func (m *Mannequin) Dimensions() (width, height float64) {
	width, height = MannequinDimensions(m.Pose)
	if m.Pose == protocol.PoseSleeping || m.Pose == protocol.PoseDying {
		return width, height
	}
	scale := float32(m.Attributes.Value(registry.AttributeScale))
	return float64(float32(width) * scale), float64(float32(height) * scale)
}

func (m *Mannequin) VehicleAttachmentY() float64 {
	return playerVehicleY * m.Attributes.Value(registry.AttributeScale)
}

func (m *Mannequin) CapFall() { CapFallAccumulation(m.VY, &m.FallDistance) }

func (m *Mannequin) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	width, height := m.Dimensions()
	half := width / 2
	return m.X - half, m.Y, m.Z - half, m.X + half, m.Y + height, m.Z + half
}

func (m *Mannequin) SetHealth(h float64) {
	if float32(h) != float32(m.Health) {
		m.HealthWrites++
	}
	m.Health = h
}

func (m *Mannequin) Dying() bool { return m.Health <= 0 }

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

func (m *Mannequin) InvulnerableTo(damageType registry.DamageType, creative bool) bool {
	if anyEnchanted(m.Worn, m.MainHand, m.OffHand, m.Body, m.Saddle) &&
		rules.ImmuneToDamage(m.EnchEquipment(), &rules.EnchContext{DamageType: damageType, Direct: true, Victim: int32(registry.EntityTypeMannequin)}) {
		return true
	}
	return m.Invulnerable && !creative && !rules.InvulnerabilityBypassed(damageType)
}

func (m *Mannequin) Hurt(amount float64, bypassesCooldown bool) (landed, softened, died bool) {
	hurt := m.HurtBy(amount, registry.DamageTypeGeneric, bypassesCooldown)
	return hurt.Landed, hurt.Softened, hurt.Died
}

type MannequinHurt struct {
	Landed, Softened, Died bool
	Taken                  float64
	Protection             *MannequinDeathProtection
}

type MannequinDeathProtection struct {
	Slot         int
	WorldActions []registry.ConsumeEffect
}

func (m *Mannequin) HurtBy(amount float64, typ registry.DamageType, bypassesCooldown bool) (out MannequinHurt) {
	if m.Dead || m.Dying() || m.RefusesEffectDamage(typ) {
		return out
	}
	amount = max(amount, 0)
	if typ.InTag(registry.DamageTypeTagIDDamagesHelmet) && !m.Worn[wornHead].Empty() {
		amount *= 0.75
	}
	if m.InvulnerableTime > hurtCooldown && !bypassesCooldown {
		if amount <= m.LastHurt {
			return out
		}
		amount, m.LastHurt = amount-m.LastHurt, amount
		out.Softened = true
	} else {
		m.LastHurt = amount
		m.InvulnerableTime = invulnerableTime
		m.HurtTime = 10
	}
	if !rules.ArmourBypassed(typ) {
		points, toughness := rules.ArmourValue(m.Attributes)
		amount = rules.DamageAfterArmour(amount, points, toughness)
	}
	amount = m.hurtAfterEffects(amount, typ)
	health := float64(max(float32(m.Health)-float32(amount), 0))
	out.Landed, out.Taken = true, m.Health-health
	m.SetHealth(health)
	if !m.Dying() {
		return out
	}
	out.Protection = m.totemSave(typ)
	if out.Protection == nil {
		out.Died = true
		m.Pose = protocol.PoseDying
	}
	return out
}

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

const MannequinDeathTicks = 20

type MannequinStep struct {
	Remove      bool
	Landed      float64
	Damage      float64
	DamageType  registry.DamageType
	PowderSound registry.Sound
	Powder      bool
	Located     int32
	Landing     bool

	Particles     int32
	ParticleState uint16
	ParticleX     float64
	ParticleZ     float64
}

func (m *Mannequin) Step(w World) (out MannequinStep) {
	return m.step(w, false)
}

func (m *Mannequin) RideStep(w World) (out MannequinStep) {
	m.ResetRidingMotion()
	return m.step(w, true)
}

func (m *Mannequin) step(w World, riding bool) (out MannequinStep) {
	if m.Dead {
		return out
	}
	if !m.Attributes.Instantiated(registry.AttributeMovementSpeed) {
		m.Attributes.Instance(registry.AttributeMovementSpeed)
	}
	out.Located = m.locatedStep()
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
		if !m.NoGravity {
			m.VY = -m.Attributes.Value(registry.AttributeGravity) * 0.98
		}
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
	if out.Particles = rules.LandingParticleCount(landed, m.Attributes.Value(registry.AttributeSafeFallDistance)); out.Particles > 0 {
		ox, _, oz, state := rules.OnPosCellFall(w, m.X, m.Y, m.Z, width/2, landed)
		if registry.BlockOf(state) == registry.BlockAir {
			out.Particles = 0
		} else {
			out.ParticleState = state
			out.ParticleX, out.ParticleZ = rules.LandingParticleXZ(m.X, m.Z, ox, oz)
		}
	}
	out.Landed = landed
	out.Landing = landed > 0 && m.locatedActive()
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

func (m *Mannequin) SyncEquipmentModifiers() {
	slots := livingEquipmentSlots(m.Worn, m.MainHand, m.OffHand)
	slots[6], slots[7] = equipmentSlot{m.Body, "body"}, equipmentSlot{m.Saddle, "saddle"}
	syncEquipmentModifiers(m.Attributes, slots, &m.attrWorn)
}

func (m *Mannequin) EnchEquipment() []rules.EnchPiece {
	return appendBodySaddle(enchEquipment(m.Worn, m.MainHand, m.OffHand), m.Body, m.Saddle)
}

func (m *Mannequin) WearEnchPiece(i int, n int32, rng *rand.Rand) uint8 {
	return wearEnchPiece(&m.Worn, &m.MainHand, &m.OffHand, &m.Body, &m.Saddle, i, n, rng)
}

func (m *Mannequin) DispenserEquip(stack protocol.ItemStack) bool {
	return m.dispenserEquip(stack, true)
}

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
	case "mainhand":
		slot = &m.MainHand
	case "offhand":
		slot = &m.OffHand
	case "body":
		slot = &m.Body
	case "saddle":
		slot = &m.Saddle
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
