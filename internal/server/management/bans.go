package management

import (
	"encoding/json"
	"fmt"
	"net"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
)

const banSource = "Management server"

type userBanOut struct {
	Player  playerOut `json:"player"`
	Reason  string    `json:"reason,omitempty"`
	Source  string    `json:"source"`
	Expires string    `json:"expires,omitempty"`
}

type ipBanOut struct {
	IP      string `json:"ip"`
	Reason  string `json:"reason,omitempty"`
	Source  string `json:"source"`
	Expires string `json:"expires,omitempty"`
}

func instantText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func userBanOutOf(b UserBan) userBanOut {
	return userBanOut{playerOut{b.Profile.UUID, b.Profile.Name}, b.Reason, b.Source, instantText(b.Expires)}
}

func ipBanOutOf(b IPBan) ipBanOut {
	return ipBanOut{b.IP, b.Reason, b.Source, instantText(b.Expires)}
}

type banFields struct {
	Reason  string
	Source  string
	Expires time.Time
}

func decodeBanFields(obj map[string]json.RawMessage) (banFields, error) {
	f := banFields{Source: banSource}
	if v, ok := field(obj, "expires"); ok {
		var str string
		if json.Unmarshal(v, &str) != nil {
			return f, codecError("Not a string: " + compactJSON(v))
		}
		t, err := time.Parse(time.RFC3339, str)
		if err != nil {
			return f, codecError(fmt.Sprintf("Text '%s' could not be parsed", str))
		}
		f.Expires = t
	}
	for _, k := range []string{"source", "reason"} {
		v, ok := field(obj, k)
		if !ok {
			continue
		}
		var str string
		if json.Unmarshal(v, &str) != nil {
			return f, codecError("Not a string: " + compactJSON(v))
		}
		if k == "source" {
			f.Source = str
		} else {
			f.Reason = str
		}
	}
	return f, nil
}

func required(obj map[string]json.RawMessage, raw json.RawMessage, k string) (json.RawMessage, error) {
	v, ok := field(obj, k)
	if !ok {
		return nil, codecError(fmt.Sprintf("No key %s in MapLike[%s]", k, compactJSON(raw)))
	}
	return v, nil
}

type userBanIn struct {
	Player playerIn
	banFields
}

func decodeUserBan(raw json.RawMessage) (userBanIn, error) {
	var b userBanIn
	obj, err := jsonObject(raw)
	if err != nil {
		return b, err
	}
	if b.banFields, err = decodeBanFields(obj); err != nil {
		return b, err
	}
	v, err := required(obj, raw, "player")
	if err != nil {
		return b, err
	}
	b.Player, err = decodePlayer(v)
	return b, err
}

type ipBanIn struct {
	Player *playerIn
	IP     string
	banFields
}

func decodeIPBan(withIP bool) func(json.RawMessage) (ipBanIn, error) {
	return func(raw json.RawMessage) (ipBanIn, error) {
		var b ipBanIn
		obj, err := jsonObject(raw)
		if err != nil {
			return b, err
		}
		if b.banFields, err = decodeBanFields(obj); err != nil {
			return b, err
		}
		if withIP {
			v, err := required(obj, raw, "ip")
			if err != nil {
				return b, err
			}
			b.IP, err = decodeString(v)
			return b, err
		}
		if v, ok := field(obj, "ip"); ok {
			if b.IP, err = decodeString(v); err != nil {
				return b, err
			}
		}
		if v, ok := field(obj, "player"); ok {
			p, err := decodePlayer(v)
			if err != nil {
				return b, err
			}
			b.Player = &p
		}
		return b, nil
	}
}

func validIP(ip string) bool { return net.ParseIP(ip) != nil }

func (s *Server) banMethods(m map[string]method) {
	listService[UserBan, player.Profile, userBanOut]{
		name: "minecraft:bans",
		list: func() []UserBan { return s.host.Bans() },
		out:  userBanOutOf,
		same: func(a, b UserBan) bool {
			return a.Profile.UUID == b.Profile.UUID && a.Profile.Name == b.Profile.Name && a.Reason == b.Reason && a.Source == b.Source && a.Expires.Equal(b.Expires)
		},
		key:       func(b UserBan) player.Profile { return b.Profile },
		parse:     s.resolveBans,
		parseKeys: s.resolvePlayers,
		put: func(c *conn, b UserBan) func() {
			reason := b.Reason
			if reason == "" {
				reason = "Banned by an operator."
			}
			c.logf("Add player '%s' to banlist. Reason: '%s'", b.Profile.Name, reason)
			s.host.BanPut(b)
			s.host.Kick(b.Profile.UUID, protocol.Text{Translate: "multiplayer.disconnect.banned"})
			return nil
		},
		remove: func(c *conn, p player.Profile) {
			c.logf("Remove player '%s' from banlist", p.Name)
			s.host.BanRemove(p)
		},
		clear: func(*conn) { s.host.BansClear() },
	}.register(m)
	listService[IPBan, string, ipBanOut]{
		name: "minecraft:ip_bans",
		list: func() []IPBan { return s.host.IPBans() },
		out:  ipBanOutOf,
		same: func(a, b IPBan) bool {
			return a.IP == b.IP && a.Reason == b.Reason && a.Source == b.Source && a.Expires.Equal(b.Expires)
		},
		parse: s.resolveIPBans,
		parseKeys: func(raw json.RawMessage) ([]string, error) {
			ips, err := decodeList(raw, decodeString)
			if err != nil {
				return nil, errInvalidParams(err.Error())
			}
			return ips, nil
		},
		key: func(b IPBan) string { return b.IP },
		put: func(c *conn, b IPBan) func() {
			c.logf("Add ip '%s' to ban list", b.IP)
			s.host.IPBanPut(b)
			var at []OnlinePlayer
			for _, o := range s.host.OnlinePlayers() {
				if o.IP == b.IP {
					at = append(at, o)
				}
			}
			return func() {
				for _, o := range at {
					s.host.Kick(o.Profile.UUID, protocol.Text{Translate: "multiplayer.disconnect.ip_banned"})
				}
			}
		},
		remove: func(c *conn, ip string) {
			c.logf("Remove ip '%s' from ban list", ip)
			s.host.IPBanRemove(ip)
		},
		clear: func(c *conn) {
			c.logf("Clear ip ban list")
			s.host.IPBansClear()
		},
	}.register(m)
}

func (s *Server) resolveBans(raw json.RawMessage, _ bool) ([]UserBan, error) {
	return resolveList(raw, decodeUserBan, func(b userBanIn) (UserBan, bool) {
		profile, ok := s.lookup(b.Player)
		return UserBan{profile, b.Reason, b.Source, b.Expires}, ok
	})
}

func (s *Server) resolveIPBans(raw json.RawMessage, set bool) ([]IPBan, error) {
	return resolveList(raw, decodeIPBan(set), func(b ipBanIn) (IPBan, bool) {
		ip := b.IP
		if !validIP(ip) {
			if set || b.Player == nil {
				return IPBan{}, false
			}
			o, ok := s.find(*b.Player)
			if !ok {
				return IPBan{}, false
			}
			ip = o.IP
		}
		return IPBan{ip, b.Reason, b.Source, b.Expires}, true
	})
}

type kickIn struct {
	Player  playerIn
	Message *messageIn
}

func decodeKick(raw json.RawMessage) (kickIn, error) {
	var k kickIn
	obj, err := jsonObject(raw)
	if err != nil {
		return k, err
	}
	if v, ok := field(obj, "message"); ok {
		m, err := decodeMessage(v)
		if err != nil {
			return k, err
		}
		k.Message = &m
	}
	v, err := required(obj, raw, "player")
	if err != nil {
		return k, err
	}
	k.Player, err = decodePlayer(v)
	return k, err
}

func (s *Server) kick(c *conn, p json.RawMessage) (any, error) {
	in, err := decodeList(p, decodeKick)
	if err != nil {
		return nil, errInvalidParams(err.Error())
	}
	kicked := []playerIn{}
	for _, k := range in {
		o, ok := s.find(k.Player)
		if !ok {
			continue
		}
		c.logf("Remove player '%s'", o.Profile.Name)
		text := protocol.Text{Translate: "multiplayer.disconnect.kicked"}
		if k.Message != nil {
			if t, ok := k.Message.text(); ok {
				text = t
			}
		}
		s.host.Kick(o.Profile.UUID, text)
		kicked = append(kicked, k.Player)
	}
	return kicked, nil
}
