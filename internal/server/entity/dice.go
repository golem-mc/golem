package entity

import "math/rand"

type Dice interface {
	NextFloat() float32
	NextIntN(n int32) int32
	NextDouble() float64
	NextBoolean() bool
}

type GoDice struct{ *rand.Rand }

func (d GoDice) NextFloat() float32 { return d.Float32() }

func (d GoDice) NextIntN(n int32) int32 { return int32(d.Intn(int(n))) }

func (d GoDice) NextDouble() float64 { return d.Float64() }

func (d GoDice) NextBoolean() bool { return d.Intn(2) == 0 }
