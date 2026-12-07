package entity

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func (m *Mob) freezeStep(w World, scan *contactScan, events []MobEvent) []MobEvent {
	inSnow := m.touches(w, scan, contactPowderSnow) && m.inPowderSnow(w)
	m.SetMetadataTicksFrozen(rules.FreezeTicksStep(m.TicksFrozen, inSnow, inSnow && m.canFreeze()))
	m.wasInPowderSnow, m.lastInPowderSnow = m.lastInPowderSnow, inSnow
	if m.TicksFrozen > 0 {
		m.underfootAir = rules.FrostSlowAir(w, m.X, m.Y, m.Z, m.BbWidth()/2, m.OnGround)
	}
	if m.TicksFrozen < rules.FullyFrozenTicks || m.Age%rules.FreezeHurtTicks != 0 {
		return events
	}
	if hurt := m.plainHurt(rules.FreezeHurt(false), rules.DamageTypeFreeze, false); hurt.BodyHurt {
		m.noteLastDamage(rules.DamageTypeFreeze)
		if !hurt.Softened {
			events = append(events, MobEvent{Mob: m, Kind: MobBurned,
				DamageType: rules.DamageTypeFreeze, Softened: hurt.Softened})
		}
	}
	return events
}

const (
	strayInSnowTicks       = 140
	strayConversionTicks   = 300
	strayNotConvertingTime = -1
)

func (m *Mob) freezeConversionStep() MobType {
	if m.Type != TypeSkeleton {
		return NoMobType
	}
	if !m.lastInPowderSnow {
		m.inPowderSnowTime = strayNotConvertingTime
		m.SetMetadataStrayConverting(false)
		return NoMobType
	}
	if m.StrayConverting {
		m.StrayConversionTime--
		if m.StrayConversionTime < 0 {
			return TypeStray
		}
		return NoMobType
	}
	m.inPowderSnowTime++
	if m.inPowderSnowTime >= strayInSnowTicks {
		m.SetMetadataStrayConverting(true)
		m.StrayConversionTime = strayConversionTicks
	}
	return NoMobType
}

type Combuster interface {
	UUID() uuid.UUID
}

type CombustSource struct {
	HasBlock bool
	X, Y, Z  int32
	By       Combuster
}

func (m *Mob) IgniteForTicks(ticks int) {
	m.IgniteForTicksBy(ticks, CombustSource{})
}

func (m *Mob) IgniteForTicksBy(ticks int, src CombustSource) {
	burning := 0.0
	if m.attrs != nil {
		burning = m.attrs.Value(rules.BurningTimeAttribute)
	} else {
		burning = rules.EquipmentAttributeValue(m.EnchEquipment(), rules.BurningTimeAttribute)
	}
	ticks = rules.ScaledIgniteTicks(ticks, burning)
	if ticks > m.FireTicks && m.Combust != nil {
		ticks = m.Combust(m, ticks, src)
	}
	if ticks > m.FireTicks {
		m.SetMetadataFireTicks(ticks)
	}
	m.SetMetadataTicksFrozen(0)
}

func (m *Mob) canFreeze() bool {
	if m.Type == TypeSkeleton {
		return false
	}
	if m.SulfurCubeFilled() || rules.FreezeImmuneWearables(m.Worn[:]...) {
		return false
	}
	_, ok := m.typeIDOK()
	return !ok || !m.inTag(registry.EntityTypeTagIDFreezeImmuneEntityTypes)
}

func (m *Mob) inPowderSnow(w World) bool {
	inSnow := false
	m.mobBox().insideCells(func(x, y, z int32) {
		if registry.BlockOf(w.BlockAt(x, y, z)) == registry.BlockPowderSnow {
			inSnow = true
		}
	})
	return inSnow
}

func (m *Mob) EnchEquipment() []rules.EnchPiece {
	return appendBodySaddle(enchEquipment(m.Worn, m.MainHand, m.OffHand), m.Body, m.SaddleSlot())
}

func appendBodySaddle(pieces []rules.EnchPiece, body, saddle protocol.ItemStack) []rules.EnchPiece {
	return append(pieces,
		rules.EnchPiece{Stack: body, Slot: "body"},
		rules.EnchPiece{Stack: saddle, Slot: "saddle"})
}

func enchEquipment(worn [4]protocol.ItemStack, main, off protocol.ItemStack) []rules.EnchPiece {
	pieces := make([]rules.EnchPiece, 0, len(worn)+4)
	for i, name := range ArmorSlotNames {
		pieces = append(pieces, rules.EnchPiece{Stack: worn[i], Slot: name})
	}
	return append(pieces,
		rules.EnchPiece{Stack: main, Slot: "mainhand"},
		rules.EnchPiece{Stack: off, Slot: "offhand"})
}

func anyEnchanted(worn [4]protocol.ItemStack, others ...protocol.ItemStack) bool {
	for i := range worn {
		if len(worn[i].Enchantments) != 0 {
			return true
		}
	}
	for i := range others {
		if len(others[i].Enchantments) != 0 {
			return true
		}
	}
	return false
}

var enchPieceBreak = [...]uint8{
	protocol.EntityStatusBreakFeet, protocol.EntityStatusBreakLegs,
	protocol.EntityStatusBreakChest, protocol.EntityStatusBreakHead,
	protocol.EntityStatusBreakMainHand, protocol.EntityStatusBreakOffHand,
	protocol.EntityStatusBreakBody, protocol.EntityStatusBreakSaddle,
}

func (m *Mob) WearEnchPiece(i int, n int32) uint8 {
	m.EquipmentRevision++
	return wearEnchPiece(&m.Worn, &m.MainHand, &m.OffHand, &m.Body, m.saddlePtr(), i, n, m.Rand)
}

func wearEnchPiece(worn *[4]protocol.ItemStack, main, off, body, saddle *protocol.ItemStack, i int, n int32, rng *rand.Rand) uint8 {
	slot := main
	switch {
	case i < len(worn):
		slot = &worn[i]
	case i == len(worn)+1:
		slot = off
	case i == len(worn)+2:
		slot = body
	case i == len(worn)+3:
		slot = saddle
	}
	updated, broke := rules.Wear(*slot, rules.ProcessDurabilityChange(*slot, n, rng))
	*slot = updated
	if !broke {
		return 0
	}
	return enchPieceBreak[i]
}

func (m *Mob) inRain(w World) bool { return rainLandsOn(w, m.X, m.Y, m.Z, m.BbHeight()) }

func rainLandsOn(w World, bx, by, bz, height float64) bool {
	x, z := int32(math.Floor(bx)), int32(math.Floor(bz))
	feetY := int32(math.Floor(by))
	if w.RainingAt(x, feetY, z) {
		return true
	}
	topY := int32(math.Floor(by + height))
	return topY != feetY && w.RainingAt(x, topY, z)
}

func (m *Mob) collideCtx() collideCtx {
	walker := false
	if m.walksOnPowderSnowByKind() {
		walker = true
	} else {
		walker = registry.Item(m.Worn[wornFeet].ItemID) == registry.ItemLeatherBoots && m.Worn[wornFeet].Count > 0
	}
	return collideCtx{fallDistance: m.FallDistance, walker: walker, lavaWalker: m.kind().walksOnLava}
}

func applyFreeze(frozen *int, snow, clearFreeze bool) {
	if snow {
		*frozen = min(rules.FullyFrozenTicks, *frozen+1)
	}
	if clearFreeze {
		*frozen = 0
	}
}

func freezeInside(w World, move bodyMove, rel AABB, frozen *int) {
	snow, lava := false, false
	walkInside(w, []bodyMove{move}, rel, func(x, y, z int32, state uint16, _ int, from AABB, dx, dy, dz float64) bool {
		if registry.BlockOf(state) == registry.BlockPowderSnow {
			snow = true
		} else if sweptFluid(w, x, y, z, state, from, dx, dy, dz) == fluidLava {
			lava = true
		}
		return true
	})
	applyFreeze(frozen, snow, lava)
}
