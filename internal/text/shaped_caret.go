package text

import (
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/bidi"
)

type caretCluster struct {
	Start, End int
	X0, X1     float64
	RTL        bool
}

// ShapedCaretMap maps between byte offsets and visual x using the real shaped
// glyph clusters (emoji fallback runs, ligatures, combining marks and bidi runs
// all agree with what the renderer draws).
type ShapedCaretMap struct {
	clusters []caretCluster
	width    float64
	length   int
}

// LineWidth returns the shaped visual width of the line.
func (m *ShapedCaretMap) LineWidth() float64 {
	if m == nil {
		return 0
	}
	return m.width
}

// CaretMap shapes s and builds the cluster-exact caret mapping.
func (f *Face) CaretMap(s string) *ShapedCaretMap {
	if f == nil || s == "" {
		return &ShapedCaretMap{}
	}
	if f.carets != nil {
		if m := f.carets[s]; m != nil {
			return m
		}
	}
	m := &ShapedCaretMap{length: len(s)}
	pen := 0.0
	for _, run := range f.ShapeRuns(s) {
		if run.Face == nil {
			continue
		}
		runes := []rune(run.Text)
		offsets := make([]int, len(runes)+1)
		for i, r := range runes {
			offsets[i+1] = offsets[i] + utf8.RuneLen(r)
		}
		type span struct {
			idx       int
			runeEnd   int
			x0, x1    float64
			firstSeen int
		}
		spans := map[int]*span{}
		order := []int{}
		seq := 0
		for _, gl := range run.Output.Glyphs {
			idx := gl.TextIndex()
			if idx < 0 {
				idx = 0
			}
			if idx > len(runes) {
				idx = len(runes)
			}
			adv := float64(gl.Advance) / 64
			if sp, ok := spans[idx]; ok {
				if pen < sp.x0 {
					sp.x0 = pen
				}
				pen += adv
				if pen > sp.x1 {
					sp.x1 = pen
				}
			} else {
				x0 := pen
				pen += adv
				spans[idx] = &span{idx: idx, x0: x0, x1: pen, firstSeen: seq}
				order = append(order, idx)
				seq++
			}
		}
		if len(order) == 0 {
			continue
		}
		sortedIdx := append([]int(nil), order...)
		sort.Ints(sortedIdx)
		runRTL := baseDirection(run.Text)
		if len(order) > 1 && order[0] > order[len(order)-1] {
			runRTL = true
		}
		for i, idx := range sortedIdx {
			runeEnd := len(runes)
			if i+1 < len(sortedIdx) {
				runeEnd = sortedIdx[i+1]
			}
			if runeEnd <= idx {
				runeEnd = idx + 1
			}
			if runeEnd > len(runes) {
				runeEnd = len(runes)
			}
			sp := spans[idx]
			sp.runeEnd = runeEnd
		}
		for _, idx := range sortedIdx {
			sp := spans[idx]
			bStart := run.Start + offsets[idx]
			bEnd := run.Start + offsets[sp.runeEnd]
			rtl := clusterRTL(runes[idx:sp.runeEnd])
			if rtl == nil {
				dir := runRTL
				rtl = &dir
			}
			m.clusters = append(m.clusters, caretCluster{
				Start: bStart, End: bEnd, X0: sp.x0, X1: sp.x1, RTL: *rtl,
			})
		}
	}
	m.width = pen
	if f.carets == nil || len(f.carets) >= maxShapedRuns {
		f.carets = make(map[string]*ShapedCaretMap)
	}
	f.carets[s] = m
	return m
}

// clusterRTL reports the direction of the first strong bidi rune in a cluster;
// nil means neutral (inherit the run/paragraph direction).
func clusterRTL(rs []rune) *bool {
	for _, r := range rs {
		prop, _ := bidi.LookupRune(r)
		switch prop.Class() {
		case bidi.R, bidi.AL:
			v := true
			return &v
		case bidi.L:
			v := false
			return &v
		}
	}
	return nil
}

func (c caretCluster) startEdge() float64 {
	if c.RTL {
		return c.X1
	}
	return c.X0
}
func (c caretCluster) endEdge() float64 {
	if c.RTL {
		return c.X0
	}
	return c.X1
}

// clusterFor returns the cluster whose logical range contains idx (for idx <
// length) or the last logical cluster at idx == length.
func (m *ShapedCaretMap) clusterFor(idx int) *caretCluster {
	if m == nil || len(m.clusters) == 0 {
		return nil
	}
	if idx >= m.length {
		for i := range m.clusters {
			if m.clusters[i].End == m.length {
				return &m.clusters[i]
			}
		}
		return &m.clusters[len(m.clusters)-1]
	}
	for i := range m.clusters {
		c := &m.clusters[i]
		if idx >= c.Start && idx < c.End {
			return c
		}
	}
	return nil
}

// CaretX returns the visual x for a byte index. Indices inside a multi-rune
// cluster (a ligature or combining sequence) snap to the cluster's logical
// start edge so the caret never sits inside one shaped glyph.
func (m *ShapedCaretMap) CaretX(idx int) float64 {
	if m == nil || len(m.clusters) == 0 {
		return 0
	}
	if idx <= 0 {
		for i := range m.clusters {
			if m.clusters[i].Start == 0 {
				return m.clusters[i].startEdge()
			}
		}
		return 0
	}
	c := m.clusterFor(idx)
	if c == nil {
		return m.width
	}
	if idx >= m.length {
		return c.endEdge()
	}
	if idx == c.Start {
		return c.startEdge()
	}
	return c.startEdge()
}

// IndexAt returns the byte index of the shaped cluster boundary nearest to x.
func (m *ShapedCaretMap) IndexAt(x float64) int {
	if m == nil || len(m.clusters) == 0 {
		return 0
	}
	bestIdx := 0
	bestD := math.Inf(1)
	passes := 2 + 2*len(m.clusters)
	for pass := 0; pass < passes; pass++ {
		var idx int
		switch {
		case pass == 0:
			idx = 0
		case pass == 1:
			idx = m.length
		default:
			c := &m.clusters[(pass-2)/2]
			if (pass-2)%2 == 0 {
				idx = c.Start
			} else {
				idx = c.End
			}
		}
		if idx < 0 || idx > m.length {
			continue
		}
		px := m.CaretX(idx)
		d := math.Abs(px - x)
		if d < bestD-1e-9 || (math.Abs(d-bestD) <= 1e-9 && idx < bestIdx) {
			bestD, bestIdx = d, idx
		}
	}
	return bestIdx
}

// Stops returns every distinct logical caret stop sorted by visual x.
func (m *ShapedCaretMap) Stops() []CaretStop {
	if m == nil || len(m.clusters) == 0 {
		return []CaretStop{{Index: 0, X: 0}}
	}
	var seenStack [256]bool
	limit := m.length + 1
	var seen []bool
	if limit <= len(seenStack) {
		seen = seenStack[:limit]
	} else {
		seen = make([]bool, limit)
	}
	stops := make([]CaretStop, 0, passesCap(len(m.clusters)))
	passes := 2 + 2*len(m.clusters)
	for pass := 0; pass < passes; pass++ {
		var idx int
		switch {
		case pass == 0:
			idx = 0
		case pass == 1:
			idx = m.length
		default:
			c := &m.clusters[(pass-2)/2]
			if (pass-2)%2 == 0 {
				idx = c.Start
			} else {
				idx = c.End
			}
		}
		if idx < 0 || idx > m.length || seen[idx] {
			continue
		}
		seen[idx] = true
		stops = append(stops, CaretStop{Index: idx, X: m.CaretX(idx)})
	}
	sort.Slice(stops, func(i, j int) bool {
		if stops[i].X == stops[j].X {
			return stops[i].Index < stops[j].Index
		}
		return stops[i].X < stops[j].X
	})
	return stops
}

// SelectionRanges returns merged visual highlight spans for logical [a,b).
// Any cluster touched by the selection is highlighted whole.
func (m *ShapedCaretMap) SelectionRanges(a, b int) [][2]float64 {
	if m == nil || len(m.clusters) == 0 {
		return nil
	}
	if a > b {
		a, b = b, a
	}
	if a < 0 {
		a = 0
	}
	if b > m.length {
		b = m.length
	}
	if b <= a {
		return nil
	}
	out := make([][2]float64, 0, len(m.clusters))
	for i := range m.clusters {
		c := m.clusters[i]
		if c.End <= a || c.Start >= b {
			continue
		}
		x0, x1 := c.X0, c.X1
		if x0 > x1 {
			x0, x1 = x1, x0
		}
		out = append(out, [2]float64{x0, x1})
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	n := 0
	for _, sp := range out {
		if n > 0 && sp[0] <= out[n-1][1]+0.01 {
			if sp[1] > out[n-1][1] {
				out[n-1][1] = sp[1]
			}
			continue
		}
		out[n] = sp
		n++
	}
	return out[:n]
}

// StyledRun is one style/font-size run of a rich line.
type StyledRun struct {
	Text string
	Face *Face
}

// StyledCaretMap matches a rich line painted as consecutive style runs. A
// right-to-left base line orders the style runs right to left; each run uses
// its own face's shaped cluster map.
func StyledCaretMap(runs []StyledRun) *ShapedCaretMap {
	if len(runs) == 0 {
		return &ShapedCaretMap{}
	}
	type part struct {
		m     *ShapedCaretMap
		start int
	}
	var partBuf [8]part
	parts := partBuf[:0]
	var all strings.Builder
	for _, r := range runs {
		all.WriteString(r.Text)
	}
	offset := 0
	for _, r := range runs {
		if r.Text == "" {
			continue
		}
		parts = append(parts, part{m: r.Face.CaretMap(r.Text), start: offset})
		offset += len(r.Text)
	}
	out := &ShapedCaretMap{length: all.Len()}
	if len(parts) == 0 {
		return out
	}
	totalClusters := 0
	for i := range parts {
		totalClusters += len(parts[i].m.clusters)
	}
	if totalClusters > 0 {
		out.clusters = make([]caretCluster, 0, totalClusters)
	}
	pen := 0.0
	if baseDirection(all.String()) {
		for pi := len(parts) - 1; pi >= 0; pi-- {
			p := parts[pi]
			for _, c := range p.m.clusters {
				out.clusters = append(out.clusters, caretCluster{
					Start: p.start + c.Start, End: p.start + c.End,
					X0: pen + c.X0, X1: pen + c.X1, RTL: c.RTL,
				})
			}
			pen += p.m.width
		}
	} else {
		for pi := range parts {
			p := parts[pi]
			for _, c := range p.m.clusters {
				out.clusters = append(out.clusters, caretCluster{
					Start: p.start + c.Start, End: p.start + c.End,
					X0: pen + c.X0, X1: pen + c.X1, RTL: c.RTL,
				})
			}
			pen += p.m.width
		}
	}
	out.width = pen
	return out
}

func passesCap(clusters int) int {
	return 2 + 2*clusters
}
