package server

import (
	"bytes"

	"github.com/golem-mc/golem/internal/protocol"
)

type metaField struct {
	index uint8
	typ   int32
	value []byte
}

type metaFields []metaField

func (m *metaFields) add(index uint8, typ int32, put func(b *protocol.Buffer)) {
	var b protocol.Buffer
	put(&b)
	*m = append(*m, metaField{index: index, typ: typ, value: b.Bytes()})
}

func metadataChanges(entityID int32, before, after metaFields) []byte {
	var b protocol.Buffer
	b.PutVarInt(entityID)
	changed := false
	for _, f := range after {
		was := false
		for _, old := range before {
			if old.index == f.index && old.typ == f.typ && bytes.Equal(old.value, f.value) {
				was = true
				break
			}
		}
		if was {
			continue
		}
		changed = true
		b.PutMetadata(f.index, f.typ)
		b.PutRaw(f.value)
	}
	if !changed {
		return nil
	}
	b.EndMetadata()
	return b.Bytes()
}
