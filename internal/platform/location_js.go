//go:build js

package platform

import (
	"math"
	"syscall/js"
	"time"
)

type jsGeoResult struct {
	lat, lon, acc float64
	ms            int64
	err           error
}

func jsGeoError(err js.Value) error {
	code := 0
	if err.Type() == js.TypeObject {
		code = err.Get("code").Int()
	}
	switch code {
	case 1:
		return ErrLocationDenied
	case 2:
		return ErrLocationUnavailable
	case 3:
		return ErrLocationTimeout
	}
	return ErrLocationUnavailable
}

func Locate() (Location, error) { return LocateWithOptions(LocationOptions{}) }

func LocateWithOptions(opt LocationOptions) (Location, error) {
	nav := js.Global().Get("navigator")
	if nav.Type() != js.TypeObject {
		return Location{}, ErrLocationUnsupported
	}
	geo := nav.Get("geolocation")
	if geo.Type() != js.TypeObject {
		return Location{}, ErrLocationUnsupported
	}
	ch := make(chan jsGeoResult, 1)
	var okFn, errFn js.Func
	okFn = js.FuncOf(func(this js.Value, args []js.Value) any {
		res := jsGeoResult{ms: time.Now().UnixMilli()}
		if len(args) > 0 {
			pos := args[0].Get("coords")
			if pos.Type() == js.TypeObject {
				res.lat = pos.Get("latitude").Float()
				res.lon = pos.Get("longitude").Float()
				res.acc = pos.Get("accuracy").Float()
			}
			if ts := args[0].Get("timestamp"); ts.Type() == js.TypeNumber {
				res.ms = int64(ts.Float())
			}
		}
		ch <- res
		return nil
	})
	errFn = js.FuncOf(func(this js.Value, args []js.Value) any {
		e := ErrLocationUnavailable
		if len(args) > 0 {
			e = jsGeoError(args[0])
		}
		ch <- jsGeoResult{err: e}
		return nil
	})
	defer okFn.Release()
	defer errFn.Release()
	opts := js.Global().Get("Object").New()
	opts.Set("enableHighAccuracy", !opt.CoarseOnly)
	opts.Set("timeout", 15000)
	opts.Set("maximumAge", 0)
	geo.Call("getCurrentPosition", okFn, errFn, opts)
	select {
	case r := <-ch:
		if r.err != nil {
			return Location{}, r.err
		}
		at := time.Now()
		if r.ms > 0 {
			at = time.UnixMilli(r.ms)
		}
		return Location{Latitude: r.lat, Longitude: r.lon, Accuracy: r.acc, Time: at}, nil
	case <-time.After(20 * time.Second):
		return Location{}, ErrLocationTimeout
	}
}

func TakeLocationRequest() int        { return 0 }
func TakeLocationRequestCoarse() bool { return false }
func CompleteLocationRequest(int, float64, float64, float64, int64, string) {
}
func OpenLocationSettings() error           { return ErrLocationUnsupported }
func TakeOpenLocationSettingsRequest() bool { return false }
func SetLocationEnabled(on bool)            {}
func LocationEnabled() bool {
	nav := js.Global().Get("navigator")
	if nav.Type() != js.TypeObject {
		return false
	}
	geo := nav.Get("geolocation")
	return geo.Type() == js.TypeObject
}

var _ = math.Abs
