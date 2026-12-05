package rules

import (
	"slices"
	"strconv"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type AdventureTarget struct {
	State   uint16
	ReadNBT func() nbt.Compound
}

func CanPlaceOnInAdventureMode(stack protocol.ItemStack, target AdventureTarget) bool {
	predicates, _ := stack.CanPlaceOn()
	return predicatesMatch(predicates, target)
}

func CanBreakInAdventureMode(stack protocol.ItemStack, target AdventureTarget) bool {
	predicates, _ := stack.CanBreak()
	return predicatesMatch(predicates, target)
}

func BlockActionRestricted(mode int32, mainHand protocol.ItemStack, target AdventureTarget) bool {
	switch {
	case ModeMayBuild(mode):
		return false
	case mode == protocol.GameModeSpectator:
		return true
	default:
		return mainHand.Empty() || !CanBreakInAdventureMode(mainHand, target)
	}
}

func MayUseItemAt(mode int32, held protocol.ItemStack, target AdventureTarget) bool {
	switch {
	case mode == protocol.GameModeSpectator:
		return false
	case ModeMayBuild(mode):
		return true
	default:
		return !held.Empty() && CanPlaceOnInAdventureMode(held, target)
	}
}

func predicatesMatch(predicates []protocol.BlockPredicate, target AdventureTarget) bool {
	name, rawProps, ok := registry.BlockStateName(target.State)
	if !ok {
		return false
	}
	props := registry.ParseStateProps(rawProps)
	var tag nbt.Compound
	read := false
	for _, predicate := range predicates {
		if !predicateMatches(predicate, name, props) {
			continue
		}
		if predicate.NBT == nil {
			return true
		}
		if !read {
			read = true
			if target.ReadNBT != nil {
				tag = target.ReadNBT()
			}
		}
		if tag != nil && nbt.Matches(predicate.NBT, tag) {
			return true
		}
	}
	return false
}

func predicateMatches(predicate protocol.BlockPredicate, name string, props map[string]string) bool {
	if !blockSetMatches(predicate.Blocks, name) {
		return false
	}
	for _, matcher := range predicate.Props {
		if !propMatcherMatches(name, matcher, props) {
			return false
		}
	}
	return true
}

func blockSetMatches(set protocol.BlockPredicateSet, name string) bool {
	if !set.Present {
		return true
	}
	if set.Tag != "" {
		return registry.BlockInTag(name, registry.Qualify(set.Tag))
	}
	id, ok := registry.BlockIDs[name]
	return ok && slices.Contains(set.Inline, id)
}

func blockSetMatchesBlock(set protocol.BlockPredicateSet, b registry.Block) bool {
	if !set.Present {
		return true
	}
	if set.Tag != "" {
		return b.InTag(registry.BlockTagOf(registry.Qualify(set.Tag)))
	}
	return slices.Contains(set.Inline, int32(b))
}

type propKind int

const (
	propInteger propKind = iota
	propBoolean
	propEnum
)

func classifyProperty(values []string) propKind {
	boolean, integer := true, true
	for _, v := range values {
		if v != "true" && v != "false" {
			boolean = false
		}
		if _, err := strconv.Atoi(v); err != nil {
			integer = false
		}
	}
	switch {
	case boolean:
		return propBoolean
	case integer:
		return propInteger
	default:
		return propEnum
	}
}

func propertyRank(kind propKind, values []string, value string) (int, bool) {
	switch kind {
	case propBoolean:
		switch value {
		case "false":
			return 0, true
		case "true":
			return 1, true
		default:
			return 0, false
		}
	case propInteger:
		n, err := strconv.Atoi(value)
		if err != nil {
			return 0, false
		}
		low, err := strconv.Atoi(values[0])
		if err != nil {
			return 0, false
		}
		high := low
		for _, v := range values[1:] {
			bound, err := strconv.Atoi(v)
			if err != nil {
				continue
			}
			low, high = min(low, bound), max(high, bound)
		}
		if n < low || n > high {
			return 0, false
		}
		return n, true
	default:
		for i, v := range values {
			if v == value {
				return i, true
			}
		}
		return 0, false
	}
}

func propMatcherMatches(block string, matcher protocol.BlockPredicateProp, props map[string]string) bool {
	value, has := props[matcher.Name]
	if !has {
		return false
	}
	values, ok := registry.BlockPropertyOrder(block, matcher.Name)
	if !ok {
		return false
	}
	kind := classifyProperty(values)
	rank, ok := propertyRank(kind, values, value)
	if !ok {
		return false
	}
	if !matcher.Ranged {
		want, ok := propertyRank(kind, values, matcher.Value)
		return ok && rank == want
	}
	if matcher.Min != "" {
		bound, ok := propertyRank(kind, values, matcher.Min)
		if !ok || rank < bound {
			return false
		}
	}
	if matcher.Max != "" {
		bound, ok := propertyRank(kind, values, matcher.Max)
		if !ok || rank > bound {
			return false
		}
	}
	return true
}
