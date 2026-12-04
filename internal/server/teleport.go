package server

import (
	"math"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
)

const teleportResendTicks = 20

func (c *client) leaveVehicleForTeleport() {
	c.dismountBoat(false) // also removes mob mounts
	c.dismountCushion(false)
	c.dismountMinecart(false)
}

type teleportWait struct {
	// Take lookMu before tp.mu, then the player's lock and s.mu.
	mu      sync.Mutex
	id      int32 // the last teleport ID sent
	pending bool
	move    command.Move
	sentAt  uint64 // s.ticksRun when it was last sent

	check rules.MoveCheck
	fly   rules.FlightCheck
	fall  *[2]player.Position
}

// Hold tp.mu across the position write and pending teleport.
func (c *client) awaitTeleport(move command.Move) []byte {
	if c.tp.id++; c.tp.id == math.MaxInt32 {
		c.tp.id = 0
	}
	payload := syncPositionMovePayload(move, c.tp.id)
	pos := move.Pos
	pos.Pitch = clampBodyPitch(pos.Pitch)
	pos.OnGround = c.player.Position().OnGround
	c.player.SetPosition(pos)
	c.portalPrevStale.Store(true)
	c.tp.pending, c.tp.move, c.tp.sentAt = true, move, c.srv.ticksRun.Load()
	c.tp.check.Reset(pos.X, pos.Y, pos.Z)
	return payload
}

// Queue under tp.mu so the client sees teleports in ID order.
func (c *client) teleport(move command.Move) {
	c.tp.mu.Lock()
	defer c.tp.mu.Unlock()
	c.tracking.invalidate()
	c.send(protocol.IDPlaySyncPosition, c.awaitTeleport(move))
	c.tp.fly.Reset()
}

func (c *client) placeAt(pos player.Position) []byte {
	return c.placeAtMove(command.Move{Pos: pos})
}

func (c *client) placeAtMove(move command.Move) []byte {
	c.tp.mu.Lock()
	defer c.tp.mu.Unlock()
	c.tp.fly.Reset()
	return c.awaitTeleport(move)
}

// Hold tp.mu across the pending teleport check and the move.
func (c *client) ignoreMove(move player.Position) bool {
	if !c.tp.pending {
		return false
	}
	if c.srv.ticksRun.Load()-c.tp.sentAt > teleportResendTicks {
		cur := c.player.Position()
		to := command.Move{Pos: player.Position{X: c.tp.move.Pos.X, Y: c.tp.move.Pos.Y, Z: c.tp.move.Pos.Z, Yaw: cur.Yaw, Pitch: cur.Pitch}}
		c.send(protocol.IDPlaySyncPosition, c.awaitTeleport(to))
	}
	pos := c.player.Position()
	pos.Yaw, pos.Pitch = move.Yaw, move.Pitch
	c.player.SetPosition(pos)
	return true
}

func (c *client) handleAcceptTeleport(r *protocol.Reader) error {
	id := r.ReadVarInt()
	x, y, z := r.ReadF64(), r.ReadF64(), r.ReadF64()
	yaw, pitch := r.ReadF32(), r.ReadF32()
	if err := r.Err(); err != nil {
		return c.decodeFailure("accept_teleportation", err)
	}
	c.tp.mu.Lock()
	if id != c.tp.id {
		c.tp.mu.Unlock()
		return nil
	}
	if !c.tp.pending || containsInvalidValues(x, y, z, yaw, pitch) {
		c.tp.mu.Unlock()
		return c.invalidPlayerMovement()
	}
	pos := c.player.Position()
	pos.X, pos.Y, pos.Z = c.tp.move.Pos.X, c.tp.move.Pos.Y, c.tp.move.Pos.Z
	pos.Yaw, pos.Pitch = absSnapLook(pos.Yaw, pos.Pitch)
	c.player.SetPosition(pos)
	c.tp.pending = false
	c.tp.mu.Unlock()
	return c.applyPositionAndRotation(x, y, z, yaw, pitch, false)
}
