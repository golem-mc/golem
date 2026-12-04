package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/nbt"
)

func (c *client) handleBlockEntityTagQuery(r *protocol.Reader) error {
	transaction := r.ReadVarInt()
	x, y, z := r.ReadPosition()
	if err := r.Err(); err != nil {
		return c.decodeFailure("block_entity_tag_query", err)
	}
	if c.PermLevel() < command.PermLevelGamemasters {
		return nil
	}
	var reply nbt.Tag
	if tag, ok := c.theWorld().BlockEntityTag(x, y, z); ok {
		out := make(nbt.Compound, len(tag))
		for k, v := range tag {
			switch k {
			case "id", "x", "y", "z":
			default:
				out[k] = v
			}
		}
		reply = out
	}
	return c.sendTagQuery(transaction, reply)
}

func (c *client) handleEntityTagQuery(r *protocol.Reader) error {
	transaction := r.ReadVarInt()
	id := r.ReadVarInt()
	if err := r.Err(); err != nil {
		return c.decodeFailure("entity_tag_query", err)
	}
	if c.PermLevel() < command.PermLevelGamemasters {
		return nil
	}
	var tag nbt.CompoundTag
	var ok bool
	switch e := c.tagQueryEntity(id).(type) {
	case *client:
		tag, ok = e.savedTag()
	case command.DataTarget:
		tag, ok = e.DataTag()
	}
	if !ok {
		return nil
	}
	return c.sendTagQuery(transaction, tag)
}

func (c *client) tagQueryEntity(id int32) command.Entity {
	dim := c.dimension()
	for _, p := range c.srv.playerClientsIn(dim.name) {
		if p.player != nil && p.EntityID() == id {
			return p
		}
	}
	s := c.srv
	s.mobsMu.Lock()
	for _, ent := range dim.mobs.book {
		if ent.mob.ID == id {
			snap := s.mobSnapshot(ent, dim.name, nil)
			s.mobsMu.Unlock()
			return snap
		}
	}
	s.mobsMu.Unlock()
	return c.cameraCommandByID(id)
}

func (c *client) sendTagQuery(transaction int32, tag nbt.Tag) error {
	var body []byte
	if tag == nil {
		body = []byte{0}
	} else {
		var err error
		if body, err = nbt.EncodeNetwork(tag); err != nil {
			return err
		}
	}
	var b protocol.Buffer
	b.PutVarInt(transaction)
	b.PutRaw(body)
	c.send(protocol.IDPlayTagQuery, b.Bytes())
	return nil
}
