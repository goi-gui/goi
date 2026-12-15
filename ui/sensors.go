package ui

import "github.com/goi-gui/goi/internal/platform"

// ErrSensorsUnsupported is returned by OpenSensors on a device with no
// supported sensor, and in browser builds.
var ErrSensorsUnsupported = platform.ErrSensorsUnsupported

// Vec3 is a three-axis sensor reading: X right, Y up, Z out of the screen.
type Vec3 = platform.Vec3

// Motion holds the latest accelerometer (m/s²), gyroscope (rad/s),
// magnetometer (µT), orientation vector quaternion (x,y,z,w), barometer (hPa),
// light (lux) and proximity readings. Has* reports which are available.
type Motion = platform.Motion

// SensorOptions configures OpenSensorsWithOptions. SampleRateHz throttles SDL
// sensor updates (0 keeps SDL's rate); Batch asks Read to return one consistent
// snapshot of all axes.
type SensorOptions = platform.SensorOptions

// Sensors is an open set of sensors. Open it with OpenSensors or
// OpenSensorsWithOptions and Close it when the screen or feature goes away.
// Reading and closing are safe; open it from Bind or App.Post because SDL
// initializes the sensor subsystem on the UI goroutine.
type Sensors struct {
	p *platform.Sensors
}

// OpenSensors opens the device's accelerometer and gyroscope plus any extra
// Android bridge sensors. A device with only some sensors succeeds and reports
// the missing axes with Has*.
func OpenSensors() (*Sensors, error) { return OpenSensorsWithOptions(SensorOptions{}) }

// OpenSensorsWithOptions opens sensors with a sample-rate limit and batching
// intent.
func OpenSensorsWithOptions(opt SensorOptions) (*Sensors, error) {
	p, err := platform.OpenSensorsWithOptions(opt)
	if err != nil {
		return nil, err
	}
	return &Sensors{p: p}, nil
}

func (s *Sensors) HasAccelerometer() bool { return s != nil && s.p != nil && s.p.HasAccelerometer() }
func (s *Sensors) HasGyroscope() bool     { return s != nil && s.p != nil && s.p.HasGyroscope() }

// HasMagnetometer, HasOrientation, HasBarometer, HasLight and HasProximity
// report the extra Android SensorManager axes. On platforms without that bridge
// they return false; check the matching Motion Has* fields while values arrive.
func (s *Sensors) HasMagnetometer() bool { return s != nil && s.Read().HasMagnetometer }
func (s *Sensors) HasOrientation() bool  { return s != nil && s.Read().HasOrientation }
func (s *Sensors) HasBarometer() bool    { return s != nil && s.Read().HasBarometer }
func (s *Sensors) HasLight() bool        { return s != nil && s.Read().HasLight }
func (s *Sensors) HasProximity() bool    { return s != nil && s.Read().HasProximity }

// Read returns the most recent readings as one batched snapshot. A nil Sensors
// returns an empty Motion.
func (s *Sensors) Read() Motion {
	if s == nil || s.p == nil {
		return Motion{}
	}
	return s.p.Read()
}

// ReadBatch is Read's explicit batching name: every axis in one consistent
// Motion snapshot rather than separate callbacks per sensor.
func (s *Sensors) ReadBatch() Motion { return s.Read() }

// SetSampleRate changes the SDL update throttle in Hz; zero removes it.
func (s *Sensors) SetSampleRate(hz int) {
	if s != nil && s.p != nil {
		s.p.SetSampleRate(hz)
	}
}

// Close releases the sensor handles. Calling Close more than once is safe.
func (s *Sensors) Close() {
	if s != nil && s.p != nil {
		s.p.Close()
	}
}

// TransformMotion rotates vectors and the orientation quaternion into screen
// coordinates for a display rotation of 0, 90, 180 or 270 degrees clockwise.
func TransformMotion(m Motion, degrees int) Motion { return platform.TransformMotion(m, degrees) }

// UpdateAndroidSensor delivers a value from the generated Android Java
// SensorManager bridge. Apps have no reason to call it.
func UpdateAndroidSensor(kind int, a, b, c, d float64) {
	platform.UpdateAndroidSensor(kind, a, b, c, d)
}

// AndroidSensorsWanted reports whether the generated Android activity should
// keep its extra sensor listeners registered. Apps have no reason to call it.
func AndroidSensorsWanted() bool { return platform.AndroidSensorsWanted() }
