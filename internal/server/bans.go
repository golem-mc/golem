package server

import (
	"slices"
	"strings"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/management"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/google/uuid"
)

const (
	bannedPlayersFile = "banned-players.json"
	bannedIPsFile     = "banned-ips.json"
)

type banEntry struct {
	UUID    string `json:"uuid"`
	Name    string `json:"name"`
	Created string `json:"created"`
	Source  string `json:"source"`
	Expires string `json:"expires"`
	Reason  string `json:"reason,omitempty"`
}

type ipBanEntry struct {
	IP      string `json:"ip"`
	Created string `json:"created"`
	Source  string `json:"source"`
	Expires string `json:"expires"`
	Reason  string `json:"reason,omitempty"`
}

type banStore struct {
	players *jsonList[banEntry]
	ips     *jsonList[ipBanEntry]
}

func newBanStore(playersPath, ipsPath string) *banStore {
	return &banStore{
		players: newJSONList[banEntry](playersPath),
		ips:     newJSONList[ipBanEntry](ipsPath),
	}
}

func banReasonMessage(reason string) protocol.Text {
	if reason == "" {
		return protocol.Text{Translate: "multiplayer.disconnect.banned.reason.default"}
	}
	return protocol.Text{Text: reason}
}

func banExpired(expires string) bool {
	if expires == "" || expires == listExpiresNever {
		return false
	}
	t, err := time.Parse(listTimeLayout, expires)
	return err == nil && t.Before(time.Now())
}

const banDateLayout = "2006-01-02 at 15:04:05 MST"

func banExpiry(expires string) (string, bool) {
	if expires == "" || expires == listExpiresNever {
		return "", false
	}
	t, err := time.Parse(listTimeLayout, expires)
	if err != nil {
		return "", false
	}
	return t.In(time.Local).Format(banDateLayout), true
}

type banEntryLike interface {
	banEntry | ipBanEntry
	expiresAt() string
}

func (e banEntry) expiresAt() string   { return e.Expires }
func (e ipBanEntry) expiresAt() string { return e.Expires }

func liveBans[T banEntryLike](entries []T) ([]T, bool) {
	kept := make([]T, 0, len(entries))
	for _, entry := range entries {
		if !banExpired(entry.expiresAt()) {
			kept = append(kept, entry)
		}
	}
	return kept, len(kept) != len(entries)
}

func (b *banStore) bannedPlayer(id uuid.UUID) (banEntry, bool) {
	entries, _ := liveBans(b.players.snapshot())
	for _, entry := range entries {
		if entry.UUID == id.String() {
			return entry, true
		}
	}
	return banEntry{}, false
}

func (b *banStore) bannedProfile(profile player.Profile) (banEntry, bool) {
	if entry, ok := b.bannedPlayer(profile.UUID); ok {
		return entry, true
	}
	var found banEntry
	ok := false
	b.players.update(func(entries []banEntry) ([]banEntry, bool) {
		entries, pruned := liveBans(entries)
		for i, entry := range entries {
			if entry.UUID == "" && strings.EqualFold(entry.Name, profile.Name) {
				entries[i].UUID = profile.UUID.String()
				entries[i].Name = profile.Name
				found, ok = entries[i], true
				return entries, true
			}
		}
		return entries, pruned
	})
	return found, ok
}

func sameBanned(a, b banEntry) bool {
	if a.UUID != "" || b.UUID != "" {
		return a.UUID == b.UUID
	}
	return strings.EqualFold(a.Name, b.Name)
}

func (b *banStore) removeName(name string) bool {
	removed := false
	b.players.update(func(entries []banEntry) ([]banEntry, bool) {
		entries, pruned := liveBans(entries)
		for i, entry := range entries {
			if entry.UUID == "" && strings.EqualFold(entry.Name, name) {
				removed = true
				return append(entries[:i], entries[i+1:]...), true
			}
		}
		return entries, pruned
	})
	return removed
}

func (b *banStore) putPlayer(e banEntry) bool {
	return putBan(b.players, e, func(o banEntry) bool { return sameBanned(o, e) },
		func(o banEntry) bool { o.Created = e.Created; return o == e })
}

func (b *banStore) clearPlayers() []banEntry { return clearBans(b.players) }

func putBan[T banEntryLike](l *jsonList[T], e T, same, equal func(T) bool) bool {
	changed := false
	l.update(func(entries []T) ([]T, bool) {
		entries, pruned := liveBans(entries)
		if i := slices.IndexFunc(entries, same); i >= 0 {
			if equal(entries[i]) {
				return entries, pruned
			}
			changed = true
			entries[i] = e
		} else {
			changed = true
			entries = append(entries, e)
		}
		return entries, changed || pruned
	})
	return changed
}

func clearBans[T banEntryLike](l *jsonList[T]) []T {
	var removed []T
	l.update(func(entries []T) ([]T, bool) {
		removed, _ = liveBans(entries)
		return nil, len(entries) > 0
	})
	return removed
}

func (b *banStore) removePlayer(id uuid.UUID) bool {
	removed := false
	b.players.update(func(entries []banEntry) ([]banEntry, bool) {
		entries, pruned := liveBans(entries)
		for i, entry := range entries {
			if entry.UUID == id.String() {
				removed = true
				return append(entries[:i], entries[i+1:]...), true
			}
		}
		return entries, pruned
	})
	return removed
}

func (b *banStore) playerProfiles() []player.Profile {
	entries, _ := liveBans(b.players.snapshot())
	profiles := make([]player.Profile, 0, len(entries))
	for _, entry := range entries {
		id, err := uuid.Parse(entry.UUID)
		if err != nil {
			continue
		}
		profiles = append(profiles, player.Profile{UUID: id, Name: entry.Name})
	}
	return profiles
}

func (b *banStore) playerEntries() []banEntry {
	entries, _ := liveBans(b.players.snapshot())
	return entries
}

func (b *banStore) bannedIP(ip string) (ipBanEntry, bool) {
	entries, _ := liveBans(b.ips.snapshot())
	for _, entry := range entries {
		if entry.IP == ip {
			return entry, true
		}
	}
	return ipBanEntry{}, false
}

func (b *banStore) putIP(e ipBanEntry) bool {
	return putBan(b.ips, e, func(o ipBanEntry) bool { return o.IP == e.IP },
		func(o ipBanEntry) bool { o.Created = e.Created; return o == e })
}

func (b *banStore) clearIPs() []ipBanEntry { return clearBans(b.ips) }

func (b *banStore) removeIP(ip string) bool {
	removed := false
	b.ips.update(func(entries []ipBanEntry) ([]ipBanEntry, bool) {
		entries, pruned := liveBans(entries)
		for i, entry := range entries {
			if entry.IP == ip {
				removed = true
				return append(entries[:i], entries[i+1:]...), true
			}
		}
		return entries, pruned
	})
	return removed
}

func (b *banStore) ipAddresses() []string {
	entries, _ := liveBans(b.ips.snapshot())
	addresses := make([]string, 0, len(entries))
	for _, entry := range entries {
		addresses = append(addresses, entry.IP)
	}
	return addresses
}

func (b *banStore) ipEntries() []ipBanEntry {
	entries, _ := liveBans(b.ips.snapshot())
	return entries
}

func banExpiryTime(expires string) time.Time {
	t, err := time.Parse(listTimeLayout, expires)
	if err != nil {
		return time.Time{}
	}
	return t
}

func banExpiryString(t time.Time) string {
	if t.IsZero() {
		return listExpiresNever
	}
	return t.In(time.Local).Format(listTimeLayout)
}

func (e banEntry) userBan() management.UserBan {
	id, _ := uuid.Parse(e.UUID)
	return management.UserBan{Profile: player.Profile{UUID: id, Name: e.Name},
		Reason: e.Reason, Source: e.Source, Expires: banExpiryTime(e.Expires)}
}

func (e ipBanEntry) ipBan() management.IPBan {
	return management.IPBan{IP: e.IP, Reason: e.Reason, Source: e.Source, Expires: banExpiryTime(e.Expires)}
}

func newBanEntry(profile player.Profile, source, reason string) banEntry {
	return banEntry{UUID: profile.UUID.String(), Name: profile.Name, Created: listTime(),
		Source: source, Expires: listExpiresNever, Reason: reason}
}

func (s *Server) banPut(e banEntry) {
	if s.bans.putPlayer(e) {
		s.mgmt.PlayerBanned(e.userBan())
	}
}

func (s *Server) banRemove(profile player.Profile) bool {
	ok := s.bans.removePlayer(profile.UUID)
	if ok {
		s.mgmt.PlayerUnbanned(profile)
	}
	return ok
}

func (s *Server) bansClear() {
	for _, e := range s.bans.clearPlayers() {
		s.mgmt.PlayerUnbanned(e.userBan().Profile)
	}
}

func (s *Server) ipBanPut(e ipBanEntry) {
	if s.bans.putIP(e) {
		s.mgmt.IPBanned(e.ipBan())
	}
}

func (s *Server) ipBanRemove(ip string) bool {
	ok := s.bans.removeIP(ip)
	if ok {
		s.mgmt.IPUnbanned(ip)
	}
	return ok
}

func (s *Server) ipBansClear() {
	for _, e := range s.bans.clearIPs() {
		s.mgmt.IPUnbanned(e.IP)
	}
}
