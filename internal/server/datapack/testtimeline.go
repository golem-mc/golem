package datapack

import (
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func decodeTestTimeline(tag nbt.Tag) (registry.EnvTimeline, error) {
	return registry.DecodeEnvTimeline(tag)
}
