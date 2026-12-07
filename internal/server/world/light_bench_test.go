package world

import (
	"strconv"
	"testing"

	"github.com/golem-mc/golem/registry"
)

func BenchmarkFarmRawLight(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	pos := ChunkPos{0, 0}
	_, _ = w.Acquire(pos)
	defer w.Release(pos)
	w.FlushLighting()

	b.ReportAllocs()
	for b.Loop() {
		_ = w.MaxLocalRawLightAt(8, GroundLevel+1, 8)
	}
}

func BenchmarkUpdateLightSections(b *testing.B) {
	for _, sections := range []int{1, 8, 24} {
		b.Run(strconv.Itoa(sections)+"Sections", func(b *testing.B) {
			w := newTestWorld(b, NewFlatGenerator())
			pos := ChunkPos{X: -1, Z: 2}
			c, _ := w.Acquire(pos)
			defer w.Release(pos)
			w.FlushLighting()

			w.mu.Lock()
			for i := range sections {
				c.blockLight[i] = &fullSection
			}
			w.mu.Unlock()
			mask := uint32(1)<<sections - 1
			if len(w.UpdateLightPacket(pos, 0, mask)) == 0 {
				b.Fatal("no light packet")
			}

			b.ReportAllocs()
			for b.Loop() {
				_ = w.UpdateLightPacket(pos, 0, mask)
			}
		})
	}
}

func BenchmarkHighSkySourceScan(b *testing.B) {
	w := newTestWorld(b, NewFlatGenerator())
	pos := ChunkPos{0, 0}
	c, _ := w.Acquire(pos)
	defer w.Release(pos)
	w.FlushLighting()
	if !w.SetBlock(8, 272, 8, torchState) {
		b.Fatal("could not place torch")
	}

	ctx := lightCtx{alone: c}
	var dq, iq lightQueue
	b.ReportAllocs()
	for b.Loop() {
		ctx.updateSkySources(8, 272, 8, &dq, &iq)
	}
	if len(dq.entries) != 0 || len(iq.entries) != 0 {
		b.Fatalf("queued %d decreases and %d increases", len(dq.entries), len(iq.entries))
	}
}

func BenchmarkRepeatRelight(b *testing.B) {
	for _, writes := range []int{4, 520} {
		b.Run(strconv.Itoa(writes)+"Writes", func(b *testing.B) {
			w, err := NewWorld(b.TempDir(), NewFlatGenerator())
			if err != nil {
				b.Fatal(err)
			}
			defer w.Close()
			for x := int32(-1); x <= 1; x++ {
				for z := int32(-1); z <= 1; z++ {
					w.Acquire(ChunkPos{X: x, Z: z})
				}
			}
			w.FlushLighting()

			const y = GroundLevel + 1
			b.ReportAllocs()
			for b.Loop() {
				for range writes / 4 {
					w.SetBlock(8, y, 8, torchState)
					w.SetBlock(9, y, 8, torchState)
					w.SetBlock(8, y, 8, airState)
					w.SetBlock(9, y, 8, airState)
				}
				w.Relight(8, 8)
			}
		})
	}
}

// BenchmarkSkyLightBelow measures missing-section searches and a stored-cell read.
func BenchmarkSkyLightBelow(b *testing.B) {
	var c Chunk
	c.lightSet(skyLayer, 3, 48, 5, 2)
	c.lightSet(skyLayer, 3, 60, 5, 11)
	for _, tc := range []struct {
		name string
		y    int32
	}{
		{"MissingSection", -1},
		{"BelowStorage", -100},
		{"StoredSection", 60},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				c.skyLightBelow(3, tc.y, 5, lightSectionOf(256))
			}
		})
	}
}

// BenchmarkFlatLightAlone measures lightAlone on a chunk of the black-box
// tests' flat world: stone to y=63, open sky above.
func BenchmarkFlatLightAlone(b *testing.B) {
	w, err := NewWorld(b.TempDir(), NewFlatGenerator())
	if err != nil {
		b.Fatal(err)
	}
	defer w.Close()
	c := newChunk(0, 0)
	NewFlatGenerator().Generate(c)
	b.ReportAllocs()
	for b.Loop() {
		w.lightAlone(c)
	}
}

func BenchmarkScanEmitters(b *testing.B) {
	for _, tc := range []struct {
		name      string
		glowstone bool
	}{
		{"Empty", false},
		{"Glowstone", true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			c := newChunk(0, 0)
			NewFlatGenerator().Generate(c)
			if tc.glowstone {
				c.SetBlock(8, 66, 8, registry.BlockStates["minecraft:glowstone"])
				c.lightSet(blockLayer, 8, 66, 8, 15)
			}
			ctx := lightCtx{alone: c}
			q := lightQueue{entries: make([]lightEntry, 0, 1)}
			b.ReportAllocs()
			for b.Loop() {
				if tc.glowstone {
					c.lightSet(blockLayer, 8, 66, 8, 0)
				}
				ctx.scanEmitters(0, 0, 15, 15, &q)
				q.entries = q.entries[:0]
			}
		})
	}
}

// BenchmarkFlatJoinArea measures what a test's join costs the world: a 9x9
// of flat chunks acquired, which lights and joins them, then released and
// saved.
func BenchmarkFlatJoinArea(b *testing.B) {
	w, err := NewWorld(b.TempDir(), NewFlatGenerator())
	if err != nil {
		b.Fatal(err)
	}
	defer w.Close()
	b.ReportAllocs()
	off := int32(0)
	for b.Loop() {
		for x := off - 4; x <= off+4; x++ {
			for z := int32(-4); z <= 4; z++ {
				w.Acquire(ChunkPos{X: x, Z: z})
			}
		}
		for x := off - 4; x <= off+4; x++ {
			for z := int32(-4); z <= 4; z++ {
				w.Release(ChunkPos{X: x, Z: z})
			}
		}
		w.FlushSaves()
		// Far enough over that the next area shares no chunk with this one.
		off += 20
	}
}

// BenchmarkStaleChunkLightForm measures the first Chunk Data light form
// after a relight on a retained flat chunk: one buffer is built, not both.
func BenchmarkStaleChunkLightForm(b *testing.B) {
	w, err := NewWorld(b.TempDir(), NewFlatGenerator())
	if err != nil {
		b.Fatal(err)
	}
	defer w.Close()
	c := newChunk(0, 0)
	NewFlatGenerator().Generate(c)
	w.lightAlone(c)
	c.lightFormsRetained = true
	b.ReportAllocs()
	for b.Loop() {
		c.invalidateLightForms()
		if len(c.chunkLightForm()) == 0 {
			b.Fatal("no light form")
		}
	}
}

// BenchmarkLightQueueLava measures the queue a lone lava light grows and the
// array it retains.
func BenchmarkLightQueueLava(b *testing.B) {
	c := newChunk(0, 0)
	c.SetBlock(8, 64, 8, registry.BlockStates["minecraft:lava"])
	ctx := lightCtx{alone: c}
	var q *lightQueue
	b.ReportAllocs()
	for b.Loop() {
		c.blockLight = [lightSections]*[lightArrayLen]byte{}
		q = &lightQueue{}
		c.lightSet(blockLayer, 8, 64, 8, 15)
		q.push(8, 64, 8, 15, blockLayer|allDirs)
		ctx.runIncreases(q)
		if got := c.lightGet(&c.blockLight, 8, 78, 8); got != 1 {
			b.Fatalf("light at (8,78,8) = %d, want 1", got)
		}
	}
	b.ReportMetric(float64(cap(q.entries)), "cap")
}

func BenchmarkLightNewLavaInLitPocket(b *testing.B) {
	c := newChunk(0, 0)
	center := lightCell{8, 64, 8}
	lava := registry.BlockLava.DefaultState()
	for _, n := range lightNeighbors {
		c.SetBlock(center.x+n.dx, center.y+n.dy, center.z+n.dz, lava)
	}
	ctx := lightCtx{alone: c}
	var dq, iq lightQueue
	ctx.scanEmitters(0, 0, 15, 15, &iq)
	ctx.runIncreases(&iq)
	if got := c.lightGet(&c.blockLight, center.x, center.y, center.z); got != 14 {
		b.Fatalf("center light before placing lava = %d, want 14", got)
	}
	c.SetBlock(center.x, center.y, center.z, lava)

	b.ReportAllocs()
	for b.Loop() {
		dq.entries, dq.head = dq.entries[:0], 0
		iq.entries, iq.head = iq.entries[:0], 0
		c.lightSet(blockLayer, center.x, center.y, center.z, 14)
		ctx.checkCell(center, &dq, &iq)
		ctx.runDecreases(&dq, &iq)
		ctx.runIncreases(&iq)
		if got := c.lightGet(&c.blockLight, center.x, center.y, center.z); got != 15 {
			b.Fatalf("center light after placing lava = %d, want 15", got)
		}
	}
}

// BenchmarkLightDecrease measures clearing a lone level-15 block light and
// draining the queues, with the light arrays restored each iteration.
func BenchmarkLightDecrease(b *testing.B) {
	c := newChunk(0, 0)
	ctx := lightCtx{alone: c}
	dq, iq := &lightQueue{}, &lightQueue{}
	c.lightSet(blockLayer, 8, 64, 8, 15)
	iq.push(8, 64, 8, 15, blockLayer|allDirs)
	ctx.runIncreases(iq)
	var saved [lightSections][lightArrayLen]byte
	for si, s := range c.blockLight {
		if s != nil {
			saved[si] = *s
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		for si, s := range c.blockLight {
			if s != nil {
				*s = saved[si]
			}
		}
		dq.entries, dq.head = dq.entries[:0], 0
		iq.entries, iq.head = iq.entries[:0], 0
		c.lightSet(blockLayer, 8, 64, 8, 0)
		dq.push(8, 64, 8, 15, blockLayer|allDirs)
		ctx.runDecreases(dq, iq)
		ctx.runIncreases(iq)
		if got := c.lightGet(&c.blockLight, 8, 78, 8); got != 0 {
			b.Fatalf("light at (8,78,8) = %d, want 0", got)
		}
	}
}

// BenchmarkSettledLightIncreases measures draining up-only increases whose
// neighbours are already lit, with no source state queued.
func BenchmarkSettledLightIncreases(b *testing.B) {
	c := newChunk(0, 0)
	water := registry.BlockStates["minecraft:water"]
	for x := range int32(16) {
		for z := range int32(16) {
			c.SetBlock(x, 64, z, water)
		}
	}
	ctx := lightCtx{alone: c}
	for x := range int32(16) {
		for z := range int32(16) {
			c.lightSet(blockLayer, x, 64, z, 14)
			c.lightSet(blockLayer, x, 65, z, 13)
		}
	}
	iq := &lightQueue{}
	fill := func() {
		for x := range int32(16) {
			for z := range int32(16) {
				iq.push(x, 64, z, 14, blockLayer|dirBit(dirUp))
			}
		}
	}
	fill()
	ctx.runIncreases(iq)
	iq.entries, iq.head = iq.entries[:0], 0
	b.ReportAllocs()
	for b.Loop() {
		fill()
		ctx.runIncreases(iq)
		iq.entries, iq.head = iq.entries[:0], 0
	}
	for x := range int32(16) {
		for z := range int32(16) {
			if c.lightGet(&c.blockLight, x, 64, z) != 14 || c.lightGet(&c.blockLight, x, 65, z) != 13 {
				b.Fatalf("light changed at (%d,%d)", x, z)
			}
		}
	}
}

// BenchmarkFlatJoinBorderLight measures newLightJoin for a fresh flat chunk
// beside a lit glowstone on its border, so block light crosses into it.
func BenchmarkFlatJoinBorderLight(b *testing.B) {
	w, err := NewWorld(b.TempDir(), NewFlatGenerator())
	if err != nil {
		b.Fatal(err)
	}
	defer w.Close()
	w.Acquire(ChunkPos{X: 0, Z: 0})
	w.SetBlock(0, 70, 8, registry.BlockStates["minecraft:glowstone"])
	w.Relight(0, 8)
	pos := ChunkPos{X: -1, Z: 0}
	// newLightJoin writes only to overlays, so the prepared chunk is reused.
	c, _, _ := w.readyChunk(pos)
	join := func() *lightJoin {
		w.mu.RLock()
		defer w.mu.RUnlock()
		return w.newLightJoin(pos, c)
	}
	j := join()
	if got := j.touched[0].lightGet(&j.over[0].layers[blockLayer], 15, 70, 8); got == 0 {
		b.Fatal("no block light crossed the border")
	}
	b.ReportAllocs()
	for b.Loop() {
		join()
	}
}
