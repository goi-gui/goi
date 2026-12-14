package ui

import "github.com/goi-gui/goi/internal/platform"

// ErrSensorsUnsupported is returned by OpenSensors on a device with no
// accelerometer or gyroscope, and in browser builds.
var ErrSensorsUnsupported = platform.ErrSensorsUnsupported

// Vec3 is a three-axis sensor reading: X right, Y up, Z out of the screen.
type Vec3 = platform.Vec3

// Motion holds the latest accelerometer (m/s²) and gyroscope (rad/s) readings.
type Motion = platform.Motion

// Sensors is an open set of motion sensors. Open it with OpenSensors and Close
// it when the screen or feature that reads it goes away. Reading and closing are
// safe; open it from Bind or App.Post because SDL initializes the sensor
// subsystem on the UI goroutine.
//
// Sensor values update as the event loop runs. To show live values, run a
// ticker on a goroutine and hand each read to App.Post; to check whether a
// device has a sensor at all, use errors.Is(err, ErrSensorsUnsupported).
type Sensors struct {
	p *platform.Sensors
}

// OpenSensors opens the device's accelerometer and gyroscope. A device with
// only one of them succeeds and reports the missing axis as unavailable in
// Motion. On a desktop without sensors it returns ErrSensorsUnsupported.
func OpenSensors() (*Sensors, error) {
	p, err := platform.OpenSensors()
	if err != nil {
		return nil, err
	}
	return &Sensors{p: p}, nil
}

// HasAccelerometer reports whether the set has an accelerometer.
func (s *Sensors) HasAccelerometer() bool { return s != nil && s.p != nil && s.p.HasAccelerometer() }

// HasGyroscope reports whether the set has a gyroscope.
func (s *Sensors) HasGyroscope() bool { return s != nil && s.p != nil && s.p.HasGyroscope() }

// Read returns the most recent readings. A nil Sensors returns an empty Motion.
func (s *Sensors) Read() Motion {
	if s == nil || s.p == nil {
		return Motion{}
	}
	return s.p.Read()
}

// Close releases the sensor handles. Calling Close more than once is safe.
func (s *Sensors) Close() {
	if s != nil && s.p != nil {
		s.p.Close()
	}
}
