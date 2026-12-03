package world

import "testing"

func BenchmarkDecorProto(b *testing.B) {
	s := decorProtoStore{dir: b.TempDir()}
	s.init()
	s.cap = 0
	pos := ChunkPos{X: 1, Z: 1}
	b.ReportAllocs()
	for b.Loop() {
		p := s.ensure(pos)
		for y := range int32(64) {
			p.set(y%16, y, y%16, 100+uint16(y))
		}
		s.spillVictims(s.pick(nil))
		if s.lookup(pos) == nil {
			b.Fatal("could not read back the spilled proto")
		}
		s.drop(pos)
	}
}
