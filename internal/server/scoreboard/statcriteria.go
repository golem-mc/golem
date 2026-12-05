package scoreboard

import (
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/golem-mc/golem/registry"
)

func statKeys(statType string) []string {
	switch statType {
	case registry.StatMined:
		return slices.Sorted(maps.Keys(registry.BlockIDs))
	case registry.StatKilled, registry.StatKilledBy:
		return registry.EntityTypes
	case registry.StatCustom:
		return registry.CustomStats
	}
	return registry.Items
}

func dotted(location string) string { return strings.ReplaceAll(location, ":", ".") }

func undotted(part string) string {
	namespace, path, ok := strings.Cut(part, ".")
	if !ok {
		return "minecraft:" + part
	}
	if namespace == "" {
		namespace = "minecraft"
	}
	return namespace + ":" + path
}

func StatCriteriaName(statType, key string) string {
	return dotted(statType) + ":" + dotted(key)
}

func lookupStat(name string) (Criteria, bool) {
	typePart, keyPart, ok := strings.Cut(name, ":")
	if !ok {
		return Criteria{}, false
	}
	statType, key := undotted(typePart), undotted(keyPart)
	if _, _, known := registry.StatID(statType, key); !known {
		return Criteria{}, false
	}
	return Criteria{Name: StatCriteriaName(statType, key), StatType: statType, StatKey: key}, true
}

var allNames = sync.OnceValue(func() []string {
	names := make([]string, 0, len(customCriteria)+len(registry.Items)*5)
	for _, c := range customCriteria {
		names = append(names, c.Name)
	}
	for _, statType := range registry.StatTypes {
		for _, key := range statKeys(statType) {
			names = append(names, StatCriteriaName(statType, key))
		}
	}
	return names
})
