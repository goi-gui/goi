//go:build terminal || all

package text

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"

	"github.com/go-text/typesetting/font"
)

// Maple Mono NF CN is the terminal face: monospace Latin, Nerd Font icons and
// CJK in one file. It ships only when the terminal tag (or all) is on, gzipped
// because the 20 MB TTF compresses to ~9.5 MB and is only decompressed if a
// design actually draws a terminal.
//
//go:embed fonts/maple-mono-nf-cn.ttf.gz
var terminalGZ []byte

const terminalFamily = "Maple Mono NF CN"

// TerminalFamily is the monospace family a terminal draws with.
func TerminalFamily() string { return terminalFamily }

// ensureTerminalFontLocked parses the embedded terminal face on first use, so
// a library that never draws a terminal does not pay for the parse. The caller
// holds l.mu.
func ensureTerminalFontLocked(l *Library) {
	if len(terminalGZ) == 0 {
		return
	}
	if _, ok := l.families[terminalFamily]; ok {
		return
	}
	zr, err := gzip.NewReader(bytes.NewReader(terminalGZ))
	if err != nil {
		return
	}
	data, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil {
		return
	}
	if f, err := font.ParseTTF(bytes.NewReader(data)); err == nil {
		l.families[terminalFamily] = familyFace{face: f, tag: l.familyTag}
		l.familyTag += 2
	}
}
