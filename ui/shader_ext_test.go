package ui

import (
	"image"
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/paint"
)

func TestShaderExtendedAPIAndErrorPaint(t *testing.T) {
	_, win, _ := inputFixture(t, `Window { Shader { id: sh width: 200 height: 100 semanticsLabel: "Procedural preview" } }`, 300, 200)
	sh := MustByID[*Shader](win, "sh")
	sh.SetFragment("@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f { return vec4f(1.0); }")
	before := sh.Revision()
	sh.SetResolutionScale(0.5)
	if sh.ResolutionScale() != 0.5 || sh.Revision() == before {
		t.Errorf("resolution scale/revision = %v/%d", sh.ResolutionScale(), sh.Revision())
	}
	sh.SetResolutionScale(99)
	if sh.ResolutionScale() != 2 {
		t.Errorf("scale clamp = %v", sh.ResolutionScale())
	}
	rev := sh.Revision()
	sh.SetVertex("@vertex fn goi_vs(@builtin(vertex_index) vi: u32) -> GoiOut { var o: GoiOut; o.pos = vec4f(0.0); return o; }")
	if sh.VertexSource() == "" || sh.Revision() != rev+1 {
		t.Error("SetVertex did not bump revision")
	}
	im := image.NewRGBA(image.Rect(0, 0, 2, 2))
	sh.SetTextures(im, nil, im, nil, im)
	if len(sh.Textures()) != 4 {
		t.Errorf("textures = %d, want capped at 4", len(sh.Textures()))
	}
	rev = sh.Revision()
	sh.Reload()
	if sh.Revision() != rev+1 || sh.Error != "" {
		t.Error("Reload did not clear error/bump revision")
	}
	// Compile error is visible as an error wash + text op.
	sh.SetFrame(nil)
	sh.SetError("shader compile error: bad")
	if sh.Error == "" {
		t.Fatal("error not recorded")
	}
	list := &paint.List{Theme: M3LightTheme()}
	list.Build(win.T(), 300, 200)
	foundText, foundFill := false, false
	for _, op := range list.Ops {
		if op.Kind == paint.Text && strings.Contains(op.Text, "shader compile error") {
			foundText = true
		}
		if op.Kind == paint.Fill && op.Color != 0 {
			foundFill = true
		}
	}
	if !foundText || !foundFill {
		t.Errorf("error overlay missing text=%v fill=%v", foundText, foundFill)
	}
	// FrameImage exposes rendered Data for render-to-texture chaining.
	sh.SetFrame(im)
	if fi := sh.FrameImage(); fi == nil || fi.Bounds().Dx() != 2 {
		t.Errorf("FrameImage = %v", fi)
	}
	// Semantics keeps a role/label for screen readers.
	sem, ok := sh.Base().Semantic()
	if !ok || sem.Role != "image" || sem.Label != "Procedural preview" {
		t.Errorf("shader semantics = %+v ok=%v", sem, ok)
	}
}
