package ui

import "testing"

func TestSensorsNilSafe(t *testing.T) {
	var s *Sensors
	if s.HasAccelerometer() || s.HasGyroscope() {
		t.Fatal("nil sensors report a sensor")
	}
	if m := s.Read(); m != (Motion{}) {
		t.Fatalf("nil sensors read %+v", m)
	}
	s.Close()
	s.Close()
}
