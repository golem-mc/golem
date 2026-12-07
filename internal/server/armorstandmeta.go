package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/registry"
)

type armorStandMeta struct {
	name      customName
	pose      [6][3]float32
	health    float32
	flags     uint8
	stand     uint8
	frozen    int32
	noGravity bool
	silent    bool
}

// The stands lock is held.
func armorStandMetaOf(ent *armorStandEntity) *armorStandMeta {
	s := ent.stand
	flags := ent.look.glowFlags()
	if s.HasEffect(registry.MobEffectGlowing) {
		flags |= protocol.EntityFlagGlowing
	}
	if ent.onFire {
		flags |= protocol.EntityFlagOnFire
	}
	if s.Invisible {
		flags |= protocol.EntityFlagInvisible
	}
	now := armorStandMeta{
		name: ent.custom, pose: s.Pose, health: float32(s.Health),
		flags: flags, stand: armorStandFlags(s), frozen: int32(s.TicksFrozen), noGravity: s.NoGravity, silent: ent.look.silent,
	}
	if ent.metadata == nil || *ent.metadata != now {
		ent.metadata = new(armorStandMeta)
		*ent.metadata = now
	}
	return ent.metadata
}

type armorStandMetaWalk uint8

const (
	armorStandMetaSpawn armorStandMetaWalk = iota
	armorStandMetaTick
	armorStandMetaFull
)

var armorStandMetaDefaults = armorStandMeta{health: 1, pose: armorStandDefaultPose}

var armorStandDefaultPose = entity.NewArmorStand(0, 0, 0, 0).Pose

func armorStandMetadataPayload(ent *armorStandEntity, full bool) []byte {
	walk := armorStandMetaSpawn
	if full {
		walk = armorStandMetaFull
	}
	now := armorStandMetaOf(ent)
	return armorStandMetadataTable(ent.stand.ID, now, &armorStandMetaDefaults, walk)
}

func armorStandMetadataTable(id int32, now, was *armorStandMeta, walk armorStandMetaWalk) []byte {
	full := walk == armorStandMetaFull
	var b protocol.Buffer
	b.PutVarInt(id)
	if walk != armorStandMetaTick || now.flags != was.flags {
		b.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
		b.PutU8(now.flags)
	}
	silentWas := was.silent
	if full {
		silentWas = !now.silent
	}
	entityLook{silent: now.silent}.putSilent(&b, silentWas)
	nameWas := was.name
	if full {
		nameWas = customName{wire: "\x00", visible: !now.name.visible}
	}
	now.name.putMetadata(&b, nameWas)
	if full || now.frozen != was.frozen {
		b.PutMetadata(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt)
		b.PutVarInt(now.frozen)
	}
	if full || now.health != was.health {
		b.PutMetadata(protocol.MetadataIndexLivingHealth, protocol.MetadataFloat)
		b.PutF32(now.health)
	}
	if full || now.noGravity != was.noGravity {
		b.PutMetadata(protocol.MetadataIndexNoGravity, protocol.MetadataBoolean)
		b.PutBool(now.noGravity)
	}
	if walk != armorStandMetaTick || now.stand != was.stand {
		b.PutMetadata(protocol.MetadataIndexArmorStandFlags, protocol.MetadataByte)
		b.PutU8(now.stand)
	}
	for _, pair := range armorStandPoseIndices {
		part := pair[1]
		if !full && now.pose[part] == was.pose[part] {
			continue
		}
		b.PutMetadata(pair[0], protocol.MetadataRotations)
		b.PutF32(now.pose[part][0])
		b.PutF32(now.pose[part][1])
		b.PutF32(now.pose[part][2])
	}
	b.EndMetadata()
	return b.Bytes()
}

// The stands lock is held.
func markArmorStandMetadata(ent *armorStandEntity) {
	now := armorStandMetaOf(ent)
	for _, told := range ent.tracked.all() {
		told.own = now
	}
}
