package world

import (
	"errors"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/google/uuid"
)

const bossBarsFile = "data/minecraft/custom_boss_events.dat"

const (
	BossColorWhite = 6
	bossDefaultMax = 100
)

var (
	bossColorNames   = []string{"pink", "blue", "red", "green", "yellow", "purple", "white"}
	bossOverlayNames = []string{"progress", "notched_6", "notched_10", "notched_12", "notched_20"}
)

var bossFormatting = []string{"red", "blue", "dark_red", "green", "yellow", "dark_blue", "white"}

const (
	bossFlagDarkenScreen = 1 << iota
	bossFlagPlayMusic
	bossFlagCreateFog
)

type BossBar struct {
	ID             string
	Wire           uuid.UUID
	Name           nbt.Tag
	Visible        bool
	Value          int32
	Max            int32
	Color, Overlay int32
	DarkenScreen   bool
	PlayMusic      bool
	CreateFog      bool
	Players        []uuid.UUID
}

func (b BossBar) Fill() float32 {
	return min(max(float32(b.Value)/float32(b.Max), 0), 1)
}

func (b BossBar) DisplayName() protocol.Text {
	name, ok := protocol.StyledTextOf(b.Name)
	if !ok {
		if c, isCompound := b.Name.(nbt.Compound); isCompound {
			text, _ := nbt.Get[nbt.String](c, "text")
			name = protocol.Text{Text: string(text)}
		}
	}
	return protocol.Text{
		Text:      "[",
		Extra:     []protocol.Text{name, {Text: "]"}},
		Color:     bossFormatting[b.Color],
		Insertion: b.ID,
		HoverText: &protocol.Text{Text: b.ID},
	}
}

func (b BossBar) Flags() uint8 {
	var flags uint8
	if b.DarkenScreen {
		flags |= bossFlagDarkenScreen
	}
	if b.PlayMusic {
		flags |= bossFlagPlayMusic
	}
	if b.CreateFog {
		flags |= bossFlagCreateFog
	}
	return flags
}

type BossBarChange struct {
	Existed       bool
	Changed       bool
	Before, After BossBar
}

type BossBars struct {
	root  string
	mu    sync.Mutex
	bars  map[string]*BossBar
	dirty bool
}

func NewBossBars(root string, validName func(nbt.Tag) bool) *BossBars {
	s := &BossBars{root: root, bars: map[string]*BossBar{}}
	data, err := readSavedData(root, bossBarsFile)
	switch {
	case errors.Is(err, errNoSavedData):
		return s
	case err != nil:
		slog.Warn("could not read the custom boss bars", "error", err)
		return s
	}
	for id, tag := range data {
		one, ok := tag.(nbt.Compound)
		if !ok {
			slog.Warn("custom boss bar with no compound", "id", id)
			continue
		}
		bar, ok := unpackBossBar(id, one, validName)
		if !ok {
			slog.Warn("custom boss bar that did not read", "id", id)
			continue
		}
		s.bars[id] = bar
	}
	return s
}

func unpackBossBar(id string, one nbt.Compound, validName func(nbt.Tag) bool) (*BossBar, bool) {
	nameTag, ok := one["Name"]
	if !ok {
		return nil, false
	}
	if !validName(nameTag) {
		return nil, false
	}
	bar := &BossBar{
		ID: id, Wire: uuid.New(), Name: nameTag, Max: bossDefaultMax, Color: BossColorWhite,
		Visible:      flag(one, "Visible"),
		DarkenScreen: flag(one, "DarkenScreen"),
		PlayMusic:    flag(one, "PlayBossMusic"),
		CreateFog:    flag(one, "CreateWorldFog"),
	}
	if v, ok := nbt.Get[nbt.Int](one, "Value"); ok {
		bar.Value = int32(v)
	}
	if v, ok := nbt.Get[nbt.Int](one, "Max"); ok && v > 0 {
		bar.Max = int32(v)
	}
	if v, ok := nbt.Get[nbt.String](one, "Color"); ok {
		if i := slices.Index(bossColorNames, string(v)); i >= 0 {
			bar.Color = int32(i)
		}
	}
	if v, ok := nbt.Get[nbt.String](one, "Overlay"); ok {
		if i := slices.Index(bossOverlayNames, string(v)); i >= 0 {
			bar.Overlay = int32(i)
		}
	}
	if list, ok := nbt.Get[nbt.List](one, "Players"); ok {
		for _, item := range list.Items {
			words, ok := item.(nbt.IntArray)
			if !ok {
				continue
			}
			if id, ok := nbt.UUIDFromIntArray(words); ok && !slices.Contains(bar.Players, id) {
				bar.Players = append(bar.Players, id)
			}
		}
	}
	return bar, true
}

func flag(c nbt.Compound, key string) bool {
	v, ok := nbt.Get[nbt.Byte](c, key)
	return ok && v != 0
}

func (b *BossBar) pack() nbt.Compound {
	one := nbt.Compound{"Name": b.Name}
	setFlag := func(key string, on bool) {
		if on {
			one[key] = nbt.Byte(1)
		}
	}
	setFlag("Visible", b.Visible)
	setFlag("DarkenScreen", b.DarkenScreen)
	setFlag("PlayBossMusic", b.PlayMusic)
	setFlag("CreateWorldFog", b.CreateFog)
	if b.Value != 0 {
		one["Value"] = nbt.Int(b.Value)
	}
	if b.Max != bossDefaultMax {
		one["Max"] = nbt.Int(b.Max)
	}
	if b.Color != BossColorWhite {
		one["Color"] = nbt.String(bossColorNames[b.Color])
	}
	if b.Overlay != 0 {
		one["Overlay"] = nbt.String(bossOverlayNames[b.Overlay])
	}
	if len(b.Players) > 0 {
		list := nbt.List{Elem: nbt.TypeIntArray}
		for _, id := range b.Players {
			list.Items = append(list.Items, nbt.UUIDToIntArray(id))
		}
		one["Players"] = list
	}
	return one
}

func (b *BossBar) snapshot() BossBar {
	c := *b
	c.Players = slices.Clone(b.Players)
	return c
}

func (s *BossBars) Add(id string, name nbt.Tag) (BossBar, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if bar, ok := s.bars[id]; ok {
		return bar.snapshot(), false
	}
	bar := &BossBar{ID: id, Wire: uuid.New(), Name: name, Visible: true, Max: bossDefaultMax, Color: BossColorWhite}
	s.bars[id] = bar
	s.dirty = true
	return bar.snapshot(), true
}

func (s *BossBars) Get(id string) (BossBar, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bar, ok := s.bars[id]
	if !ok {
		return BossBar{}, false
	}
	return bar.snapshot(), true
}

func (s *BossBars) IDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(maps.Keys(s.bars))
}

func (s *BossBars) All() []BossBar {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]BossBar, 0, len(s.bars))
	for _, id := range slices.Sorted(maps.Keys(s.bars)) {
		out = append(out, s.bars[id].snapshot())
	}
	return out
}

// change runs fn on the bar under the lock; fn reports whether it moved the
func (s *BossBars) change(id string, fn func(b *BossBar) bool) BossBarChange {
	s.mu.Lock()
	defer s.mu.Unlock()
	bar, ok := s.bars[id]
	if !ok {
		return BossBarChange{}
	}
	before := bar.snapshot()
	changed := fn(bar)
	if changed {
		s.dirty = true
	}
	return BossBarChange{Existed: true, Changed: changed, Before: before, After: bar.snapshot()}
}

func (s *BossBars) SetPlayers(id string, players []uuid.UUID) BossBarChange {
	return s.change(id, func(b *BossBar) bool {
		var next []uuid.UUID
		for _, p := range players {
			if !slices.Contains(next, p) {
				next = append(next, p)
			}
		}
		if len(next) == len(b.Players) && !slices.ContainsFunc(next, func(p uuid.UUID) bool { return !slices.Contains(b.Players, p) }) {
			return false
		}
		b.Players = next
		return true
	})
}

func (s *BossBars) SetValue(id string, value int32) BossBarChange {
	return s.change(id, func(b *BossBar) bool {
		if b.Value == value {
			return false
		}
		b.Value = value
		return true
	})
}

func (s *BossBars) SetMax(id string, maxValue int32) BossBarChange {
	return s.change(id, func(b *BossBar) bool {
		if b.Max == maxValue {
			return false
		}
		b.Max = maxValue
		return true
	})
}

func (s *BossBars) SetVisible(id string, visible bool) BossBarChange {
	return s.change(id, func(b *BossBar) bool {
		if b.Visible == visible {
			return false
		}
		b.Visible = visible
		return true
	})
}

func (s *BossBars) Remove(id string) BossBarChange {
	s.mu.Lock()
	defer s.mu.Unlock()
	bar, ok := s.bars[id]
	if !ok {
		return BossBarChange{}
	}
	delete(s.bars, id)
	s.dirty = true
	snap := bar.snapshot()
	return BossBarChange{Existed: true, Changed: true, Before: snap, After: snap}
}

func (s *BossBars) SetName(id string, name nbt.Tag) BossBarChange {
	return s.change(id, func(b *BossBar) bool {
		if bossNameEqual(b.Name, name) {
			return false
		}
		b.Name = name
		return true
	})
}

func bossNameEqual(a, b nbt.Tag) bool {
	ta, okA := protocol.TextOf(a)
	tb, okB := protocol.TextOf(b)
	if okA && okB {
		return protocol.TextEqual(ta, tb)
	}
	return reflect.DeepEqual(a, b)
}

func (s *BossBars) SetColor(id string, color int32) BossBarChange {
	return s.change(id, func(b *BossBar) bool {
		if b.Color == color {
			return false
		}
		b.Color = color
		return true
	})
}

func (s *BossBars) SetOverlay(id string, overlay int32) BossBarChange {
	return s.change(id, func(b *BossBar) bool {
		if b.Overlay == overlay {
			return false
		}
		b.Overlay = overlay
		return true
	})
}

func (s *BossBars) Save() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty {
		return
	}
	data := nbt.Compound{}
	for id, bar := range s.bars {
		data[id] = bar.pack()
	}
	if err := writeSavedData(s.root, bossBarsFile, data); err != nil {
		slog.Error("could not save the custom boss bars", "error", err)
		return
	}
	s.dirty = false
}

func (s *BossBars) Update(id string, wire uuid.UUID, fn func(*BossBar) bool) BossBarChange {
	return s.change(id, func(b *BossBar) bool {
		if b.Wire != wire {
			return false
		}
		return fn(b)
	})
}
