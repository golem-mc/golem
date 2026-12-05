package world

import (
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/golem-mc/golem/nbt"
)

type CommandStorages struct {
	root  string
	mu    sync.Mutex
	files map[string]*commandStorageFile
}

type commandStorageFile struct {
	contents nbt.Compound
	dirty    bool
}

func NewCommandStorages(root string) *CommandStorages {
	return &CommandStorages{root: root, files: map[string]*commandStorageFile{}}
}

// under the store's lock. fn must neither keep nor modify it.
func (s *CommandStorages) Read(id string, fn func(storage nbt.CompoundTag)) {
	namespace, path, ok := splitID(id)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := s.file(namespace)
	if err != nil {
		slog.Warn("could not read a command storage", "storage", id, "error", err)
		return
	}
	live, had := nbt.Get[nbt.CompoundTag](file.contents, path)
	if !had {
		live = &nbt.OrderedCompound{}
	}
	fn(live)
}

// Modify edits id's live compound under the store's lock. fn reports whether
func (s *CommandStorages) Modify(id string, fn func(live nbt.CompoundTag) (changed bool)) {
	namespace, path, ok := splitID(id)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := s.file(namespace)
	if err != nil {
		slog.Warn("could not read a command storage", "storage", id, "error", err)
		return
	}
	live, had := nbt.Get[nbt.CompoundTag](file.contents, path)
	if !had {
		live = &nbt.OrderedCompound{}
	}
	if !fn(live) {
		return
	}
	if len(live.Entries()) == 0 {
		delete(file.contents, path)
	} else {
		file.contents[path] = live
	}
	file.dirty = true
}

func (s *CommandStorages) Set(id string, data nbt.CompoundTag) {
	namespace, path, ok := splitID(id)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := s.file(namespace)
	if err != nil {
		slog.Warn("could not read a command storage", "storage", id, "error", err)
		return
	}
	live, had := nbt.Get[nbt.CompoundTag](file.contents, path)
	if !had {
		live = &nbt.OrderedCompound{}
	}
	if nbt.Equal(live, data) {
		return
	}
	if len(data.Entries()) == 0 {
		delete(file.contents, path)
	} else {
		file.contents[path] = data
	}
	file.dirty = true
}

func (s *CommandStorages) Save() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for namespace, file := range s.files {
		if !file.dirty {
			continue
		}
		data := nbt.Compound{"contents": file.contents}
		if err := writeSavedData(s.root, commandStoragePath(namespace), data); err != nil {
			slog.Error("could not save a command storage", "namespace", namespace, "error", err)
			continue
		}
		file.dirty = false
	}
}

func commandStoragePath(namespace string) string {
	return fmt.Sprintf("data/%s/command_storage.dat", namespace)
}

func (s *CommandStorages) file(namespace string) (*commandStorageFile, error) {
	if file, ok := s.files[namespace]; ok {
		return file, nil
	}
	file := &commandStorageFile{contents: nbt.Compound{}}
	data, err := readSavedDataTags(s.root, commandStoragePath(namespace), MaxSavedData, true)
	if err != nil && !errors.Is(err, errNoSavedData) {
		return nil, err
	}
	if contents, ok := nbt.Get[nbt.CompoundTag](data, "contents"); ok && contents.Entries() != nil {
		file.contents = contents.Entries()
	}
	s.files[namespace] = file
	return file, nil
}

func splitID(id string) (namespace, path string, ok bool) {
	namespace, path, has := cutID(id)
	if has {
		if !namespaceName(namespace) {
			return "", "", false
		}
		return namespace, path, true
	}
	if !resourceName(id) {
		return "", "", false
	}
	return "minecraft", id, true
}

func cutID(id string) (namespace, path string, has bool) {
	for i := 0; i < len(id); i++ {
		if id[i] == ':' {
			return id[:i], id[i+1:], true
		}
	}
	return "", id, false
}

func resourceName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '.', r == '-', r == '/':
		default:
			return false
		}
	}
	return true
}
