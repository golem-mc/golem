package server

import (
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func (c *client) WaypointIcon() player.LocatorIcon { return c.player.LocatorIcon() }

func (c *client) SetWaypointIcon(icon player.LocatorIcon) {
	c.player.SetLocatorIcon(icon)
	c.retrackWaypoints()
}

func (c *client) CarriesWaypoint() bool { return true }

func (c *client) TransmitsWaypoint() bool {
	var transmit float64
	c.player.Attributes(func(a *player.Attributes) {
		transmit = a.Value(registry.AttributeWaypointTransmitRange)
	})
	return transmit > 0
}

// locatorBar is the waypoint state of a living entity; listed mirrors vanilla's mutateIcon re-tracking it.
type locatorBar struct {
	icon   player.LocatorIcon
	listed bool
}

func (l *locatorBar) put(tag nbt.CompoundTag) {
	if l.icon.HasData() {
		tag.Set("locator_bar_icon", l.icon.Tag())
	}
}

func (l *locatorBar) load(compound nbt.Compound) {
	l.icon = player.LocatorIcon{}
	if icon, ok := nbt.Get[nbt.Compound](compound, "locator_bar_icon"); ok {
		l.icon = player.LocatorIconFromTag(icon)
	}
}

// withWaypoint runs fn on the entity's locator bar and transmit range under its kind's lock.
func (e *entitySnapshot) withWaypoint(fn func(l *locatorBar, transmit float64)) bool {
	transmit := func(a *player.Attributes) float64 {
		if a == nil {
			return 0
		}
		return a.Value(registry.AttributeWaypointTransmitRange)
	}
	switch ref := e.ref.(type) {
	case *mobEntity:
		e.srv.mobsMu.Lock()
		defer e.srv.mobsMu.Unlock()
		fn(&ref.locator, transmit(ref.mob.Attributes()))
	case *armorStandEntity:
		e.srv.armorStandsMu.Lock()
		defer e.srv.armorStandsMu.Unlock()
		fn(&ref.locator, transmit(ref.stand.Attributes()))
	case *mannequinEntity:
		e.srv.mannequinsMu.Lock()
		defer e.srv.mannequinsMu.Unlock()
		fn(&ref.locator, transmit(ref.mannequin.Attributes))
	default:
		return false
	}
	return true
}

func (e *entitySnapshot) CarriesWaypoint() bool { return e.withWaypoint(func(*locatorBar, float64) {}) }

func (e *entitySnapshot) WaypointIcon() (icon player.LocatorIcon) {
	e.withWaypoint(func(l *locatorBar, _ float64) { icon = l.icon })
	return icon
}

func (e *entitySnapshot) SetWaypointIcon(icon player.LocatorIcon) {
	e.withWaypoint(func(l *locatorBar, _ float64) { l.icon, l.listed = icon, true })
}

func (e *entitySnapshot) TransmitsWaypoint() (transmits bool) {
	e.withWaypoint(func(l *locatorBar, transmit float64) { transmits = transmit > 0 || l.listed })
	return transmits
}
