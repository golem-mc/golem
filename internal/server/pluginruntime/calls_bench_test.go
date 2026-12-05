package pluginruntime

import (
	"reflect"
	"testing"

	"github.com/golem-mc/golem/plugin"
)

func benchRuntime() *Runtime {
	return New(nil, func(*Host) plugin.Server { return nil })
}

func BenchmarkStartTickIdle(b *testing.B) {
	r := benchRuntime()
	for b.Loop() {
		r.StartTick()
	}
}

func BenchmarkStartTickPosted(b *testing.B) {
	r := benchRuntime()
	for b.Loop() {
		r.Post(func() {})
		r.StartTick()
	}
}

func BenchmarkFireOneListener(b *testing.B) {
	r := New([]plugin.Registration{{Name: "p", Plugin: enablePlugin{enable: func() error { return nil }}}},
		func(*Host) plugin.Server { return nil })
	r.Load()
	r.Enable()
	host := r.hosts[0]
	cases := []struct {
		name string
		ev   plugin.Event
	}{
		{"physics", &plugin.BlockPhysicsEvent{}},
		{"explode0", &plugin.BlockExplodeEvent{}},
		{"explode300", &plugin.BlockExplodeEvent{Blocks: make([]plugin.Block, 300)}},
	}
	r.bus.listeners = map[reflect.Type][]*pluginListener{}
	for _, c := range cases {
		t := reflect.TypeOf(c.ev)
		r.bus.listeners[t] = []*pluginListener{{host: host, t: t, fn: func(plugin.Event) {}}}
		r.bus.updateMask(t)
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				r.bus.fire(c.ev)
			}
		})
	}
}

func BenchmarkOnTick(b *testing.B) {
	r := benchRuntime()
	r.BindTick()
	for b.Loop() {
		r.OnTick()
	}
}
