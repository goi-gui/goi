//go:build android

package platform

// androidExtraSensorsPossible reports that the generated Android activity has a
// SensorManager bridge for magnetometer/barometer/light/proximity/orientation.
func androidExtraSensorsPossible() bool { return true }
