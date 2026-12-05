package management

import (
	"encoding/json"
	"slices"
)

type listService[T, K, O any] struct {
	name      string
	list      func() []T
	out       func(T) O
	same      func(a, b T) bool
	parse     func(raw json.RawMessage, set bool) ([]T, error)
	parseKeys func(raw json.RawMessage) ([]K, error)
	key       func(T) K
	put       func(c *conn, t T) func()
	remove    func(c *conn, k K)
	clear     func(c *conn)
	settle    func(c *conn)
}

func (l listService[T, K, O]) register(m map[string]method) {
	if l.settle == nil {
		l.settle = func(*conn) {}
	}
	reply := func() (any, error) { return mapSlice(l.list(), l.out), nil }
	contains := func(list []T, t T) bool { return slices.ContainsFunc(list, func(o T) bool { return l.same(o, t) }) }
	putAll := func(c *conn, in, current []T, dedupe bool) {
		var later []func()
		for i, t := range in {
			if dedupe && (contains(current, t) || contains(in[:i], t)) {
				continue
			}
			if f := l.put(c, t); f != nil {
				later = append(later, f)
			}
		}
		for _, f := range later {
			f()
		}
	}
	m[l.name] = method{run: func(*conn, json.RawMessage) (any, error) { return reply() }}
	m[l.name+"/add"] = method{run: func(c *conn, p json.RawMessage) (any, error) {
		in, err := l.parse(p, false)
		if err != nil {
			return nil, err
		}
		putAll(c, in, nil, false)
		return reply()
	}}
	m[l.name+"/remove"] = method{run: func(c *conn, p json.RawMessage) (any, error) {
		keys, err := l.parseKeys(p)
		if err != nil {
			return nil, err
		}
		for _, k := range keys {
			l.remove(c, k)
		}
		l.settle(c)
		return reply()
	}}
	m[l.name+"/set"] = method{run: func(c *conn, p json.RawMessage) (any, error) {
		final, err := l.parse(p, true)
		if err != nil {
			return nil, err
		}
		current := l.list()
		for _, t := range current {
			if !contains(final, t) {
				l.remove(c, l.key(t))
			}
		}
		putAll(c, final, current, true)
		l.settle(c)
		return reply()
	}}
	m[l.name+"/clear"] = method{run: func(c *conn, _ json.RawMessage) (any, error) {
		l.clear(c)
		return reply()
	}}
}

func mapSlice[X, T any](in []X, f func(X) T) []T {
	out := make([]T, len(in))
	for i, x := range in {
		out[i] = f(x)
	}
	return out
}
