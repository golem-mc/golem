package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
)

func minecartSpawnMetadataPayload(it *minecartEntity) []byte {
	now, was := minecartMetaOf(it), minecartMetaDefaults(it)
	if now == was {
		return nil
	}
	return minecartMetadataPayload(it.cart.ID, minecartMetaSpawn, &now, &was)
}

func minecartDeltaMetadata(id int32, was, now *minecartMeta) []byte {
	return minecartMetadataPayload(id, minecartMetaTick, now, was)
}

func minecartShakeMetadata(m *entity.Minecart) []byte {
	now := minecartMeta{hurtTime: m.HurtTime, hurtDir: m.HurtDir, hurtDamage: m.HurtDamage}
	was := minecartMeta{hurtDir: entity.MinecartHurtDirDefault}
	return minecartMetadataPayload(m.ID, minecartMetaShake, &now, &was)
}

type minecartMeta struct {
	name      string
	nameShown bool
	noGravity bool
	silent    bool

	flags uint8

	lit bool

	cmd, output string

	hurtTime, hurtDir int32

	frozen int32

	state, offset int32
	hurtDamage    float64
}

func minecartMetaOf(it *minecartEntity) minecartMeta {
	m := it.cart
	meta := minecartMeta{
		name: it.custom.wire, nameShown: it.custom.visible,
		silent: it.look.silent, noGravity: m.NoGravity, flags: it.look.glowFlags(),
		hurtTime: m.HurtTime, hurtDir: m.HurtDir, hurtDamage: m.HurtDamage,
		frozen: int32(m.TicksFrozen),
		state:  it.displayState, offset: it.displayOffset,
		lit: m.Furnace != nil && m.Furnace.Lit,
	}
	if c := it.command; c != nil {
		meta.cmd, meta.output = c.Command, c.Output()
	}
	return meta
}

func minecartMetaDefaults(it *minecartEntity) minecartMeta {
	meta := minecartMeta{hurtDir: entity.MinecartHurtDirDefault, offset: it.kindInfo().DisplayOffset}
	if it.command != nil {
		meta.output = emptyCommandOutput
	}
	return meta
}

var emptyCommandOutput = entity.NewCommandCart().Output()

type minecartMetaField uint16

const (
	minecartMetaNoGravity minecartMetaField = 1 << iota
	minecartMetaHurtTime
	minecartMetaHurtDir
	minecartMetaHurtDamage
	minecartMetaState
	minecartMetaOffset
	minecartMetaLit
	minecartMetaName
	minecartMetaCommand
	minecartMetaOutput
	minecartMetaFlags
	minecartMetaSilent
	minecartMetaFrozen

	minecartMetaRocking = minecartMetaHurtTime | minecartMetaHurtDir | minecartMetaHurtDamage
	minecartMetaAll     = minecartMetaNoGravity | minecartMetaRocking | minecartMetaState | minecartMetaOffset | minecartMetaLit | minecartMetaName | minecartMetaCommand | minecartMetaOutput | minecartMetaFlags | minecartMetaSilent | minecartMetaFrozen
)

type minecartMetaWalk struct {
	fields, always minecartMetaField
}

var (
	minecartMetaSpawn = minecartMetaWalk{fields: minecartMetaAll}

	minecartMetaTick = minecartMetaWalk{fields: minecartMetaAll}

	minecartMetaShake = minecartMetaWalk{fields: minecartMetaRocking, always: minecartMetaHurtTime | minecartMetaHurtDir}
)

func (w minecartMetaWalk) tells(f minecartMetaField, differs bool) bool {
	return w.always&f != 0 || w.fields&f != 0 && differs
}

func minecartMetadataPayload(id int32, walk minecartMetaWalk, now, was *minecartMeta) []byte {
	var b protocol.Buffer
	if walk == minecartMetaSpawn {
		b.Grow(32)
	}
	b.PutVarInt(id)
	head := b.Len()
	minecartMetadataTable(&b, walk, now, was)
	if b.Len() == head {
		return nil
	}
	b.EndMetadata()
	return b.Bytes()
}

func minecartMetadataTable(b *protocol.Buffer, walk minecartMetaWalk, now, was *minecartMeta) {
	if walk.tells(minecartMetaFlags, now.flags != was.flags) {
		b.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
		b.PutU8(now.flags)
	}
	if walk.tells(minecartMetaName, now.name != was.name || now.nameShown != was.nameShown) {
		customName{now.name, now.nameShown}.putTurned(b, customName{was.name, was.nameShown})
	}
	if walk.tells(minecartMetaSilent, now.silent != was.silent) {
		entityLook{silent: now.silent}.putSilent(b, !now.silent)
	}
	if walk.tells(minecartMetaNoGravity, now.noGravity != was.noGravity) {
		b.PutMetadata(protocol.MetadataIndexNoGravity, protocol.MetadataBoolean)
		b.PutBool(now.noGravity)
	}
	if walk.tells(minecartMetaFrozen, now.frozen != was.frozen) {
		b.PutMetadata(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt)
		b.PutVarInt(now.frozen)
	}
	if walk.tells(minecartMetaHurtTime, now.hurtTime != was.hurtTime) {
		b.PutMetadata(protocol.MetadataIndexVehicleShake, protocol.MetadataVarInt)
		b.PutVarInt(now.hurtTime)
	}
	if walk.tells(minecartMetaHurtDir, now.hurtDir != was.hurtDir) {
		b.PutMetadata(protocol.MetadataIndexVehicleShakeDirection, protocol.MetadataVarInt)
		b.PutVarInt(now.hurtDir)
	}
	if walk.tells(minecartMetaHurtDamage, now.hurtDamage != was.hurtDamage) {
		b.PutMetadata(protocol.MetadataIndexVehicleShakeDamage, protocol.MetadataFloat)
		b.PutF32(float32(now.hurtDamage))
	}
	if walk.tells(minecartMetaState, now.state != was.state) {
		b.PutMetadata(protocol.MetadataIndexMinecartDisplayBlock, protocol.MetadataOptionalBlockState)
		b.PutVarInt(now.state)
	}
	if walk.tells(minecartMetaOffset, now.offset != was.offset) {
		b.PutMetadata(protocol.MetadataIndexMinecartDisplayOffset, protocol.MetadataVarInt)
		b.PutVarInt(now.offset)
	}
	if walk.tells(minecartMetaLit, now.lit != was.lit) {
		b.PutMetadata(protocol.MetadataIndexMinecartFurnaceFuel, protocol.MetadataBoolean)
		b.PutBool(now.lit)
	}
	if walk.tells(minecartMetaCommand, now.cmd != was.cmd) {
		b.PutMetadata(protocol.MetadataIndexMinecartCommand, protocol.MetadataString)
		b.PutString(now.cmd)
	}
	if walk.tells(minecartMetaOutput, now.output != was.output) {
		b.PutMetadata(protocol.MetadataIndexMinecartLastOutput, protocol.MetadataText)
		b.PutRaw([]byte(now.output))
	}
}
