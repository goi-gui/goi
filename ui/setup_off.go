//go:build !setup && !all && !goi_compiled_setup

package ui

import (
	"errors"

	"github.com/goi-gui/goi/internal/syntax"
)

// loadSetups keeps a core build free of the interpreter. A design that asks
// for setup needs the tag; silently treating its names as literals would hide
// the missing feature.
func loadSetups(f *syntax.File) (setupBuild, error) {
	if f != nil && len(f.Setups) > 0 {
		return setupBuild{}, errors.New("this design uses setup; build with -tags setup (or all)")
	}
	if f != nil && len(syntax.FuncLits(f)) > 0 {
		return setupBuild{}, errors.New("this design uses inline functions; build with -tags setup (or all)")
	}
	return setupBuild{}, nil
}
