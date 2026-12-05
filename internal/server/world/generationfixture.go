package world

import (
	"log/slog"
	"slices"
	"sync"

	"github.com/golem-mc/golem/nbt"
)

type GenerationFixture struct {
	gen    Generator
	chunks sync.Map
}

type fixtureChunk struct {
	data  []byte
	ticks []posKey
}

func NewGenerationFixture(gen Generator) *GenerationFixture {
	return &GenerationFixture{gen: gen}
}

func (f *GenerationFixture) chunk(pos ChunkPos) (*Chunk, error) {
	build, _ := f.chunks.LoadOrStore(pos, sync.OnceValues(func() (fixtureChunk, error) {
		c := newChunk(pos.X, pos.Z)
		f.gen.Generate(c)
		root, err := encodeChunkNBTWith(c, encodeBlockEntities(c.blockEntities()), chunkTicks{})
		if err != nil {
			return fixtureChunk{}, err
		}
		data, err := nbt.Encode("", root)
		return fixtureChunk{data: data, ticks: c.pendingGenerated}, err
	}))
	generated, err := build.(func() (fixtureChunk, error))()
	if err != nil {
		return nil, err
	}
	tag, err := decodeRoot(generated.data)
	if err != nil {
		return nil, err
	}
	c, err := decodeChunkNBT(tag)
	if err != nil {
		return nil, err
	}
	c.dataVersion = 0
	c.pendingGenerated = slices.Clone(generated.ticks)
	return c, nil
}

func (w *World) GenerateFrom(f *GenerationFixture) { w.fixture = f }

func (w *World) fromFixture(pos ChunkPos) *Chunk {
	if w.fixture == nil {
		return nil
	}
	c, err := w.fixture.chunk(pos)
	if err != nil {
		slog.Warn("could not copy a fixture chunk, generating instead", "x", pos.X, "z", pos.Z, "error", err)
	}
	return c
}
