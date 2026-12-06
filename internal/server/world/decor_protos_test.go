package world

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// worldFileTemplates holds, per seed, the files a created overworld leaves
// behind: level.dat and world_gen_settings.dat. Creating a world searches the
// seed's spawn, which costs generated chunks; a folder with these files is
// opened as an existing world, so the search runs once per seed.
var worldFileTemplates sync.Map // int64 -> func() map[string][]byte

func seedWorldDir(t *testing.T, dir string, seed int64) {
	t.Helper()
	build, _ := worldFileTemplates.LoadOrStore(seed, sync.OnceValue(func() map[string][]byte {
		tmp, err := os.MkdirTemp("", "world-template")
		if err != nil {
			panic(err)
		}
		defer os.RemoveAll(tmp)
		w, err := NewWorld(tmp, NewOverworldGenerator(seed))
		if err != nil {
			panic(err)
		}
		_ = w.Close()
		files := map[string][]byte{}
		for _, name := range []string{"level.dat", "data/minecraft/world_gen_settings.dat"} {
			if files[name], err = os.ReadFile(filepath.Join(tmp, name)); err != nil {
				panic(err)
			}
		}
		return files
	}))
	for name, data := range build.(func() map[string][]byte)() {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// netherWorld opens the nether of a world folder, the way the server does.
func netherWorld(t *testing.T, dir string, seed int64) *World {
	t.Helper()
	seedWorldDir(t, dir, seed)
	ow, err := NewWorld(dir, NewOverworldGenerator(seed))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ow.Close() })
	w := NewDimensionWorld(dir, true, NewNetherGenerator(seed))
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func acquireNetherRange(w *World, x0, z0, x1, z1 int32, out map[ChunkPos][]byte) {
	for cx := x0; cx <= x1; cx++ {
		for cz := z0; cz <= z1; cz++ {
			pos := ChunkPos{X: cx, Z: cz}
			c, _ := w.Acquire(pos)
			out[pos] = encodeWhole(c)
			w.Release(pos)
		}
	}
}

// TestNetherProtosSurviveARestart stops a world halfway through a range and
// goes on with a new one: the chunks must come out as in a run that never
// stopped, which they only do if the unfinished chunks were saved.
func TestNetherProtosSurviveARestart(t *testing.T) {
	t.Parallel()
	const seed = 0
	whole := map[ChunkPos][]byte{}
	acquireNetherRange(netherWorld(t, t.TempDir(), seed), -42, -16, -40, -14, whole)

	dir := t.TempDir()
	got := map[ChunkPos][]byte{}
	first := netherWorld(t, dir, seed)
	acquireNetherRange(first, -42, -16, -41, -14, got)
	first.Close()
	second := netherWorld(t, dir, seed)
	acquireNetherRange(second, -40, -16, -40, -14, got)

	for pos, want := range whole {
		if g, ok := got[pos]; ok && !bytes.Equal(g, want) {
			t.Errorf("chunk %v differs after a restart", pos)
		}
	}
}

// acquireFortressRange acquires a range like acquireNetherRange and records
// the chests and spawners of each chunk, which encodeWhole leaves out.
func acquireFortressRange(w *World, x0, z0, x1, z1 int32, blocks map[ChunkPos][]byte, entities map[ChunkPos]string) {
	for cx := x0; cx <= x1; cx++ {
		for cz := z0; cz <= z1; cz++ {
			pos := ChunkPos{X: cx, Z: cz}
			c, _ := w.Acquire(pos)
			blocks[pos] = encodeWhole(c)
			var list []string
			for k, be := range c.entities {
				list = append(list, fmt.Sprint(k, be.Kind, be.LootTable, be.LootTableSeed))
			}
			slices.Sort(list)
			entities[pos] = strings.Join(list, ";")
			w.Release(pos)
		}
	}
}

// TestNetherFortressSurvivesARestart does the same where a fortress is: its
// fences, chests and spawner live in the protos and their save format.
func TestNetherFortressSurvivesARestart(t *testing.T) {
	t.Parallel()
	const seed = 0
	whole, wholeBE := map[ChunkPos][]byte{}, map[ChunkPos]string{}
	acquireFortressRange(netherWorld(t, t.TempDir(), seed), 17, 0, 20, 5, whole, wholeBE)

	dir := t.TempDir()
	got, gotBE := map[ChunkPos][]byte{}, map[ChunkPos]string{}
	first := netherWorld(t, dir, seed)
	acquireFortressRange(first, 17, 0, 18, 5, got, gotBE)
	first.Close()
	acquireFortressRange(netherWorld(t, dir, seed), 19, 0, 20, 5, got, gotBE)

	withEntities := 0
	for pos, want := range whole {
		if !bytes.Equal(got[pos], want) {
			t.Errorf("chunk %v differs after a restart", pos)
		}
		if gotBE[pos] != wholeBE[pos] {
			t.Errorf("chunk %v: block entities %q after a restart, want %q", pos, gotBE[pos], wholeBE[pos])
		}
		if wholeBE[pos] != "" {
			withEntities++
		}
	}
	if withEntities == 0 {
		t.Error("the range has no fortress block entity, so the test checks nothing")
	}
}

func TestNetherProtoCodecRoundTrips(t *testing.T) {
	t.Parallel()
	p := &decorProto{decorated: true, final: true, finals: 0x1a5, sources: []posKey{{1, 40, 2}}, shapes: []posKey{{15, 77, 0}},
		fluidTicks: []decorFluidTick{{pos: posKey{3, 40, 4}, kind: fluidTypeOf(fluidState{kind: fluidWater, amount: 7})}},
		entities: []protoEntity{{x: 3, y: 75, z: 4, lootSeed: -5}, {spawner: true, x: 1, y: 76, z: 2},
			{x: 9, y: 50, z: 8, tag: nbt.Compound{"id": nbt.String("minecraft:chest"), "LootTableSeed": nbt.Long(77)}}}}
	p.set(5, 70, 6, 1234)
	got, err := decodeDecorProto(appendDecorProto(nil, p))
	if err != nil {
		t.Fatal(err)
	}
	if !got.decorated || !got.final || got.finals != p.finals || !slices.Equal(got.sources, p.sources) ||
		!slices.Equal(got.fluidTicks, p.fluidTicks) ||
		!slices.Equal(got.shapes, p.shapes) || !slices.EqualFunc(got.entities, p.entities, func(a, b protoEntity) bool { return reflect.DeepEqual(a, b) }) {
		t.Errorf("decoded %+v, want %+v", got, p)
	}
	if s, ok := got.get(5, 70, 6); !ok || s != 1234 {
		t.Errorf("block read back as %d, %v", s, ok)
	}
}

// TestGeneratedSculkSensorHasItsBlockEntity pins a sculk sensor a seed-0 sculk
// patch places at (414, -38, -1763), which vanilla saves with a fresh block
// entity although the feature gave it no data.
// vanilla: WorldGenRegion.setBlock, LevelChunk.promotePendingBlockEntity
func TestGeneratedSculkSensorHasItsBlockEntity(t *testing.T) {
	t.Parallel()
	const x, y, z = 414, -38, -1763
	c := newChunk(x>>4, z>>4)
	NewOverworldGenerator(0).Generate(c)
	if got := c.BlockAt(x&15, y, z&15); registry.BlockOf(got) != registry.BlockSculkSensor {
		t.Fatalf("block at %d,%d,%d is %s, want a sculk sensor", x, y, z, registry.BlockOf(got).Name())
	}
	be := c.blockEntity(x, y, z)
	if be == nil {
		t.Fatal("the generated sculk sensor has no block entity")
	}
	if be.Kind != KindSculkSensor {
		t.Fatalf("block entity kind %s, want sculk_sensor", be.Kind)
	}
	// The fresh entity's fields, as vanilla's chunk saves them.
	want := nbt.Compound{
		"id": nbt.String("minecraft:sculk_sensor"), "x": nbt.Int(x), "y": nbt.Int(y), "z": nbt.Int(z),
		"components":               nbt.Compound{},
		"last_vibration_frequency": nbt.Int(0),
		"listener":                 nbt.Compound{"event_delay": nbt.Int(0), "selector": nbt.Compound{"tick": nbt.Long(-1)}},
	}
	if got := be.EncodeNBT(); !nbt.Equal(got, want) {
		t.Errorf("saved %v, want %v", got, want)
	}
}

func spilledProtoBytes() (*decorProto, []byte) {
	p := &decorProto{decorated: true, final: true}
	for y := range int32(64) {
		p.set(y%16, y, y%16, 100+uint16(y))
	}
	buf := new(decorProtoBuf)
	buf.deflate(p)
	return p, bytes.Clone(buf.out.Bytes())
}

func TestInflateRoundTripsAndRejectsGarbage(t *testing.T) {
	t.Parallel()
	_, data := spilledProtoBytes()
	buf := new(decorProtoBuf)
	for range 3 {
		got, err := decodeDecorProto(buf.inflate(data))
		if err != nil {
			t.Fatal(err)
		}
		if s, ok := got.get(5, 5, 5); !ok || s != 105 {
			t.Errorf("block read back as %d, %v", s, ok)
		}
		if _, err := decodeDecorProto(buf.inflate([]byte("garbage"))); err == nil {
			t.Error("garbage decoded")
		}
	}
}

func BenchmarkInflateDecodeProto(b *testing.B) {
	_, data := spilledProtoBytes()
	buf := new(decorProtoBuf)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := decodeDecorProto(buf.inflate(data)); err != nil {
			b.Fatal(err)
		}
	}
}

func TestProtoReleaseAfterFinalNeighbors(t *testing.T) {
	t.Parallel()
	var s decorProtoStore
	pos := ChunkPos{X: 1, Z: 1}
	p := s.ensure(pos)
	p.set(1, 2, 3, 0)
	p.set(2, 34, 3, 7)
	for bit := range 8 {
		s.markFinal(ChunkPos{X: pos.X + int32(bit%3) - 1, Z: pos.Z + int32(bit/3) - 1})
	}
	if got := s.lookup(pos); got != p {
		t.Fatal("proto discarded before all its neighbors were final")
	}
	if state, ok := p.get(1, 2, 3); !ok || state != 0 {
		t.Fatalf("explicit air before final neighbor = %d, %v", state, ok)
	}

	s.markFinal(ChunkPos{X: pos.X + 1, Z: pos.Z + 1})
	if s.lookup(pos) != nil || p.blocks[0] != nil || p.blocks[2] != nil {
		t.Fatal("completed proto still holds decoration sections")
	}
	next := s.ensure(pos)
	next.set(2, 2, 3, 8)
	if _, ok := next.get(1, 2, 3); ok {
		t.Fatal("new section contains an old decoration")
	}
}

func TestProtoSpillSectionOwnership(t *testing.T) {
	for _, action := range []string{"save", "reclaim", "drop", "fail"} {
		t.Run(action, func(t *testing.T) {
			s := decorProtoStore{dir: t.TempDir()}
			s.init()
			s.cap = 0
			pos := ChunkPos{X: 1, Z: 1}
			p := s.ensure(pos)
			p.set(1, 2, 3, 7)
			victims := s.pick(nil)
			if len(victims) != 1 {
				t.Fatal("expected one spill victim")
			}

			encoded, write, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
			originalWrite := writeDecorProtoFile
			t.Cleanup(func() { writeDecorProtoFile = originalWrite })
			writeDecorProtoFile = func(path string, data []byte, mode os.FileMode) error {
				close(encoded)
				<-write
				if action == "fail" {
					return os.ErrPermission
				}
				return originalWrite(path, data, mode)
			}
			go func() {
				defer close(finished)
				s.spillVictims(victims)
			}()
			select {
			case <-encoded:
			case <-finished:
				t.Fatal("spill finished without writing")
			}
			var reclaimed *decorProto
			switch action {
			case "reclaim":
				reclaimed = s.lookup(pos)
			case "drop":
				s.drop(pos)
			}
			close(write)
			<-finished

			if action == "save" || action == "drop" {
				if p.blocks[0] != nil {
					t.Fatal("discarded spill still holds its section")
				}
			}
			got := s.lookup(pos)
			if action == "drop" {
				if got != nil {
					t.Fatal("dropped proto reappeared after the spill")
				}
				return
			}
			if action == "reclaim" && (reclaimed != p || got != p) {
				t.Fatal("spill replaced a reclaimed proto")
			}
			if action == "fail" && got != p {
				t.Fatal("failed spill lost the in-memory proto")
			}
			if got == nil {
				t.Fatal("proto lost during spill")
			}
			if state, ok := got.get(1, 2, 3); !ok || state != 7 {
				t.Fatalf("block after spill = %d, %v", state, ok)
			}
		})
	}
}

func TestProtoAttachReadsZlibFilesOfOlderGolem(t *testing.T) {
	dir := t.TempDir()
	p := &decorProto{decorated: true, final: true, finals: 5}
	p.set(1, 2, 3, 7)
	var file bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&file, zlib.BestSpeed)
	_, _ = zw.Write(appendDecorProto(nil, p))
	_ = zw.Close()
	pos := ChunkPos{X: 3, Z: -2}
	s := &decorProtoStore{}
	if err := os.WriteFile(filepath.Join(dir, "3.-2"), file.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	s.attach(dir)
	if got := s.spilled[pos]; !got.decorated || !got.final || got.finals != 5 {
		t.Fatalf("flags = %+v", got)
	}
	got := s.lookup(pos)
	if got == nil {
		t.Fatal("proto lost")
	}
	if state, ok := got.get(1, 2, 3); !ok || state != 7 {
		t.Fatalf("block = %d, %v", state, ok)
	}
}

func TestProtoReadBackHoldsNoStoreLock(t *testing.T) {
	s := &decorProtoStore{dir: t.TempDir()}
	s.init()
	a, b := ChunkPos{X: 1, Z: 1}, ChunkPos{X: 5, Z: 5}
	p := s.ensure(a)
	p.set(1, 2, 3, 7)
	s.ensure(b).set(1, 2, 3, 7)
	s.spill(a)
	if _, ok := s.spilled[a]; !ok {
		t.Fatal("proto was not spilled")
	}
	if p.blocks[0] != nil {
		t.Fatal("synchronous spill still holds its section")
	}
	entered, release := make(chan struct{}), make(chan struct{})
	s.readHook = func(ChunkPos) {
		close(entered)
		<-release
	}
	first := make(chan *decorProto)
	go func() { first <- s.lookup(a) }()
	<-entered
	got := make(chan *decorProto)
	go func() { got <- s.lookup(b) }()
	select {
	case p := <-got:
		if p == nil {
			t.Fatal("in-memory proto not found")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("lookup of another proto waits for the read-back")
	}
	if f, ok := s.flags(a); !ok || f.final {
		t.Fatalf("flags during read-back: %v %v", f, ok)
	}
	second := make(chan *decorProto)
	go func() { second <- s.lookup(a) }()
	select {
	case <-second:
		t.Fatal("second lookup returned before the read finished")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	p1, p2 := <-first, <-second
	if p1 == nil || p1 != p2 {
		t.Fatalf("lookups returned %p and %p", p1, p2)
	}
	if st, ok := p1.get(1, 2, 3); !ok || st != 7 {
		t.Fatalf("block after read-back = %d, %v", st, ok)
	}
}

func TestProtoLookupRechecksSpillingAfterWaitingOnReadBack(t *testing.T) {
	s := &decorProtoStore{dir: t.TempDir()}
	s.init()
	a := ChunkPos{X: 1, Z: 1}
	s.ensure(a).set(1, 2, 3, 7)
	s.spill(a)
	entered, release := make(chan struct{}), make(chan struct{})
	s.readHook = func(ChunkPos) {
		close(entered)
		<-release
	}
	first := make(chan *decorProto)
	go func() { first <- s.lookup(a) }()
	<-entered
	s.resumeHook = func(pos ChunkPos) {
		// A trim moves the read-back proto to spilling before the waiter resumes.
		s.mu.Lock()
		defer s.mu.Unlock()
		p := s.mem[pos]
		delete(s.mem, pos)
		e := &spillEntry{pos: pos, p: p, flags: flagsOf(p), done: make(chan struct{})}
		close(e.done)
		s.spilling[pos] = e
	}
	second := make(chan *decorProto)
	go func() { second <- s.lookup(a) }()
	time.Sleep(50 * time.Millisecond)
	close(release)
	p1, p2 := <-first, <-second
	if p1 == nil || p2 == nil {
		t.Fatalf("lookups returned %p and %p", p1, p2)
	}
	if st, ok := p2.get(1, 2, 3); !ok || st != 7 {
		t.Fatalf("block = %d, %v", st, ok)
	}
}
