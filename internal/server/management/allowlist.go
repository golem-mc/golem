package management

import (
	"encoding/json"

	"github.com/golem-mc/golem/internal/server/player"
)

func (s *Server) allowlistMethods(m map[string]method) {
	listService[player.Profile, player.Profile, playerOut]{
		name:      "minecraft:allowlist",
		list:      func() []player.Profile { return s.host.Allowlist() },
		out:       func(p player.Profile) playerOut { return playerOut{p.UUID, p.Name} },
		same:      func(a, b player.Profile) bool { return a.UUID == b.UUID && a.Name == b.Name },
		key:       func(p player.Profile) player.Profile { return p },
		parse:     func(raw json.RawMessage, _ bool) ([]player.Profile, error) { return s.resolvePlayers(raw) },
		parseKeys: s.resolvePlayers,
		put: func(c *conn, p player.Profile) func() {
			c.logf("Add player '%s' to allowlist", p.Name)
			s.host.AllowlistAdd(p)
			return nil
		},
		remove: func(c *conn, p player.Profile) {
			c.logf("Remove player '%s' from allowlist", p.Name)
			s.host.AllowlistRemove(p)
		},
		clear: func(c *conn) {
			c.logf("Clear allowlist")
			s.host.AllowlistClear()
		},
		settle: func(c *conn) {
			c.logf("Kick unlisted players")
			s.host.KickUnlisted()
		},
	}.register(m)
}
