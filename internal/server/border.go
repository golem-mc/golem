package server

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
)

func (c *client) sendInitializeBorder() error {
	return c.writePacket(protocol.IDPlayInitializeBorder, "initialize world border",
		initializeBorderPayload(c.dimension().border.State()))
}

func initializeBorderPayload(st world.BorderState) []byte {
	var b protocol.Buffer
	b.PutF64(st.CenterX)
	b.PutF64(st.CenterZ)
	b.PutF64(st.Size)
	b.PutF64(st.Target)
	b.PutVarLong(st.LerpTicks)
	b.PutVarInt(st.AbsoluteMax)
	b.PutVarInt(st.WarningBlocks)
	b.PutVarInt(st.WarningTime)
	return b.Bytes()
}

func (s *Server) tickBorders() {
	for _, d := range s.allDims() {
		d.border.Tick()
	}
}

type borderView struct {
	srv *Server
	dim *dimension
}

var _ command.WorldBorder = borderView{}

func (v borderView) tell(id int32, data []byte) {
	v.srv.broadcastWorld(v.dim.w, id, data)
}

func (v borderView) State() world.BorderState { return v.dim.border.State() }

func (v borderView) DamageSettings() (perBlock, buffer float64) {
	return v.dim.border.DamageSettings()
}

func (v borderView) SetCenter(x, z float64) {
	v.dim.border.SetCenter(x, z)
	var b protocol.Buffer
	b.PutF64(x)
	b.PutF64(z)
	v.tell(protocol.IDPlaySetBorderCenter, b.Bytes())
}

func (v borderView) SetSize(d float64) {
	v.dim.border.SetSize(d)
	var b protocol.Buffer
	b.PutF64(d)
	v.tell(protocol.IDPlaySetBorderSize, b.Bytes())
}

func (v borderView) LerpSize(from, to float64, ticks int64) {
	v.dim.border.LerpSize(from, to, ticks)
	st := v.dim.border.State()
	var b protocol.Buffer
	b.PutF64(st.Size)
	b.PutF64(st.Target)
	b.PutVarLong(st.LerpTicks)
	v.tell(protocol.IDPlaySetBorderLerpSize, b.Bytes())
}

func (v borderView) SetDamagePerBlock(d float64) { v.dim.border.SetDamagePerBlock(d) }

func (v borderView) SetSafeZone(d float64) { v.dim.border.SetSafeZone(d) }

func (v borderView) SetWarningBlocks(n int32) {
	v.dim.border.SetWarningBlocks(n)
	var b protocol.Buffer
	b.PutVarInt(n)
	v.tell(protocol.IDPlaySetBorderWarningDistance, b.Bytes())
}

func (v borderView) SetWarningTime(n int32) {
	v.dim.border.SetWarningTime(n)
	var b protocol.Buffer
	b.PutVarInt(n)
	v.tell(protocol.IDPlaySetBorderWarningDelay, b.Bytes())
}

func (ws worldScope) WorldBorder() command.WorldBorder {
	return borderView{srv: ws.srv, dim: ws.in()}
}

func (c *client) borderHurt(x, z float64) (rules.Hurt, bool) {
	hw := c.dims(c.player.Appearance().Pose).Width / 2
	amount := c.dimension().border.OutsideDamage(x-hw, z-hw, x+hw, z+hw, x, z)
	if amount <= 0 {
		return rules.Hurt{}, false
	}
	return rules.Hurt{DamageType: rules.DamageTypeOutsideBorder, Amount: amount}, true
}

func (c *client) mayInteractAt(x, z int32) bool {
	if c.underSpawnProtection(x, z) {
		return false
	}
	if c.dimension().border.ContainsBlock(x, z) {
		return true
	}
	c.log.Debug("block edit outside the world border", "x", x, "z", z)
	return false
}

func (c *client) targetOutsideBorder(id int32) bool {
	border := c.dimension().border
	// The default-border shortcut can allow hits in the outer 16 blocks.
	if st := border.State(); st.Size >= world.BorderMaxSize && st.CenterX == 0 && st.CenterZ == 0 && st.AbsoluteMax == world.BorderAbsoluteMax {
		return false
	}
	target := c.cameraCommandByID(id)
	if target == nil {
		return false
	}
	p := target.Position()
	return !border.ContainsBlock(int32(math.Floor(p.X)), int32(math.Floor(p.Z)))
}
