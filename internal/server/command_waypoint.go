package server

import (
	"github.com/golem-mc/golem/internal/server/player"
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

func (e *entitySnapshot) CarriesWaypoint() bool {
	_, ok := e.ref.(*mobEntity)
	return ok
}

func (e *entitySnapshot) WaypointIcon() player.LocatorIcon {
	ref, ok := e.ref.(*mobEntity)
	if !ok {
		return player.LocatorIcon{}
	}
	e.srv.mobsMu.Lock()
	defer e.srv.mobsMu.Unlock()
	return ref.locatorIcon
}

func (e *entitySnapshot) SetWaypointIcon(icon player.LocatorIcon) {
	if ref, ok := e.ref.(*mobEntity); ok {
		e.srv.mobsMu.Lock()
		ref.locatorIcon = icon
		e.srv.mobsMu.Unlock()
	}
}

func (e *entitySnapshot) TransmitsWaypoint() bool {
	ref, ok := e.ref.(*mobEntity)
	if !ok {
		return false
	}
	e.srv.mobsMu.Lock()
	defer e.srv.mobsMu.Unlock()
	a := ref.mob.Attributes()
	return a != nil && a.Value(registry.AttributeWaypointTransmitRange) > 0
}
