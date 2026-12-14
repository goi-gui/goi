package platform

import "errors"

// ErrSensorsUnsupported reports a device or build without an accelerometer or
// gyroscope that SDL can open.
var ErrSensorsUnsupported = errors.New("platform: no accelerometer or gyroscope available")

// Vec3 is one three-axis sensor reading. Accelerometer values are in m/s² and
// gyroscope values in rad/s, in the coordinate system SDL reports: X right, Y
// up and Z out of the screen when the device is held upright.
type Vec3 struct {
	X, Y, Z float64
}

// Motion is the latest accelerometer and gyroscope values from a sensor set.
type Motion struct {
	Accelerometer    Vec3
	Gyroscope        Vec3
	HasAccelerometer bool
	HasGyroscope     bool
}

// motionFromData turns raw SDL sensor vectors into a Motion. SDL always gives
// three values per accelerometer or gyroscope; anything shorter is unavailable.
func motionFromData(accel, gyro []float32) Motion {
	m := Motion{}
	if len(accel) >= 3 {
		m.Accelerometer = Vec3{X: float64(accel[0]), Y: float64(accel[1]), Z: float64(accel[2])}
		m.HasAccelerometer = true
	}
	if len(gyro) >= 3 {
		m.Gyroscope = Vec3{X: float64(gyro[0]), Y: float64(gyro[1]), Z: float64(gyro[2])}
		m.HasGyroscope = true
	}
	return m
}
