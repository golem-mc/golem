package rules

import (
	"math"

	"github.com/golem-mc/golem/internal/server/world"
)

const WaypointReallyFar = 332.0

const WaypointAngleStep = math.Pi / 360

type WaypointForm int

const (
	WaypointBlock WaypointForm = iota
	WaypointChunk
	WaypointAzimuth
)

func WaypointIgnoresReceiver(transmitterSpectator, receiverSpectator bool, dist, transmitRange, receiveRange float64) bool {
	if receiverSpectator {
		return false
	}
	if transmitterSpectator {
		return true
	}
	return dist >= math.Min(transmitRange, receiveRange)
}

func WaypointFormFor(dist float64, chunkVisible bool) WaypointForm {
	switch {
	case dist > WaypointReallyFar:
		return WaypointAzimuth
	case !chunkVisible:
		return WaypointChunk
	}
	return WaypointBlock
}

func WaypointBroken(form WaypointForm, drift int32, chunkVisible bool, dist float64) bool {
	switch form {
	case WaypointBlock:
		return drift > 1
	case WaypointChunk:
		return drift > 1 || chunkVisible
	}
	return chunkVisible || dist <= WaypointReallyFar
}

func WaypointBearing(dx, dz float64) float32 {
	return float32(math.Atan2(dx, -dz))
}

type WaypointView struct {
	Dist                   float64
	DX, DZ                 float64
	BlockX, BlockY, BlockZ int32
	ChunkX, ChunkZ         int32

	ViewerChunkX, ViewerChunkZ, ViewerRadius int32
}

func (v *WaypointView) ChunkVisible(chunkX, chunkZ int32) bool {
	return world.InChunkTrackingView(world.ChunkPos{X: chunkX, Z: chunkZ}, world.ChunkPos{X: v.ViewerChunkX, Z: v.ViewerChunkZ}, v.ViewerRadius)
}

func (v *WaypointView) Bearing() float32 {
	return WaypointBearing(v.DX, v.DZ)
}

type WaypointConnection struct {
	Form WaypointForm

	X, Y, Z int32
	Angle   float32
}

type WaypointStep int

const (
	WaypointHold WaypointStep = iota
	WaypointUpdate
	WaypointRetrack
)

func NewWaypointConnection(v *WaypointView) WaypointConnection {
	c := WaypointConnection{Form: WaypointFormFor(v.Dist, v.ChunkVisible(v.ChunkX, v.ChunkZ))}
	switch c.Form {
	case WaypointAzimuth:
		c.Angle = v.Bearing()
	case WaypointChunk:
		c.X, c.Z = v.ChunkX, v.ChunkZ
	default:
		c.X, c.Y, c.Z = v.BlockX, v.BlockY, v.BlockZ
	}
	return c
}

func (c *WaypointConnection) Step(v *WaypointView) WaypointStep {
	abs := func(a int32) int32 {
		if a < 0 {
			return -a
		}
		return a
	}
	switch c.Form {
	case WaypointBlock:
		drift := abs(v.BlockX-c.X) + abs(v.BlockY-c.Y) + abs(v.BlockZ-c.Z)
		if WaypointBroken(WaypointBlock, drift, false, v.Dist) {
			return WaypointRetrack
		}
		if drift > 0 {
			c.X, c.Y, c.Z = v.BlockX, v.BlockY, v.BlockZ
			return WaypointUpdate
		}
	case WaypointChunk:
		drift := max(abs(v.ChunkX-c.X), abs(v.ChunkZ-c.Z))
		if WaypointBroken(WaypointChunk, drift, v.ChunkVisible(c.X, c.Z), v.Dist) {
			return WaypointRetrack
		}
		if drift > 0 {
			c.X, c.Z = v.ChunkX, v.ChunkZ
			return WaypointUpdate
		}
	default:
		if WaypointBroken(WaypointAzimuth, 0, v.ChunkVisible(v.ChunkX, v.ChunkZ), v.Dist) {
			return WaypointRetrack
		}

		angle := v.Bearing()
		if math.Abs(float64(angle-c.Angle)) > WaypointAngleStep {
			c.Angle = angle
			return WaypointUpdate
		}
	}
	return WaypointHold
}
