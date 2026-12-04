package server

import (
	"fmt"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/world"
)

// Cap game rule packet allocations. Vanilla leaves the entry count uncapped.
const gameRuleEntryLimit = 256

type gameRuleEntry struct {
	name  string
	value string
}

func readGameRuleEntries(r *protocol.Reader) ([]gameRuleEntry, error) {
	count := r.ReadVarInt()
	if err := r.Err(); err != nil {
		return nil, err
	}
	if count < 0 || count > gameRuleEntryLimit {
		return nil, fmt.Errorf("game rule entries %d out of range (max %d)", count, gameRuleEntryLimit)
	}
	entries := make([]gameRuleEntry, 0, count)
	for range count {
		entries = append(entries, gameRuleEntry{name: r.ReadString(32767), value: r.ReadString(32767)})
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	return entries, nil
}

func (c *client) sendGameRuleValues() {
	if c.PermLevel() < command.PermLevelGamemasters {
		c.log.Warn("player tried to request game rule values without permission",
			"player", c.player.Name)
		return
	}
	var entries []gameRuleEntry
	for _, rule := range world.GameRuleTable {
		if rule.FeatureGated {
			continue
		}
		entries = append(entries, gameRuleEntry{
			name:  "minecraft:" + rule.ID,
			value: command.GameRuleValueText(c, rule.ID, rule.Kind).Text,
		})
	}
	var b protocol.Buffer
	b.PutVarInt(int32(len(entries)))
	for _, e := range entries {
		b.PutString(e.name)
		b.PutString(e.value)
	}
	c.send(protocol.IDPlayGameRuleValues, b.Bytes())
}

func (c *client) handleSetGameRule(r *protocol.Reader) error {
	entries, err := readGameRuleEntries(r)
	if err != nil {
		return c.decodeFailure("set_game_rule", err)
	}
	if c.PermLevel() < command.PermLevelGamemasters {
		c.log.Warn("player tried to set game rules without permission",
			"player", c.player.Name)
		return nil
	}
	for _, e := range entries {
		id := strings.TrimPrefix(e.name, "minecraft:")
		rule, ok := world.RuleByID(id)
		if !ok {
			c.log.Warn(fmt.Sprintf("Received request to set unknown game rule: %s", e.name))
			continue
		}
		if !command.SetGamerule(c, id, e.value) {
			continue
		}
		c.srv.broadcastGameRuleChangeToOperators(id, command.GameRuleValueText(c, id, rule.Kind))
	}
	return nil
}

func (s *Server) broadcastGameRuleChangeToOperators(id string, value protocol.Text) {
	message := protocol.Text{
		Translate: "commands.gamerule.set",
		With:      []protocol.Text{{Text: id}, value},
	}
	for _, op := range s.playerClients() {
		if s.ops.Level(op.player.UUID) == 0 {
			continue
		}
		op.Notify(message)
	}
}
