// Package qr encodes byte-mode QR Code symbols (versions 1-10) for goi's
// scannable Code widgets. It is pure Go and has no external dependencies.
package qr

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// ErrTooLong is returned when the payload does not fit any supported version
// (versions 1-10) at the requested error correction level.
var ErrTooLong = errors.New("qr: data too long")

// ErrInvalidLevel is returned when Encode gets a Level outside Low..High.
var ErrInvalidLevel = errors.New("qr: invalid error correction level")

// Level is a QR error correction level.
type Level int

// Error correction levels, from the least to the most redundant.
const (
	Low Level = iota
	Medium
	Quartile
	High
)

// ParseLevel maps a design's errorCorrection word (and the short spec letters
// L/M/Q/H) to a Level. Unknown values fall back to Medium.
func ParseLevel(s string) Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "low", "l":
		return Low
	case "medium", "m":
		return Medium
	case "quartile", "q":
		return Quartile
	case "high", "h":
		return High
	default:
		return Medium
	}
}

// MaxVersion is the largest QR version this encoder produces.
const MaxVersion = 10

// totalCodewords is the number of data + error correction codewords per version.
var totalCodewords = [MaxVersion + 1]int{0, 26, 44, 70, 100, 134, 172, 196, 242, 292, 346}

// ecPerBlock and numBlocks index [level][version].
var ecPerBlock = [4][MaxVersion + 1]int{
	Low:      {0, 7, 10, 15, 20, 26, 18, 20, 24, 30, 18},
	Medium:   {0, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26},
	Quartile: {0, 13, 22, 18, 26, 18, 24, 18, 22, 20, 24},
	High:     {0, 17, 28, 22, 16, 22, 28, 26, 26, 24, 28},
}

var numBlocks = [4][MaxVersion + 1]int{
	Low:      {0, 1, 1, 1, 1, 1, 2, 2, 2, 2, 4},
	Medium:   {0, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5},
	Quartile: {0, 1, 1, 2, 2, 4, 4, 6, 6, 8, 8},
	High:     {0, 1, 1, 2, 4, 4, 4, 5, 6, 8, 8},
}

var alignCenters = [MaxVersion + 1][]int{
	1:  nil,
	2:  {6, 18},
	3:  {6, 22},
	4:  {6, 26},
	5:  {6, 30},
	6:  {6, 34},
	7:  {6, 22, 38},
	8:  {6, 24, 42},
	9:  {6, 26, 46},
	10: {6, 28, 50},
}

// dataCodewords returns the number of data codewords in one symbol.
func dataCodewords(version int, level Level) int {
	return totalCodewords[version] - ecPerBlock[level][version]*numBlocks[level][version]
}

// countBits is the byte-mode character count field width for a version.
func countBits(version int) int {
	if version <= 9 {
		return 8
	}
	return 16
}

// bitWriter appends bits MSB-first.
type bitWriter struct {
	bits []bool
}

func (w *bitWriter) append(value, n int) {
	for i := n - 1; i >= 0; i-- {
		w.bits = append(w.bits, (value>>i)&1 != 0)
	}
}

// Galois field GF(256) with primitive polynomial x^8 + x^4 + x^3 + x^2 + 1.
var gfExp [512]byte
var gfLog [256]byte

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		gfExp[i] = byte(x)
		gfLog[x] = byte(i)
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11D
		}
	}
	for i := 255; i < len(gfExp); i++ {
		gfExp[i] = gfExp[i-255]
	}
}

func gfMul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return gfExp[int(gfLog[a])+int(gfLog[b])]
}

// rsGenerator builds the Reed-Solomon generator polynomial of the given degree,
// with coefficients in descending order and a leading one.
func rsGenerator(degree int) []byte {
	gen := []byte{1}
	for i := 0; i < degree; i++ {
		root := gfExp[i]
		next := make([]byte, len(gen)+1)
		for j, v := range gen {
			next[j] ^= v
			next[j+1] ^= gfMul(v, root)
		}
		gen = next
	}
	return gen
}

// rsRemainder returns the Reed-Solomon error correction codewords for data.
func rsRemainder(data, gen []byte) []byte {
	rem := make([]byte, len(gen)-1)
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[len(rem)-1] = 0
		for i, g := range gen[1:] {
			rem[i] ^= gfMul(g, factor)
		}
	}
	return rem
}

// needsUTF8ECI reports whether data is non-ASCII valid UTF-8, which is what
// the UTF-8 ECI header should mark.
func needsUTF8ECI(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	for _, b := range data {
		if b >= 0x80 {
			return true
		}
	}
	return false
}

// Encode returns the QR module matrix for a payload. The result is size x size
// in row-major order, where true is a dark module; the quiet zone is not
// included.
func Encode(data []byte, level Level) ([][]bool, error) {
	if level < Low || level > High {
		return nil, ErrInvalidLevel
	}
	// Non-ASCII valid UTF-8 payloads carry an ECI 26 header so decoders do not
	// read the bytes as Latin-1. Invalid UTF-8 bytes are left as raw bytes.
	utf8ECI := needsUTF8ECI(data)
	bitsNeeded := func(v int) int {
		n := 4 + countBits(v) + len(data)*8
		if utf8ECI {
			n += 12
		}
		return n
	}
	version := 0
	for v := 1; v <= MaxVersion; v++ {
		if bitsNeeded(v) <= dataCodewords(v, level)*8 {
			version = v
			break
		}
	}
	if version == 0 {
		return nil, ErrTooLong
	}
	size := version*4 + 17

	// Build the data codeword stream: optional ECI, mode, length, payload,
	// terminator and pad bytes.
	dataBytes := dataCodewords(version, level)
	var w bitWriter
	if utf8ECI {
		w.append(0b0111, 4)
		w.append(26, 8)
	}
	w.append(0b0100, 4)
	w.append(len(data), countBits(version))
	for _, b := range data {
		w.append(int(b), 8)
	}
	capacity := dataBytes * 8
	for i := 0; i < 4 && len(w.bits) < capacity; i++ {
		w.bits = append(w.bits, false)
	}
	for len(w.bits)%8 != 0 {
		w.bits = append(w.bits, false)
	}
	pad := []byte{0xEC, 0x11}
	for i := 0; len(w.bits) < capacity; i++ {
		p := pad[i%2]
		for b := 7; b >= 0; b-- {
			w.bits = append(w.bits, (p>>b)&1 != 0)
		}
	}
	dataCW := make([]byte, dataBytes)
	for i := range dataCW {
		var b byte
		for j := 0; j < 8; j++ {
			b <<= 1
			if w.bits[i*8+j] {
				b |= 1
			}
		}
		dataCW[i] = b
	}

	// Split into Reed-Solomon blocks and interleave.
	blocks := numBlocks[level][version]
	ecLen := ecPerBlock[level][version]
	shortLen := dataBytes / blocks
	longBlocks := dataBytes % blocks
	shortBlocks := blocks - longBlocks
	gen := rsGenerator(ecLen)
	dataBlocks := make([][]byte, blocks)
	ecBlocks := make([][]byte, blocks)
	offset := 0
	maxData := shortLen
	if longBlocks > 0 {
		maxData++
	}
	for i := 0; i < blocks; i++ {
		n := shortLen
		if i >= shortBlocks {
			n++
		}
		block := dataCW[offset : offset+n]
		dataBlocks[i] = block
		ecBlocks[i] = rsRemainder(block, gen)
		offset += n
	}
	stream := make([]byte, 0, totalCodewords[version])
	for i := 0; i < maxData; i++ {
		for j := 0; j < blocks; j++ {
			if i < len(dataBlocks[j]) {
				stream = append(stream, dataBlocks[j][i])
			}
		}
	}
	for i := 0; i < ecLen; i++ {
		for j := 0; j < blocks; j++ {
			stream = append(stream, ecBlocks[j][i])
		}
	}

	// Function patterns and reserved areas.
	modules := makeBoolMatrix(size)
	function := makeBoolMatrix(size)
	setFunc := func(r, c int, dark bool) {
		if r < 0 || c < 0 || r >= size || c >= size {
			return
		}
		modules[r][c] = dark
		function[r][c] = true
	}
	for i := 0; i < size; i++ {
		setFunc(6, i, i%2 == 0)
		setFunc(i, 6, i%2 == 0)
	}
	drawFinder := func(cr, cc int) {
		for dr := -4; dr <= 4; dr++ {
			for dc := -4; dc <= 4; dc++ {
				dist := max(absInt(dr), absInt(dc))
				setFunc(cr+dr, cc+dc, dist == 3 || dist <= 1)
			}
		}
	}
	drawFinder(3, 3)
	drawFinder(3, size-4)
	drawFinder(size-4, 3)
	centers := alignCenters[version]
	for _, cr := range centers {
		for _, cc := range centers {
			// The three finder corners have no alignment pattern; patterns on
			// the timing row/column are real and replace the timing modules.
			if (cr == 6 && cc == 6) || (cr == 6 && cc == size-7) || (cr == size-7 && cc == 6) {
				continue
			}
			for dr := -2; dr <= 2; dr++ {
				for dc := -2; dc <= 2; dc++ {
					dist := max(absInt(dr), absInt(dc))
					setFunc(cr+dr, cc+dc, dist != 1)
				}
			}
		}
	}
	// Reserve the format information modules and the always-dark module.
	for i := 0; i <= 8; i++ {
		if i != 6 {
			setFunc(i, 8, false)
			setFunc(8, i, false)
		}
	}
	for i := 0; i < 8; i++ {
		setFunc(8, size-1-i, false)
	}
	for i := 0; i < 7; i++ {
		setFunc(size-7+i, 8, false)
	}
	setFunc(size-8, 8, true)
	if version >= 7 {
		bits := versionInfo(version)
		for i := 0; i < 18; i++ {
			bit := (bits>>i)&1 != 0
			a := size - 11 + i%3
			b := i / 3
			setFunc(b, a, bit)
			setFunc(a, b, bit)
		}
	}

	// Place data modules in the two-column zigzag from the bottom-right.
	bitIndex := 0
	nextBit := func() bool {
		if bitIndex >= len(stream)*8 {
			bitIndex++
			return false
		}
		b := (stream[bitIndex/8]>>(7-bitIndex%8))&1 != 0
		bitIndex++
		return b
	}
	upward := true
	for right := size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < size; vert++ {
			r := vert
			if upward {
				r = size - 1 - vert
			}
			for j := 0; j < 2; j++ {
				c := right - j
				if function[r][c] {
					continue
				}
				modules[r][c] = nextBit()
			}
		}
		upward = !upward
	}

	// Pick the mask with the lowest penalty.
	best := modules
	bestPenalty := int(^uint(0) >> 1)
	for mask := 0; mask < 8; mask++ {
		candidate := cloneMatrix(modules)
		for r := 0; r < size; r++ {
			for c := 0; c < size; c++ {
				if !function[r][c] && maskBit(mask, r, c) {
					candidate[r][c] = !candidate[r][c]
				}
			}
		}
		drawFormatBits(candidate, size, level, mask)
		if p := penalty(candidate); p < bestPenalty {
			bestPenalty = p
			best = candidate
		}
	}
	return best, nil
}

func makeBoolMatrix(n int) [][]bool {
	m := make([][]bool, n)
	for i := range m {
		m[i] = make([]bool, n)
	}
	return m
}

func cloneMatrix(m [][]bool) [][]bool {
	out := make([][]bool, len(m))
	for i, row := range m {
		out[i] = append([]bool(nil), row...)
	}
	return out
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func formatBits(level Level) int {
	switch level {
	case Low:
		return 1
	case Quartile:
		return 3
	case High:
		return 2
	default:
		return 0
	}
}

// drawFormatBits writes the 15-bit BCH format information in both copies.
func drawFormatBits(m [][]bool, size int, level Level, mask int) {
	data := formatBits(level)<<3 | mask
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	bits := (data<<10 | rem) ^ 0x5412
	get := func(i int) bool { return (bits>>i)&1 != 0 }
	for i := 0; i <= 5; i++ {
		m[i][8] = get(i)
	}
	m[7][8] = get(6)
	m[8][8] = get(7)
	m[8][7] = get(8)
	for i := 9; i < 15; i++ {
		m[8][14-i] = get(i)
	}
	for i := 0; i < 8; i++ {
		m[8][size-1-i] = get(i)
	}
	for i := 8; i < 15; i++ {
		m[size-15+i][8] = get(i)
	}
	m[size-8][8] = true
}

// versionInfo computes the 18-bit BCH version information for versions 7-10.
func versionInfo(version int) int {
	rem := version
	for i := 0; i < 12; i++ {
		rem = (rem << 1) ^ ((rem >> 11) * 0x1F25)
	}
	return (version << 12) | rem
}

func maskBit(mask, r, c int) bool {
	switch mask {
	case 0:
		return (r+c)%2 == 0
	case 1:
		return r%2 == 0
	case 2:
		return c%3 == 0
	case 3:
		return (r+c)%3 == 0
	case 4:
		return (r/2+c/3)%2 == 0
	case 5:
		return (r*c)%2+(r*c)%3 == 0
	case 6:
		return ((r*c)%2+(r*c)%3)%2 == 0
	case 7:
		return ((r+c)%2+(r*c)%3)%2 == 0
	}
	return false
}

// penalty scores one masked candidate using the four QR penalty rules.
func penalty(m [][]bool) int {
	size := len(m)
	total := 0
	// Rule 1: runs of five or more same-colour modules in a row or column.
	for r := 0; r < size; r++ {
		run := 1
		for c := 1; c < size; c++ {
			if m[r][c] == m[r][c-1] {
				run++
				if run == 5 {
					total += 3
				} else if run > 5 {
					total++
				}
			} else {
				run = 1
			}
		}
	}
	for c := 0; c < size; c++ {
		run := 1
		for r := 1; r < size; r++ {
			if m[r][c] == m[r-1][c] {
				run++
				if run == 5 {
					total += 3
				} else if run > 5 {
					total++
				}
			} else {
				run = 1
			}
		}
	}
	// Rule 2: 2x2 blocks of one colour.
	for r := 0; r < size-1; r++ {
		for c := 0; c < size-1; c++ {
			v := m[r][c]
			if v == m[r][c+1] && v == m[r+1][c] && v == m[r+1][c+1] {
				total += 3
			}
		}
	}
	// Rule 3: finder-like 1:1:3:1:1 patterns with four light modules beside them.
	pattern := func(get func(i int) bool) bool {
		// 10111010000 or 00001011101
		a := get(0) && !get(1) && get(2) && get(3) && get(4) && !get(5) && get(6) && !get(7) && !get(8) && !get(9) && !get(10)
		b := !get(0) && !get(1) && !get(2) && !get(3) && get(4) && !get(5) && get(6) && get(7) && get(8) && !get(9) && get(10)
		return a || b
	}
	for r := 0; r < size; r++ {
		for c := 0; c+11 <= size; c++ {
			if pattern(func(i int) bool { return m[r][c+i] }) {
				total += 40
			}
		}
	}
	for c := 0; c < size; c++ {
		for r := 0; r+11 <= size; r++ {
			if pattern(func(i int) bool { return m[r+i][c] }) {
				total += 40
			}
		}
	}
	// Rule 4: balance dark and light modules around 50%.
	dark := 0
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if m[r][c] {
				dark++
			}
		}
	}
	percent := dark * 100 / (size * size)
	diff := percent - 50
	if diff < 0 {
		diff = -diff
	}
	total += (diff / 5) * 10
	return total
}
