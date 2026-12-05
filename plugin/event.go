package plugin

import "reflect"

// Event is a pointer to one of this package's *Event structs; it fires on the tick goroutine unless its doc says otherwise.
type Event interface{ event() }

// Base is embedded in every event.
type Base struct{}

func (Base) event() {}

// Cancellable is embedded in every event that can be cancelled.
type Cancellable struct {
	Base
	cancelled bool
}

func (c *Cancellable) Cancelled() bool     { return c.cancelled }
func (c *Cancellable) SetCancelled(v bool) { c.cancelled = v }

// Priority orders a type's listeners: Lowest runs first, Monitor last.
type Priority int8

const (
	Lowest Priority = iota - 2
	Low
	Normal
	High
	Highest
	Monitor
)

// ListenOptions are a listener's priority and filter.
type ListenOptions struct {
	Priority Priority
	// IgnoreCancelled skips the listener for an event a listener before it cancelled.
	IgnoreCancelled bool
}

// Listener is a registered listener.
type Listener interface {
	// Unregister removes it; it is removed anyway when the plugin is disabled.
	Unregister()
}

// Listen registers fn for events of type E, at Normal priority unless opts say otherwise.
func Listen[E any, P interface {
	*E
	Event
}](s Server, fn func(P), opts ...ListenOptions) Listener {
	o := ListenOptions{Priority: Normal}
	if len(opts) > 0 {
		o = opts[0]
	}
	return s.Events().Register(reflect.TypeFor[P](), func(e Event) { fn(e.(P)) }, o)
}

// DefineEvent makes E, a struct of the plugin's own that embeds Base or Cancellable and is
// named ...Event, an event type that plugins can fire.
func DefineEvent[E any, P interface {
	*E
	Event
}](s Server) {
	s.Events().Define(reflect.TypeFor[P]())
}
