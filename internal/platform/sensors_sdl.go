//go:build !js && !ios

package platform

import (
	"sync"
	"time"

	sdl "github.com/Zyko0/go-sdl3/sdl"
)

// sensorMu serializes SDL sensor calls. SDL requires UpdateSensors on the
// thread that initialized the subsystem (the event loop), while an app may call
// Read from a goroutine; one lock keeps those calls from overlapping.
var (
	sensorMu         sync.Mutex
	sensorActive     int
	sensorSets       = map[*Sensors]bool{}
	sensorRateHz     int
	sensorLastUpdate time.Time
)

// Sensors holds the accelerometer and gyroscope SDL opened for one caller and
// exposes extra Android sensors merged from the generated Java bridge.
type Sensors struct {
	accel  *sdl.Sensor
	gyro   *sdl.Sensor
	closed bool
	rateHz int
}

// OpenSensors opens the first accelerometer and gyroscope SDL reports. A device
// with only one of the two still succeeds; a device with neither returns
// ErrSensorsUnsupported (unless the Android extra sensor bridge reports values
// later; the handle is returned when Android callbacks are possible). Call it
// on the UI goroutine, usually from Bind.
func OpenSensors() (*Sensors, error) { return OpenSensorsWithOptions(SensorOptions{}) }

// OpenSensorsWithOptions opens sensors and applies opt's sample-rate throttle.
func OpenSensorsWithOptions(opt SensorOptions) (*Sensors, error) {
	if err := loadSDL(); err != nil {
		return nil, ErrSensorsUnsupported
	}
	sensorMu.Lock()
	defer sensorMu.Unlock()
	if sensorActive == 0 {
		if err := sdl.InitSubSystem(sdl.INIT_SENSOR); err != nil {
			// Android may still provide extra SensorManager sources; keep the
			// handle usable so Read can merge them once Java reports.
			if !androidExtraSensorsPossible() {
				return nil, ErrSensorsUnsupported
			}
		}
	}
	ids, err := sdl.GetSensors()
	if err != nil {
		if !androidExtraSensorsPossible() {
			if sensorActive == 0 {
				sdl.QuitSubSystem(sdl.INIT_SENSOR)
			}
			return nil, ErrSensorsUnsupported
		}
		ids = nil
	}
	s := &Sensors{rateHz: opt.SampleRateHz}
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
	if s.accel == nil && s.gyro == nil && !androidExtraSensorsPossible() {
		if sensorActive == 0 {
			sdl.QuitSubSystem(sdl.INIT_SENSOR)
		}
		return nil, ErrSensorsUnsupported
	}
	if opt.SampleRateHz > 0 {
		if sensorRateHz == 0 || opt.SampleRateHz < sensorRateHz {
			sensorRateHz = opt.SampleRateHz
		}
	}
	sensorActive++
	sensorSets[s] = true
	setAndroidSensorsWanted(true)
	return s, nil
}

// updateSensors advances the sensor state on the thread that initialized it.
// The event pump calls it every loop iteration, throttled to the lowest
// requested sample rate when one was set.
func updateSensors() {
	sensorMu.Lock()
	defer sensorMu.Unlock()
	if sensorActive <= 0 {
		return
	}
	if sensorRateHz > 0 {
		interval := time.Second / time.Duration(sensorRateHz)
		now := time.Now()
		if !sensorLastUpdate.IsZero() && now.Sub(sensorLastUpdate) < interval {
			return
		}
		sensorLastUpdate = now
	}
	sdl.UpdateSensors()
}

// closeAllSensors releases handles left open when the app shuts down.
func closeAllSensors() {
	sensorMu.Lock()
	defer sensorMu.Unlock()
	for s := range sensorSets {
		s.closeLocked()
	}
	clear(sensorSets)
	sensorRateHz = 0
	sensorLastUpdate = time.Time{}
	setAndroidSensorsWanted(false)
	if sensorActive > 0 {
		sensorActive = 0
		sdl.QuitSubSystem(sdl.INIT_SENSOR)
	}
}

func (s *Sensors) HasAccelerometer() bool { return s != nil && s.accel != nil }
func (s *Sensors) HasGyroscope() bool     { return s != nil && s.gyro != nil }

// Read returns the latest sensor values, including extra Android sensors from
// the Java bridge. It is safe to call while the event loop updates the sensor
// subsystem.
func (s *Sensors) Read() Motion {
	sensorMu.Lock()
	var accel, gyro [3]float32
	var accelData, gyroData []float32
	if s != nil && !s.closed {
		if s.accel != nil && s.accel.Data(accel[:], 3) == nil {
			accelData = accel[:]
		}
		if s.gyro != nil && s.gyro.Data(gyro[:], 3) == nil {
			gyroData = gyro[:]
		}
	}
	sensorMu.Unlock()
	return mergeExtraSensors(motionFromData(accelData, gyroData))
}

// SetSampleRate changes the SDL update throttle for this set and future sets;
// zero removes the throttle.
func (s *Sensors) SetSampleRate(hz int) {
	if s == nil {
		return
	}
	if hz < 0 {
		hz = 0
	}
	sensorMu.Lock()
	s.rateHz = hz
	if hz > 0 {
		if sensorRateHz == 0 || hz < sensorRateHz {
			sensorRateHz = hz
		}
	}
	sensorMu.Unlock()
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
			setAndroidSensorsWanted(false)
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
