package server

import (
	"github.com/golem-mc/golem/internal/protocol"
)

func arrowMetadataPayload(it *arrowEntity) []byte {
	return arrowMetadataTable(it, arrowMetaSpawn, &arrowMetaDefaults)
}

func arrowMetadataDeltaPayload(it *arrowEntity, was arrowMetadataState) []byte {
	return arrowMetadataTable(it, arrowMetaTick, &was)
}

var arrowMetaDefaults = arrowMetadataState{color: -1}

type arrowMetaWalk uint8

const (
	arrowMetaSpawn arrowMetaWalk = iota
	arrowMetaTick
)

func arrowMetadataTable(it *arrowEntity, walk arrowMetaWalk, was *arrowMetadataState) []byte {
	a := it.arrow
	now := arrowMetadataStateOf(it)
	var b protocol.Buffer
	if walk == arrowMetaSpawn {
		b.Grow(16)
	}
	b.PutVarInt(a.ID)
	head := b.Len()
	if now.flags != was.flags {
		b.PutMetadata(protocol.MetadataIndexEntityFlags, protocol.MetadataByte)
		b.PutU8(now.flags)
	}
	it.look.putSilent(&b, was.silent)
	if now.noGravity != was.noGravity {
		b.PutMetadata(protocol.MetadataIndexNoGravity, protocol.MetadataBoolean)
		b.PutBool(now.noGravity)
	}
	if now.frozen != was.frozen {
		b.PutMetadata(protocol.MetadataIndexTicksFrozen, protocol.MetadataVarInt)
		b.PutVarInt(now.frozen)
	}
	if now.crit != was.crit || now.noclip != was.noclip {
		b.PutMetadata(protocol.MetadataIndexArrowFlags, protocol.MetadataByte)
		b.PutU8(arrowFlagsByte(now.crit, now.noclip))
	}
	if arrowPierceTurned(walk, now.pierce, was.pierce) {
		b.PutMetadata(protocol.MetadataIndexArrowPierce, protocol.MetadataByte)
		b.PutU8(uint8(now.pierce))
	}
	if now.inGround != was.inGround {
		b.PutMetadata(protocol.MetadataIndexArrowInGround, protocol.MetadataBoolean)
		b.PutBool(now.inGround)
	}
	if !a.Trident {
		if now.color != was.color {
			b.PutMetadata(protocol.MetadataIndexArrowColor, protocol.MetadataVarInt)
			b.PutVarInt(now.color)
		}
	} else {
		if now.loyalty != was.loyalty {
			b.PutMetadata(protocol.MetadataIndexTridentLoyalty, protocol.MetadataByte)
			b.PutU8(uint8(now.loyalty))
		}
		if now.foil != was.foil {
			b.PutMetadata(protocol.MetadataIndexTridentFoil, protocol.MetadataBoolean)
			b.PutBool(now.foil)
		}
	}
	now.name.putMetadata(&b, was.name)
	if b.Len() == head {
		return nil
	}
	b.EndMetadata()
	return b.Bytes()
}

func arrowPierceTurned(walk arrowMetaWalk, now, was int32) bool {
	if walk == arrowMetaSpawn {
		return now > 0
	}
	return now != was
}

func arrowFlagsByte(crit, noclip bool) uint8 {
	var flags uint8
	if crit {
		flags |= protocol.EntityFlagArrowCrit
	}
	if noclip {
		flags |= protocol.EntityFlagArrowNoClip
	}
	return flags
}

func tridentFoil(stack *protocol.ItemStack) bool {
	if stack.GlintOverride != protocol.GlintUnset {
		return stack.GlintOverride == protocol.GlintShown
	}
	return len(stack.Enchantments) > 0
}
