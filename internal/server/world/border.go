package world

import (
	"math"
	"sync"
	"sync/atomic"
)

const (
	BorderMaxSize         = 59_999_968.0
	BorderMaxCenter       = 29_999_984.0
	BorderAbsoluteMax     = 29_999_984
	borderDefaultDamage   = 0.2
	borderDefaultBuffer   = 5.0
	borderDefaultWarnBlk  = 5
	borderDefaultWarnTime = 300
	borderEdgeEpsilon     = float64(float32(1.0e-5))
)

type BorderState struct {
	CenterX, CenterZ float64
	Size, Target     float64
	LerpTicks        int64
	WarningBlocks    int32
	WarningTime      int32
	AbsoluteMax      int32
}

type Border struct {
	mu                 sync.Mutex
	centerX, centerZ   float64
	damagePerBlock     float64
	safeZone           float64
	warningBlocks      int32
	warningTime        int32
	size, from, to     float64
	duration, progress int64
	absoluteMax        float64
	// Contains reads it without mu.
	published atomic.Pointer[[4]float64]
}

// publish stores the current edges; the caller holds mu or owns b.
func (b *Border) publish() {
	minX, minZ, maxX, maxZ := b.edges()
	b.published.Store(&[4]float64{minX, minZ, maxX, maxZ})
}

func NewBorder() *Border {
	b := &Border{
		damagePerBlock: borderDefaultDamage,
		safeZone:       borderDefaultBuffer,
		warningBlocks:  borderDefaultWarnBlk,
		warningTime:    borderDefaultWarnTime,
		size:           BorderMaxSize,
		to:             BorderMaxSize,
		absoluteMax:    BorderAbsoluteMax,
	}
	b.publish()
	return b
}

func (b *Border) State() BorderState {
	b.mu.Lock()
	defer b.mu.Unlock()
	return BorderState{
		CenterX: b.centerX, CenterZ: b.centerZ,
		Size: b.size, Target: b.to, LerpTicks: b.progress,
		WarningBlocks: b.warningBlocks, WarningTime: b.warningTime,
		AbsoluteMax: int32(b.absoluteMax),
	}
}

func (b *Border) SetAbsoluteMax(n int32) {
	b.mu.Lock()
	b.absoluteMax = float64(n)
	b.publish()
	b.mu.Unlock()
}

func (b *Border) DamageSettings() (perBlock, buffer float64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.damagePerBlock, b.safeZone
}

func (b *Border) Size() float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.size
}

func (b *Border) SetCenter(x, z float64) {
	b.mu.Lock()
	b.centerX, b.centerZ = x, z
	b.publish()
	b.mu.Unlock()
}

func (b *Border) SetSize(d float64) {
	b.mu.Lock()
	b.size, b.from, b.to, b.progress, b.duration = d, d, d, 0, 0
	b.publish()
	b.mu.Unlock()
}

func (b *Border) LerpSize(from, to float64, ticks int64) {
	if from == to || ticks <= 0 {
		b.SetSize(to)
		return
	}
	b.mu.Lock()
	b.size, b.from, b.to, b.duration, b.progress = from, from, to, ticks, ticks
	b.publish()
	b.mu.Unlock()
}

func (b *Border) SetDamagePerBlock(d float64) {
	b.mu.Lock()
	b.damagePerBlock = d
	b.mu.Unlock()
}

func (b *Border) SetSafeZone(d float64) {
	b.mu.Lock()
	b.safeZone = d
	b.mu.Unlock()
}

func (b *Border) SetWarningBlocks(n int32) {
	b.mu.Lock()
	b.warningBlocks = n
	b.mu.Unlock()
}

func (b *Border) SetWarningTime(n int32) {
	b.mu.Lock()
	b.warningTime = n
	b.mu.Unlock()
}

func (b *Border) Tick() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.progress <= 0 {
		return
	}
	defer b.publish()
	b.progress--
	if b.progress <= 0 {
		b.size, b.from, b.duration = b.to, b.to, 0
		return
	}
	frac := float64(b.duration-b.progress) / float64(b.duration)
	b.size = b.from + (b.to-b.from)*frac
}

func (b *Border) edges() (minX, minZ, maxX, maxZ float64) {
	clamp := func(v float64) float64 { return math.Max(-b.absoluteMax, math.Min(b.absoluteMax, v)) }
	half := b.size / 2
	return clamp(b.centerX - half), clamp(b.centerZ - half), clamp(b.centerX + half), clamp(b.centerZ + half)
}

func (b *Border) Contains(x, z float64) bool {
	e := b.published.Load()
	return x >= e[0] && x < e[2] && z >= e[1] && z < e[3]
}

func (b *Border) contains(x, z float64) bool {
	minX, minZ, maxX, maxZ := b.edges()
	return x >= minX && x < maxX && z >= minZ && z < maxZ
}

func (b *Border) ContainsBlock(x, z int32) bool {
	return b.Contains(float64(x), float64(z))
}

func (b *Border) ClampBlock(x, z int32) (int32, int32) {
	b.mu.Lock()
	minX, minZ, maxX, maxZ := b.edges()
	b.mu.Unlock()
	const inset = float64(float32(1e-5))
	return int32(math.Max(math.Floor(minX), math.Min(float64(x), math.Floor(maxX-inset)))),
		int32(math.Max(math.Floor(minZ), math.Min(float64(z), math.Floor(maxZ-inset))))
}

func (b *Border) DistanceTo(x, z float64) float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.distanceTo(x, z)
}

func (b *Border) distanceTo(x, z float64) float64 {
	minX, minZ, maxX, maxZ := b.edges()
	return math.Min(math.Min(x-minX, maxX-x), math.Min(z-minZ, maxZ-z))
}

func (b *Border) OutsideDamage(minX, minZ, maxX, maxZ, x, z float64) float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.contains(minX, minZ) && b.contains(maxX-borderEdgeEpsilon, maxZ-borderEdgeEpsilon) {
		return 0
	}
	dist := b.distanceTo(x, z) + b.safeZone
	if dist >= 0 || b.damagePerBlock <= 0 {
		return 0
	}
	return math.Max(1, math.Floor(-dist*b.damagePerBlock))
}

func (w *World) SetBorder(b *Border) { w.limit = b }

func (w *World) InBorder(x, z int32) bool {
	return w.limit == nil || w.limit.ContainsBlock(x, z)
}

func (w *World) InBorderPoint(x, z float64) bool {
	return w.limit == nil || w.limit.Contains(x, z)
}

func (w *World) ClampToBorder(x, z float64) (float64, float64) {
	if w.limit == nil {
		return x, z
	}
	b := w.limit
	b.mu.Lock()
	minX, minZ, maxX, maxZ := b.edges()
	b.mu.Unlock()
	const inset = float64(float32(1e-5))
	return math.Max(minX, math.Min(x, maxX-inset)), math.Max(minZ, math.Min(z, maxZ-inset))
}

func (w *World) BorderEdges() (minX, minZ, maxX, maxZ float64, ok bool) {
	if w.limit == nil {
		return 0, 0, 0, 0, false
	}
	e := w.limit.published.Load()
	return e[0], e[1], e[2], e[3], true
}

func (w *World) InBorderBox(minX, minZ, maxX, maxZ float64) bool {
	if w.limit == nil {
		return true
	}
	b := w.limit
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.contains(minX, minZ) && b.contains(maxX-borderEdgeEpsilon, maxZ-borderEdgeEpsilon)
}

func (b *Border) ContainsChunk(pos ChunkPos) bool {
	e := b.published.Load()
	x, z := float64(pos.X*16), float64(pos.Z*16)
	xx, zz := float64(pos.X*16+15), float64(pos.Z*16+15)
	return x >= e[0] && x < e[2] && z >= e[1] && z < e[3] && xx >= e[0] && xx < e[2] && zz >= e[1] && zz < e[3]
}

func (w *World) ChunkInBorder(pos ChunkPos) bool {
	return w.limit == nil || w.limit.ContainsChunk(pos)
}
