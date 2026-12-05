package datapack

import "github.com/golem-mc/golem/registry"

type ResourceDecoder struct {
	tags   *registry.TagLookup
	layers *registry.PackLayers
}

func NewResourceDecoder(layers *registry.PackLayers) ResourceDecoder {
	return ResourceDecoder{tags: layers.TagLookup(), layers: layers}
}

func liveResourceDecoder() ResourceDecoder {
	return NewResourceDecoder(nil)
}
