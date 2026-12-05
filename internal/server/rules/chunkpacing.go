package rules

import "math"

const (
	startChunksPerTick       = 9.0
	minChunksPerTick         = 0.01
	maxChunksPerTick         = 64.0
	maxUnacknowledgedBatches = 10
)

type ChunkPacer struct {
	rate              float32
	quota             float32
	unacknowledged    int
	maxUnacknowledged int
}

func (p *ChunkPacer) Start() {
	if p.maxUnacknowledged == 0 {
		p.rate = startChunksPerTick
		p.maxUnacknowledged = 1
	}
}

func (p *ChunkPacer) Take(pending int) int {
	if p.unacknowledged >= p.maxUnacknowledged {
		return 0
	}
	maxBatch := max(1.0, p.rate)
	p.quota = min(p.quota+p.rate, maxBatch)
	if p.quota < 1 || pending == 0 {
		return 0
	}
	size := min(pending, int(p.quota))
	p.unacknowledged++
	p.quota -= float32(size)
	return size
}

func (p *ChunkPacer) Acknowledge(rate float32) {
	p.unacknowledged = max(0, p.unacknowledged-1)
	if math.IsNaN(float64(rate)) {
		rate = minChunksPerTick
	} else {
		rate = min(maxChunksPerTick, max(minChunksPerTick, rate))
	}
	p.rate = rate
	if p.unacknowledged == 0 {
		p.quota = 1
	}
	p.maxUnacknowledged = maxUnacknowledgedBatches
}
