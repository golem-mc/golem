package protocol

func PutMoveEntityPos(b *Buffer, id int32, dx, dy, dz int16, stepTicks int32, onGround bool) {
	b.PutVarInt(id)
	var properties int32
	if onGround {
		properties = 1
	}
	if stepTicks > 0 {
		b.PutVarInt(properties | 1<<1)
		b.PutVarInt(stepTicks)
	} else {
		b.PutVarInt(properties)
	}
	b.PutI16(dx)
	b.PutI16(dy)
	b.PutI16(dz)
}

func PutMoveEntityPosRot(b *Buffer, id int32, dx, dy, dz int16, yaw, pitch uint8, stepTicks int32, onGround bool) {
	PutMoveEntityPos(b, id, dx, dy, dz, stepTicks, onGround)
	b.PutU8(yaw)
	b.PutU8(pitch)
}

func PutMoveEntityRot(b *Buffer, id int32, yaw, pitch uint8, onGround bool) {
	b.PutVarInt(id)
	b.PutBool(onGround)
	b.PutU8(yaw)
	b.PutU8(pitch)
}

func PutEntityPositionSync(b *Buffer, id int32, x, y, z float64, yaw, pitch float32, onGround bool) {
	b.PutVarInt(id)
	b.PutVarInt(0)
	b.PutF64(x)
	b.PutF64(y)
	b.PutF64(z)
	b.PutF32(yaw)
	b.PutF32(pitch)
	b.PutBool(onGround)
}

func PutEntityPositionSyncStepped(b *Buffer, id int32, x, y, z float64, stepTicks int32, yaw, pitch float32, onGround bool) {
	b.PutVarInt(id)
	b.PutVarInt(1)
	b.PutVarInt(1)
	b.PutF64(x)
	b.PutF64(y)
	b.PutF64(z)
	b.PutVarInt(stepTicks)
	b.PutF32(yaw)
	b.PutF32(pitch)
	b.PutBool(onGround)
}
