package server

import (
	"time"

	"github.com/golem-mc/golem/internal/protocol"
)

const idleMoveSq = 1.0e-5

func (c *client) isIdleResetPacket(id int32) bool {
	switch id {
	case protocol.IDPlayPlayerInput,
		protocol.IDPlayPlayerAction,
		protocol.IDPlayUseItemOn,
		protocol.IDPlayUseItem,
		protocol.IDPlayPlayerCommand,
		protocol.IDPlayAttackIn,
		protocol.IDPlayInteractIn,
		protocol.IDPlaySpectatorAction:
		return c.clientLoaded()
	case protocol.IDPlayChatMessage:
		return c.chatMode.Load() != protocol.ChatModeHidden
	case protocol.IDPlayHeldItemIn,
		protocol.IDPlayChatCommand,
		protocol.IDPlaySignedChatCommand,
		protocol.IDPlayPunch,
		protocol.IDPlayClientCommandIn,
		protocol.IDPlayClickContainer,
		protocol.IDPlayPlaceRecipe,
		protocol.IDPlayContainerButtonClickIn,
		protocol.IDPlaySignUpdateIn:
		return true
	}
	return false
}

func (c *client) noteMovement(dx, dy, dz float64) {
	if dx*dx+dy*dy+dz*dz > idleMoveSq {
		c.resetLastAction()
	}
}

func (c *client) resetLastAction() {
	c.lastAction.Store(c.spamTime().UnixNano())
}

func (c *client) tickIdle() {
	last := c.lastAction.Load()
	minutes := c.srv.idleTimeout.Load()
	if last <= 0 || minutes <= 0 || c.wonGame.Load() || c.kicked.Load() {
		return
	}
	if c.spamTime().UnixNano()-last <= int64(time.Duration(minutes)*time.Minute) {
		return
	}
	c.kicked.Store(true)
	// Keep disconnect writes off the tick goroutine.
	c.disconnectAfterDrain(protocol.Text{Translate: "multiplayer.disconnect.idling"})
}
