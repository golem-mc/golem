package rules

import "github.com/golem-mc/golem/registry"

func DebugStickSelect(state uint16, current string, backward bool) (prop, value string, ok bool) {
	name, raw, known := registry.BlockStateName(state)
	names := registry.BlockPropertyNames(name)
	if !known || len(names) == 0 {
		return "", "", false
	}
	prop = relative(names, current, backward)
	return prop, registry.ParseStateProps(raw)[prop], true
}

func DebugStickCycle(state uint16, prop string, backward bool) (newState uint16, usedProp, value string, ok bool) {
	name, raw, known := registry.BlockStateName(state)
	names := registry.BlockPropertyNames(name)
	if !known || len(names) == 0 {
		return state, "", "", false
	}
	order, has := registry.BlockPropertyOrder(name, prop)
	if !has {
		prop = names[0]
		order, _ = registry.BlockPropertyOrder(name, prop)
	}
	props := registry.ParseStateProps(raw)
	value = relative(order, props[prop], backward)
	props[prop] = value
	newState, _ = registry.FindState(name, props)
	return newState, prop, value, true
}

func relative(list []string, current string, backward bool) string {
	at := -1
	for i, s := range list {
		if s == current {
			at = i
			break
		}
	}
	n := len(list)
	switch {
	case backward && at < 0:
		return list[n-1]
	case backward:
		return list[(at+n-1)%n]
	case at < 0:
		return list[0]
	default:
		return list[(at+1)%n]
	}
}
