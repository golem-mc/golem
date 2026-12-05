package rules

import "github.com/golem-mc/golem/registry"

const (
	BrushUseDuration = 200

	BrushStrokeTicks = 10
	brushStrokeAt    = 5

	BrushesToBreak    = 10
	brushResetTicks   = 40
	brushRetractTicks = 4
	brushRetractCount = 2
)

type BrushableBlock struct {
	TurnsInto registry.Block
	Sound     registry.Sound
}

var brushableBlocks = map[registry.Block]BrushableBlock{
	registry.BlockSuspiciousSand:   {registry.BlockSand, registry.SoundItemBrushBrushingSand},
	registry.BlockSuspiciousGravel: {registry.BlockGravel, registry.SoundItemBrushBrushingGravel},
}

func BrushableBlockOf(b registry.Block) (BrushableBlock, bool) {
	d, ok := brushableBlocks[b]
	return d, ok
}

const BrushSoundGeneric = registry.SoundItemBrushBrushingGeneric

func BrushStrokeDue(elapsed int) bool {
	return elapsed%BrushStrokeTicks == brushStrokeAt
}

func BrushHoldOver(elapsed int) bool {
	return BrushUseDuration-elapsed+1 < 0
}

func DustedStage(count int) int {
	switch {
	case count == 0:
		return 0
	case count < 3:
		return 1
	case count < 6:
		return 2
	}
	return 3
}

type BrushProgress struct {
	Count        int
	ResetsAt     int64
	CooldownEnds int64
	Face         int32
}

func NewBrushProgress() *BrushProgress { return &BrushProgress{Face: -1} }

type BrushStep struct {
	Counted  bool
	Done     bool
	From, To int
}

func (p *BrushProgress) Brush(gameTime int64, face int32) BrushStep {
	if p.Face < 0 {
		p.Face = face
	}
	p.ResetsAt = gameTime + brushResetTicks
	if gameTime < p.CooldownEnds {
		return BrushStep{}
	}
	p.CooldownEnds = gameTime + BrushStrokeTicks
	from := DustedStage(p.Count)
	p.Count++
	if p.Count >= BrushesToBreak {
		return BrushStep{Counted: true, Done: true, From: from, To: from}
	}
	return BrushStep{Counted: true, From: from, To: DustedStage(p.Count)}
}

func (p *BrushProgress) Recover(gameTime int64) (from, to int, active bool) {
	from = DustedStage(p.Count)
	to = from
	if p.Count != 0 && gameTime >= p.ResetsAt {
		p.Count = max(0, p.Count-brushRetractCount)
		to = DustedStage(p.Count)
		p.ResetsAt = gameTime + brushRetractTicks
	}
	if p.Count == 0 {
		p.Face, p.ResetsAt, p.CooldownEnds = -1, 0, 0
		return from, to, false
	}
	return from, to, true
}
