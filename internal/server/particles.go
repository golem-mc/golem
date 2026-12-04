package server

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
)

func particlesPayload(particle int32, longDistance bool, x, y, z float64, dx, dy, dz, speed float32, count int32) []byte {
	return particleDataPayload(particle, nil, longDistance, x, y, z, dx, dy, dz, speed, count)
}

func particleDataPayload(particle int32, data []byte, longDistance bool, x, y, z float64, dx, dy, dz, speed float32, count int32) []byte {
	var b protocol.Buffer
	putParticle(&b, particle, data, longDistance, false, x, y, z, dx, dy, dz, speed, speed, speed, count, particleRandomDefault)
	return b.Bytes()
}

func trailParticlePayload(x, y, z, tx, ty, tz float64, color, ticks int32, longDistance, alwaysShow bool) []byte {
	var o protocol.Buffer
	o.PutF64(tx)
	o.PutF64(ty)
	o.PutF64(tz)
	o.PutI32(color)
	o.PutVarInt(ticks)
	var b protocol.Buffer
	putParticle(&b, protocol.ParticleTrail, o.Bytes(), longDistance, alwaysShow, x, y, z, 0, 0, 0, 0, 0, 0, 1, particleRandomDefault)
	return b.Bytes()
}

func blockParticlesPayload(particle int32, state uint16, x, y, z float64, dx, dy, dz, speed float32, count int32) []byte {
	var o protocol.Buffer
	o.PutVarInt(int32(state))
	return particleDataPayload(particle, o.Bytes(), false, x, y, z, dx, dy, dz, speed, count)
}

type particleRandomization int32

const (
	particleRandomDefault     particleRandomization = 0
	particleRandomAlternative particleRandomization = 1

	particleRandomAlternativeWithSpeed particleRandomization = 2
)

func putParticle(b *protocol.Buffer, particle int32, data []byte, longDistance, alwaysShow bool, x, y, z float64, dx, dy, dz, sx, sy, sz float32, count int32, rnd particleRandomization) {
	b.PutVarInt(particle)
	b.PutRaw(data)
	b.PutBool(longDistance)
	b.PutBool(alwaysShow)
	b.PutF64(x)
	b.PutF64(y)
	b.PutF64(z)
	b.PutF32(dx)
	b.PutF32(dy)
	b.PutF32(dz)
	b.PutF32(sx)
	b.PutF32(sy)
	b.PutF32(sz)
	b.PutVarInt(count)
	b.PutVarInt(int32(rnd))
}

func motionParticlesPayload(particle int32, x, y, z float64, dx, dy, dz, sx, sy, sz float32, count int32, rnd particleRandomization) []byte {
	var b protocol.Buffer
	putParticle(&b, particle, nil, false, false, x, y, z, dx, dy, dz, sx, sy, sz, count, rnd)
	return b.Bytes()
}

const particleRange = 32.0

func (s *Server) sendParticles(w *world.World, particle int32, x, y, z float64, dx, dy, dz, speed float32, count int32) {
	s.sendParticlePayload(w, particlesPayload(particle, false, x, y, z, dx, dy, dz, speed, count), x, y, z)
}

func (s *Server) sendBlockParticles(w *world.World, particle int32, state uint16, x, y, z float64, dx, dy, dz, speed float32, count int32) {
	s.sendParticlePayload(w, blockParticlesPayload(particle, state, x, y, z, dx, dy, dz, speed, count), x, y, z)
}

func (s *Server) sendParticlePayload(w *world.World, data []byte, x, y, z float64) {
	s.sendParticlePayloadRange(w, data, x, y, z, particleRange)
}

func (s *Server) sendParticlePayloadRange(w *world.World, data []byte, x, y, z, radius float64) {
	for _, c := range s.particleRecipients(w, x, y, z, radius) {
		c.sendIn(w, protocol.IDPlayLevelParticles, data)
	}
}

func (s *Server) particleRecipients(w *world.World, x, y, z, radius float64) []*client {
	s.mu.RLock()
	recipients := make([]*client, 0, len(s.clients))
	for _, c := range s.clients {
		if c.theWorld() != w {
			continue
		}
		pos := c.player.Position()
		dx := math.Floor(pos.X) + 0.5 - x
		dy := math.Floor(pos.Y) + 0.5 - y
		dz := math.Floor(pos.Z) + 0.5 - z
		if dx*dx+dy*dy+dz*dz < radius*radius {
			recipients = append(recipients, c)
		}
	}
	s.mu.RUnlock()
	return recipients
}

type bubbleSurface struct {
	w       *world.World
	x, y, z int32
}

func (s *Server) sendBubbleSurface(b bubbleSurface) {
	for _, data := range s.bubbleColumnParticles(b.x, b.y, b.z) {
		s.sendParticlePayload(b.w, data, float64(b.x)+0.5, float64(b.y)+1, float64(b.z)+0.5)
	}
}

func (s *Server) bubbleColumnParticles(x, y, z int32) [][]byte {
	out := make([][]byte, 0, 4)
	for range 2 {
		out = append(out,
			particlesPayload(protocol.ParticleSplash, false, float64(x)+s.levelRng.Float64(), float64(y+1), float64(z)+s.levelRng.Float64(), 0, 0, 0, 1.0, 1),
			particlesPayload(protocol.ParticleBubble, false, float64(x)+s.levelRng.Float64(), float64(y+1), float64(z)+s.levelRng.Float64(), 0, 0.01, 0, 0.2, 1))
	}
	return out
}
