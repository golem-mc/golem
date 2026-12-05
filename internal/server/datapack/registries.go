package datapack

import (
	"path/filepath"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

func LoadRegistryEntries(packs []string, dir string, skip func(file string, err error)) (map[string]nbt.Tag, error) {
	raw, err := LoadResources(packs, dir, skip)
	if err != nil {
		return nil, err
	}
	toTag := JSONTag
	if dir == "worldgen/biome" {
		toTag = biomeRegistryTag
	}
	out := make(map[string]nbt.Tag, len(raw))
	for id, data := range raw {
		tag, err := toTag(data)
		if err != nil {
			skip(id, err)
			continue
		}
		out[id] = tag
	}
	return out, nil
}

func biomeRegistryTag(data []byte) (nbt.Tag, error) {
	v, err := decodeJSONValue(data)
	if err != nil {
		return nil, err
	}
	biome, _ := v.(map[string]any)
	if biome["attributes"] == nil {
		delete(biome, "attributes")
	}
	attrs, _ := biome["attributes"].(map[string]any)
	for _, entry := range attrs {
		normalizeBiomeAttribute(entry)
	}
	return protocol.JSONValueTag(v)
}

func UnloadedWorldgen(packs []string) ([]string, error) {
	ignore := func(string, error) {}
	var out []string
	for _, pack := range packs {
		found := false
		ids, err := LoadResources([]string{pack}, "worldgen", ignore)
		if err != nil {
			return nil, err
		}
		for id := range ids {
			if !loadedWorldgen(id[strings.IndexByte(id, ':')+1:]) {
				found = true
			}
		}
		if found {
			out = append(out, filepath.Base(pack))
		}
	}
	return out, nil
}

func loadedWorldgen(path string) bool {
	for _, dir := range []string{"biome/", "structure/", "structure_set/", "template_pool/", "processor_list/"} {
		if strings.HasPrefix(path, dir) {
			return true
		}
	}
	return false
}
