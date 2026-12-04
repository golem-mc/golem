package server

import (
	"sync/atomic"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
)

const whitelistFile = "whitelist.json"

type whitelistEntry struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

type whitelistStore struct {
	list    *jsonList[whitelistEntry]
	enabled atomic.Bool
}

func newWhitelistStore(path string, enabled bool) *whitelistStore {
	w := &whitelistStore{list: newJSONList[whitelistEntry](path)}
	w.enabled.Store(enabled)
	return w
}

func (w *whitelistStore) isEnabled() bool { return w.enabled.Load() }

func (w *whitelistStore) setEnabled(enabled bool) { w.enabled.Store(enabled) }

func (w *whitelistStore) contains(id uuid.UUID) bool {
	for _, entry := range w.list.snapshot() {
		if entry.UUID == id.String() {
			return true
		}
	}
	return false
}

func (w *whitelistStore) add(profile player.Profile) bool {
	added := false
	w.list.update(func(entries []whitelistEntry) ([]whitelistEntry, bool) {
		for _, entry := range entries {
			if entry.UUID == profile.UUID.String() {
				return entries, false
			}
		}
		added = true
		return append(entries, whitelistEntry{UUID: profile.UUID.String(), Name: profile.Name}), true
	})
	return added
}

func (w *whitelistStore) remove(id uuid.UUID) bool {
	removed := false
	w.list.update(func(entries []whitelistEntry) ([]whitelistEntry, bool) {
		for i, entry := range entries {
			if entry.UUID == id.String() {
				removed = true
				return append(entries[:i], entries[i+1:]...), true
			}
		}
		return entries, false
	})
	return removed
}

func (w *whitelistStore) clear() []player.Profile {
	removed := w.profiles()
	w.list.update(func(entries []whitelistEntry) ([]whitelistEntry, bool) {
		return nil, len(entries) > 0
	})
	return removed
}

func (w *whitelistStore) profiles() []player.Profile {
	entries := w.list.snapshot()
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

func (w *whitelistStore) reload() { w.list.reload() }

func (s *Server) allowlistAdd(profile player.Profile) {
	if s.whitelist.add(profile) {
		s.mgmt.AllowlistAdded(profile)
	}
}

func (s *Server) allowlistRemove(profile player.Profile) {
	if s.whitelist.remove(profile.UUID) {
		s.mgmt.AllowlistRemoved(profile)
	}
}

func (s *Server) allowlistClear() {
	for _, profile := range s.whitelist.clear() {
		s.mgmt.AllowlistRemoved(profile)
	}
}

func (s *Server) kickUnlisted() {
	if !s.enforceWhitelist.Load() || !s.whitelist.isEnabled() {
		return
	}
	kick := protocol.Text{Translate: "multiplayer.disconnect.not_whitelisted"}
	for _, c := range s.playerClients() {
		if !s.whitelist.contains(c.player.UUID) {
			c.Disconnect(kick)
		}
	}
}
