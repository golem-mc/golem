package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

type customName struct {
	wire    string
	visible bool
}

func customNameOfTag(compound nbt.Compound) customName {
	n := customName{visible: nbt.BoolField(compound, "CustomNameVisible")}
	if name, ok := protocol.ComponentTextOf(protocol.CleanStyle(compound["CustomName"])); ok {
		if data, err := nbt.EncodeNetwork(protocol.TextTag(name)); err == nil {
			n.wire = string(data)
		}
	}
	return n
}

func customNameOfStack(stack protocol.ItemStack) customName {
	if stack.CustomName == nil {
		return customName{}
	}
	data, _ := nbt.EncodeNetwork(protocol.TextTag(*stack.CustomName))
	return customName{wire: string(data)}
}

func (n customName) tag() nbt.Tag {
	if n.wire == "" {
		return nil
	}
	tag, _, _ := nbt.DecodeNetwork([]byte(n.wire))
	return tag
}

func (n customName) put(tag nbt.CompoundTag) {
	if name := n.tag(); name != nil {
		tag.Set("CustomName", name)
	}
	if n.visible {
		tag.Set("CustomNameVisible", boolTag(true))
	}
}

func (n customName) putMetadata(b *protocol.Buffer, was customName) bool {
	if n.wire == "" && was.wire == "" && n.visible == was.visible {
		return false
	}
	return n.putTurned(b, was)
}

func (n customName) putTurned(b *protocol.Buffer, was customName) bool {
	if n.wire != was.wire {
		b.PutMetadata(protocol.MetadataIndexCustomName, protocol.MetadataOptionalText)
		n.putName(b)
	}
	if n.visible != was.visible {
		b.PutMetadata(protocol.MetadataIndexCustomNameVisible, protocol.MetadataBoolean)
		b.PutBool(n.visible)
	}
	return n != was
}

func (n customName) putName(b *protocol.Buffer) {
	b.PutBool(n.wire != "")
	b.PutRaw([]byte(n.wire))
}

func (n customName) addFields(m *metaFields) {
	m.add(protocol.MetadataIndexCustomName, protocol.MetadataOptionalText, n.putName)
	m.add(protocol.MetadataIndexCustomNameVisible, protocol.MetadataBoolean, func(b *protocol.Buffer) { b.PutBool(n.visible) })
}

func (n customName) metadataPayload(id int32) []byte {
	var b protocol.Buffer
	b.PutVarInt(id)
	if !n.putMetadata(&b, customName{}) {
		return nil
	}
	b.EndMetadata()
	return b.Bytes()
}
