package server

import (
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/plugin"
	"log/slog"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/scoreboard"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

func (s *Server) entityDestroyed(id uuid.UUID) { s.entityDestroyedBy(id, plugin.RemoveDiscard) }

func (s *Server) entityDestroyedBy(id uuid.UUID, cause plugin.RemoveCause) {
	s.destroyedMu.Lock()
	s.destroyed = append(s.destroyed, goneMob{id, cause})
	s.destroyedMu.Unlock()
}

type goneMob struct {
	id    uuid.UUID
	cause plugin.RemoveCause
}

// Release the entity lock before calling remove listeners.
func (s *Server) fireEntityRemove(id uuid.UUID, cause plugin.RemoveCause) {
	if r := s.plugins; r != nil && r.Has(pluginruntime.EntityRemove) {
		r.Fire(&plugin.EntityRemoveEvent{Entity: pluginEntity{host: s.pluginAdapter, id: id}, Cause: cause})
	}
}

func (s *Server) flushDestroyed() {
	s.destroyedMu.Lock()
	ids := s.destroyed
	s.destroyed = nil
	s.destroyedMu.Unlock()
	for _, gone := range ids {
		id := gone.id
		s.fireEntityRemove(id, gone.cause)
		s.forgetEntity(id)
	}
}

func (s *Server) forgetEntity(id uuid.UUID) {
	s.scoreboard.EntityRemoved(id.String())
	s.dropEntityData(id.String())
	for _, board := range s.privateScoreboards() {
		board.EntityRemoved(id.String())
	}
}

func (s *Server) newScoreboard(root string) *scoreboard.Board {
	board := scoreboard.New(func(e scoreboard.Event) {
		id, payload := scoreboardPacket(e)
		if s.plugins == nil {
			s.broadcast(id, payload)
		} else {
			s.sendScoreboardEvent(s.scoreboard, id, payload)
		}
	})
	data, version, ok, err := world.ReadSavedDataVersion(root, scoreboard.File, world.MaxSavedData)
	if err != nil {
		slog.Warn("could not read scoreboard.dat, starting with an empty scoreboard", "error", err)
	} else if ok {
		world.UpgradeScoreboard(data, version)
		board.Load(data)
	}
	return board
}

func (s *Server) saveScoreboard() {
	if !s.scoreboard.Dirty() {
		return
	}
	if err := world.WriteSavedData(s.levelDir, scoreboard.File, s.scoreboard.Pack()); err != nil {
		slog.Error("could not save the scoreboard", "error", err)
		s.scoreboard.MarkDirty()
	}
}

func (c *client) sendScoreboard() error {
	for _, e := range c.srv.scoreboard.JoinEvents() {
		id, payload := scoreboardPacket(e)
		if err := c.writePacket(id, "scoreboard", payload); err != nil {
			return err
		}
	}
	return nil
}

func scoreboardPacket(e scoreboard.Event) (int32, []byte) {
	var b protocol.Buffer
	switch e := e.(type) {
	case *scoreboard.ObjectiveEvent:
		b.PutString(e.Objective.Name)
		b.PutU8(uint8(e.Mode))
		if e.Mode != scoreboard.ObjectiveRemove {
			putComponent(&b, e.Objective.DisplayName)
			b.PutVarInt(int32(e.Objective.Render))
			putOptionalFormat(&b, e.Objective.Format)
		}
		return protocol.IDPlayUpdateObjectives, b.Bytes()
	case *scoreboard.DisplayEvent:
		b.PutVarInt(int32(e.Slot))
		b.PutString(e.Objective)
		return protocol.IDPlayDisplayObjective, b.Bytes()
	case *scoreboard.ScoreEvent:
		b.PutString(e.Holder)
		b.PutString(e.Objective)
		b.PutVarInt(e.Score.Value)
		b.PutBool(e.Score.Display != nil)
		if e.Score.Display != nil {
			putComponent(&b, e.Score.Display)
		}
		putOptionalFormat(&b, e.Score.Format)
		return protocol.IDPlayUpdateScore, b.Bytes()
	case *scoreboard.ResetEvent:
		b.PutString(e.Holder)
		b.PutBool(e.Objective != "")
		if e.Objective != "" {
			b.PutString(e.Objective)
		}
		return protocol.IDPlayResetScore, b.Bytes()
	case *scoreboard.TeamEvent:
		b.PutString(e.Team.Name)
		b.PutU8(uint8(e.Mode))
		if e.Mode != scoreboard.TeamRemove {
			putComponent(&b, e.Team.DisplayName)
			putComponent(&b, e.Team.Prefix)
			putComponent(&b, e.Team.Suffix)
			var options uint8
			if e.Team.FriendlyFire {
				options |= 1
			}
			if e.Team.SeeFriendlyInvisible {
				options |= 2
			}
			b.PutVarInt(int32(e.Team.NameTag))
			b.PutVarInt(int32(e.Team.Collision))
			b.PutBool(e.Team.Color != scoreboard.NoColor)
			if e.Team.Color != scoreboard.NoColor {
				b.PutVarInt(int32(e.Team.Color))
			}
			b.PutU8(options)
		}
		if e.Mode == scoreboard.TeamAdd {
			putStrings(&b, e.Team.Players)
		}
		return protocol.IDPlaySetPlayerTeam, b.Bytes()
	case *scoreboard.TeamMemberEvent:
		b.PutString(e.Team)
		if e.Joined {
			b.PutU8(3)
		} else {
			b.PutU8(4)
		}
		putStrings(&b, []string{e.Player})
		return protocol.IDPlaySetPlayerTeam, b.Bytes()
	}
	panic("unknown scoreboard event")
}

func putComponent(b *protocol.Buffer, tag nbt.Tag) {
	if tag == nil {
		tag = nbt.String("")
	}
	encoded, err := nbt.EncodeNetwork(tag)
	if err != nil {
		encoded, _ = nbt.EncodeNetwork(nbt.String(""))
	}
	b.PutRaw(encoded)
}

func putOptionalFormat(b *protocol.Buffer, format *scoreboard.NumberFormat) {
	b.PutBool(format != nil)
	if format == nil {
		return
	}
	b.PutVarInt(int32(format.Kind))
	switch format.Kind {
	case scoreboard.FormatStyled:
		style := format.Style
		if style == nil {
			style = nbt.Compound{}
		}
		putComponent(b, style)
	case scoreboard.FormatFixed:
		putComponent(b, format.Fixed)
	}
}

func putStrings(b *protocol.Buffer, list []string) {
	b.PutVarInt(int32(len(list)))
	for _, s := range list {
		b.PutString(s)
	}
}
