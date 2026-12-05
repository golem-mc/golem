package management

import (
	"time"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
)

type OnlinePlayer struct {
	Profile player.Profile
	IP      string
}

type Operator struct {
	Profile             player.Profile
	Level               int
	BypassesPlayerLimit bool
}

type UserBan struct {
	Profile player.Profile
	Reason  string
	Source  string
	Expires time.Time
}

type IPBan struct {
	IP      string
	Reason  string
	Source  string
	Expires time.Time
}

type Host interface {
	OnlinePlayers() []OnlinePlayer
	SaveAll(flush bool) bool
	RequestStop()
	TellAll(text protocol.Text, overlay bool)
	Tell(id uuid.UUID, text protocol.Text, overlay bool)

	LookupProfile(id *uuid.UUID, name string) (player.Profile, bool)

	Allowlist() []player.Profile
	AllowlistAdd(p player.Profile)
	AllowlistRemove(p player.Profile)
	AllowlistClear()
	KickUnlisted()

	Operators() []Operator
	DefaultOpLevel() int
	OpPut(op Operator)
	Deop(p player.Profile)
	OpsClear()

	Bans() []UserBan
	BanPut(b UserBan)
	BanRemove(p player.Profile)
	BansClear()

	IPBans() []IPBan
	IPBanPut(b IPBan)
	IPBanRemove(ip string)
	IPBansClear()

	Kick(id uuid.UUID, reason protocol.Text) bool

	GameRules() []GameRule
	SetGameRule(r GameRule)
	BoolSetting(name string) bool
	SetBoolSetting(name string, v bool) bool
	IntSetting(name string) int
	SetIntSetting(name string, v int) int
	StringSetting(name string) string
	SetStringSetting(name string, v string) string
}
