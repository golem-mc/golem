package world

import (
	"bytes"
	"os"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const (
	DimensionName = "minecraft:overworld"
	DimensionType = "minecraft:overworld"

	NetherName = "minecraft:the_nether"
	NetherType = "minecraft:the_nether"

	EndName = "minecraft:the_end"
	EndType = "minecraft:the_end"
)

type dimensionShape struct {
	ceiling                bool
	minY                   int32
	height                 int32
	logicalHeight          int32
	skyLight               bool
	fixedTime              bool
	typ                    string
	defaultClock           string
	dragonFight            bool
	ambientLight           float32
	monsterBlockLightLimit int
	monsterLightMin        int
	monsterLightMax        int
	coordinateScale        float64
	infiniburn             registry.BlockTagID
}

var dimensionShapes = map[string]dimensionShape{
	DimensionName: {minY: worldMinY, height: worldHeight, logicalHeight: worldHeight, skyLight: true, typ: DimensionType, coordinateScale: 1, infiniburn: registry.TagIDInfiniburnOverworld, defaultClock: OverworldClock, monsterLightMin: 0, monsterLightMax: 7},
	NetherName:    {minY: 0, height: 256, logicalHeight: 128, skyLight: false, ceiling: true, fixedTime: true, typ: NetherType, coordinateScale: 8, infiniburn: registry.TagIDInfiniburnNether, ambientLight: 0.1, monsterBlockLightLimit: 15, monsterLightMin: 7, monsterLightMax: 7},
	EndName:       {minY: 0, height: 256, logicalHeight: 256, skyLight: true, fixedTime: true, typ: EndType, coordinateScale: 1, infiniburn: registry.TagIDInfiniburnEnd, defaultClock: TheEndClock, dragonFight: true, monsterLightMin: 15, monsterLightMax: 15},
}

func NewDimensionWorld(dir string, nether bool, gen Generator) *World {
	name := EndName
	if nether {
		name = NetherName
	}
	w, _ := newWorld(dir, gen, name, dimensionShapes[name], false)
	return w
}

func (w *World) firstSection() int {
	return int((w.dim.minY - worldMinY) / sectionSize)
}

func (w *World) Name() string {
	return w.dimName
}

func (w *World) DimensionTypeName() string { return w.dim.typ }

func (w *World) CoordinateScale() float64 { return w.dim.coordinateScale }

func (w *World) DefaultClock() (string, bool) {
	return w.dim.defaultClock, w.dim.defaultClock != ""
}

func (w *World) HasCeiling() bool { return w.dim.ceiling }

func (w *World) HasEnderDragonFight() bool { return w.dim.dragonFight }

func (w *World) CanHaveWeather() bool {
	return w.dim.skyLight && !w.dim.ceiling && w.dimName != EndName
}

func (w *World) MinY() int32 {
	return w.dim.minY
}

func (w *World) MaxY() int32 {
	return w.dim.minY + w.dim.height
}

func (w *World) Height() int32 {
	return w.dim.height
}

func (w *World) LogicalHeight() int32 {
	return w.dim.logicalHeight
}

func (w *World) wireSections() int {
	return int(w.dim.height / sectionSize)
}

func (c *Chunk) encodeChunkSections(from, count int) []byte {
	b := scratchBuffer()
	defer scratchBuffers.Put(b)
	for i := from; i < from+count; i++ {
		c.sections[i].encode(b)
	}
	return bytes.Clone(b.Bytes())
}

func (w *World) encodeChunkWired(c *Chunk) []byte {
	return c.encodeChunkSections(w.firstSection(), w.wireSections())
}

func (w *World) encodeChunk(c *Chunk) {
	c.encoded = w.encodeChunkWired(c)
	c.heightmaps = w.encodeHeightmaps(c)
}

func (c *Chunk) encodeLightSpan(offset, sections int, skyLight bool, f lightFilter, pos *ChunkPos) []byte {
	var m lightMasks
	sky, block := c.skyLight[offset:offset+sections], c.blockLight[offset:offset+sections]
	for i := range sections {
		if skyLight && sky[i] != nil {
			m.sky |= 1 << i
		} else {
			m.emptySky |= 1 << i
		}
		if block[i] != nil {
			m.block |= 1 << i
		} else {
			m.emptyBlock |= 1 << i
		}
	}
	return m.filter(f).encode(sky, block, pos)
}

func (w *World) lightWired(c *Chunk) []byte {
	if w.dim.minY == worldMinY && w.dim.height == worldHeight {
		return c.lightForm()
	}
	return c.encodeLightSpan(w.firstSection(), w.wireSections()+2, w.dim.skyLight, allLight, nil)
}

func (w *World) chunkLightWired(c *Chunk) []byte {
	if w.dim.minY == worldMinY && w.dim.height == worldHeight {
		return c.chunkLightForm()
	}
	return w.lightWired(c)
}

func (w *World) UpdateLightPacket(pos ChunkPos, sky, block uint32) []byte {
	if sky|block == 0 {
		return nil
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	loaded, ok := w.chunks[pos]
	if !ok {
		return nil
	}
	c := loaded.chunk
	f := lightFilter{uint64(sky), uint64(block)}
	if w.dim.minY == worldMinY && w.dim.height == worldHeight {
		return c.encodeLightForm(lightSections, f, &pos)
	}
	offset, sections := w.firstSection(), w.wireSections()+2
	span := uint64(1)<<sections - 1
	f = lightFilter{f.sky >> offset & span, f.block >> offset & span}
	if f.sky|f.block == 0 {
		return nil
	}
	return c.encodeLightSpan(offset, sections, w.dim.skyLight, f, &pos)
}

func (w *World) clipChunkNBT(root nbt.Compound) nbt.Compound {
	if w.dim.minY == worldMinY && w.dim.height == worldHeight {
		return root
	}
	if sections, ok := nbt.Get[nbt.List](root, "sections"); ok {
		firstY := w.dim.minY / sectionSize
		lastY := firstY + int32(w.wireSections())
		kept := make([]nbt.Tag, 0, len(sections.Items))
		for _, item := range sections.Items {
			sec, ok := nbt.CompoundView(item)
			if !ok {
				kept = append(kept, item)
				continue
			}
			y, _ := nbt.ByteField(sec, "Y")
			if int32(y) < firstY || int32(y) >= lastY {
				continue
			}
			kept = append(kept, item)
		}
		sections.Items = kept
		root["sections"] = sections
	}
	root["yPos"] = nbt.Int(w.dim.minY / sectionSize)
	return root
}

func (w *World) VoidY() int32 {
	return w.dim.minY - 64
}

func (w *World) FastLava() bool {
	return w.environmentGlobal(envFastLava) != 0
}

func (w *World) WaterEvaporates(x, y, z int32) bool {
	l := w.tickEnvLayers(envWaterEvaporates)
	biome := ""
	if l.hasBiome {
		biome = w.NoiseBiome(x, y, z).Name()
	}
	return w.envValue(l, biome) != 0
}

func (w *World) RespawnAnchorWorks(x, y, z int32) bool {
	layers := w.tickEnvLayers(envRespawnAnchorWorks)
	biome := ""
	if layers.hasBiome {
		biome = w.NoiseBiome(x, y, z).Name()
	}
	return w.envValue(layers, biome) != 0
}

func (w *World) CanStartRaid(x, y, z int32) bool {
	return w.environmentAtBlock(envCanStartRaid, x, y, z) != 0
}

func (w *World) MonsterSpawnLight() (blockLimit, lightMin, lightMax int) {
	return w.dim.monsterBlockLightLimit, w.dim.monsterLightMin, w.dim.monsterLightMax
}

func (w *World) HasChunk(pos ChunkPos) bool {
	w.mu.RLock()
	_, loaded := w.chunks[pos]
	w.mu.RUnlock()
	if loaded {
		return true
	}
	rx, rz := regionCoords(pos)
	if _, err := os.Stat(regionFilePath(w.storage, rx, rz)); err != nil {
		return false
	}
	rf, err := w.region(rx, rz)
	if err != nil {
		return false
	}
	defer w.releaseRegion(rf)
	data, err := rf.readChunk(pos)
	return err == nil && data != nil
}
