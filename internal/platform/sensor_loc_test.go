package platform

import (
	"errors"
	"testing"
)

func TestSensorMotionTransformAndExtraMerge(t *testing.T) {
	m := motionFromData([]float32{0, 9.8, 0}, []float32{0.1, 0, 0})
	if !m.HasAccelerometer || !m.HasGyroscope || m.HasBarometer {
		t.Errorf("motion = %+v", m)
	}
	UpdateAndroidSensor(AndroidSensorMagnetometer, 1, 2, 3, 0)
	UpdateAndroidSensor(AndroidSensorPressure, 1005, 0, 0, 0)
	merged := mergeExtraSensors(m)
	if !merged.HasMagnetometer || merged.Magnetometer.Y != 2 || !merged.HasBarometer || merged.Barometer != 1005 {
		t.Errorf("merged = %+v", merged)
	}
	setAndroidSensorsWanted(true)
	if !AndroidSensorsWanted() {
		t.Error("wanted flag not set")
	}
	setAndroidSensorsWanted(false)
	if AndroidSensorsWanted() {
		t.Error("wanted flag not cleared")
	}
	r := TransformMotion(motionFromData([]float32{1, 0, 0}, nil), 180)
	if r.Accelerometer.X != -1 {
		t.Errorf("180deg accel = %+v", r.Accelerometer)
	}
	if got := locationError("disabled"); !errors.Is(got, ErrLocationDisabled) {
		t.Errorf("disabled error = %v", got)
	}
}
