package world

import (
	"log/slog"
	"slices"
	"sync"
)

type TemplateFiles interface {
	ReadTemplate(id string) (data []byte, ok bool, err error)
	ListTemplates() []string
	WriteTemplate(id string, data []byte) error
}

type TemplateStore struct {
	files       TemplateFiles
	dataVersion int32
	mu          sync.Mutex
	m           map[string]*Template
}

func NewTemplateStore(files TemplateFiles, dataVersion int32) *TemplateStore {
	return &TemplateStore{files: files, dataVersion: dataVersion, m: map[string]*Template{}}
}

func (s *TemplateStore) Get(id string) (*Template, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.m[id]; ok {
		return t, true
	}
	data, ok, err := s.files.ReadTemplate(id)
	if err == nil && ok {
		var t *Template
		t, err = ParseTemplate(data)
		if err == nil {
			s.m[id] = t
			return t, true
		}
		slog.Warn("Couldn't load structure " + id + ": " + err.Error())
	}
	t, ok := builtinTemplate(id)
	if !ok {
		return nil, false
	}
	s.m[id] = t
	return t, true
}

func (s *TemplateStore) List(builtin map[string]bool) []string {
	seen := map[string]bool{}
	for _, id := range s.files.ListTemplates() {
		seen[id] = true
	}
	for id := range builtin {
		seen[id] = true
	}
	s.mu.Lock()
	for id := range s.m {
		seen[id] = true
	}
	s.mu.Unlock()
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func (s *TemplateStore) Put(id string, t *Template) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[id] = t
}

func (s *TemplateStore) Remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, id)
}

func (s *TemplateStore) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.m)
}

func (s *TemplateStore) Save(id string) bool {
	s.mu.Lock()
	t, ok := s.m[id]
	s.mu.Unlock()
	if !ok {
		return false
	}
	data, err := t.Encode(s.dataVersion)
	if err == nil {
		err = s.files.WriteTemplate(id, data)
	}
	if err != nil {
		slog.Warn("Couldn't save structure " + id + ": " + err.Error())
		return false
	}
	return true
}
