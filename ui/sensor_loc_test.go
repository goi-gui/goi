package ui

import (
	"math"
	"testing"
	"time"
)

func TestSensorTransformAndExtras(t *testing.T) {
	m := Motion{
		Accelerometer:    Vec3{X: 1, Y: 0, Z: 0},
		Gyroscope:        Vec3{X: 0, Y: 1, Z: 0},
		Magnetometer:     Vec3{X: 0, Y: 0, Z: 5},
		Orientation:      [4]float64{0, 0, 0, 1},
		HasAccelerometer: true, HasGyroscope: true, HasMagnetometer: true, HasOrientation: true,
	}
	r := TransformMotion(m, 90)
	if math.Abs(r.Accelerometer.X) > 1e-6 || math.Abs(r.Accelerometer.Y+1) > 1e-6 {
		t.Errorf("90deg accel = %+v", r.Accelerometer)
	}
	if math.Abs(r.Gyroscope.X-1) > 1e-6 || math.Abs(r.Gyroscope.Y) > 1e-6 {
		t.Errorf("90deg gyro = %+v", r.Gyroscope)
	}
	if r.Magnetometer.Z != 5 {
		t.Errorf("scalar/Z changed: %+v", r.Magnetometer)
	}
	if math.Abs(r.Orientation[0]) < 1e-6 && math.Abs(r.Orientation[3]-1) < 1e-6 {
		// identity quaternion rotated around Z is still non-identity at 90deg
		t.Errorf("orientation unchanged: %v", r.Orientation)
	}
	if got := TransformMotion(m, 45); got.Accelerometer != m.Accelerometer {
		t.Error("unsupported angle changed motion")
	}
	// Extra Android bridge values merge into Read snapshots on an open set.
	UpdateAndroidSensor(1, 10, 20, 30, 0)
	UpdateAndroidSensor(2, 0, 0, 0, 1)
	UpdateAndroidSensor(3, 1013.2, 0, 0, 0)
	UpdateAndroidSensor(4, 50, 0, 0, 0)
	UpdateAndroidSensor(5, 3, 0, 0, 0)
	var nilS *Sensors
	if nilS.HasMagnetometer() || nilS.ReadBatch().HasLight {
		t.Error("nil sensor returned extras")
	}
	// Platform-level merge is verified through a fake open handle in platform
	// tests; here verify no panic on update and nil close.
	nilS.Close()
	_ = AndroidSensorsWanted()
}

func TestLocationDistanceWatchAndErrors(t *testing.T) {
	a := Location{Latitude: 41.0082, Longitude: 28.9784}
	b := Location{Latitude: 41.0092, Longitude: 28.9784}
	d := DistanceMeters(a, b)
	if d < 100 || d > 130 {
		t.Errorf("distance = %v m, want ~111m", d)
	}
	if d2 := DistanceMeters(a, a); d2 != 0 {
		t.Errorf("self distance = %v", d2)
	}
	if LocationEnabled() {
		t.Error("desktop reports location enabled")
	}
	if err := OpenLocationSettings(); err == nil {
		t.Error("desktop OpenLocationSettings succeeded")
	}
	// WatchLocation on a platform without a provider reports an error through
	// OnError and stops cleanly.
	errCh := make(chan error, 4)
	w := WatchLocation(LocationWatchOptions{
		Interval: 500 * time.Millisecond,
		OnError: func(err error) {
			select {
			case errCh <- err:
			default:
			}
		},
	})
	select {
	case err := <-errCh:
		if err == nil {
			t.Error("nil error from watcher")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("watcher did not report provider error")
	}
	w.Stop()
	w.Stop()
	if _, ok := w.Latest(); ok {
		t.Error("unsupported watcher produced a fix")
	}
	if _, err := LocateWithOptions(LocationOptions{CoarseOnly: true}); err == nil {
		t.Errorf("LocateWithOptions unexpectedly succeeded")
	}
}
