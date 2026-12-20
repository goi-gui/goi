package accent

import (
	"bufio"
	"encoding/json"
	"strconv"
	"strings"
)

// gnomeAccents is GNOME's fixed accent palette, as used by libadwaita.
var gnomeAccents = map[string]Color{
	"blue":   {0x35, 0x84, 0xe4},
	"teal":   {0x21, 0x90, 0xa4},
	"green":  {0x3a, 0x94, 0x4a},
	"yellow": {0xc8, 0x88, 0x00},
	"orange": {0xed, 0x5b, 0x00},
	"red":    {0xe6, 0x2d, 0x42},
	"pink":   {0xd5, 0x61, 0x99},
	"purple": {0x91, 0x41, 0xac},
	"slate":  {0x6f, 0x83, 0x96},
}

func parseHex(s string) (Color, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "#"))
	if len(s) != 6 {
		return Color{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return Color{}, false
	}
	return Color{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v)}, true
}

// parseDMS reads the active mode's primary from DMS's generated palette.
func parseDMS(data []byte) (Color, bool) {
	var doc struct {
		Mode   string `json:"mode"`
		Colors map[string]struct {
			Primary string `json:"primary"`
		} `json:"colors"`
	}
	if json.Unmarshal(data, &doc) != nil || doc.Mode == "" {
		return Color{}, false
	}
	mode, ok := doc.Colors[doc.Mode]
	if !ok {
		return Color{}, false
	}
	return parseHex(mode.Primary)
}

func parseKDE(data []byte) (Color, bool) {
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	inGeneral := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inGeneral = line == "[General]"
			continue
		}
		if !inGeneral {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != "AccentColor" {
			continue
		}
		parts := strings.Split(strings.TrimSpace(v), ",")
		if len(parts) != 3 {
			return Color{}, false
		}
		var ch [3]uint8
		for i, p := range parts {
			n, err := strconv.Atoi(strings.TrimSpace(p))
			if err != nil || n < 0 || n > 255 {
				return Color{}, false
			}
			ch[i] = uint8(n)
		}
		return Color{R: ch[0], G: ch[1], B: ch[2]}, true
	}
	return Color{}, false
}

func parseGsettings(data []byte) (Color, bool) {
	name := strings.Trim(strings.TrimSpace(string(data)), "'\"")
	c, ok := gnomeAccents[name]
	return c, ok
}

// parsePortalValue unwraps the portal's variant (sometimes nested) and reads a
// (r, g, b) float triple. Values outside 0..1 mean the user has not set one.
func parsePortalValue(v any) (Color, bool) {
	for i := 0; i < 8; i++ {
		unwrapper, ok := v.(interface{ Value() any })
		if !ok {
			break
		}
		v = unwrapper.Value()
	}
	var f []float64
	switch x := v.(type) {
	case []float64:
		f = x
	case []any:
		for _, e := range x {
			n, ok := e.(float64)
			if !ok {
				return Color{}, false
			}
			f = append(f, n)
		}
	case [3]float64:
		f = x[:]
	default:
		return Color{}, false
	}
	if len(f) != 3 {
		return Color{}, false
	}
	for _, n := range f {
		if n < 0 || n > 1 {
			return Color{}, false
		}
	}
	return Color{R: unit(f[0]), G: unit(f[1]), B: unit(f[2])}, true
}
