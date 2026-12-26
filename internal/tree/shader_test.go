package tree

import (
	"image"
	"image/color"
	"testing"
)

func TestShaderFragmentAndFrame(t *testing.T) {
	n := newNode("Shader")
	sh, ok := n.(*Shader)
	if !ok || sh.Kind() != "Shader" {
		t.Fatalf("newNode(Shader) = %T", n)
	}
	if sh.Fragment() != "" || sh.Animating() || sh.Revision() != 0 {
		t.Fatalf("zero shader = %q animate=%v rev=%d", sh.Fragment(), sh.Animating(), sh.Revision())
	}
	sh.SetFragment("A")
	r1 := sh.Revision()
	sh.SetFragment("A")
	if sh.Revision() != r1 {
		t.Fatal("setting the same source bumped the revision")
	}
	sh.SetFragment("B")
	if sh.Fragment() != "B" || sh.Revision() != r1+1 {
		t.Fatalf("fragment/revision = %q/%d", sh.Fragment(), sh.Revision())
	}
	sh.Animate(true)
	if !sh.Animating() || sh.Revision() != r1+2 {
		t.Fatal("Animate(true) did not bump the revision")
	}
	sh.Animate(true)
	if sh.Revision() != r1+2 {
		t.Fatal("Animate(true) repeated bumped the revision")
	}
	sh.Invalidate()
	if sh.Revision() != r1+3 {
		t.Fatal("Invalidate did not bump the revision")
	}

	frame := image.NewRGBA(image.Rect(0, 0, 2, 2))
	frame.SetRGBA(0, 0, color.RGBA{R: 10, A: 255})
	sh.SetFrame(frame)
	if sh.Data == nil || sh.Data.W != 2 || sh.Data.H != 2 || sh.Data.Pix[0] != 10 {
		t.Fatalf("first frame data = %+v", sh.Data)
	}
	first := sh.Data
	gen := first.Gen
	frame.SetRGBA(0, 0, color.RGBA{G: 20, A: 255})
	sh.SetFrame(frame)
	if sh.Data != first || sh.Data.Gen != gen+1 {
		t.Fatalf("same-size frame did not reuse Data: %p vs %p gen %d", sh.Data, first, sh.Data.Gen)
	}
	if sh.Data.Pix[0] != 0 || sh.Data.Pix[1] != 20 || sh.Data.Pix[3] != 255 {
		t.Fatalf("frame pixels = %v", sh.Data.Pix[:4])
	}
	sh.SetFragment("")
	if sh.Data != nil {
		t.Fatal("clearing the fragment kept the frame")
	}
}

func TestShaderParamsAndLinearMode(t *testing.T) {
	n := newNode("Shader")
	sh := n.(*Shader)
	if got := sh.Params(); len(got) != ShaderParamFloats {
		t.Fatalf("initial params length = %d", len(got))
	}
	rev := sh.Revision()
	vals := make([]float32, ShaderParamFloats+4)
	for i := range vals {
		vals[i] = float32(i + 1)
	}
	sh.SetParams(vals...)
	if sh.Revision() != rev+1 {
		t.Fatal("SetParams did not bump revision")
	}
	got := sh.Params()
	if got[0] != 1 || got[7] != 8 || got[ShaderParamFloats-1] != ShaderParamFloats {
		t.Fatalf("params = %v, %v, %v", got[0], got[7], got[ShaderParamFloats-1])
	}
	sh.SetParams(3.5, -1)
	got = sh.Params()
	if got[0] != 3.5 || got[1] != -1 || got[2] != 0 || got[ShaderParamFloats-1] != 0 {
		t.Fatalf("short params were not zero-filled: %v %v %v %v", got[0], got[1], got[2], got[ShaderParamFloats-1])
	}
	if sh.Linear() {
		t.Fatal("new shader started linear")
	}
	sh.SetFragment("A")
	sh.SetFrame(image.NewRGBA(image.Rect(0, 0, 2, 2)))
	if sh.FrameImage() == nil {
		t.Fatal("SDR shader lost FrameImage")
	}
	sh.SetLinear(true)
	if !sh.Linear() || sh.FrameImage() != nil || sh.Data != nil {
		t.Fatalf("linear shader kept bitmap: linear=%v data=%v", sh.Linear(), sh.Data)
	}
	sh.SetFrame(image.NewRGBA(image.Rect(0, 0, 2, 2)))
	if sh.Data != nil || sh.FrameImage() != nil {
		t.Error("linear shader accepted SetFrame")
	}
	sh.SetLinear(false)
	if sh.Linear() {
		t.Error("SetLinear(false) did not switch back")
	}
}

func TestShaderTexturesMixedInputsAndDependencies(t *testing.T) {
	parent := newNode("Shader").(*Shader)
	parent2 := newNode("Shader").(*Shader)
	child := newNode("Shader").(*Shader)
	other := newNode("Shader").(*Shader)
	im := image.NewRGBA(image.Rect(0, 0, 2, 2))
	child.SetTextures(parent, nil, im, "ignored", parent2)
	ins := child.Inputs()
	if len(ins) != 4 || ins[0].Shader != parent || ins[1].Data != nil || ins[2].Data == nil ||
		ins[3].Shader != nil || ins[3].Data != nil {
		t.Fatalf("mixed inputs = %+v", ins)
	}
	// One input beyond the four-slot cap is ignored, including its dependency.
	if _, ok := parent2.dependents[child]; ok {
		t.Error("fifth input registered a dependency")
	}
	clearAll := func() {
		for _, s := range []*Shader{parent, child, other} {
			s.ClearDirty()
		}
	}
	clearAll()
	parent.SetParams(1)
	if _, dirty := child.Base().Dirty(); !dirty {
		t.Error("parent SetParams did not dirty the dependent")
	}
	clearAll()
	parent.Invalidate()
	if _, dirty := child.Base().Dirty(); !dirty {
		t.Error("parent Invalidate did not dirty the dependent")
	}
	clearAll()
	parent.SetLinear(true)
	if _, dirty := child.Base().Dirty(); !dirty {
		t.Error("parent SetLinear did not dirty the dependent")
	}
	child.SetTextures(parent2)
	if _, ok := parent.dependents[child]; ok {
		t.Error("old parent dependency was not detached")
	}
	if _, ok := parent2.dependents[child]; !ok {
		t.Error("new parent dependency was not registered")
	}
	// Self-reference must mark dirty without recursing forever.
	parent.SetTextures(parent)
	clearAll()
	parent.SetParams(2)
	if _, dirty := parent.Base().Dirty(); !dirty {
		t.Error("self-dependent shader was not marked dirty")
	}
}
