package world

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/klauspost/compress/zlib"
)

const decorProtoCap = 2048

const decorProtoComplete = 1<<9 - 1

const decorProtoSections = sectionCount

var decorProtoBlocks = sync.Pool{New: func() any { return new([blocksPerSection]uint16) }}

type decorProto struct {
	decorated  bool
	final      bool
	finals     uint16
	blocks     [decorProtoSections]*[blocksPerSection]uint16
	sources    []posKey
	fluidTicks []decorFluidTick
	shapes     []posKey
	entities   []protoEntity
	used       uint64
}

type decorFluidTick struct {
	pos  posKey
	kind fluidType
}

func (p *decorProto) transferFluidTicks(c *Chunk, minY int32) {
	for _, t := range p.fluidTicks {
		c.loadedTicks = append(c.loadedTicks, loadedTick{
			id: t.kind.name(), x: c.x*16 + t.pos[0], y: minY + t.pos[1], z: c.z*16 + t.pos[2],
			delay: waterTickDelay, priority: tickPriorityNormal,
			fluid: true,
		})
	}
}

type protoEntity struct {
	spawner  bool
	hive     bool
	x, y, z  int32
	lootSeed int64
	tag      nbt.Compound
}

func (e protoEntity) isCart() bool {
	id, _ := nbt.Get[nbt.String](e.tag, "id")
	return id == "minecraft:chest_minecart"
}

func (e protoEntity) isBlockEntity() bool {
	return e.tag == nil || e.tag["Pos"] == nil && !e.isCart()
}

func (e protoEntity) build(cx, cz, minY int32) *BlockEntity {
	x, y, z := cx*sectionSize+e.x, e.y+minY, cz*sectionSize+e.z
	if e.spawner {
		be := newBlockEntity(KindSpawner, x, y, z)
		be.SetSpawnEntityID("minecraft:blaze")
		return be
	}
	be := newBlockEntity(KindChest, x, y, z)
	be.LootTable, be.LootTableSeed = fortressLootTable, e.lootSeed
	return be
}

func (e protoEntity) resolve(cx, cz, minY int32, seed int64) (blockEntity, entity nbt.Compound) {
	x, y, z := cx*sectionSize+e.x, e.y+minY, cz*sectionSize+e.z
	switch {
	case e.hive:
		return hiveEntry(x, y, z, e.lootSeed), nil
	case e.isCart():
		return nil, cartTag(seed, x, y, z, e.tag)
	case e.tag == nil:
		return e.build(cx, cz, minY).EncodeNBT(), nil
	case e.tag["Pos"] != nil:
		return nil, nbt.Copy(e.tag).(nbt.Compound)
	}
	entry := nbt.Copy(e.tag).(nbt.Compound)
	entry["x"], entry["y"], entry["z"] = nbt.Int(x), nbt.Int(y), nbt.Int(z)
	return entry, nil
}

func (e protoEntity) place(c *Chunk, minY int32) {
	be, _ := e.resolve(c.x, c.z, minY, 0)
	c.placeGeneratedBlockEntity(be)
}

func (c *Chunk) placeGeneratedBlockEntity(entry nbt.Compound) {
	if be, ok := decodeBlockEntity(entry); ok {
		c.setBlockEntity(be)
	} else {
		filterSavedCarried(entry)
		c.setCarriedBlockEntity(asSaved(entry))
	}
}

func asSaved(entry nbt.Compound) nbt.Compound {
	if _, ok := entry["components"]; !ok {
		entry["components"] = nbt.Compound{}
	}
	id, _ := nbt.Get[nbt.String](entry, "id")
	if id == "minecraft:beehive" {
		if _, ok := entry["bees"]; !ok {
			entry["bees"] = nbt.List{Elem: nbt.TypeCompound}
		}
	}
	if id != "minecraft:vault" {
		return entry
	}
	if cfg, ok := nbt.Get[nbt.Compound](entry, "config"); ok {
		cfg = maps.Clone(cfg)
		for key, def := range map[string]nbt.Tag{
			"loot_table":         nbt.String("minecraft:chests/trial_chambers/reward"),
			"activation_range":   nbt.Double(4),
			"deactivation_range": nbt.Double(4.5),
		} {
			if cfg[key] == def {
				delete(cfg, key)
			}
		}
		entry["config"] = cfg
	} else {
		entry["config"] = nbt.Compound{"key_item": registry.StackTag(protocol.ItemStack{
			ItemID: int32(registry.ItemTrialKey), Count: 1,
		})}
	}
	for _, key := range []string{"server_data", "shared_data"} {
		if _, ok := entry[key]; !ok {
			entry[key] = nbt.Compound{}
		}
	}
	return entry
}

var dummyEntityKinds = func() *[registry.BlockCount]BlockEntityKind {
	t := new([registry.BlockCount]BlockEntityKind)
	for b := range registry.Block(registry.BlockCount) {
		kind, _ := BlockEntityKindByName(registry.BlockEntityTypes[b.Name()])
		if containerKind(kind) || kind == KindBanner || kind == KindSkull {
			t[b] = kind
		}
	}
	return t
}()

type dummyEntity struct {
	x, y, z int32
	kind    BlockEntityKind
}

func appendDummy(dummies []dummyEntity, x, y, z int32, state uint16) []dummyEntity {
	if kind := dummyEntityKinds[registry.BlockOf(state)]; kind != KindNone {
		dummies = append(dummies, dummyEntity{x, y, z, kind})
	}
	return dummies
}

func (c *Chunk) promoteDummies(dummies []dummyEntity) {
	for _, d := range dummies {
		if c.blockEntity(d.x, d.y, d.z) != nil {
			continue
		}
		if _, ok := c.carriedBlockEntityAt(d.x, d.y, d.z); ok {
			continue
		}
		if containerKind(d.kind) {
			c.setBlockEntity(newBlockEntity(d.kind, d.x, d.y, d.z))
			continue
		}
		c.setCarriedBlockEntity(nbt.Compound{
			"id": nbt.String(d.kind.Name()), "x": nbt.Int(d.x), "y": nbt.Int(d.y), "z": nbt.Int(d.z),
			"components": nbt.Compound{},
		})
	}
}

func protoIndex(x, y, z int32) int32 { return ((y&15)*sectionSize+z&15)*sectionSize + x&15 }

func (p *decorProto) get(x, y, z int32) (uint16, bool) {
	s := p.blocks[y>>4]
	if s == nil {
		return 0, false
	}
	v := s[protoIndex(x, y, z)]
	return v - 1, v != 0
}

func (p *decorProto) set(x, y, z int32, state uint16) {
	s := p.blocks[y>>4]
	if s == nil {
		s = decorProtoBlocks.Get().(*[blocksPerSection]uint16)
		p.blocks[y>>4] = s
	}
	s[protoIndex(x, y, z)] = state + 1
}

func (p *decorProto) release() {
	for i, s := range p.blocks {
		if s != nil {
			p.blocks[i] = nil
			clear(s[:])
			decorProtoBlocks.Put(s)
		}
	}
}

func (p *decorProto) dropBlockEntity(x, y, z int32) {
	p.entities = slices.DeleteFunc(p.entities, func(e protoEntity) bool {
		return e.x == x && e.y == y && e.z == z && e.isBlockEntity()
	})
}

type decorProtoStore struct {
	mu       sync.Mutex
	mem      map[ChunkPos]*decorProto
	spilling map[ChunkPos]*spillEntry
	spilled  map[ChunkPos]spilledProto
	reading  map[ChunkPos]*readEntry
	// readHook runs without mu; resumeHook runs after a wait, before mu is retaken.
	readHook          func(ChunkPos)
	resumeHook        func(ChunkPos)
	dir               string
	clock             uint64
	cap               int
	peak              int
	spills, readbacks atomic.Int64
}

type spilledProto struct {
	decorated, final, dirty bool
	finals                  uint16
}

func flagsOf(p *decorProto) spilledProto {
	return spilledProto{decorated: p.decorated, final: p.final, finals: p.finals}
}

type spillEntry struct {
	pos       ChunkPos
	p         *decorProto
	flags     spilledProto
	done      chan struct{}
	cancelled bool
}

type readEntry struct {
	done    chan struct{}
	flags   spilledProto
	dropped bool
}

func (s *decorProtoStore) init() {
	if s.mem == nil {
		s.mem = map[ChunkPos]*decorProto{}
		s.spilling = map[ChunkPos]*spillEntry{}
		s.spilled = map[ChunkPos]spilledProto{}
		s.reading = map[ChunkPos]*readEntry{}
		s.cap = decorProtoCap
	}
}

func (s *decorProtoStore) lookup(pos ChunkPos) *decorProto {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lookupLocked(pos)
}

// lookupLocked may release s.mu.
func (s *decorProtoStore) lookupLocked(pos ChunkPos) *decorProto {
	s.init()
	for {
		if p := s.mem[pos]; p != nil {
			return p
		}
		if e := s.spilling[pos]; e != nil && !e.cancelled {
			select {
			case <-e.done:
			default:
				s.mu.Unlock()
				<-e.done
				s.mu.Lock()
				continue
			}
			e.cancelled = true
			p := e.p
			e.p = nil
			p.finals = e.flags.finals
			s.mem[pos] = p
			s.peak = max(s.peak, len(s.mem))
			return p
		}
		if re := s.reading[pos]; re != nil {
			s.mu.Unlock()
			<-re.done
			if s.resumeHook != nil {
				s.resumeHook(pos)
			}
			s.mu.Lock()
			continue
		}
		break
	}
	flags, ok := s.spilled[pos]
	if !ok {
		return nil
	}
	delete(s.spilled, pos)
	re := &readEntry{done: make(chan struct{}), flags: flags}
	s.reading[pos] = re
	s.readbacks.Add(1)
	s.mu.Unlock()
	if s.readHook != nil {
		s.readHook(pos)
	}
	p, err := s.readFile(pos)
	s.mu.Lock()
	delete(s.reading, pos)
	close(re.done)
	if err != nil {
		slog.Warn("could not read a proto chunk, decorating it again", "x", pos.X, "z", pos.Z, "error", err)
		return nil
	}
	if re.dropped {
		p.release()
		return nil
	}
	p.finals = re.flags.finals
	s.mem[pos] = p
	s.peak = max(s.peak, len(s.mem))
	return p
}

func (s *decorProtoStore) readFile(pos ChunkPos) (*decorProto, error) {
	path := s.path(pos)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	os.Remove(path)
	buf := decorProtoBufs.Get().(*decorProtoBuf)
	defer decorProtoBufs.Put(buf)
	return decodeDecorProto(buf.inflate(data))
}

func (s *decorProtoStore) flags(pos ChunkPos) (f spilledProto, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.mem[pos]; p != nil {
		return flagsOf(p), true
	}
	if e := s.spilling[pos]; e != nil && !e.cancelled {
		return e.flags, true
	}
	if re := s.reading[pos]; re != nil && !re.dropped {
		return re.flags, true
	}
	f, ok = s.spilled[pos]
	return f, ok
}

func (s *decorProtoStore) decorated(pos ChunkPos) bool {
	f, _ := s.flags(pos)
	return f.decorated
}

func (s *decorProtoStore) final(pos ChunkPos) bool {
	f, _ := s.flags(pos)
	return f.final
}

func (s *decorProtoStore) ensure(pos ChunkPos) *decorProto {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.lookupLocked(pos); p != nil {
		return p
	}
	p := &decorProto{}
	s.mem[pos] = p
	s.peak = max(s.peak, len(s.mem))
	return p
}

func (s *decorProtoStore) path(pos ChunkPos) string {
	return filepath.Join(s.dir, strconv.Itoa(int(pos.X))+"."+strconv.Itoa(int(pos.Z)))
}

func (s *decorProtoStore) dropLocked(pos ChunkPos) {
	if p := s.mem[pos]; p != nil {
		delete(s.mem, pos)
		p.release()
	}
	if e := s.spilling[pos]; e != nil {
		e.cancelled = true
	}
	if re := s.reading[pos]; re != nil {
		re.dropped = true
	}
	if _, ok := s.spilled[pos]; ok {
		delete(s.spilled, pos)
		os.Remove(s.path(pos))
	}
}

func (s *decorProtoStore) markFinal(pos ChunkPos) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for dx := int32(-1); dx <= 1; dx++ {
		for dz := int32(-1); dz <= 1; dz++ {
			q := ChunkPos{X: pos.X + dx, Z: pos.Z + dz}
			bit := uint16(1) << ((1-dz)*3 + 1 - dx)
			var finals uint16
			if p := s.mem[q]; p != nil {
				p.finals |= bit
				finals = p.finals
			} else if e := s.spilling[q]; e != nil && !e.cancelled {
				e.flags.finals |= bit
				e.flags.dirty = true
				finals = e.flags.finals
			} else if re := s.reading[q]; re != nil && !re.dropped {
				re.flags.finals |= bit
				re.flags.dirty = true
				finals = re.flags.finals
			} else if f, ok := s.spilled[q]; ok {
				f.finals |= bit
				f.dirty = true
				s.spilled[q] = f
				finals = f.finals
			}
			if finals == decorProtoComplete {
				s.dropLocked(q)
			}
		}
	}
}

func (s *decorProtoStore) pick(skip func(ChunkPos) bool) []*spillEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" || len(s.mem) <= s.cap {
		return nil
	}
	order := make([]ChunkPos, 0, len(s.mem))
	for pos := range s.mem {
		if s.spilling[pos] == nil && (skip == nil || !skip(pos)) {
			order = append(order, pos)
		}
	}
	slices.SortFunc(order, func(a, b ChunkPos) int {
		return cmp.Compare(s.mem[a].used, s.mem[b].used)
	})
	order = order[:min(len(order), len(s.mem)-s.cap*3/4)]
	victims := make([]*spillEntry, len(order))
	for i, pos := range order {
		p := s.mem[pos]
		victims[i] = &spillEntry{pos: pos, p: p, flags: flagsOf(p), done: make(chan struct{})}
		s.spilling[pos] = victims[i]
		delete(s.mem, pos)
	}
	return victims
}

// spillVictims runs without s.mu.
func (s *decorProtoStore) spillVictims(victims []*spillEntry) {
	if len(victims) == 0 {
		return
	}
	buf := decorProtoBufs.Get().(*decorProtoBuf)
	defer decorProtoBufs.Put(buf)
	buf.out.Reset()
	ends := make([]int, len(victims))
	for i, e := range victims {
		buf.deflate(e.p)
		ends[i] = buf.out.Len()
		close(e.done)
	}
	errs := make([]error, len(victims))
	mkdirErr := os.MkdirAll(s.dir, 0o755)
	for i, e := range victims {
		start := 0
		if i > 0 {
			start = ends[i-1]
		}
		if errs[i] = mkdirErr; errs[i] == nil {
			errs[i] = writeDecorProtoFile(s.path(e.pos), buf.out.Bytes()[start:ends[i]], 0o644)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for i, e := range victims {
		delete(s.spilling, e.pos)
		switch {
		case e.cancelled:
			if e.p != nil {
				e.p.release()
			}
			if errs[i] == nil {
				os.Remove(s.path(e.pos))
			}
		case errs[i] != nil:
			slog.Warn("could not save a proto chunk", "x", e.pos.X, "z", e.pos.Z, "error", errs[i])
			s.mem[e.pos] = e.p
		default:
			s.spilled[e.pos] = e.flags
			s.spills.Add(1)
			e.p.release()
		}
	}
}

func (s *decorProtoStore) spillLocked(pos ChunkPos) {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		slog.Warn("could not save a proto chunk", "error", err)
		return
	}
	p := s.mem[pos]
	buf := decorProtoBufs.Get().(*decorProtoBuf)
	defer decorProtoBufs.Put(buf)
	buf.out.Reset()
	buf.deflate(p)
	if err := writeDecorProtoFile(s.path(pos), buf.out.Bytes(), 0o644); err != nil {
		slog.Warn("could not save a proto chunk", "x", pos.X, "z", pos.Z, "error", err)
		return
	}
	delete(s.mem, pos)
	s.spilled[pos] = flagsOf(p)
	s.spills.Add(1)
	p.release()
}

func (s *decorProtoStore) attach(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	s.dir = dir
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		xs, zs, ok := strings.Cut(e.Name(), ".")
		x, errX := strconv.Atoi(xs)
		z, errZ := strconv.Atoi(zs)
		if ok && errX == nil && errZ == nil {
			s.spilled[ChunkPos{X: int32(x), Z: int32(z)}] = readDecorProtoFlags(filepath.Join(dir, e.Name()))
		}
	}
}

func readDecorProtoFlags(path string) spilledProto {
	f, err := os.Open(path)
	if err != nil {
		return spilledProto{}
	}
	defer f.Close()
	var h [4]byte
	zr, err := zlib.NewReader(f)
	if err != nil {
		return spilledProto{}
	}
	if _, err := io.ReadFull(zr, h[:]); err != nil || h[0] != decorProtoVersion {
		return spilledProto{}
	}
	return spilledProto{decorated: h[1]&1 != 0, final: h[1]&2 != 0, finals: binary.LittleEndian.Uint16(h[2:])}
}

var writeDecorProtoFile = os.WriteFile

type decorProtoBuf struct {
	raw []byte
	out bytes.Buffer
	in  bytes.Buffer
}

var decorProtoBufs = sync.Pool{New: func() any { return new(decorProtoBuf) }}

var decorProtoZlib = sync.Pool{New: func() any {
	zw, _ := zlib.NewWriterLevel(nil, zlib.BestSpeed)
	return zw
}}

func (b *decorProtoBuf) deflate(p *decorProto) {
	b.raw = appendDecorProto(b.raw[:0], p)
	b.deflateRaw()
}

func (b *decorProtoBuf) deflateRaw() {
	zw := decorProtoZlib.Get().(*zlib.Writer)
	defer decorProtoZlib.Put(zw)
	zw.Reset(&b.out)
	_, _ = zw.Write(b.raw)
	_ = zw.Close()
}

func (b *decorProtoBuf) inflate(data []byte) []byte {
	b.in.Reset()
	src := bytes.NewReader(data)
	var zr io.ReadCloser
	if r, ok := zlibReaders.Get().(io.ReadCloser); ok {
		if r.(zlib.Resetter).Reset(src, nil) != nil {
			return nil
		}
		zr = r
	} else {
		var err error
		if zr, err = zlib.NewReader(src); err != nil {
			return nil
		}
	}
	_, _ = b.in.ReadFrom(zr)
	_ = zr.Close()
	zlibReaders.Put(zr)
	return b.in.Bytes()
}

const decorProtoVersion = 7

func appendDecorProto(b []byte, p *decorProto) []byte {
	var flags byte
	if p.decorated {
		flags |= 1
	}
	if p.final {
		flags |= 2
	}
	b = append(b, decorProtoVersion, flags)
	b = binary.LittleEndian.AppendUint16(b, p.finals)
	pos := func(b []byte, x, y, z int32) []byte {
		b = append(b, byte(x))
		b = binary.LittleEndian.AppendUint16(b, uint16(y))
		return append(b, byte(z))
	}
	b = binary.LittleEndian.AppendUint16(b, uint16(len(p.sources)))
	for _, k := range p.sources {
		b = pos(b, k[0], k[1], k[2])
	}
	b = binary.LittleEndian.AppendUint16(b, uint16(len(p.shapes)))
	for _, k := range p.shapes {
		b = pos(b, k[0], k[1], k[2])
	}
	b = binary.LittleEndian.AppendUint16(b, uint16(len(p.entities)))
	for _, e := range p.entities {
		kind := byte(0)
		switch {
		case e.tag != nil:
			kind = 2
		case e.spawner:
			kind = 1
		case e.hive:
			kind = 3
		}
		b = append(b, kind)
		b = pos(b, e.x, e.y, e.z)
		b = binary.LittleEndian.AppendUint64(b, uint64(e.lootSeed))
		if e.tag != nil {
			data, _ := nbt.Encode("", e.tag)
			b = binary.LittleEndian.AppendUint32(b, uint32(len(data)))
			b = append(b, data...)
		}
	}
	var mask uint32
	for i, s := range p.blocks {
		if s != nil {
			mask |= 1 << i
		}
	}
	b = binary.LittleEndian.AppendUint32(b, mask)
	for _, s := range p.blocks {
		if s == nil {
			continue
		}
		for _, v := range s {
			b = binary.LittleEndian.AppendUint16(b, v)
		}
	}
	if len(p.fluidTicks) > 0 {
		b = binary.LittleEndian.AppendUint16(b, uint16(len(p.fluidTicks)))
		for _, t := range p.fluidTicks {
			b = pos(b, t.pos[0], t.pos[1], t.pos[2])
			b = append(b, byte(t.kind))
		}
	}
	return b
}

func decodeDecorProto(b []byte) (*decorProto, error) {
	bad := errors.New("truncated or unknown proto chunk")
	if len(b) < 6 || b[0] != decorProtoVersion {
		return nil, bad
	}
	p := &decorProto{decorated: b[1]&1 != 0, final: b[1]&2 != 0, finals: binary.LittleEndian.Uint16(b[2:])}
	b = b[4:]
	count := func(size int) (int, bool) {
		if len(b) < 2 {
			return 0, false
		}
		n := int(binary.LittleEndian.Uint16(b))
		b = b[2:]
		return n, len(b) >= n*size
	}
	pos := func() (x, y, z int32) {
		x, y, z = int32(b[0]), int32(binary.LittleEndian.Uint16(b[1:])), int32(b[3])
		b = b[4:]
		return
	}
	n, ok := count(4)
	if !ok {
		return nil, bad
	}
	for range n {
		x, y, z := pos()
		p.sources = append(p.sources, posKey{x, y, z})
	}
	if n, ok = count(4); !ok {
		return nil, bad
	}
	for range n {
		x, y, z := pos()
		p.shapes = append(p.shapes, posKey{x, y, z})
	}
	if n, ok = count(0); !ok {
		return nil, bad
	}
	for range n {
		if len(b) < 13 {
			return nil, bad
		}
		e := protoEntity{spawner: b[0] == 1, hive: b[0] == 3}
		withTag := b[0] == 2
		b = b[1:]
		e.x, e.y, e.z = pos()
		e.lootSeed = int64(binary.LittleEndian.Uint64(b))
		b = b[8:]
		if withTag {
			if len(b) < 4 {
				return nil, bad
			}
			size := int(binary.LittleEndian.Uint32(b))
			if len(b) < 4+size {
				return nil, bad
			}
			_, tag, err := nbt.Decode(b[4 : 4+size])
			if err != nil {
				return nil, bad
			}
			e.tag, _ = tag.(nbt.Compound)
			b = b[4+size:]
		}
		p.entities = append(p.entities, e)
	}
	if len(b) < 4 {
		return nil, bad
	}
	mask := binary.LittleEndian.Uint32(b)
	b = b[4:]
	for i := range p.blocks {
		if mask&(1<<i) == 0 {
			continue
		}
		if len(b) < blocksPerSection*2 {
			p.release()
			return nil, bad
		}
		s := decorProtoBlocks.Get().(*[blocksPerSection]uint16)
		for j := range s {
			s[j] = binary.LittleEndian.Uint16(b[j*2:])
		}
		p.blocks[i] = s
		b = b[blocksPerSection*2:]
	}
	if len(b) > 0 {
		n, ok := count(5)
		if !ok {
			p.release()
			return nil, bad
		}
		for range n {
			x, y, z := pos()
			p.fluidTicks = append(p.fluidTicks, decorFluidTick{pos: posKey{x, y, z}, kind: fluidType(b[0])})
			b = b[1:]
		}
	}
	return p, nil
}

const decorClaimGap = 6

type decorState struct {
	// mu guards claims, all, lightReplay and lightDirty. Lock order: mu, then protos.mu.
	mu          sync.Mutex
	free        sync.Cond
	claims      []ChunkPos
	all         bool
	protos      decorProtoStore
	cache       shapedTerrainCache
	lightReplay map[ChunkPos]decorLight
	lightDirty  map[ChunkPos]bool
}

func (g *decorState) initCond() {
	if g.free.L == nil {
		g.free.L = &g.mu
	}
}

func (g *decorState) claim(pos ChunkPos) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initCond()
	for g.all || (g.lightReplay != nil && len(g.claims) > 0) || g.nearClaim(pos, decorClaimGap) {
		g.free.Wait()
	}
	g.claims = append(g.claims, pos)
}

func (g *decorState) nearClaim(pos ChunkPos, gap int32) bool {
	for _, p := range g.claims {
		if max(absInt32(p.X-pos.X), absInt32(p.Z-pos.Z)) <= gap {
			return true
		}
	}
	return false
}

func (g *decorState) release(pos ChunkPos) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, p := range g.claims {
		if p == pos {
			g.claims = slices.Delete(g.claims, i, i+1)
			break
		}
	}
	g.free.Broadcast()
}

func (g *decorState) claimAll() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initCond()
	for g.all {
		g.free.Wait()
	}
	g.all = true
	for len(g.claims) > 0 {
		g.free.Wait()
	}
}

func (g *decorState) releaseAll() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.all = false
	g.free.Broadcast()
}

func (g *decorState) trim() {
	g.mu.Lock()
	victims := g.protos.pick(func(pos ChunkPos) bool { return g.nearClaim(pos, 3) })
	g.mu.Unlock()
	g.protos.spillVictims(victims)
}

func (s *decorProtoStore) touch(p *decorProto) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock++
	p.used = s.clock
}

func (g *decorState) BeginLightReplay() {
	g.claimAll()
	defer g.releaseAll()
	g.lightReplay = map[ChunkPos]decorLight{}
	g.lightDirty = map[ChunkPos]bool{}
}

type decorLight struct {
	lit, initialized bool
	top              int32
	occupied         bool
	sources          *[256]int32
}

func (g *decorState) OpenProtos(dir string) {
	g.claimAll()
	defer g.releaseAll()
	g.protos.attach(dir)
}

func (g *decorState) FlushProtos() {
	g.claimAll()
	defer g.releaseAll()
	g.protos.flush()
}

func (s *decorProtoStore) flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		return
	}
	var dirty []ChunkPos
	for pos, f := range s.spilled {
		if f.dirty {
			dirty = append(dirty, pos)
		}
	}
	for _, pos := range dirty {
		s.lookupLocked(pos)
	}
	for pos := range s.mem {
		s.spillLocked(pos)
	}
}
