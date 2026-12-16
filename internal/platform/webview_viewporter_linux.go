//go:build linux && !android && !js && (webview || all)

package platform

import "unsafe"

// wlMessageDesc and wlInterfaceDesc mirror Wayland's wl_message and
// wl_interface structs so the client library can marshal the stable
// wp_viewporter protocol without linking its generated C code.
type wlMessageDesc struct {
	name      *byte
	signature *byte
	types     *unsafe.Pointer
}

type wlInterfaceDesc struct {
	name        *byte
	version     int32
	methodCount int32
	methods     *wlMessageDesc
	eventCount  int32
	events      *wlMessageDesc
}

var (
	wlViewporter uintptr

	wpViewporterDesc    wlInterfaceDesc
	wpViewportDesc      wlInterfaceDesc
	wpViewporterMethods [2]wlMessageDesc
	wpViewportMethods   [3]wlMessageDesc
	wpViewporterTypes   [6]unsafe.Pointer
	wpViewporterReady   bool

	wpStrViewporter = []byte("wp_viewporter\x00")
	wpStrViewport   = []byte("wp_viewport\x00")
	wpStrDestroy    = []byte("destroy\x00")
	wpStrGet        = []byte("get_viewport\x00")
	wpStrSetSource  = []byte("set_source\x00")
	wpStrSetDest    = []byte("set_destination\x00")
	wpStrNo         = []byte("no\x00")
	wpStrFixed      = []byte("ffff\x00")
	wpStrIntInt     = []byte("ii\x00")
	wpStrEmpty      = []byte("\x00")
)

func initViewporterProtocol() {
	if wpViewporterReady || wlSurfaceInterface == 0 {
		return
	}
	wpViewporterTypes[4] = unsafe.Pointer(&wpViewportDesc)
	surfaceIface := wlSurfaceInterface
	wpViewporterTypes[5] = *(*unsafe.Pointer)(unsafe.Pointer(&surfaceIface))

	wpViewporterMethods[0] = wlMessageDesc{name: &wpStrDestroy[0], signature: &wpStrEmpty[0], types: &wpViewporterTypes[0]}
	wpViewporterMethods[1] = wlMessageDesc{name: &wpStrGet[0], signature: &wpStrNo[0], types: &wpViewporterTypes[4]}
	wpViewporterDesc = wlInterfaceDesc{
		name: &wpStrViewporter[0], version: 1,
		methodCount: 2, methods: &wpViewporterMethods[0],
	}

	wpViewportMethods[0] = wlMessageDesc{name: &wpStrDestroy[0], signature: &wpStrEmpty[0], types: &wpViewporterTypes[0]}
	wpViewportMethods[1] = wlMessageDesc{name: &wpStrSetSource[0], signature: &wpStrFixed[0], types: &wpViewporterTypes[0]}
	wpViewportMethods[2] = wlMessageDesc{name: &wpStrSetDest[0], signature: &wpStrIntInt[0], types: &wpViewporterTypes[0]}
	wpViewportDesc = wlInterfaceDesc{
		name: &wpStrViewport[0], version: 1,
		methodCount: 3, methods: &wpViewportMethods[0],
	}
	wpViewporterReady = true
}

func newWaylandViewport(surface uintptr) uintptr {
	if wlViewporter == 0 || surface == 0 || !wpViewporterReady {
		return 0
	}
	return wlMarshal(0, wlViewporter, 1, uintptr(unsafe.Pointer(&wpViewportDesc)), 1, 0,
		0, uint64(surface))
}

// waylandViewportCrop maps a sub-rectangle of the surface's buffer to a smaller
// destination surface placed at the visible part's window coordinates.
func waylandViewportCrop(vp uintptr, sx, sy, sw, sh int32, dw, dh int32) {
	if vp == 0 {
		return
	}
	wlMarshal(0, vp, 1, 0, 0, 0,
		uint64(uint32(sx)), uint64(uint32(sy)), uint64(uint32(sw)), uint64(uint32(sh)))
	wlMarshal(0, vp, 2, 0, 0, 0, uint64(uint32(dw)), uint64(uint32(dh)))
}

func waylandViewportReset(vp uintptr) {
	if vp == 0 {
		return
	}
	// -1.0 fixed unsets the source and -1x-1 unsets the destination, which
	// restores the full surface.
	const (
		fixedUnset = uint64(0xffffff00)
		intUnset   = uint64(0xffffffff)
	)
	wlMarshal(0, vp, 1, 0, 0, 0, fixedUnset, fixedUnset, fixedUnset, fixedUnset)
	wlMarshal(0, vp, 2, 0, 0, 0, intUnset, intUnset)
}
