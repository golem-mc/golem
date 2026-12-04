package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
)

func putCreakingMetadata(b *protocol.Buffer, was, now entity.CreakingView) {
	if now.Frozen != was.Frozen {
		b.PutMetadata(protocol.MetadataIndexCreakingCanMove, protocol.MetadataBoolean)
		b.PutBool(!now.Frozen)
	}
	if now.Active != was.Active {
		b.PutMetadata(protocol.MetadataIndexCreakingActive, protocol.MetadataBoolean)
		b.PutBool(now.Active)
	}
	if now.TearingDown != was.TearingDown {
		b.PutMetadata(protocol.MetadataIndexCreakingTearingDown, protocol.MetadataBoolean)
		b.PutBool(now.TearingDown)
	}
	if now.Bound != was.Bound || now.Home != was.Home {
		b.PutMetadata(protocol.MetadataIndexCreakingHome, protocol.MetadataOptionalPosition)
		b.PutBool(now.Bound)
		if now.Bound {
			b.PutPosition(now.Home[0], now.Home[1], now.Home[2])
		}
	}
}

func creakingTearingDownPayload(id int32) []byte {
	var b protocol.Buffer
	b.PutVarInt(id)
	putCreakingMetadata(&b, entity.CreakingView{}, entity.CreakingView{TearingDown: true})
	b.EndMetadata()
	return b.Bytes()
}
