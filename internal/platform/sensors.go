package platform

import (
	"errors"
	"math"
	"sync"
	"time"
)

// ErrSensorsUnsupported reports a device or build without any supported
// sensor that SDL or the platform bridge can open.
var ErrSensorsUnsupported = errors.New("platform: no sensors available")

// Vec3 is one three-axis sensor reading. Accelerometer values are in m/s²,
// gyroscope in rad/s and magnetometer in µT, in the coordinate system SDL
// reports: X right, Y up and Z out of the screen when the device is held
// upright. Use TransformMotion to remap for screen rotation.
type Vec3 struct {
	X, Y, Z float64
}

// Motion is the latest accelerometer, gyroscope and optional Android bridge
// values from a sensor set. Has* reports which axes are really present.
type Motion struct {
	Accelerometer    Vec3
	Gyroscope        Vec3
	Magnetometer     Vec3
	Orientation      [4]float64 // rotation vector quaternion x,y,z,w
	Barometer        float64    // hPa
	Light            float64    // lux
	Proximity        float64    // cm (0 or near/far depending on device)
	HasAccelerometer bool
	HasGyroscope     bool
	HasMagnetometer  bool
	HasOrientation   bool
	HasBarometer     bool
	HasLight         bool
	HasProximity     bool
	// SampledAt is when the snapshot was assembled.
	SampledAt time.Time
}

// SensorOptions configures OpenSensorsWithOptions. SampleRateHz throttles SDL
// sensor updates; 0 keeps SDL's own rate. Batch says Read returns one snapshot
// of all axes (always true; kept so callers can express intent).
type SensorOptions struct {
	SampleRateHz int
	Batch        bool
}

// Android extra sensor IDs shared between the generated Java activity and Go.
const (
	AndroidSensorMagnetometer = 1
	AndroidSensorOrientation  = 2
	AndroidSensorPressure     = 3
	AndroidSensorLight        = 4
	AndroidSensorProximity    = 5
)

type extraSensorState struct {
	mag      Vec3
	hasMag   bool
	ori      [4]float64
	hasOri   bool
	press    float64
	hasPress bool
	light    float64
	hasLight bool
	prox     float64
	hasProx  bool
	wanted   bool
}

var (
	extraSensorMu sync.Mutex
	extraSensor   extraSensorState
)

// AndroidSensorsWanted reports whether a Sensors handle has asked the Android
// activity to register its extra SensorManager listeners. The generated
// activity polls this to start/stop listeners and save battery.
func AndroidSensorsWanted() bool {
	extraSensorMu.Lock()
	defer extraSensorMu.Unlock()
	return extraSensor.wanted
}

func setAndroidSensorsWanted(on bool) {
	extraSensorMu.Lock()
	if on {
		extraSensor.wanted = true
	} else {
		extraSensor = extraSensorState{wanted: false}
	}
	extraSensorMu.Unlock()
}

// UpdateAndroidSensor delivers a value from the generated Java SensorManager
// bridge. kind is one of AndroidSensor* constants; values are x,y,z,w or a
// scalar in x. Unknown kinds are ignored so a newer Java side cannot crash Go.
func UpdateAndroidSensor(kind int, a, b, c, d float64) {
	extraSensorMu.Lock()
	defer extraSensorMu.Unlock()
	switch kind {
	case AndroidSensorMagnetometer:
		extraSensor.mag = Vec3{a, b, c}
		extraSensor.hasMag = true
	case AndroidSensorOrientation:
		extraSensor.ori = [4]float64{a, b, c, d}
		extraSensor.hasOri = true
	case AndroidSensorPressure:
		extraSensor.press = a
		extraSensor.hasPress = true
	case AndroidSensorLight:
		extraSensor.light = a
		extraSensor.hasLight = true
	case AndroidSensorProximity:
		extraSensor.prox = a
		extraSensor.hasProx = true
	}
}

// motionFromData turns raw SDL sensor vectors into a Motion. SDL always gives
// three values per accelerometer or gyroscope; anything shorter is unavailable.
func motionFromData(accel, gyro []float32) Motion {
	m := Motion{SampledAt: time.Now()}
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

func mergeExtraSensors(m Motion) Motion {
	extraSensorMu.Lock()
	defer extraSensorMu.Unlock()
	if extraSensor.hasMag {
		m.Magnetometer, m.HasMagnetometer = extraSensor.mag, true
	}
	if extraSensor.hasOri {
		m.Orientation, m.HasOrientation = extraSensor.ori, true
	}
	if extraSensor.hasPress {
		m.Barometer, m.HasBarometer = extraSensor.press, true
	}
	if extraSensor.hasLight {
		m.Light, m.HasLight = extraSensor.light, true
	}
	if extraSensor.hasProx {
		m.Proximity, m.HasProximity = extraSensor.prox, true
	}
	return m
}

// TransformMotion rotates sensor vectors into screen coordinates for a display
// rotation in degrees (0, 90, 180, 270 clockwise). Vectors rotate around Z;
// the orientation quaternion is premultiplied by the inverse rotation, and
// scalars are left alone. Unknown angles return m unchanged.
func TransformMotion(m Motion, degrees int) Motion {
	deg := ((degrees % 360) + 360) % 360
	if deg == 0 {
		return m
	}
	if deg != 90 && deg != 180 && deg != 270 {
		return m
	}
	rad := float64(deg) * math.Pi / 180
	cs, sn := math.Cos(rad), math.Sin(rad)
	// Rotate the device frame counter-clockwise by -deg to express it in the
	// screen's upright frame.
	rot := func(v Vec3) Vec3 {
		return Vec3{X: v.X*cs + v.Y*sn, Y: -v.X*sn + v.Y*cs, Z: v.Z}
	}
	if m.HasAccelerometer {
		m.Accelerometer = rot(m.Accelerometer)
	}
	if m.HasGyroscope {
		m.Gyroscope = rot(m.Gyroscope)
	}
	if m.HasMagnetometer {
		m.Magnetometer = rot(m.Magnetometer)
	}
	if m.HasOrientation {
		// Rotation vector transforms by the inverse screen rotation around Z.
		qx, qy, qz, qw := m.Orientation[0], m.Orientation[1], m.Orientation[2], m.Orientation[3]
		// q' = qz(deg) * q where qz has half-angle -rad/2? Use -deg/2 to undo
		// a clockwise device rotation.
		half := -rad / 2
		sz, cz := math.Sin(half), math.Cos(half)
		// multiply (0,0,sz,cz) * (qx,qy,qz,qw)
		nx := -sz*qz + cz*qx + sz*qy*0 - (-cz * qy * 0) // expand explicitly below
		_ = nx
		// quaternion product for (0,0,sz,cz) * (qx,qy,qz,qw):
		// x = w1*x2 + x1*w2 + y1*z2 - z1*y2 = cz*qx - sz*qy
		// y = w1*y2 - x1*z2 + y1*w2 + z1*x2 = cz*qy + sz*qx
		// z = w1*z2 + x1*y2 - y1*x2 + z1*w2 = cz*qz + sz*qw
		// w = w1*w2 - x1*x2 - y1*y2 - z1*z2 = cz*qw - sz*qz
		m.Orientation = [4]float64{
			cz*qx - sz*qy,
			cz*qy + sz*qx,
			cz*qz + sz*qw,
			cz*qw - sz*qz,
		}
	}
	return m
}
