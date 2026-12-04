package server

import (
	"encoding/base64"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/tickrate"
)

func (c *client) sendTickingState() error {
	return c.writePacket(protocol.IDPlayTickingState, "set ticking state",
		tickingStatePayload(c.srv.tickRate))
}

func tickingStatePayload(m *tickrate.Manager) []byte {
	var b protocol.Buffer
	b.PutF32(m.Rate())
	b.PutBool(m.Frozen())
	return b.Bytes()
}

func (s *Server) broadcastTickingState() {
	s.broadcast(protocol.IDPlayTickingState, tickingStatePayload(s.tickRate))
}

func (c *client) sendTickingStep() error {
	return c.writePacket(protocol.IDPlayTickingStep, "step tick", tickingStepPayload(c.srv.tickRate))
}

func tickingStepPayload(m *tickrate.Manager) []byte {
	var b protocol.Buffer
	b.PutVarInt(int32(m.Steps()))
	return b.Bytes()
}

func (s *Server) broadcastTickingStep() {
	s.broadcast(protocol.IDPlayTickingStep, tickingStepPayload(s.tickRate))
}

func (c *client) sendServerData() error {
	return c.writePacket(protocol.IDPlayServerData, "server data", c.serverDataPayload())
}

func (c *client) serverDataPayload() []byte {
	var b protocol.Buffer
	b.PutText(*c.srv.motd.Load())
	if icon, ok := faviconBytes(c.srv.favicon); ok {
		b.PutBool(true)
		b.PutVarInt(int32(len(icon)))
		b.PutRaw(icon)
		return b.Bytes()
	}
	b.PutBool(false) // no icon
	return b.Bytes()
}

func faviconBytes(dataURI string) ([]byte, bool) {
	const prefix = "data:image/png;base64,"
	encoded, found := strings.CutPrefix(dataURI, prefix)
	if !found {
		return nil, false
	}
	icon, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, false
	}
	return icon, true
}
