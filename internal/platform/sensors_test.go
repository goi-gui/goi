package platform

import (
	"math"
	"testing"
	"time"
)

func TestMotionFromData(t *testing.T) {
	m := motionFromData([]float32{1, -2, 3}, []float32{0.5, 0.25, -0.5})
	if !m.HasAccelerometer || m.Accelerometer != (Vec3{1, -2, 3}) {
		t.Errorf("accelerometer = %+v (has=%v)", m.Accelerometer, m.HasAccelerometer)
	}
	if !m.HasGyroscope || math.Abs(m.Gyroscope.X-0.5) > 1e-9 || math.Abs(m.Gyroscope.Z+0.5) > 1e-9 {
		t.Errorf("gyroscope = %+v (has=%v)", m.Gyroscope, m.HasGyroscope)
	}
	partial := motionFromData([]float32{1, 2}, nil)
	partial.SampledAt = time.Time{}
	if partial.HasAccelerometer || partial.HasGyroscope || partial != (Motion{}) {
		t.Errorf("short data = %+v, want empty Motion", partial)
	}
	accelOnly := motionFromData([]float32{0, 9.8, 0}, nil)
	if !accelOnly.HasAccelerometer || accelOnly.HasGyroscope {
		t.Errorf("accel only = %+v", accelOnly)
	}
}
