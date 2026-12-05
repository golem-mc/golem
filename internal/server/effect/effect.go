package effect

import (
	"math/bits"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

const Infinite = -1

type Instance struct {
	ID        int32
	Amplifier int32
	Duration  int32
	Ambient   bool
	Visible   bool
	ShowIcon  bool
	Hidden    *Instance
}

func FromSpec(spec registry.EffectSpec) (Instance, bool) {
	id, ok := registry.MobEffectID(spec.Effect)
	if !ok {
		return Instance{}, false
	}
	return New(id, spec.Duration, spec.Amplifier, spec.Ambient, spec.ShowParticles, spec.ShowIcon), true
}

func FromWireSpec(spec protocol.PotionEffectSpec) Instance {
	in := New(spec.ID, spec.Duration, spec.Amplifier, spec.Ambient, spec.ShowParticles, spec.ShowIcon)
	if spec.Hidden != nil {
		hidden := FromWireSpec(*spec.Hidden)
		in.Hidden = &hidden
	}
	return in
}

func WireSpec(in Instance) protocol.PotionEffectSpec {
	spec := protocol.PotionEffectSpec{ID: in.ID, Amplifier: in.Amplifier, Duration: in.Duration,
		Ambient: in.Ambient, ShowParticles: in.Visible, ShowIcon: in.ShowIcon}
	if in.Hidden != nil {
		hidden := WireSpec(*in.Hidden)
		spec.Hidden = &hidden
	}
	return spec
}

func Clone(in Instance) Instance {
	if in.Hidden == nil {
		return in
	}
	return Instance{ID: in.ID, Duration: in.Duration, Amplifier: in.Amplifier,
		Ambient: in.Ambient, Visible: in.Visible, ShowIcon: in.ShowIcon,
		Hidden: cloneInstance(in.Hidden)}
}

func New(id, duration, amplifier int32, ambient, visible, showIcon bool) Instance {
	return Instance{
		ID: id, Duration: duration, Amplifier: min(max(amplifier, 0), 255),
		Ambient: ambient, Visible: visible, ShowIcon: showIcon,
	}
}

func (in *Instance) IsInfinite() bool { return in.Duration == Infinite }

func (in *Instance) shorterThan(other *Instance) bool {
	return !in.IsInfinite() && (in.Duration < other.Duration || other.IsInfinite())
}

func (in *Instance) copyDetails(from *Instance) {
	in.Duration, in.Amplifier = from.Duration, from.Amplifier
	in.Ambient, in.Visible, in.ShowIcon = from.Ambient, from.Visible, from.ShowIcon
}

func (in *Instance) detached() *Instance {
	c := &Instance{ID: in.ID}
	c.copyDetails(in)
	return c
}

func (in *Instance) update(takeOver *Instance) bool {
	changed := false
	if takeOver.Amplifier > in.Amplifier {
		if takeOver.shorterThan(in) {
			prev := in.Hidden
			in.Hidden = in.detached()
			in.Hidden.Hidden = prev
		}
		in.Amplifier = takeOver.Amplifier
		in.Duration = takeOver.Duration
		changed = true
	} else if in.shorterThan(takeOver) {
		switch {
		case takeOver.Amplifier == in.Amplifier:
			in.Duration = takeOver.Duration
			changed = true
		case in.Hidden == nil:
			in.Hidden = takeOver.detached()
		default:
			in.Hidden.update(takeOver)
		}
	}
	if !takeOver.Ambient && in.Ambient || changed {
		in.Ambient = takeOver.Ambient
		changed = true
	}
	if takeOver.Visible != in.Visible {
		in.Visible = takeOver.Visible
		changed = true
	}
	if takeOver.ShowIcon != in.ShowIcon {
		in.ShowIcon = takeOver.ShowIcon
		changed = true
	}
	return changed
}

func (in *Instance) tickDown() {
	if in.Hidden != nil {
		in.Hidden.tickDown()
	}
	if !in.IsInfinite() && in.Duration != 0 {
		in.Duration--
	}
}

func (in *Instance) downgrade() bool {
	if in.Duration == 0 && in.Hidden != nil {
		in.copyDetails(in.Hidden)
		in.Hidden = in.Hidden.Hidden
		return true
	}
	return false
}

func ShouldApply(id, tickCount, amplifier int32) bool {
	var interval int32
	switch id {
	case poison:
		interval = 25
	case wither:
		interval = 40
	case regeneration:
		interval = 50
	case hunger, absorption:
		return true
	default:
		return registry.MobEffectOf(id).Instant && tickCount >= 1
	}

	if interval >>= amplifier & 31; interval > 0 {
		return tickCount%interval == 0
	}
	return true
}

const (
	poison       = registry.MobEffectPoison
	wither       = registry.MobEffectWither
	regeneration = registry.MobEffectRegeneration
	hunger       = registry.MobEffectHunger
	absorption   = registry.MobEffectAbsorption
)

type ChangeKind uint8

const (
	Added ChangeKind = iota

	Updated

	Removed
)

type Change struct {
	Kind     ChangeKind
	Instance Instance

	DurationOnly bool
}

type Set struct {
	active [64]*Instance
	mask   uint64
}

func (s *Set) Add(in Instance) (Change, bool) {
	if uint32(in.ID) >= uint32(len(s.active)) {
		return Change{}, false
	}
	cur := s.active[in.ID]
	if cur == nil {
		added := cloneInstance(&in)
		s.active[in.ID] = added
		s.mask |= uint64(1) << in.ID
		return Change{Kind: Added, Instance: *cloneInstance(added)}, true
	}
	if cur.update(&in) {
		return Change{Kind: Updated, Instance: *cloneInstance(cur)}, true
	}
	return Change{}, false
}

func (s *Set) Remove(id int32) (Change, bool) {
	if uint32(id) >= uint32(len(s.active)) || s.active[id] == nil {
		return Change{}, false
	}
	in := s.active[id]
	s.active[id] = nil
	s.mask &^= uint64(1) << id
	return Change{Kind: Removed, Instance: *cloneInstance(in)}, true
}

func (s *Set) Clear() []Change {
	var changes []Change
	for mask := s.mask; mask != 0; mask &= mask - 1 {
		id := int32(bits.TrailingZeros64(mask))
		ch, _ := s.Remove(id)
		changes = append(changes, ch)
	}
	return changes
}

func (s *Set) Get(id int32) (Instance, bool) {
	if uint32(id) >= uint32(len(s.active)) || s.active[id] == nil {
		return Instance{}, false
	}
	return *cloneInstance(s.active[id]), true
}

func (s *Set) Amplifier(id int32) (int32, bool) {
	if uint32(id) >= uint32(len(s.active)) || s.active[id] == nil {
		return 0, false
	}
	return s.active[id].Amplifier, true
}

func (s *Set) Clone() Set {
	out := Set{mask: s.mask}
	for mask := s.mask; mask != 0; mask &= mask - 1 {
		id := bits.TrailingZeros64(mask)
		out.active[id] = cloneInstance(s.active[id])
	}
	return out
}

func cloneInstance(in *Instance) *Instance {
	copied := *in
	if in.Hidden != nil {
		copied.Hidden = cloneInstance(in.Hidden)
	}
	return &copied
}

func (s *Set) All() []Instance {

	if s.mask == 0 {
		return []Instance{}
	}
	return s.all()
}

func (s *Set) all() []Instance {
	all := make([]Instance, 0, bits.OnesCount64(s.mask))
	for mask := s.mask; mask != 0; mask &= mask - 1 {
		all = append(all, *cloneInstance(s.active[bits.TrailingZeros64(mask)]))
	}
	return all
}

func (s *Set) ParticleAmbience(previous bool) bool {
	if s.mask == 0 {
		return previous
	}
	for mask := s.mask; mask != 0; mask &= mask - 1 {
		in := s.active[bits.TrailingZeros64(mask)]
		if in.Visible && !in.Ambient {
			return false
		}
	}
	return true
}

func (s *Set) Tick(age int32, apply func(in *Instance) bool) []Change {
	var changes []Change
	for mask := s.mask; mask != 0; mask &= mask - 1 {
		id := int32(bits.TrailingZeros64(mask))
		in := s.active[id]
		keep, downgraded := in.tick(age, apply)
		if downgraded {
			changes = append(changes, Change{Kind: Updated, Instance: *cloneInstance(in)})
		}
		if !keep {
			s.active[id] = nil
			s.mask &^= uint64(1) << id
			changes = append(changes, Change{Kind: Removed, Instance: *cloneInstance(in)})
			continue
		}
		if in.Duration%600 == 0 {
			changes = append(changes, Change{Kind: Updated, Instance: *cloneInstance(in), DurationOnly: true})
		}
	}
	return changes
}

func (in *Instance) tick(age int32, apply func(in *Instance) bool) (keep, downgraded bool) {
	if !in.IsInfinite() && in.Duration <= 0 {
		return false, false
	}
	tickCount := in.Duration
	if in.IsInfinite() {
		tickCount = age
	}
	if ShouldApply(in.ID, tickCount, in.Amplifier) && !apply(in) {
		return false, false
	}
	in.tickDown()
	downgraded = in.downgrade()
	return in.IsInfinite() || in.Duration > 0, downgraded
}

type Particle struct {
	Type  string
	Color int32
}

const ambientAlpha = 38

func Particles(active []Instance) ([]Particle, bool) {
	var particles []Particle
	ambient := true
	for _, in := range active {
		if !in.Visible {
			continue
		}
		ambient = ambient && in.Ambient
		props := registry.MobEffectOf(in.ID)
		if props.Particle != "" {
			particles = append(particles, Particle{Type: props.Particle})
			continue
		}
		alpha := int32(255)
		if in.Ambient {
			alpha = ambientAlpha
		}
		particles = append(particles, Particle{Type: "minecraft:entity_effect", Color: alpha<<24 | props.Color&0xFFFFFF})
	}
	return particles, ambient
}
