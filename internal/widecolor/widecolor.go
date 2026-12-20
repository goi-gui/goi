// Package widecolor holds linear RGB color space conversions and HDR transfer
// and tone-mapping helpers shared by image decoding, shaders and exports.
package widecolor

import "math"

// RGB is a linear-light RGB colour in 0..1+ range (HDR can exceed 1).
type RGB struct{ R, G, B float64 }

// Mat3 is a row-major 3x3 matrix.
type Mat3 [9]float64

func mul(a, b Mat3) Mat3 {
	var o Mat3
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			o[r*3+c] = a[r*3]*b[c] + a[r*3+1]*b[3+c] + a[r*3+2]*b[6+c]
		}
	}
	return o
}

func (m Mat3) apply(v RGB) RGB {
	return RGB{
		m[0]*v.R + m[1]*v.G + m[2]*v.B,
		m[3]*v.R + m[4]*v.G + m[5]*v.B,
		m[6]*v.R + m[7]*v.G + m[8]*v.B,
	}
}

func inv3(m Mat3) Mat3 {
	a, b, c := m[0], m[1], m[2]
	d, e, f := m[3], m[4], m[5]
	g, h, i := m[6], m[7], m[8]
	det := a*(e*i-f*h) - b*(d*i-f*g) + c*(d*h-e*g)
	if math.Abs(det) < 1e-15 {
		return Mat3{1, 0, 0, 0, 1, 0, 0, 0, 1}
	}
	k := 1 / det
	return Mat3{
		(e*i - f*h) * k, (c*h - b*i) * k, (b*f - c*e) * k,
		(f*g - d*i) * k, (a*i - c*g) * k, (c*d - a*f) * k,
		(d*h - e*g) * k, (b*g - a*h) * k, (a*e - b*d) * k,
	}
}

type primaries struct {
	rx, ry, gx, gy, bx, by float64
}

const (
	whiteX = 0.95047
	whiteY = 1.0
	whiteZ = 1.08883
)

// Normalize primaries to Y=1 and compute an RGB -> XYZ matrix (D65).
func rgbToXYZMatrix(p primaries) Mat3 {
	// Columns are the unnormalized chromaticity XYZ for each primary.
	col := func(x, y float64) [3]float64 {
		return [3]float64{x / y, 1, (1 - x - y) / y}
	}
	r, g, b := col(p.rx, p.ry), col(p.gx, p.gy), col(p.bx, p.by)
	// Solve scale factors S = M^-1 * white. M columns r,g,b.
	m := Mat3{r[0], g[0], b[0], r[1], g[1], b[1], r[2], g[2], b[2]}
	s := inv3(m).apply(RGB{whiteX, whiteY, whiteZ})
	return Mat3{
		r[0] * s.R, g[0] * s.G, b[0] * s.B,
		r[1] * s.R, g[1] * s.G, b[1] * s.B,
		r[2] * s.R, g[2] * s.G, b[2] * s.B,
	}
}

var (
	srgbPrim    = primaries{0.64, 0.33, 0.30, 0.60, 0.15, 0.06}
	p3Prim      = primaries{0.680, 0.320, 0.265, 0.690, 0.150, 0.060}
	rec2020Prim = primaries{0.708, 0.292, 0.170, 0.797, 0.131, 0.046}

	srgbXYZ = rgbToXYZMatrix(srgbPrim)

	p3ToSRGB      = mul(inv3(srgbXYZ), rgbToXYZMatrix(p3Prim))
	srgbToP3      = mul(inv3(rgbToXYZMatrix(p3Prim)), srgbXYZ)
	rec2020ToSRGB = mul(inv3(srgbXYZ), rgbToXYZMatrix(rec2020Prim))
	srgbToRec2020 = mul(inv3(rgbToXYZMatrix(rec2020Prim)), srgbXYZ)
)

// SRGBToLinear applies the sRGB EOTF.
func SRGBToLinear(v float64) float64 {
	if v <= 0 {
		return 0
	}
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

// fastLog2 returns log2(x) for positive normal x with ~1e-14 accuracy using
// range reduction and an odd series, avoiding the generic pow path.
func fastLog2(x float64) float64 {
	bits := math.Float64bits(x)
	e := int((bits>>52)&0x7ff) - 1023
	m := math.Float64frombits((bits & (1<<52 - 1)) | (1023 << 52))
	if m > 1.4142135623730951 {
		m *= 0.5
		e++
	}
	f := (m - 1) / (m + 1)
	f2 := f * f
	p := f * (1 + f2*(1.0/3+f2*(1.0/5+f2*(1.0/7+f2*(1.0/9+f2*(1.0/11+f2*(1.0/13+f2*(1.0/15))))))))
	return float64(e) + (2/math.Ln2)*p
}

// fastExp2Neg returns 2^y for y in about [-4, 0] with ~1e-14 accuracy.
func fastExp2Neg(y float64) float64 {
	n := int(y - 0.5)
	f := y - float64(n)
	t := f * math.Ln2
	p := 1 + t*(1+t*(0.5+t*(1.0/6+t*(1.0/24+t*(1.0/120+t*(1.0/720+t*(1.0/5040+t*(1.0/40320+t*(1.0/362880+t*(1.0/3628800+t*(1.0/39916800+t*(1.0/479001600))))))))))))
	return math.Float64frombits(uint64(1023+n)<<52) * p
}

// LinearToSRGB applies the sRGB OETF.
func LinearToSRGB(v float64) float64 {
	if math.IsNaN(v) || v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	if v <= 0.0031308 {
		return 12.92 * v
	}
	return 1.055*fastExp2Neg(fastLog2(v)*(5.0/12.0)) - 0.055
}

// LinearToSRGB8 encodes a linear channel to an 8-bit sRGB byte.
func LinearToSRGB8(v float64) uint8 {
	if v <= 0 || math.IsNaN(v) {
		return 0
	}
	if math.IsInf(v, 1) {
		return 255
	}
	return uint8(math.Round(LinearToSRGB(v) * 255))
}

// P3ToSRGB converts linear Display P3 RGB to linear sRGB, clamping only
// negative components after the matrix so HDR values keep their headroom.
func P3ToSRGB(c RGB) RGB {
	out := p3ToSRGB.apply(c)
	return RGB{clampLower(out.R), clampLower(out.G), clampLower(out.B)}
}

// SRGBToP3 converts linear sRGB to linear Display P3.
func SRGBToP3(c RGB) RGB { return srgbToP3.apply(c) }

// Rec2020ToSRGB converts linear Rec.2020 RGB to linear sRGB, clamping only
// negative components after the matrix so HDR values keep their headroom.
func Rec2020ToSRGB(c RGB) RGB {
	out := rec2020ToSRGB.apply(c)
	return RGB{clampLower(out.R), clampLower(out.G), clampLower(out.B)}
}

// SRGBToRec2020 converts linear sRGB to linear Rec.2020.
func SRGBToRec2020(c RGB) RGB { return srgbToRec2020.apply(c) }

func clampLower(v float64) float64 {
	if v < 0 {
		return 0
	}
	return v
}

// PQ constants (SMPTE ST 2084, 10000 nits normalized to 1.0).
const (
	pqm1 = 2610.0 / 16384.0
	pqm2 = 2523.0 / 4096.0 * 128.0
	pqc1 = 3424.0 / 4096.0
	pqc2 = 2413.0 / 4096.0 * 32.0
	pqc3 = 2392.0 / 4096.0 * 32.0
)

// PQEncode encodes a linear luminance (0..1 = 0..10000 nits) to PQ.
func PQEncode(lin float64) float64 {
	if lin <= 0 {
		return 0
	}
	y := math.Pow(lin, pqm1)
	return math.Pow((pqc1+pqc2*y)/(1+pqc3*y), pqm2)
}

// PQDecode decodes a PQ signal to linear (0..1 = 0..10000 nits).
func PQDecode(pq float64) float64 {
	if pq <= 0 {
		return 0
	}
	p := math.Pow(pq, 1/pqm2)
	num := math.Max(p-pqc1, 0)
	den := pqc2 - pqc3*p
	if den <= 0 {
		return 0
	}
	return math.Pow(num/den, 1/pqm1)
}

// HLGEncode encodes a scene-linear value (0..1) to HLG.
func HLGEncode(lin float64) float64 {
	if lin <= 0 {
		return 0
	}
	if lin <= 1.0/12.0 {
		return math.Sqrt(3 * lin)
	}
	return 0.17883277*math.Log(12*lin-0.28466892) + 0.55991073
}

// HLGDecode decodes HLG to scene-linear (0..1).
func HLGDecode(hlg float64) float64 {
	if hlg <= 0 {
		return 0
	}
	if hlg <= 0.5 {
		return hlg * hlg / 3
	}
	return (math.Exp((hlg-0.55991073)/0.17883277) + 0.28466892) / 12
}

// ToneMapValue maps a linear value to 0..1 using a tone-mapping curve.
// mode is "aces" (default), "reinhard", "filmic" or "linear". exposure <= 0
// uses 0.6.
func ToneMapValue(v, exposure float64, mode string) float64 {
	if v <= 0 || math.IsNaN(v) {
		return 0
	}
	if math.IsInf(v, 1) {
		return 1
	}
	if exposure <= 0 {
		exposure = 0.6
	}
	x := v * exposure
	var y float64
	if math.IsInf(x, 1) {
		return 1
	}
	switch mode {
	case "reinhard":
		y = x / (1 + x)
	case "filmic":
		// A soft shoulder that keeps highlights below white without the hue
		// shift of the ACES fit.
		y = (x * (0.8*x + 0.05)) / (x*(0.9*x+0.75) + 0.14)
	case "linear":
		y = x
	default: // aces
		y = (x * (2.51*x + 0.03)) / (x*(2.43*x+0.59) + 0.14)
	}
	if math.IsNaN(y) {
		return 0
	}
	if y <= 0 {
		return 0
	}
	if y >= 1 {
		return 1
	}
	return y
}
