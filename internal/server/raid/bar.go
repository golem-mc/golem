package raid

import (
	"slices"

	"github.com/google/uuid"
)

type TitleKind int

const (
	TitleRaid TitleKind = iota
	TitleVictory
	TitleDefeat
)

type Title struct {
	Kind      TitleKind
	Remaining int
}

type BarAction int

const (
	BarAdd BarAction = iota
	BarRemove
	BarProgress
	BarName
)

type BarView struct {
	Wire     uuid.UUID
	Progress float32
	Title    Title
}

type Viewer struct {
	UUID     uuid.UUID
	EntityID int32
}

type Bar interface {
	SendBar(players []Viewer, action BarAction, bar BarView)
}

type bossBar struct {
	out      Bar
	wire     uuid.UUID
	progress float32
	title    Title
	visible  bool
	players  []Viewer
}

func newBossBar(out Bar, wire uuid.UUID) *bossBar {
	return &bossBar{out: out, wire: wire, visible: true}
}

func (b *bossBar) view() BarView { return BarView{b.wire, b.progress, b.title} }

func (b *bossBar) send(players []Viewer, a BarAction) {
	if len(players) > 0 {
		b.out.SendBar(slices.Clone(players), a, b.view())
	}
}

func (b *bossBar) setProgress(p float32) {
	if p != b.progress {
		b.progress = p
		if b.visible {
			b.send(b.players, BarProgress)
		}
	}
}

func (b *bossBar) setTitle(t Title) {
	if t != b.title {
		b.title = t
		if b.visible {
			b.send(b.players, BarName)
		}
	}
}

func (b *bossBar) setVisible(v bool) {
	if v == b.visible {
		return
	}
	b.visible = v
	if v {
		b.send(b.players, BarAdd)
	} else {
		b.send(b.players, BarRemove)
	}
}

func (b *bossBar) addPlayer(id Viewer) {
	if slices.Contains(b.players, id) {
		return
	}
	b.players = append(b.players, id)
	if b.visible {
		b.send([]Viewer{id}, BarAdd)
	}
}

func (b *bossBar) removePlayer(id Viewer) {
	i := slices.Index(b.players, id)
	if i < 0 {
		return
	}
	b.players = slices.Delete(b.players, i, i+1)
	if b.visible {
		b.send([]Viewer{id}, BarRemove)
	}
}

func (b *bossBar) removeAll() {
	if b.visible {
		b.send(b.players, BarRemove)
	}
	b.players = nil
}
