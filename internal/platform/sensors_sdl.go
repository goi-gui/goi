//go:build !js

package platform

import (
	"sync"

	sdl "github.com/Zyko0/go-sdl3/sdl"
)

// sensorMu serializes SDL sensor calls. SDL requires UpdateSensors on the
// thread that initialized the subsystem (the event loop), while an app may call
// Read from a goroutine; one lock keeps those calls from overlapping.
var (
	sensorMu     sync.Mutex
	sensorActive int
	sensorSets   = map[*Sensors]bool{}
)

// Sensors holds the accelerometer and gyroscope SDL opened for one caller.
type Sensors struct {
	accel  *sdl.Sensor
	gyro   *sdl.Sensor
	closed bool
}

// OpenSensors opens the first accelerometer and gyroscope SDL reports. A device
// with only one of the two still succeeds; a device with neither returns
// ErrSensorsUnsupported. Call it on the UI goroutine, usually from Bind.
func OpenSensors() (*Sensors, error) {
	if err := loadSDL(); err != nil {
		return nil, ErrSensorsUnsupported
	}
	sensorMu.Lock()
	defer sensorMu.Unlock()
	if sensorActive == 0 {
		if err := sdl.InitSubSystem(sdl.INIT_SENSOR); err != nil {
			return nil, ErrSensorsUnsupported
		}
	}
	ids, err := sdl.GetSensors()
	if err != nil {
		if sensorActive == 0 {
			sdl.QuitSubSystem(sdl.INIT_SENSOR)
		}
		return nil, ErrSensorsUnsupported
	}
	s := &Sensors{}
	for _, id := range ids {
		switch id.SensorType() {
		case sdl.SENSOR_ACCEL:
			if s.accel == nil {
				if acc, err := id.OpenSensor(); err == nil {
					s.accel = acc
				}
			}
		case sdl.SENSOR_GYRO:
			if s.gyro == nil {
				if gyro, err := id.OpenSensor(); err == nil {
					s.gyro = gyro
				}
			}
		}
	}
	if s.accel == nil && s.gyro == nil {
		if sensorActive == 0 {
			sdl.QuitSubSystem(sdl.INIT_SENSOR)
		}
		return nil, ErrSensorsUnsupported
	}
	sensorActive++
	sensorSets[s] = true
	return s, nil
}

// updateSensors advances the sensor state on the thread that initialized it.
// The event pump calls it every loop iteration, so values stay current when the
// app reads them from a posted update.
func updateSensors() {
	sensorMu.Lock()
	if sensorActive > 0 {
		sdl.UpdateSensors()
	}
	sensorMu.Unlock()
}

// closeAllSensors releases handles left open when the app shuts down.
func closeAllSensors() {
	sensorMu.Lock()
	defer sensorMu.Unlock()
	for s := range sensorSets {
		s.closeLocked()
	}
	clear(sensorSets)
	if sensorActive > 0 {
		sensorActive = 0
		sdl.QuitSubSystem(sdl.INIT_SENSOR)
	}
}

func (s *Sensors) HasAccelerometer() bool { return s != nil && s.accel != nil }
func (s *Sensors) HasGyroscope() bool     { return s != nil && s.gyro != nil }

// Read returns the latest sensor values. It is safe to call while the event
// loop updates the sensor subsystem.
func (s *Sensors) Read() Motion {
	sensorMu.Lock()
	defer sensorMu.Unlock()
	if s == nil || s.closed {
		return Motion{}
	}
	var accel, gyro [3]float32
	var accelData, gyroData []float32
	if s.accel != nil && s.accel.Data(accel[:], 3) == nil {
		accelData = accel[:]
	}
	if s.gyro != nil && s.gyro.Data(gyro[:], 3) == nil {
		gyroData = gyro[:]
	}
	return motionFromData(accelData, gyroData)
}

// Close releases the sensor handles. Call it from the UI goroutine or before
// exiting; calling Close twice is safe.
func (s *Sensors) Close() {
	if s == nil {
		return
	}
	sensorMu.Lock()
	defer sensorMu.Unlock()
	if s.closed || !sensorSets[s] {
		return
	}
	s.closeLocked()
	delete(sensorSets, s)
	if sensorActive > 0 {
		sensorActive--
		if sensorActive == 0 {
			sdl.QuitSubSystem(sdl.INIT_SENSOR)
		}
	}
}

// closeLocked closes the handles; the caller holds sensorMu.
func (s *Sensors) closeLocked() {
	if s.closed {
		return
	}
	s.closed = true
	if s.accel != nil {
		s.accel.Close()
		s.accel = nil
	}
	if s.gyro != nil {
		s.gyro.Close()
		s.gyro = nil
	}
}
