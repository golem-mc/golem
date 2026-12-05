package world

import (
	"crypto/md5"
	"encoding/binary"
	"errors"
	"log/slog"
	"math/bits"
	"sync"

	"github.com/golem-mc/golem/nbt"
)

const randomSequencesFile = "data/minecraft/random_sequences.dat"

type RandomSequence struct{ lo, hi int64 }

const (
	xoroshiroGoldenRatio int64 = -7046029254386353131
	xoroshiroSilverRatio int64 = 7640891576956012809
)

func mixStafford13(z int64) int64 {
	v := uint64(z)
	v ^= v >> 30
	v *= 0xBF58476D1CE4E5B9
	v ^= v >> 27
	v *= 0x94D049BB133111EB
	v ^= v >> 31
	return int64(v)
}

func NewRandomSequence(seed int64, id string) *RandomSequence {
	lo := seed ^ xoroshiroSilverRatio
	hi := lo + xoroshiroGoldenRatio
	if id != "" {
		sum := md5.Sum([]byte(id))
		lo ^= int64(binary.BigEndian.Uint64(sum[0:8]))
		hi ^= int64(binary.BigEndian.Uint64(sum[8:]))
	}
	return &RandomSequence{lo: mixStafford13(lo), hi: mixStafford13(hi)}
}

func RandomSequenceFromState(lo, hi int64) *RandomSequence {
	if lo|hi == 0 {
		return &RandomSequence{lo: xoroshiroGoldenRatio, hi: xoroshiroSilverRatio}
	}
	return &RandomSequence{lo: lo, hi: hi}
}

func (s *RandomSequence) State() (lo, hi int64) { return s.lo, s.hi }

func (s *RandomSequence) nextLong() int64 {
	s0, s1 := s.lo, s.hi
	result := int64(bits.RotateLeft64(uint64(s0+s1), 17)) + s0
	s1 ^= s0
	s.lo = int64(bits.RotateLeft64(uint64(s0), 49)) ^ s1 ^ s1<<21
	s.hi = int64(bits.RotateLeft64(uint64(s1), 28))
	return result
}

func (s *RandomSequence) nextInt() int32 { return int32(s.nextLong()) }

func (s *RandomSequence) Float32() float32 {
	return float32(uint64(s.nextLong())>>40) * (1.0 / (1 << 24))
}

func (s *RandomSequence) NextBoolean() bool { return s.nextLong()&1 != 0 }

func (s *RandomSequence) Intn(n int) int { return int(s.NextIntBound(int32(n))) }

func (s *RandomSequence) Int31n(n int32) int32 { return s.NextIntBound(n) }

func (s *RandomSequence) NextIntBound(bound int32) int32 {
	if bound <= 0 {
		panic("world: RandomSequence.NextIntBound with a non-positive bound")
	}
	product := uint64(uint32(s.nextInt())) * uint64(bound)
	low := product & 0xFFFFFFFF
	if low < uint64(bound) {
		threshold := (uint64(1)<<32 - uint64(bound)) % uint64(bound)
		for low < threshold {
			product = uint64(uint32(s.nextInt())) * uint64(bound)
			low = product & 0xFFFFFFFF
		}
	}
	return int32(product >> 32)
}

func (s *RandomSequence) NextIntBetween(lo, hi int32) int32 {
	return lo + s.NextIntBound(hi-lo+1)
}

type RandomSequences struct {
	root string
	mu   sync.Mutex

	salt              int32
	includeWorldSeed  bool
	includeSequenceID bool
	sequences         map[string]*SequenceRandom
	// Unlike vanilla, a create or reset sets dirty too, so an undrawn sequence is saved.
	dirty bool
}

func NewRandomSequences(root string) *RandomSequences {
	s := &RandomSequences{
		root:              root,
		includeWorldSeed:  true,
		includeSequenceID: true,
		sequences:         map[string]*SequenceRandom{},
	}
	data, err := readSavedData(root, randomSequencesFile)
	switch {
	case errors.Is(err, errNoSavedData):
		return s
	case err != nil:
		slog.Warn("could not read the random sequences", "error", err)
		return s
	}
	if v, ok := nbt.Get[nbt.Int](data, "salt"); ok {
		s.salt = int32(v)
	}
	if v, ok := nbt.Get[nbt.Byte](data, "include_world_seed"); ok {
		s.includeWorldSeed = v != 0
	}
	if v, ok := nbt.Get[nbt.Byte](data, "include_sequence_id"); ok {
		s.includeSequenceID = v != 0
	}
	if all, ok := nbt.Get[nbt.Compound](data, "sequences"); ok {
		for id, tag := range all {
			one, ok := tag.(nbt.Compound)
			if !ok {
				slog.Warn("random sequence with no compound", "id", id)
				continue
			}
			source, ok := nbt.Get[nbt.LongArray](one, "source")
			if !ok || len(source) != 2 {
				slog.Warn("random sequence with no seed pair", "id", id)
				continue
			}
			s.sequences[id] = &SequenceRandom{owner: s, sequence: *RandomSequenceFromState(int64(source[0]), int64(source[1]))}
		}
	}
	return s
}

func (s *RandomSequences) Get(id string, worldSeed int64) *SequenceRandom {
	s.mu.Lock()
	defer s.mu.Unlock()
	seq, ok := s.sequences[id]
	if !ok {
		seq = s.create(id, worldSeed, s.salt, s.includeWorldSeed, s.includeSequenceID)
		s.sequences[id] = seq
		s.dirty = true
	}
	return seq
}

type SequenceRandom struct {
	owner    *RandomSequences
	sequence RandomSequence
}

func (r *SequenceRandom) IntBetween(lo, hi int32) int32 { return lo + r.Int31n(hi-lo+1) }

func (r *SequenceRandom) Intn(n int) int { return int(r.Int31n(int32(n))) }

func (r *SequenceRandom) Int31n(n int32) int32 {
	r.owner.mu.Lock()
	defer r.owner.mu.Unlock()
	r.owner.dirty = true
	return r.sequence.NextIntBound(n)
}

func (r *SequenceRandom) Float32() float32 {
	r.owner.mu.Lock()
	defer r.owner.mu.Unlock()
	r.owner.dirty = true
	return r.sequence.Float32()
}

func (r *SequenceRandom) NextBoolean() bool {
	r.owner.mu.Lock()
	defer r.owner.mu.Unlock()
	r.owner.dirty = true
	return r.sequence.NextBoolean()
}

func (s *RandomSequences) Reset(id string, worldSeed int64, salt int32, hasSalt bool, includeWorldSeed, includeSequenceID bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !hasSalt {
		salt, includeWorldSeed, includeSequenceID = s.salt, s.includeWorldSeed, s.includeSequenceID
	}
	s.sequences[id] = s.create(id, worldSeed, salt, includeWorldSeed, includeSequenceID)
	s.dirty = true
}

func (s *RandomSequences) ResetAll(salt int32, hasSalt bool, includeWorldSeed, includeSequenceID bool) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if hasSalt {
		s.salt, s.includeWorldSeed, s.includeSequenceID = salt, includeWorldSeed, includeSequenceID
	}
	count := len(s.sequences)
	clear(s.sequences)
	s.dirty = true
	return count
}

func (s *RandomSequences) IDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.sequences))
	for id := range s.sequences {
		ids = append(ids, id)
	}
	return ids
}

func (s *RandomSequences) create(id string, worldSeed int64, salt int32, includeWorldSeed, includeSequenceID bool) *SequenceRandom {
	seed := int64(0)
	if includeWorldSeed {
		seed = worldSeed
	}
	if !includeSequenceID {
		id = ""
	}
	return &SequenceRandom{owner: s, sequence: *NewRandomSequence(seed^int64(salt), id)}
}

func (s *RandomSequences) Save() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty {
		return
	}
	data := nbt.Compound{"salt": nbt.Int(s.salt)}
	if !s.includeWorldSeed {
		data["include_world_seed"] = nbt.Byte(0)
	}
	if !s.includeSequenceID {
		data["include_sequence_id"] = nbt.Byte(0)
	}
	sequences := nbt.Compound{}
	for id, seq := range s.sequences {
		lo, hi := seq.sequence.State()
		sequences[id] = nbt.Compound{"source": nbt.LongArray{lo, hi}}
	}
	data["sequences"] = sequences
	if err := writeSavedData(s.root, randomSequencesFile, data); err != nil {
		slog.Error("could not save the random sequences", "error", err)
		return
	}
	s.dirty = false
}
