//go:build js

package platform

// Sensors is a placeholder in a browser build; sensor access is unavailable.
type Sensors struct{}

func OpenSensors() (*Sensors, error) { return nil, ErrSensorsUnsupported }
func OpenSensorsWithOptions(opt SensorOptions) (*Sensors, error) {
	return nil, ErrSensorsUnsupported
}
func (s *Sensors) HasAccelerometer() bool { return false }
func (s *Sensors) HasGyroscope() bool     { return false }
func (s *Sensors) Read() Motion           { return Motion{} }
func (s *Sensors) SetSampleRate(hz int)   {}
func (s *Sensors) Close()                 {}
