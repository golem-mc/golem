package server

import (
	"github.com/golem-mc/golem/internal/protocol"
)

const SmithingRecipeErrorProperty = 0

func (c *client) sendSmithingError(view windowView) error {
	if view.kind != windowSmithing || view.w == nil {
		return nil
	}
	state, moved := view.w.SmithingErrorMoved()
	if !moved {
		return nil
	}
	return c.sendContainerProperty(view, SmithingRecipeErrorProperty, state)
}

func (c *client) smithingTakeEvent(view windowView) error {
	if view.w.virtual {
		return nil
	}
	payload := worldEvent(protocol.WorldEventSmithingUse, view.w.x, view.w.y, view.w.z, 0)
	c.sendIn(view.w.w, protocol.IDPlayWorldEvent, payload)
	c.srv.broadcastNearExcept(view.w.w, c, float64(view.w.x), float64(view.w.y), float64(view.w.z), levelEventRange,
		protocol.IDPlayWorldEvent, payload)
	return nil
}
