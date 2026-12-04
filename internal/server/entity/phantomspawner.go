package entity

import (
	"math"
	"math/rand"
)

type PhantomWorld interface {
	SpawnWorld
	HasSkyLight() bool
}

type PhantomPlayer struct {
	X, Y, Z       float64
	Spectator     bool
	TimeSinceRest int
	Effective     float32
}

const (
	phantomRestThreshold = 72000
	phantomIntervalMin   = 60
	phantomIntervalSpan  = 60
	phantomDarkEnough    = 5
)

type PhantomSpawner struct {
	nextTick int
}

func (s *PhantomSpawner) Tick(w PhantomWorld, rng *rand.Rand, players []PhantomPlayer, spawn func(SpawnRequest)) {
	s.nextTick--
	if s.nextTick > 0 {
		return
	}
	s.nextTick += (phantomIntervalMin + rng.Intn(phantomIntervalSpan)) * 20
	skyLit := w.HasSkyLight()
	if skyLit && w.SkyDarken() < phantomDarkEnough {
		return
	}
	for i := range players {
		p := &players[i]
		if p.Spectator {
			continue
		}
		px, py, pz := int32(math.Floor(p.X)), int32(math.Floor(p.Y)), int32(math.Floor(p.Z))
		if skyLit && (py < w.SeaLevel() || w.SkyLightAt(px, py, pz) < 15) {
			continue
		}
		if !(p.Effective > rng.Float32()*3) {
			continue
		}
		rest := int(min(max(int64(p.TimeSinceRest), 1), math.MaxInt32))
		if rng.Intn(rest) < phantomRestThreshold {
			continue
		}
		sy := py + 20 + int32(rng.Intn(15))
		sx := px - 10 + int32(rng.Intn(21))
		sz := pz - 10 + int32(rng.Intn(21))
		if !w.ChunkLoadedAt(sx, sz) || !emptySpawnBlock(TypePhantom, w.BlockAt(sx, sy, sz)) {
			continue
		}
		size := 1 + rng.Intn(int(w.Difficulty())+1)
		for range size {
			spawn(SpawnRequest{Type: TypePhantom, X: float64(sx) + 0.5, Y: float64(sy), Z: float64(sz) + 0.5})
		}
	}
}
