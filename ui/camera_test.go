package ui

import (
	"errors"
	"testing"
)

func TestCameraNilSafe(t *testing.T) {
	var c *Camera
	if c.Index() != 0 || c.Facing() != "unknown" || c.Width() != 0 || c.Height() != 0 {
		t.Fatal("nil camera returned values")
	}
	if _, err := c.Read(); !errors.Is(err, ErrCameraNoFrame) {
		t.Fatalf("nil camera Read = %v", err)
	}
	c.Close()
}
