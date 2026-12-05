package scoreboard

type Samples struct {
	Health, Food, Air, Armor, XP, Level int32
}

type Sampler struct {
	last    Samples
	written bool
}

func (s *Sampler) Reset() { *s = Sampler{} }

func (s *Sampler) Apply(b *Board, holder func() Holder, now Samples) {
	set := func(criteria string, last *int32, value int32) {
		if s.written && *last == value {
			return
		}
		*last = value
		b.UpdateCriteria(criteria, holder(), func(int32) int32 { return value })
	}
	set("health", &s.last.Health, now.Health)
	set("food", &s.last.Food, now.Food)
	set("air", &s.last.Air, now.Air)
	set("armor", &s.last.Armor, now.Armor)
	set("xp", &s.last.XP, now.XP)
	set("level", &s.last.Level, now.Level)
	s.written = true
}
