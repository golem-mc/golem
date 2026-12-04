package entity

import "math"

const (
	FurnaceFuelPerItem = 3600
	FurnaceMaxFuel     = 32000

	furnacePushKeep   = 0.8
	furnacePushWater  = 0.1
	furnaceIdleKeep   = 0.98
	furnaceLandSpeed  = 0.5
	furnaceWaterSpeed = 0.75
)

type FurnaceCart struct {
	Fuel                int32
	PushX, PushY, PushZ float64
	Lit                 bool
}

func (f *FurnaceCart) Tick() {
	if f.Fuel > 0 {
		f.Fuel--
	}
	if f.Fuel <= 0 {
		f.PushX, f.PushY, f.PushZ = 0, 0, 0
	}
	f.Lit = f.Fuel > 0
}

func (f *FurnaceCart) AddFuel(cartX, cartZ, px, pz float64) bool {
	if f.Fuel+FurnaceFuelPerItem > FurnaceMaxFuel {
		return false
	}
	f.Fuel += FurnaceFuelPerItem
	f.PushX, f.PushY, f.PushZ = cartX-px, 0, cartZ-pz
	return true
}

func (f *FurnaceCart) Slowdown(vx, vy, vz float64, inWater bool) (float64, float64) {
	if f.PushX*f.PushX+f.PushY*f.PushY+f.PushZ*f.PushZ <= 1.0e-7 {
		return vx * furnaceIdleKeep, vz * furnaceIdleKeep
	}
	f.turnPush(vx, vy, vz)
	nx, nz := vx*furnacePushKeep+f.PushX, vz*furnacePushKeep+f.PushZ
	if inWater {
		nx, nz = nx*furnacePushWater, nz*furnacePushWater
	}
	return nx, nz
}

func (f *FurnaceCart) turnPush(vx, vy, vz float64) {
	if f.PushX*f.PushX+f.PushZ*f.PushZ <= 1.0e-4 || vx*vx+vz*vz <= 0.001 {
		return
	}
	pushLen := math.Sqrt(f.PushX*f.PushX + f.PushY*f.PushY + f.PushZ*f.PushZ)
	lenSq := vx*vx + vy*vy + vz*vz
	dot := f.PushX*vx + f.PushY*vy + f.PushZ*vz
	px, py, pz := vx*dot/lenSq, vy*dot/lenSq, vz*dot/lenSq
	if dist := math.Sqrt(px*px + py*py + pz*pz); dist < 1.0e-5 {
		f.PushX, f.PushY, f.PushZ = 0, 0, 0
	} else {
		f.PushX, f.PushY, f.PushZ = px/dist*pushLen, py/dist*pushLen, pz/dist*pushLen
	}
}
