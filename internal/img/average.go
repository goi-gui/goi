package img

import "sync"

// averageSamples is the most points Average reads. A grid rather than every
// pixel keeps a 4K photo at a few thousand reads, which is what lets the bar
// sampling run on a frame.
const averageSamples = 4096

var (
	avgMu   sync.Mutex
	avgData = map[*Data]averageEntry{}
)

type averageEntry struct {
	gen     int
	r, g, b float64
}

// Average returns the mean sRGB the image shows, 0..1, sampled on a grid. The
// result is cached per image and recomputed when Gen says the pixels changed,
// so a still picture pays once and a video frame pays its own.
func (d *Data) Average() (r, g, b float64) {
	if d == nil || d.W == 0 || d.H == 0 || len(d.Pix) < 4 {
		return 0, 0, 0
	}
	avgMu.Lock()
	if e, ok := avgData[d]; ok && e.gen == d.Gen {
		avgMu.Unlock()
		return e.r, e.g, e.b
	}
	avgMu.Unlock()

	// A square grid, so a wide picture and a tall one cost the same.
	n := 1
	for n*n < averageSamples {
		n++
	}
	stepX := max(d.W/n, 1)
	stepY := max(d.H/n, 1)
	var sr, sg, sb, count float64
	for y := 0; y < d.H; y += stepY {
		row := y * d.W * 4
		for x := 0; x < d.W; x += stepX {
			i := row + x*4
			if i+3 >= len(d.Pix) {
				continue
			}
			sr += float64(d.Pix[i])
			sg += float64(d.Pix[i+1])
			sb += float64(d.Pix[i+2])
			count++
		}
	}
	if count == 0 {
		return 0, 0, 0
	}
	r, g, b = sr/count/255, sg/count/255, sb/count/255

	avgMu.Lock()
	if avgData == nil {
		avgData = map[*Data]averageEntry{}
	}
	// Dropping another image's entry keeps the map from growing with every
	// picture an app has ever shown; the cache is only a hint.
	if len(avgData) > 256 {
		clear(avgData)
	}
	avgData[d] = averageEntry{gen: d.Gen, r: r, g: g, b: b}
	avgMu.Unlock()
	return r, g, b
}

// ForgetAverage drops the cached mean of an image whose pixels Gen does not
// describe, such as one released and replaced.
func ForgetAverage(d *Data) {
	avgMu.Lock()
	delete(avgData, d)
	avgMu.Unlock()
}
