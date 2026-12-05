package scoreboard

import (
	"errors"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/nbt"
)

type RenderType int32

const (
	RenderInteger RenderType = 0
	RenderHearts  RenderType = 1
)

func (r RenderType) String() string {
	if r == RenderHearts {
		return "hearts"
	}
	return "integer"
}

func ParseRenderType(name string) (RenderType, bool) {
	switch name {
	case "integer":
		return RenderInteger, true
	case "hearts":
		return RenderHearts, true
	}
	return 0, false
}

type FormatKind int32

const (
	FormatBlank  FormatKind = 0
	FormatStyled FormatKind = 1
	FormatFixed  FormatKind = 2
)

type NumberFormat struct {
	Kind  FormatKind
	Style nbt.Compound
	Fixed nbt.Tag
}

type Criteria struct {
	Name              string
	ReadOnly          bool
	Render            RenderType
	StatType, StatKey string
}

var teamColors = []string{
	"black", "dark_blue", "dark_green", "dark_aqua", "dark_red", "dark_purple",
	"gold", "gray", "dark_gray", "blue", "green", "aqua", "red", "light_purple",
	"yellow", "white",
}

var customCriteria = func() []Criteria {
	out := []Criteria{
		{Name: "dummy"}, {Name: "trigger"}, {Name: "deathCount"},
		{Name: "playerKillCount"}, {Name: "totalKillCount"},
		{Name: "health", ReadOnly: true, Render: RenderHearts},
		{Name: "food", ReadOnly: true}, {Name: "air", ReadOnly: true},
		{Name: "armor", ReadOnly: true}, {Name: "xp", ReadOnly: true},
		{Name: "level", ReadOnly: true},
	}
	for _, color := range teamColors {
		out = append(out, Criteria{Name: "teamkill." + color})
	}
	for _, color := range teamColors {
		out = append(out, Criteria{Name: "killedByTeam." + color})
	}
	return out
}()

func LookupCriteria(name string) (Criteria, bool) {
	for _, c := range customCriteria {
		if c.Name == name {
			return c, true
		}
	}
	return lookupStat(name)
}

func CriteriaNames() []string { return allNames() }

type DisplaySlot int32

const SlotCount = 19

var SlotNames = func() []string {
	names := []string{"list", "sidebar", "below_name"}
	for _, color := range teamColors {
		names = append(names, "sidebar.team."+color)
	}
	return names
}()

func LookupSlot(name string) (DisplaySlot, bool) {
	i := slices.Index(SlotNames, name)
	return DisplaySlot(i), i >= 0
}

type InstanceID uint64

type Objective struct {
	ID          InstanceID
	Name        string
	Criteria    Criteria
	DisplayName nbt.Tag
	Render      RenderType
	AutoUpdate  bool
	Format      *NumberFormat
}

type Score struct {
	Value   int32
	Locked  bool
	Display nbt.Tag
	Format  *NumberFormat
}

type Holder struct {
	Name    string
	Display func() nbt.Tag
}

type ObjectiveMode int8

const (
	ObjectiveAdd    ObjectiveMode = 0
	ObjectiveRemove ObjectiveMode = 1
	ObjectiveChange ObjectiveMode = 2
)

type Event interface{ scoreboardEvent() }

type ObjectiveEvent struct {
	Mode      ObjectiveMode
	Objective Objective
}

type DisplayEvent struct {
	Slot      DisplaySlot
	Objective string
}

type ScoreEvent struct {
	Holder    string
	Objective string
	Score     Score
}

type ResetEvent struct {
	Holder    string
	Objective string
}

func (*ObjectiveEvent) scoreboardEvent() {}
func (*DisplayEvent) scoreboardEvent()   {}
func (*ScoreEvent) scoreboardEvent()     {}
func (*ResetEvent) scoreboardEvent()     {}

type objective struct {
	Objective
}

type holderScores map[*objective]*Score

type Board struct {
	mu     sync.Mutex
	nextID InstanceID
	// notify runs under the board lock and must not call back into the board.
	notify         func(Event)
	objectives     []*objective
	holders        []string
	scores         map[string]holderScores
	display        [SlotCount]*objective
	tracked        map[*objective]bool
	teams          []*Team
	teamOf         map[string]*Team
	members        map[string]string
	collisions     map[string]CollisionRule
	version        uint64
	dirty          bool
	statObjectives atomic.Int32
	byStat         map[statRef][]*objective
}

type statRef struct{ statType, key string }

func New(notify func(Event)) *Board {
	return &Board{notify: notify, scores: map[string]holderScores{}, teamOf: map[string]*Team{}, tracked: map[*objective]bool{}}
}

func (b *Board) emit(e Event) {
	if b.notify != nil {
		b.notify(e)
	}
}

func (b *Board) newID() InstanceID {
	b.nextID++
	return b.nextID
}

func (b *Board) find(name string, instance ...InstanceID) *objective {
	for _, o := range b.objectives {
		if o.Name == name && (len(instance) == 0 || o.ID == instance[0]) {
			return o
		}
	}
	return nil
}

func copyObjective(o *objective) Objective {
	out := o.Objective
	if o.Format != nil {
		format := *o.Format
		out.Format = &format
	}
	return out
}

func (b *Board) Objective(name string, instance ...InstanceID) (Objective, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	o := b.find(name, instance...)
	if o == nil {
		return Objective{}, false
	}
	return copyObjective(o), true
}

func (b *Board) Objectives() []Objective {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Objective, len(b.objectives))
	for i, o := range b.objectives {
		out[i] = copyObjective(o)
	}
	return out
}

func (b *Board) AddObjective(name string, criteria Criteria, displayName nbt.Tag) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.find(name) != nil {
		return false
	}
	b.objectives = append(b.objectives, &objective{Objective{
		ID:   b.newID(),
		Name: name, Criteria: criteria, DisplayName: displayName, Render: criteria.Render,
	}})
	b.countStatObjectives()
	b.dirty = true
	return true
}

func (b *Board) countStatObjectives() {
	n := 0
	b.byStat = nil
	for _, o := range b.objectives {
		if o.Criteria.StatType == "" {
			continue
		}
		n++
		if b.byStat == nil {
			b.byStat = map[statRef][]*objective{}
		}
		ref := statRef{o.Criteria.StatType, o.Criteria.StatKey}
		b.byStat[ref] = append(b.byStat[ref], o)
	}
	b.statObjectives.Store(int32(n))
}

func (b *Board) RemoveObjective(name string, instance ...InstanceID) (int, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	o := b.find(name, instance...)
	if o == nil {
		return len(b.objectives), false
	}
	b.objectives = slices.DeleteFunc(b.objectives, func(x *objective) bool { return x == o })
	for slot := range b.display {
		if b.display[slot] == o {
			b.setDisplay(DisplaySlot(slot), nil)
		}
	}
	for _, scores := range b.scores {
		delete(scores, o)
	}
	if b.tracked[o] {
		b.stopTracking(o)
	}
	b.countStatObjectives()
	b.dirty = true
	return len(b.objectives), true
}

func (b *Board) changed(o *objective) {
	if b.tracked[o] {
		b.emit(&ObjectiveEvent{Mode: ObjectiveChange, Objective: copyObjective(o)})
	}
	b.dirty = true
}

func (b *Board) SetDisplayName(name string, displayName nbt.Tag, instance ...InstanceID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if o := b.find(name, instance...); o != nil {
		o.DisplayName = displayName
		b.changed(o)
	}
}

func (b *Board) SetRenderType(name string, render RenderType, instance ...InstanceID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if o := b.find(name, instance...); o != nil {
		o.Render = render
		b.changed(o)
	}
}

func (b *Board) SetAutoUpdate(name string, autoUpdate bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if o := b.find(name); o != nil {
		o.AutoUpdate = autoUpdate
		b.changed(o)
	}
}

func (b *Board) SetObjectiveFormat(name string, format *NumberFormat) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if o := b.find(name); o != nil {
		o.Format = format
		b.changed(o)
	}
}

func (b *Board) Displayed(slot DisplaySlot) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if o := b.display[slot]; o != nil {
		return o.Name, true
	}
	return "", false
}

func (b *Board) SetDisplay(slot DisplaySlot, name string, instance ...InstanceID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	o := b.find(name, instance...)
	if len(instance) != 0 && o == nil {
		return
	}
	b.setDisplay(slot, o)
	b.dirty = true
}

func (b *Board) setDisplay(slot DisplaySlot, o *objective) {
	old := b.display[slot]
	b.display[slot] = o
	if old != o && old != nil {
		if b.slotCount(old) > 0 {
			b.emit(&DisplayEvent{Slot: slot, Objective: objectiveName(o)})
		} else {
			b.stopTracking(old)
		}
	}
	if o != nil {
		if b.tracked[o] {
			b.emit(&DisplayEvent{Slot: slot, Objective: o.Name})
		} else {
			b.startTracking(o)
		}
	}
}

func objectiveName(o *objective) string {
	if o == nil {
		return ""
	}
	return o.Name
}

func (b *Board) slotCount(o *objective) int {
	count := 0
	for _, shown := range b.display {
		if shown == o {
			count++
		}
	}
	return count
}

func (b *Board) startEvents(o *objective) []Event {
	events := []Event{&ObjectiveEvent{Mode: ObjectiveAdd, Objective: copyObjective(o)}}
	for slot, shown := range b.display {
		if shown == o {
			events = append(events, &DisplayEvent{Slot: DisplaySlot(slot), Objective: o.Name})
		}
	}
	for _, holder := range b.holders {
		if score, ok := b.scores[holder][o]; ok {
			events = append(events, &ScoreEvent{Holder: holder, Objective: o.Name, Score: copyScore(score)})
		}
	}
	return events
}

func (b *Board) startTracking(o *objective) {
	for _, e := range b.startEvents(o) {
		b.emit(e)
	}
	b.tracked[o] = true
}

func (b *Board) stopTracking(o *objective) {
	b.emit(&ObjectiveEvent{Mode: ObjectiveRemove, Objective: copyObjective(o)})
	for slot, shown := range b.display {
		if shown == o {
			b.emit(&DisplayEvent{Slot: DisplaySlot(slot), Objective: o.Name})
		}
	}
	delete(b.tracked, o)
}

func (b *Board) JoinEvents() []Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.joinEvents()
}

func (b *Board) WithView(send func([]Event)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	send(b.joinEvents())
}

func (b *Board) joinEvents() []Event {
	events := b.teamJoinEvents()
	var seen []*objective
	for _, o := range b.display {
		if o == nil || slices.Contains(seen, o) {
			continue
		}
		seen = append(seen, o)
		events = append(events, b.startEvents(o)...)
	}
	return events
}

func copyScore(s *Score) Score {
	out := *s
	if s.Format != nil {
		format := *s.Format
		out.Format = &format
	}
	return out
}

func (b *Board) scoreFor(holder string, o *objective) (score *Score, created bool) {
	scores, ok := b.scores[holder]
	if !ok {
		scores = holderScores{}
		b.scores[holder] = scores
		b.holders = append(b.holders, holder)
	}
	if score, ok := scores[o]; ok {
		return score, false
	}
	score = &Score{Locked: true}
	scores[o] = score
	b.dirty = true
	return score, true
}

func (b *Board) sendScore(holder string, o *objective, score *Score) {
	if b.tracked[o] {
		b.emit(&ScoreEvent{Holder: holder, Objective: o.Name, Score: copyScore(score)})
	}
	b.dirty = true
}

func (b *Board) set(holder string, display nbt.Tag, o *objective, score *Score, created bool, value int32) {
	changed := created
	if o.AutoUpdate && display != nil && !tagsEqual(display, score.Display) {
		score.Display = display
		changed = true
	}
	if score.Value != value {
		score.Value = value
		changed = true
	}
	if changed {
		b.sendScore(holder, o, score)
	}
}

func (b *Board) displays(holders []Holder, match func(*objective) bool) []nbt.Tag {
	b.mu.Lock()
	wanted := false
	for _, o := range b.objectives {
		if o.AutoUpdate && match(o) {
			wanted = true
			break
		}
	}
	b.mu.Unlock()
	if !wanted {
		return nil
	}
	out := make([]nbt.Tag, len(holders))
	for i, h := range holders {
		if h.Display != nil {
			out[i] = h.Display()
		}
	}
	return out
}

func named(names ...string) func(*objective) bool {
	return func(o *objective) bool { return slices.Contains(names, o.Name) }
}

func displayAt(displays []nbt.Tag, i int) nbt.Tag {
	if displays == nil {
		return nil
	}
	return displays[i]
}

func (b *Board) Score(holder, objective string, instance ...InstanceID) (Score, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	o := b.find(objective, instance...)
	if o == nil {
		return Score{}, false
	}
	score, ok := b.scores[holder][o]
	if !ok {
		return Score{}, false
	}
	return copyScore(score), true
}

func (b *Board) Update(holders []Holder, objective string, change func(int32) int32) int64 {
	displays := b.displays(holders, named(objective))
	b.mu.Lock()
	defer b.mu.Unlock()
	o := b.find(objective)
	if o == nil {
		return 0
	}
	var sum int64
	for i, holder := range holders {
		score, created := b.scoreFor(holder.Name, o)
		value := change(score.Value)
		b.set(holder.Name, displayAt(displays, i), o, score, created, value)
		sum += int64(value)
	}
	return sum
}

func (b *Board) Store(holders []Holder, objective string, value int32, instance ...InstanceID) error {
	displays := b.displays(holders, named(objective))
	b.mu.Lock()
	defer b.mu.Unlock()
	o := b.find(objective, instance...)
	if o == nil {
		return nil
	}
	for i, holder := range holders {
		score, created := b.scoreFor(holder.Name, o)
		if o.Criteria.ReadOnly {
			return ErrReadOnlyScore
		}
		b.set(holder.Name, displayAt(displays, i), o, score, created, value)
	}
	return nil
}

var ErrReadOnlyScore = errors.New("cannot modify read-only score")

func (b *Board) Operation(targets []Holder, targetObjective string, sources []Holder, sourceObjective string,
	swap bool, op func(a, b int32) (int32, int32, error)) (int64, error) {
	targetDisplays := b.displays(targets, named(targetObjective))
	sourceDisplays := b.displays(sources, named(sourceObjective))
	b.mu.Lock()
	defer b.mu.Unlock()
	to, so := b.find(targetObjective), b.find(sourceObjective)
	if to == nil || so == nil {
		return 0, nil
	}
	var sum int64
	for ti, target := range targets {
		score, created := b.scoreFor(target.Name, to)
		for si, source := range sources {
			sourceScore, sourceCreated := b.scoreFor(source.Name, so)
			before := sourceScore.Value
			a, s, err := op(score.Value, before)
			if err != nil {
				return sum, err
			}
			b.set(target.Name, displayAt(targetDisplays, ti), to, score, created, a)
			if swap || s != before {
				if so.Criteria.ReadOnly {
					return sum, ErrReadOnlyScore
				}
				b.set(source.Name, displayAt(sourceDisplays, si), so, sourceScore, sourceCreated, s)
			}
		}
		sum += int64(score.Value)
	}
	return sum, nil
}

func (b *Board) Enable(holders []Holder, objective string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	o := b.find(objective)
	if o == nil {
		return 0
	}
	count := 0
	for _, holder := range holders {
		score, created := b.scoreFor(holder.Name, o)
		if !score.Locked {
			continue
		}
		score.Locked = false
		if created {
			b.sendScore(holder.Name, o, score)
		}
		b.dirty = true
		count++
	}
	return count
}

func (b *Board) Trigger(holder Holder, objective string, change func(int32) int32) (int32, bool) {
	displays := b.displays([]Holder{holder}, named(objective))
	b.mu.Lock()
	defer b.mu.Unlock()
	o := b.find(objective)
	if o == nil {
		return 0, false
	}
	score, ok := b.scores[holder.Name][o]
	if !ok || score.Locked {
		return 0, false
	}
	score.Locked = true
	b.dirty = true
	value := change(score.Value)
	b.set(holder.Name, displayAt(displays, 0), o, score, false, value)
	return value, true
}

func (b *Board) SetScoreDisplay(holders []Holder, objective string, display nbt.Tag) {
	b.mu.Lock()
	defer b.mu.Unlock()
	o := b.find(objective)
	if o == nil {
		return
	}
	for _, holder := range holders {
		score, created := b.scoreFor(holder.Name, o)
		if created || !tagsEqual(display, score.Display) {
			score.Display = display
			b.sendScore(holder.Name, o, score)
		}
	}
}

func (b *Board) SetScoreFormat(holders []Holder, objective string, format *NumberFormat, instance ...InstanceID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	o := b.find(objective, instance...)
	if o == nil {
		return
	}
	for _, holder := range holders {
		score, _ := b.scoreFor(holder.Name, o)
		score.Format = format
		b.sendScore(holder.Name, o, score)
	}
}

func (b *Board) ResetAll(holders []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, holder := range holders {
		b.removeHolder(holder)
	}
}

func (b *Board) EntityRemoved(holder string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.removeHolder(holder)
	b.leave(holder)
}

func (b *Board) removeHolder(holder string) {
	if _, ok := b.scores[holder]; !ok {
		return
	}
	delete(b.scores, holder)
	b.holders = slices.DeleteFunc(b.holders, func(h string) bool { return h == holder })
	b.emit(&ResetEvent{Holder: holder})
	b.dirty = true
}

func (b *Board) Reset(holders []string, objective string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	o := b.find(objective)
	if o == nil {
		return
	}
	for _, holder := range holders {
		b.resetOne(holder, o)
	}
}

func (b *Board) resetOne(holder string, o *objective) {
	scores, ok := b.scores[holder]
	if !ok {
		return
	}
	_, had := scores[o]
	delete(scores, o)
	if len(scores) == 0 {
		b.removeHolder(holder)
	} else if had {
		if b.tracked[o] {
			b.emit(&ResetEvent{Holder: holder, Objective: o.Name})
		}
		b.dirty = true
	}
}

func (b *Board) Holders() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.holders)
}

type HolderScore struct {
	Objective Objective
	Value     int32
}

func (b *Board) HolderScores(holder string) []HolderScore {
	b.mu.Lock()
	defer b.mu.Unlock()
	scores := b.scores[holder]
	var out []HolderScore
	for _, o := range b.objectives {
		if score, ok := scores[o]; ok {
			out = append(out, HolderScore{Objective: copyObjective(o), Value: score.Value})
		}
	}
	return out
}

func tagsEqual(a, b nbt.Tag) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return reflect.DeepEqual(a, b)
}

func (b *Board) UpdateCriteria(criteria string, holder Holder, change func(int32) int32) {
	displays := b.displays([]Holder{holder}, func(o *objective) bool { return o.Criteria.Name == criteria })
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, o := range b.objectives {
		if o.Criteria.Name != criteria {
			continue
		}
		score, created := b.scoreFor(holder.Name, o)
		b.set(holder.Name, displayAt(displays, 0), o, score, created, change(score.Value))
	}
}

func (b *Board) CountsStats() bool { return b.statObjectives.Load() > 0 }

func (b *Board) CountsStat(statType, key string) bool {
	if b.statObjectives.Load() == 0 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.byStat[statRef{statType, key}]) > 0
}

func (b *Board) UpdateStat(statType, key string, holder Holder, change func(int32) int32) {
	if b.statObjectives.Load() == 0 {
		return
	}
	ref := statRef{statType, key}
	displays := b.displays([]Holder{holder}, func(o *objective) bool { return slices.Contains(b.byStat[ref], o) })
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, o := range b.byStat[ref] {
		score, created := b.scoreFor(holder.Name, o)
		b.set(holder.Name, displayAt(displays, 0), o, score, created, change(score.Value))
	}
}
