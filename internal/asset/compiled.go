package asset

import (
	"bytes"
	"compress/gzip"
	"encoding/gob"
	"fmt"
	"io"
	"sync"

	"github.com/goi-gui/goi/internal/syntax"
)

var registerGobOnce sync.Once

func registerGobTypes() {
	registerGobOnce.Do(func() {
		for _, v := range []any{
			&syntax.String{}, &syntax.Number{}, &syntax.Bool{}, &syntax.Color{},
			&syntax.List{}, &syntax.Transition{}, &syntax.Effect{},
			&syntax.ThemeTransition{}, &syntax.Duration{}, &syntax.Nil{},
			&syntax.Ident{}, &syntax.Map{}, &syntax.Percent{}, &syntax.Ref{},
			&syntax.Index{}, &syntax.SlotRef{}, &syntax.FuncLit{}, &syntax.Call{},
			&syntax.Binary{}, &syntax.Unary{}, &syntax.Shadow{}, &syntax.Rotate{},
			&syntax.Scale{}, &syntax.Ternary{}, &syntax.Modifier{},
			&syntax.Property{}, &syntax.Element{}, &syntax.Block{},
		} {
			gob.Register(v)
		}
	})
}

// EncodeCompiledBundle serializes one validated design bundle for a release
// build. The generator embeds the returned gzip/gob bytes in Go source, and
// DecodeCompiledBundle restores the expanded syntax tree without parsing source
// or validating it again on startup.
func EncodeCompiledBundle(b *Bundle) ([]byte, error) {
	if b == nil || b.File == nil {
		return nil, fmt.Errorf("asset: cannot compile an empty bundle")
	}
	registerGobTypes()
	// Sources are only for diagnostics against the original .goi files, which
	// release builds no longer embed. The validated syntax tree carries every
	// runtime detail.
	compiled := &Bundle{File: b.File, Files: append([]string(nil), b.Files...)}
	var raw bytes.Buffer
	if err := gob.NewEncoder(&raw).Encode(compiled); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	zw, err := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(raw.Bytes()); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// DecodeCompiledBundle restores a bundle made by EncodeCompiledBundle.
func DecodeCompiledBundle(data []byte) (*Bundle, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("asset: empty compiled design")
	}
	registerGobTypes()
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("asset: compiled design: %w", err)
	}
	raw, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil {
		return nil, fmt.Errorf("asset: compiled design: %w", err)
	}
	var b Bundle
	if err := gob.NewDecoder(bytes.NewReader(raw)).Decode(&b); err != nil {
		return nil, fmt.Errorf("asset: compiled design: %w", err)
	}
	if b.File == nil {
		return nil, fmt.Errorf("asset: compiled design has no syntax tree")
	}
	return &b, nil
}
