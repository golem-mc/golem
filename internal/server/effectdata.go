package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

type effectData struct {
	vx, vy, vz        float64
	yaw, pitch        float32
	onGround          bool
	noGravity, silent bool
	entityCounters
	custom customName
	look   entityLook
}

func (d *effectData) load(tag nbt.Compound) {
	d.vx, d.vy, d.vz = entityMotionOfTag(tag)
	d.yaw, d.pitch = entityRotationOfTag(tag)
	d.onGround = nbt.BoolField(tag, "OnGround")
	d.noGravity = nbt.BoolField(tag, "NoGravity")
	d.silent = nbt.BoolField(tag, "Silent")
	d.entityCounters = entityCountersOf(tag)
	d.custom = customNameOfTag(tag)
	d.look = entityLookOf(tag)
}

func (d effectData) put(tag nbt.CompoundTag) {
	putEntityOptions(tag, d.custom, d.silent, d.noGravity, d.look, nbt.StringSet{})
	tag.Set("Invulnerable", boolTag(d.look.invulnerable))
}

func (d *effectData) tickCounters() {
	d.tickCooldown()
	if d.fire > restingFire {
		d.fire--
	}
}

func (d effectData) pose(x, y, z float64) bodyPose {
	return bodyPose{x: x, y: y, z: z, yaw: d.yaw, pitch: d.pitch, onGround: d.onGround}
}

func (d effectData) fields() metaFields {
	var fields metaFields
	fields.add(protocol.MetadataIndexEntityFlags, protocol.MetadataByte, func(b *protocol.Buffer) { b.PutU8(d.look.flags(d.fire > 0)) })
	d.custom.addFields(&fields)
	fields.add(protocol.MetadataIndexSilent, protocol.MetadataBoolean, func(b *protocol.Buffer) { b.PutBool(d.silent) })
	fields.add(protocol.MetadataIndexNoGravity, protocol.MetadataBoolean, func(b *protocol.Buffer) { b.PutBool(d.noGravity) })
	return fields
}

func effectMetadata(id int32, d effectData) []byte {
	return metadataChanges(id, effectData{}.fields(), d.fields())
}
