package entity

import "testing"

func BenchmarkArrowStepFlying(b *testing.B) {
	w := snowField(b)
	for _, bc := range []struct {
		name string
		z    float64
	}{{"air", 5.5}, {"powder snow", 0.5}} {
		b.Run(bc.name, func(b *testing.B) {
			a := NewArrow(1, -1.5, 63.2, bc.z, 3, 0, 0, false, ArrowBaseDamage, PickupAllowed, 0, 3)
			b.ReportAllocs()
			for b.Loop() {
				a.X, a.Y, a.Z = -1.5, 63.2, bc.z
				a.VX, a.VY, a.VZ = 3, 0, 0
				a.Step(w, nil, nil)
			}
		})
	}
}
