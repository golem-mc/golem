package servertest

import (
	"encoding/hex"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
)

type MetadataRecorder struct {
	T       *testing.T
	Srv     *server.Server
	C       *Client
	Ticks   int
	Rewrite func(id int32, payload []byte) string
	Got     map[string][]string
}

func NewMetadataRecorder(t *testing.T, srv *server.Server, c *Client) *MetadataRecorder {
	return &MetadataRecorder{T: t, Srv: srv, C: c, Ticks: 2, Got: map[string][]string{}}
}

func (r *MetadataRecorder) Run(command string) []PushedPacket {
	r.T.Helper()
	r.C.ChatCommand(command)
	return r.Read(r.Ticks)
}

func (r *MetadataRecorder) Read(n int) []PushedPacket {
	r.T.Helper()
	var packets []PushedPacket
	keep := func(id int32, data []byte) {
		packets = append(packets, PushedPacket{Id: id, Data: slices.Clone(data)})
	}
	r.C.SettleAndCollect(keep)
	r.C.ReadTicks(r.Srv, n, func(id int32, data []byte) bool {
		keep(id, data)
		return false
	})
	return packets
}

func (r *MetadataRecorder) Record(name string, id int32, packets []PushedPacket) {
	for _, p := range packets {
		if p.Id != protocol.IDPlayEntityMetadata {
			continue
		}
		rd := protocol.NewReader(p.Data)
		if rd.ReadVarInt() != id {
			continue
		}
		payload := p.Data[len(p.Data)-rd.Remaining():]
		text := hex.EncodeToString(payload)
		if r.Rewrite != nil {
			text = r.Rewrite(id, payload)
		}
		r.Got[name] = append(r.Got[name], text)
	}
}

func SpawnedID(packets []PushedPacket, entityType int32) int32 {
	for _, p := range packets {
		if p.Id != protocol.IDPlaySpawnEntity {
			continue
		}
		rd := protocol.NewReader(p.Data)
		id := rd.ReadVarInt()
		rd.ReadUUID()
		if rd.ReadVarInt() == entityType {
			return id
		}
	}
	return 0
}

func MetadataIndices(t *testing.T, payload string) []uint8 {
	t.Helper()
	raw, err := hex.DecodeString(payload)
	if err != nil {
		t.Fatalf("payload %q: %v", payload, err)
	}
	m, ok := ReadMetadata(protocol.NewReader(raw))
	if !ok {
		t.Fatalf("payload %q did not decode", payload)
	}
	var indices []uint8
	for _, e := range m {
		indices = append(indices, e.Index)
	}
	return indices
}
