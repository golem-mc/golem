package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

type locatedKey struct {
	slot, enchantment string
	group             int
}

type LocatedState struct {
	active map[locatedKey][]LocatedAction
}

func (s *LocatedState) Step(slot string, stack protocol.ItemStack, ctx *EnchContext, restart bool) (apply, remove []LocatedAction) {
	if restart || stack.Empty() || broken(stack) {
		remove = s.Stop(slot)
	}
	if stack.Empty() || broken(stack) {
		return nil, remove
	}

	var here EnchContext
	var wasActive bool
	var enchBuf [4]enchInstance
	for _, ench := range enchantsOnInto(enchBuf[:0], stack) {
		if !ench.def.MatchesSlot(slot) {
			continue
		}
		here = *ctx
		here.Level, here.Tool = ench.level, stack
		entries := ench.def.Effects.LocationChanged
		for i := 0; i < len(entries); {
			group := entries[i].Group
			end := i
			for end < len(entries) && entries[end].Group == group {
				end++
			}
			key := locatedKey{slot, ench.def.Name, group}
			held, was := s.active[key]
			wasActive = was
			here.Active = &wasActive
			matched := enchCondition(entries[i].Requires, &here)
			switch {
			case matched && was && len(held) > 0 && held[0].Level == ench.level:
				apply = append(apply, held...)
			case matched:
				now := make([]LocatedAction, 0, end-i)
				for _, entry := range entries[i:end] {
					if entry.Attribute != nil {
						now = append(now, LocatedAction{Slot: slot, Enchantment: ench.def.Name, Level: ench.level, Entry: entry})
						continue
					}
					entry.Effect.Each(func(e registry.EnchEntityEffect) {
						one := entry
						one.Effect = e
						now = append(now, LocatedAction{Slot: slot, Enchantment: ench.def.Name, Level: ench.level, Entry: one})
					})
				}
				if len(now) == 0 {
					if was {
						delete(s.active, key)
						remove = append(remove, held...)
					}
					break
				}
				if s.active == nil {
					s.active = map[locatedKey][]LocatedAction{}
				}
				s.active[key] = now
				start := len(apply)
				apply = append(apply, now...)
				for j := start; !was && j < len(apply); j++ {
					apply[j].Became = true
				}
			case was:
				delete(s.active, key)
				remove = append(remove, held...)
			}
			i = end
		}
	}
	return apply, remove
}

func (s *LocatedState) Stop(slot string) (remove []LocatedAction) {
	if len(s.active) == 0 {
		return nil
	}
	for key, held := range s.active {
		if key.slot == slot {
			remove = append(remove, held...)
			delete(s.active, key)
		}
	}
	return remove
}

func (s *LocatedState) Empty() bool { return len(s.active) == 0 }
