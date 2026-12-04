package entity

import "math/rand"

type ReplaySource struct {
	src  rand.Source64
	seed int64
	n    uint64
}

type Rolls struct {
	*rand.Rand
	Src *ReplaySource
}

func NewRolls(seed int64) *Rolls {
	s := &ReplaySource{src: rand.NewSource(seed).(rand.Source64), seed: seed}
	return &Rolls{Rand: rand.New(s), Src: s}
}

func (s *ReplaySource) Int63() int64 { s.n++; return s.src.Int63() }

func (s *ReplaySource) Uint64() uint64 { s.n++; return s.src.Uint64() }

func (s *ReplaySource) Seed(seed int64) { s.src.Seed(seed); s.seed, s.n = seed, 0 }

func (s *ReplaySource) Mark() uint64 {
	if s == nil {
		return 0
	}
	return s.n
}

func (s *ReplaySource) Rewind(mark uint64) {
	if s == nil || s.n == mark {
		return
	}
	s.src.Seed(s.seed)
	for s.n = 0; s.n < mark; s.n++ {
		s.src.Uint64()
	}
}
