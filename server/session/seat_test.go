package session

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl64"
)

// The client turns a seat with what is ridden (forward is -sin, cos): turned back, it is where it was.
func TestTurnSeat(t *testing.T) {
	world := mgl64.Vec3{0.8, 1.62, -0.3}
	for _, yaw := range []float64{0, 45, 90, 180, 270} {
		l := turnSeat(world, yaw)
		sin, cos := math.Sincos(yaw * math.Pi / 180)
		shown := mgl64.Vec3{l[0]*cos - l[2]*sin, l[1], l[2]*cos + l[0]*sin}
		if shown.Sub(world).Len() > 1e-9 {
			t.Errorf("yaw %v: shown at %v", yaw, shown)
		}
	}
}
