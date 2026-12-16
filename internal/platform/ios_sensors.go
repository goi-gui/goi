//go:build ios

package platform

import (
	"sync"
	"time"
)

// Sensors holds CoreMotion feeds for one caller.
type Sensors struct {
	mu     sync.Mutex
	closed bool
	rateHz int
}

var iosSensorMu sync.Mutex
var iosSensorOpen int

// OpenSensors opens the device motion sensors. The simulator has no motion
// hardware, so the handle is usable but every Has* reports false until values
// arrive.
func OpenSensors() (*Sensors, error) { return OpenSensorsWithOptions(SensorOptions{}) }

// OpenSensorsWithOptions opens CoreMotion and records the requested sample rate
// throttle. CoreMotion updates at 30 Hz; zero keeps that rate.
func OpenSensorsWithOptions(opt SensorOptions) (*Sensors, error) {
	iosSensorMu.Lock()
	defer iosSensorMu.Unlock()
	if iosSensorOpen == 0 {
		iosSensorsStart()
	}
	iosSensorOpen++
	hz := opt.SampleRateHz
	if hz < 0 {
		hz = 0
	}
	return &Sensors{rateHz: hz}, nil
}

// updateSensors is called on the event pump; CoreMotion callbacks fill the
// bridge state independently, so there is nothing to pull here.
func updateSensors() {}

func closeAllSensors() {
	iosSensorMu.Lock()
	defer iosSensorMu.Unlock()
	if iosSensorOpen > 0 {
		iosSensorOpen = 0
		iosSensorsStop()
	}
}

func (s *Sensors) HasAccelerometer() bool {
	if s == nil || s.closed {
		return false
	}
	_, _, _, _, _, flags := iosSensorsRead()
	return flags&1 != 0
}

func (s *Sensors) HasGyroscope() bool {
	if s == nil || s.closed {
		return false
	}
	_, _, _, _, _, flags := iosSensorsRead()
	return flags&2 != 0
}

// Read returns the latest CoreMotion values merged into a Motion.
func (s *Sensors) Read() Motion {
	if s == nil || s.closed {
		return Motion{}
	}
	accel, gyro, mag, quat, pressure, flags := iosSensorsRead()
	m := Motion{SampledAt: time.Now()}
	if flags&1 != 0 {
		m.Accelerometer = Vec3{X: accel[0], Y: accel[1], Z: accel[2]}
		m.HasAccelerometer = true
	}
	if flags&2 != 0 {
		m.Gyroscope = Vec3{X: gyro[0], Y: gyro[1], Z: gyro[2]}
		m.HasGyroscope = true
	}
	if flags&4 != 0 {
		m.Magnetometer = Vec3{X: mag[0], Y: mag[1], Z: mag[2]}
		m.HasMagnetometer = true
	}
	if flags&8 != 0 {
		m.Orientation = [4]float64{quat[0], quat[1], quat[2], quat[3]}
		m.HasOrientation = true
	}
	if flags&16 != 0 {
		m.Barometer = pressure
		m.HasBarometer = true
	}
	return m
}

// SetSampleRate is accepted for API parity. CoreMotion polls at 30 Hz.
func (s *Sensors) SetSampleRate(hz int) {
	if s == nil {
		return
	}
	if hz < 0 {
		hz = 0
	}
	s.mu.Lock()
	s.rateHz = hz
	s.mu.Unlock()
}

// Close releases the CoreMotion feeds.
func (s *Sensors) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	iosSensorMu.Lock()
	defer iosSensorMu.Unlock()
	if iosSensorOpen > 0 {
		iosSensorOpen--
		if iosSensorOpen == 0 {
			iosSensorsStop()
		}
	}
}
