package server

import (
	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/server/management"
	"github.com/golem-mc/golem/internal/server/player"
)

const opsFile = "ops.json"

var configDifficultyNames = map[string]uint8{
	"peaceful": 0,
	"easy":     1,
	"normal":   2,
	"hard":     3,
}

func configDifficulty(name string) uint8 {
	if d, ok := configDifficultyNames[name]; ok {
		return d
	}
	return 1
}

type opEntry struct {
	UUID                string `json:"uuid"`
	Name                string `json:"name"`
	Level               int    `json:"level"`
	BypassesPlayerLimit bool   `json:"bypassesPlayerLimit"`
}

type opsStore struct {
	list *jsonList[opEntry]
}

func newOpsStore(path string) *opsStore {
	return &opsStore{list: newJSONList[opEntry](path)}
}

func (s *opsStore) Level(id uuid.UUID) int {
	for _, entry := range s.list.snapshot() {
		if entry.UUID == id.String() {
			return entry.Level
		}
	}
	return 0
}

func (s *opsStore) listed(id uuid.UUID) bool {
	return indexOfOp(s.list.snapshot(), id) >= 0
}

func (s *opsStore) bypassesPlayerLimit(id uuid.UUID) bool {
	entries := s.list.snapshot()
	i := indexOfOp(entries, id)
	return i >= 0 && entries[i].BypassesPlayerLimit
}

func (s *opsStore) hasList() bool { return s.list.hasFile() }

func (s *opsStore) put(e opEntry) bool {
	changed := false
	s.list.update(func(entries []opEntry) ([]opEntry, bool) {
		id, _ := uuid.Parse(e.UUID)
		if i := indexOfOp(entries, id); i >= 0 {
			changed = entries[i] != e
			entries[i] = e
		} else {
			changed = true
			entries = append(entries, e)
		}
		return entries, changed
	})
	return changed
}

func (s *opsStore) revoke(id uuid.UUID) (opEntry, bool) {
	var removed opEntry
	ok := false
	s.list.update(func(entries []opEntry) ([]opEntry, bool) {
		i := indexOfOp(entries, id)
		if i < 0 {
			return entries, false
		}
		removed, ok = entries[i], true
		return append(entries[:i], entries[i+1:]...), true
	})
	return removed, ok
}

func (s *opsStore) clear() []opEntry {
	var removed []opEntry
	s.list.update(func(entries []opEntry) ([]opEntry, bool) {
		removed = entries
		return nil, len(entries) > 0
	})
	return removed
}

func indexOfOp(entries []opEntry, id uuid.UUID) int {
	for i, entry := range entries {
		if entry.UUID == id.String() {
			return i
		}
	}
	return -1
}

func (e opEntry) operator() management.Operator {
	id, _ := uuid.Parse(e.UUID)
	return management.Operator{Profile: player.Profile{UUID: id, Name: e.Name},
		Level: e.Level, BypassesPlayerLimit: e.BypassesPlayerLimit}
}

func (s *Server) opPut(e opEntry) {
	if s.ops.put(e) {
		s.mgmt.OperatorAdded(e.operator())
	}
}

func (s *Server) deop(id uuid.UUID) bool {
	e, ok := s.ops.revoke(id)
	if ok {
		s.mgmt.OperatorRemoved(e.operator())
	}
	return ok
}

func (s *Server) opsClear() []opEntry {
	removed := s.ops.clear()
	for _, e := range removed {
		s.mgmt.OperatorRemoved(e.operator())
	}
	return removed
}
