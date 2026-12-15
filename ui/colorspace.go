package ui

import (
	"fmt"
	"math"
	"reflect"

	"github.com/goi-gui/goi/internal/render"
	"github.com/goi-gui/goi/internal/widecolor"
)

// ColorSpace names an output colour space for wide-gamut palettes and exports.
type ColorSpace string

const (
	ColorSpaceSRGB      ColorSpace = "srgb"
	ColorSpaceDisplayP3 ColorSpace = "display-p3"
	ColorSpaceRec2020   ColorSpace = "rec-2020"
)

// ParseColorSpace accepts "srgb", "display-p3" (also "p3") and "rec-2020"
// (also "rec2020").
func ParseColorSpace(s string) (ColorSpace, error) {
	switch s {
	case "", "srgb", "sRGB":
		return ColorSpaceSRGB, nil
	case "display-p3", "p3", "P3":
		return ColorSpaceDisplayP3, nil
	case "rec-2020", "rec2020", "bt2020":
		return ColorSpaceRec2020, nil
	}
	return "", fmt.Errorf("ui: unknown color space %q (use srgb, display-p3 or rec-2020)", s)
}

// ConvertSRGBColor converts a 0xRRGGBBAA sRGB colour to the target colour
// space, encoding with the sRGB transfer function (display-p3 and Rec.2020 are
// encoded this way for PNG/export). Out-of-gamut components are clamped.
func ConvertSRGBColor(c uint32, cs ColorSpace) uint32 {
	if cs == "" || cs == ColorSpaceSRGB {
		return c
	}
	r := widecolor.SRGBToLinear(float64((c>>24)&0xFF) / 255)
	g := widecolor.SRGBToLinear(float64((c>>16)&0xFF) / 255)
	b := widecolor.SRGBToLinear(float64((c>>8)&0xFF) / 255)
	var out widecolor.RGB
	switch cs {
	case ColorSpaceDisplayP3:
		out = widecolor.SRGBToP3(widecolor.RGB{R: r, G: g, B: b})
	case ColorSpaceRec2020:
		out = widecolor.SRGBToRec2020(widecolor.RGB{R: r, G: g, B: b})
	default:
		return c
	}
	cl := func(v float64) uint32 {
		enc := widecolor.LinearToSRGB(v)
		if enc < 0 {
			enc = 0
		}
		if enc > 1 {
			enc = 1
		}
		return uint32(math.Round(enc * 255))
	}
	return cl(out.R)<<24 | cl(out.G)<<16 | cl(out.B)<<8 | (c & 0xFF)
}

// ThemeInColorSpace returns a copy of the theme whose colour roles are
// converted from sRGB to cs. It leaves the original theme untouched so a design
// can keep using the same named theme while an export or wide-gamut surface
// opts in.
func ThemeInColorSpace(t *Theme, cs ColorSpace) *Theme {
	if t == nil {
		return nil
	}
	if cs == "" || cs == ColorSpaceSRGB {
		return t
	}
	out := *t
	va := reflect.ValueOf(t.Colors)
	vo := reflect.ValueOf(&out.Colors).Elem()
	for i := 0; i < va.NumField(); i++ {
		vo.Field(i).SetUint(uint64(ConvertSRGBColor(uint32(va.Field(i).Uint()), cs)))
	}
	return &out
}

// SetColorSpace chooses the palette/export colour space: ColorSpaceSRGB
// (default), ColorSpaceDisplayP3 or ColorSpaceRec2020. The SDR compositor keeps
// drawing sRGB; use ConvertSRGBColor, ThemeInColorSpace or Capture16 when
// exporting wide-gamut output. An invalid value returns an error and leaves
// the setting unchanged.
func (a *App) SetColorSpace(cs ColorSpace) error {
	parsed, err := ParseColorSpace(string(cs))
	if err != nil {
		return err
	}
	if a == nil {
		return nil
	}
	a.colorSpace = parsed
	if parsed != ColorSpaceSRGB && a.driver != nil {
		if d, ok := a.driver.(*gpuDriver); ok {
			if gpu, ok := d.gpu.(*render.GPU); ok && !gpu.HDRSupported() {
				return fmt.Errorf("ui: color space %s requested but the surface is SDR (%s)", parsed, gpu.HDRCapabilities().Reason)
			}
		}
	}
	return nil
}

// ColorSpace reports the selected palette/export colour space.
func (a *App) ColorSpace() ColorSpace {
	if a == nil || a.colorSpace == "" {
		return ColorSpaceSRGB
	}
	return a.colorSpace
}

// HDRSupported reports whether the live window's presentation surface can
// present HDR frames. It is false in headless tests and on SDR backends; frames
// stay tone-mapped SDR and HDRCapabilities explains why.
func (a *App) HDRSupported() bool {
	if a == nil || a.driver == nil {
		return false
	}
	d, ok := a.driver.(*gpuDriver)
	if !ok || d == nil {
		return false
	}
	gpu, ok := d.gpu.(*render.GPU)
	return ok && gpu != nil && gpu.HDRSupported()
}

// HDRCapabilities returns the surface HDR/wide-gamut capability report, or a
// fallback report with the reason when no live GPU window exists.
func (a *App) HDRCapabilities() render.HDRCapabilities {
	if a == nil || a.driver == nil {
		return render.HDRCapabilities{Reason: "no live window (headless or not running); SDR RGBA8 only"}
	}
	d, ok := a.driver.(*gpuDriver)
	if !ok || d == nil {
		return render.HDRCapabilities{Reason: "no live window; SDR RGBA8 only"}
	}
	gpu, ok := d.gpu.(*render.GPU)
	if !ok || gpu == nil {
		return render.HDRCapabilities{Reason: "renderer unavailable; SDR RGBA8 only"}
	}
	return gpu.HDRCapabilities()
}

// HDRCapabilities is the exported report type from the renderer.
type HDRCapabilities = render.HDRCapabilities
