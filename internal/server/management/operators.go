package management

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/golem-mc/golem/internal/server/player"
)

type operatorIn struct {
	Player playerIn
	Level  *int
	Bypass *bool
}

type operatorOut struct {
	Player playerOut `json:"player"`
	Level  int       `json:"permissionLevel"`
	Bypass bool      `json:"bypassesPlayerLimit"`
}

func operatorOutOf(op Operator) operatorOut {
	return operatorOut{playerOut{op.Profile.UUID, op.Profile.Name}, op.Level, op.BypassesPlayerLimit}
}

func decodeOperator(raw json.RawMessage) (operatorIn, error) {
	var op operatorIn
	obj, err := jsonObject(raw)
	if err != nil {
		return op, err
	}
	if v, ok := field(obj, "bypassesPlayerLimit"); ok {
		var b bool
		if json.Unmarshal(v, &b) != nil {
			return op, codecError("Not a boolean: " + compactJSON(v))
		}
		op.Bypass = &b
	}
	if v, ok := field(obj, "permissionLevel"); ok {
		var f float64
		if json.Unmarshal(v, &f) != nil {
			return op, codecError("Not a number: " + compactJSON(v))
		}
		level := min(max(int(f), 0), 4)
		op.Level = &level
	}
	v, ok := field(obj, "player")
	if !ok {
		return op, codecError(fmt.Sprintf("No key player in MapLike[%s]", compactJSON(raw)))
	}
	op.Player, err = decodePlayer(v)
	return op, err
}

func (s *Server) operatorMethods(m map[string]method) {
	listService[Operator, player.Profile, operatorOut]{
		name: "minecraft:operators",
		list: func() []Operator { return s.host.Operators() },
		out:  operatorOutOf,
		same: func(a, b Operator) bool {
			return a.Profile.UUID == b.Profile.UUID && a.Profile.Name == b.Profile.Name && a.Level == b.Level && a.BypassesPlayerLimit == b.BypassesPlayerLimit
		},
		key:       func(op Operator) player.Profile { return op.Profile },
		parse:     s.resolveOperators,
		parseKeys: s.resolvePlayers,
		put: func(c *conn, op Operator) func() {
			c.logf("Op '%s'", op.Profile.Name)
			s.host.OpPut(op)
			return nil
		},
		remove: func(c *conn, p player.Profile) {
			c.logf("Deop '%s'", p.Name)
			s.host.Deop(p)
		},
		clear: func(c *conn) {
			c.logf("Clear operator list")
			s.host.OpsClear()
		},
	}.register(m)
}

func (s *Server) resolveOperators(raw json.RawMessage, set bool) ([]Operator, error) {
	current := s.host.Operators()
	return resolveList(raw, decodeOperator, func(o operatorIn) (Operator, bool) {
		profile, ok := s.lookup(o.Player)
		if !ok {
			return Operator{}, false
		}
		op := Operator{Profile: profile, Level: s.host.DefaultOpLevel()}
		if o.Level != nil {
			op.Level = *o.Level
		}
		if o.Bypass != nil {
			op.BypassesPlayerLimit = *o.Bypass
		} else if i := slices.IndexFunc(current, func(c Operator) bool { return c.Profile.UUID == profile.UUID }); !set && i >= 0 {
			op.BypassesPlayerLimit = current[i].BypassesPlayerLimit
		}
		return op, true
	})
}
