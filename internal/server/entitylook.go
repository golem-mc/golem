package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

type entityLook struct {
	glowing, visualFire, silent bool

	invulnerable, noGravity bool

	customData nbt.Compound

	airOffset    int16
	fallDistance float64

	yaw, pitch float32
}

func (l entityLook) air() int16 { return defaultAirSupply + l.airOffset }

func entityLookOf(compound nbt.Compound) entityLook {
	yaw, pitch := entityRotationOfTag(compound)
	return entityLook{
		silent:     nbt.BoolField(compound, "Silent"),
		glowing:    nbt.BoolField(compound, "Glowing"),
		visualFire: nbt.BoolField(compound, "HasVisualFire"),

		invulnerable: nbt.BoolField(compound, "Invulnerable"),
		noGravity:    nbt.BoolField(compound, "NoGravity"),

		customData:   customDataOfTag(compound),
		airOffset:    airOffsetOfTag(compound),
		fallDistance: nbt.DoubleFieldOr(compound, "fall_distance", 0),
		yaw:          yaw,
		pitch:        pitch,
	}
}

func customDataOfTag(compound nbt.Compound) nbt.Compound {
	data, _ := nbt.Get[nbt.Compound](compound, "data")
	if len(data) == 0 {
		return nil
	}
	return nbt.Copy(data).(nbt.Compound)
}

func airOffsetOfTag(compound nbt.Compound) int16 {
	air, named := nbt.ShortField(compound, "Air")
	if !named {
		return 0
	}
	return int16(air) - defaultAirSupply
}

func (l entityLook) putBase(tag nbt.CompoundTag) {
	tag.Set("fall_distance", nbt.Double(l.fallDistance))
	tag.Set("Air", nbt.Short(l.air()))
}

func (l entityLook) putData(tag nbt.CompoundTag) {
	if len(l.customData) != 0 {
		tag.Set("data", l.customData)
	}
}

func (l entityLook) put(tag nbt.CompoundTag) {
	if l.glowing {
		tag.Set("Glowing", boolTag(true))
	}
	if l.visualFire {
		tag.Set("HasVisualFire", boolTag(true))
	}
}

func (l entityLook) flags(fire bool) uint8 {
	return l.flagsWithFire(fire || l.visualFire)
}

func (l entityLook) flagsWithFire(fire bool) uint8 {
	var f uint8
	if fire {
		f |= protocol.EntityFlagOnFire
	}
	if l.glowing {
		f |= protocol.EntityFlagGlowing
	}
	return f
}

func (l entityLook) glowFlags() uint8 {
	return l.flagsWithFire(false)
}

func (l entityLook) putSilent(b *protocol.Buffer, was bool) {
	if l.silent != was {
		b.PutMetadata(protocol.MetadataIndexSilent, protocol.MetadataBoolean)
		b.PutBool(l.silent)
	}
}

func (l entityLook) addSilentField(m *metaFields) {
	m.add(protocol.MetadataIndexSilent, protocol.MetadataBoolean, func(b *protocol.Buffer) { b.PutBool(l.silent) })
}

func (l entityLook) putNoGravity(b *protocol.Buffer, was bool) {
	if l.noGravity != was {
		b.PutMetadata(protocol.MetadataIndexNoGravity, protocol.MetadataBoolean)
		b.PutBool(l.noGravity)
	}
}
