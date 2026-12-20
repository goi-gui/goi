package scene3d

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/img"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestMat4AndQuat(t *testing.T) {
	// Point transforms: T * R * S around origin.
	m := Translate(Vec3{1, 2, 3}).Mul(RotateY(math.Pi / 2)).Mul(Scale(Vec3{2, 1, 1}))
	p := m.TransformPoint(Vec3{1, 0, 0})
	if !near(p.X, 1) || !near(p.Y, 2) || !near(p.Z, 1) {
		t.Fatalf("transformed point = %+v, want (1,2,1)", p)
	}
	inv := m.Inverse()
	pinv := inv.TransformPoint(p)
	if !near(pinv.X, 1) || !near(pinv.Y, 0) || !near(pinv.Z, 0) {
		t.Fatalf("inverse point = %+v", pinv)
	}
	// Perspective near/far map to z 0 and 1 after w divide.
	vp := Perspective(math.Pi/2, 2, 1, 100)
	for _, tc := range []struct{ z, want float64 }{{-1, 0}, {-100, 1}} {
		clip := [4]float64{0, 0, vp[10]*tc.z + vp[14], -tc.z}
		if got := clip[2] / clip[3]; !near(got, tc.want) {
			t.Errorf("perspective z=%g -> %g, want %g", tc.z, got, tc.want)
		}
	}
	ortho := Orthographic(-2, 2, -1, 1, 1, 10)
	if p := ortho.TransformPoint(Vec3{2, 1, -1}); !near(p.X, 1) || !near(p.Y, 1) || !near(p.Z, 0) {
		t.Errorf("ortho near = %+v", p)
	}
	if p := ortho.TransformPoint(Vec3{0, 0, -10}); !near(p.Z, 1) {
		t.Errorf("ortho far z = %v", p.Z)
	}
	// LookAt puts eye at origin and looks down -Z.
	view := LookAt(Vec3{0, 2, 5}, Vec3{0, 0, 0}, Vec3{0, 1, 0})
	if p := view.TransformPoint(Vec3{0, 0, 0}); !near(p.X, 0) || !near(p.Y, 0) || !near(p.Z, -5.385164807) && p.Z >= 0 {
		t.Errorf("target in view = %+v", p)
	}
	if p := view.TransformPoint(Vec3{0, 2, 5}); p.Length() > 1e-6 {
		t.Errorf("eye in view = %+v", p)
	}
	// Normal matrix keeps a normal perpendicular to the scaled surface.
	s := Scale(Vec3{2, 1, 1})
	n := s.NormalMatrix().TransformDir(Vec3{1, 0, 0}).Normalize()
	if !near(n.X, 1) || !near(n.Y, 0) || !near(n.Z, 0) {
		t.Errorf("normal = %+v", n)
	}
	// Quaternion matches its matrix.
	q := QuatFromEuler(0.3, 0.7, -0.2)
	v := Vec3{0.4, -1.2, 2}
	a := q.Rotate(v)
	b := q.Mat4().TransformPoint(v)
	if math.Abs(a.X-b.X) > 1e-6 || math.Abs(a.Y-b.Y) > 1e-6 || math.Abs(a.Z-b.Z) > 1e-6 {
		t.Errorf("quat rotate %+v vs matrix %+v", a, b)
	}
	ga := QuatFromAxisAngle(Vec3{0, 1, 0}, math.Pi/2).Rotate(Vec3{1, 0, 0})
	if !near(ga.X, 0) || !near(ga.Z, -1) {
		t.Errorf("axis-angle rotate = %+v", ga)
	}
}

func TestCameraOrbitFitAndRay(t *testing.T) {
	c := NewOrbitCamera()
	mesh := Cube(1)
	model := ModelFromMesh(mesh)
	c.Fit(model.Bounds)
	if c.Target != (Vec3{0, 0, 0}) || c.Distance <= 0.5 {
		t.Fatalf("fit camera = %+v", c)
	}
	if !near(c.Eye().Length(), c.Distance) {
		t.Errorf("eye distance = %v, want %v", c.Eye().Length(), c.Distance)
	}
	c.FOV = math.Pi / 3
	hit, ok := c.Pick(model, 100, 100, 200, 200)
	if !ok {
		t.Fatal("center ray missed cube")
	}
	if math.Abs(hit.Normal.Z) < 0.9 {
		t.Errorf("normal = %+v, want ±Z face", hit.Normal)
	}
	if hit.Distance <= c.Distance-1 {
		t.Errorf("hit at %v, too close; camera %v", hit.Distance, c.Distance)
	}
	if _, ok := c.Pick(model, 1, 1, 200, 200); ok {
		t.Error("corner ray hit cube")
	}
	c.Orbit(0.5, 10)
	if c.Pitch > 1.553344 {
		t.Errorf("pitch not clamped: %v", c.Pitch)
	}
	oldTarget := c.Target
	c.Pan(20, 10, 200, 200)
	if c.Target == oldTarget {
		t.Error("Pan did not move target")
	}
	d := c.Distance
	c.Zoom(1)
	if !(c.Distance < d) {
		t.Errorf("positive Zoom did not zoom in: %v -> %v", d, c.Distance)
	}
	c.Orbit(0, -20)
	c.Ortho = true
	c.OrthoH = 2
	if hit, ok := c.Pick(model, 100, 100, 200, 200); !ok || hit.Distance <= 0 {
		t.Errorf("ortho pick = %+v ok=%v", hit, ok)
	}
}

func TestPrimitivesAndMesh(t *testing.T) {
	cube := Cube(2)
	if len(cube.Vertices) != 24 || len(cube.Indices) != 36 {
		t.Fatalf("cube vertices=%d indices=%d", len(cube.Vertices), len(cube.Indices))
	}
	if cube.Bounds.Min != (Vec3{-1, -1, -1}) || cube.Bounds.Max != (Vec3{1, 1, 1}) {
		t.Errorf("cube bounds = %+v", cube.Bounds)
	}
	sph := Sphere(2, 8, 4)
	if sph.Bounds.Min.X > -1.8 || sph.Bounds.Max.Y < 1.8 || len(sph.Indices) != 8*4*6 {
		t.Errorf("sphere bounds=%+v indices=%d", sph.Bounds, len(sph.Indices))
	}
	plane := Plane(4, 2)
	if plane.Bounds.Min != (Vec3{-2, 0, -1}) || plane.Bounds.Max != (Vec3{2, 0, 1}) {
		t.Errorf("plane bounds = %+v", plane.Bounds)
	}
	// Missing normals are filled from the triangle.
	m := NewMesh("tri", []Vertex{
		{Position: Vec3{0, 0, 0}, Color: [4]float32{1, 1, 1, 1}},
		{Position: Vec3{1, 0, 0}, Color: [4]float32{1, 1, 1, 1}},
		{Position: Vec3{0, 1, 0}, Color: [4]float32{1, 1, 1, 1}},
	}, []uint32{0, 1, 2}, Material{})
	if m.Vertices[0].Normal != (Vec3{0, 0, 1}) || m.Material.BaseColor[3] != 1 {
		t.Errorf("auto normal/material = %+v / %+v", m.Vertices[0], m.Material)
	}
}

func TestRaycastTransformedAndFrustum(t *testing.T) {
	cube := Cube(2)
	model := NewModel(
		Part{Mesh: cube, Transform: Translate(Vec3{3, 0, 0}).Mul(Scale(Vec3{0.5, 0.5, 0.5}))},
		Part{Mesh: cube, Transform: Translate(Vec3{-20, 0, 0})},
	)
	ray := Ray{Origin: Vec3{3, 0, 10}, Dir: Vec3{0, 0, -1}}
	hit, ok := Raycast(model, ray)
	if !ok || hit.Part != 0 || !near(hit.Point.Z, 0.5) {
		t.Fatalf("transformed hit = %+v ok=%v", hit, ok)
	}
	if !near(hit.Point.X, 3) || !near(hit.Point.Y, 0) {
		t.Errorf("hit point = %+v", hit.Point)
	}
	c := NewOrbitCamera()
	c.Target = Vec3{0, 0, 0}
	c.Distance = 6
	vp := c.ViewProjection(1)
	vis := VisibleParts(model, vp)
	if len(vis) != 1 || vis[0] != 0 {
		t.Errorf("visible parts = %v, want [0]", vis)
	}
	if f := FrustumFromViewProjection(vp); f.Intersects(EmptyAABB()) {
		t.Error("empty AABB intersects")
	}
}

func TestLoadOBJAndMTL(t *testing.T) {
	obj := `
mtllib cube.mtl
v 0 0 0
v 1 0 0
v 1 1 0
v 0 1 0
vt 0 0
vt 1 0
vt 1 1
vt 0 1
vn 0 0 1
usemtl paint
f 1/1/1 2/2/1 3/3/1 4/4/1
f -4//1 -2//1 -1//1
`
	mtl := `
newmtl paint
Kd 0.25 0.5 0.75
d 0.5
map_Kd skin.png
`
	texCalls := 0
	model, err := LoadOBJ([]byte(obj), []byte(mtl), func(path string) (*img.Data, error) {
		texCalls++
		if path != "skin.png" {
			t.Errorf("texture path = %q", path)
		}
		return &img.Data{W: 1, H: 1, Pix: []byte{255, 255, 255, 255}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Parts) != 1 || len(model.Parts[0].Mesh.Indices) != 9 {
		t.Fatalf("parts=%d indices=%d", len(model.Parts), len(model.Parts[0].Mesh.Indices))
	}
	m := model.Parts[0].Mesh
	if m.Material.BaseColor[0] != 0.25 || m.Material.BaseColor[1] != 0.5 || m.Material.BaseColor[2] != 0.75 || m.Material.BaseColor[3] != 0.5 {
		t.Errorf("material color = %+v", m.Material.BaseColor)
	}
	if m.Material.Texture == nil || texCalls != 1 {
		t.Errorf("texture=%v calls=%d", m.Material.Texture, texCalls)
	}
	if m.Bounds.Max != (Vec3{1, 1, 0}) {
		t.Errorf("bounds = %+v", m.Bounds)
	}
	if _, err := LoadOBJ([]byte("v 0 0 0\n"), nil, nil); err == nil {
		t.Error("OBJ without faces was accepted")
	}
}

func TestLoadGLTFAndGLB(t *testing.T) {
	// Triangle buffer: 3 positions (float32), 3 indices (uint16), plus a 1x1
	// PNG data URI for the material texture.
	pos := make([]byte, 36)
	for i, f := range []float32{0, 0, 0, 1, 0, 0, 0, 1, 0} {
		binary.LittleEndian.PutUint32(pos[i*4:], math.Float32bits(f))
	}
	idx := make([]byte, 6)
	binary.LittleEndian.PutUint16(idx[0:], 0)
	binary.LittleEndian.PutUint16(idx[2:], 1)
	binary.LittleEndian.PutUint16(idx[4:], 2)
	buf := append(pos, idx...)
	uri := "data:application/octet-stream;base64," + base64.StdEncoding.EncodeToString(buf)
	doc := map[string]any{
		"asset":  map[string]any{"version": "2.0"},
		"scene":  0,
		"scenes": []any{map[string]any{"nodes": []int{0}}},
		"nodes":  []any{map[string]any{"mesh": 0, "translation": []float64{2, 0, 0}}},
		"meshes": []any{map[string]any{"name": "tri", "primitives": []any{
			map[string]any{"attributes": map[string]int{"POSITION": 0}, "indices": 1, "material": 0},
		}}},
		"materials": []any{map[string]any{"name": "red", "doubleSided": true, "pbrMetallicRoughness": map[string]any{"baseColorFactor": []float64{1, 0, 0, 1}}}},
		"accessors": []any{
			map[string]any{"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3"},
			map[string]any{"bufferView": 1, "componentType": 5123, "count": 3, "type": "SCALAR"},
		},
		"bufferViews": []any{
			map[string]any{"buffer": 0, "byteOffset": 0, "byteLength": 36},
			map[string]any{"buffer": 0, "byteOffset": 36, "byteLength": 6},
		},
		"buffers": []any{map[string]any{"uri": uri, "byteLength": len(buf)}},
	}
	data, _ := json.Marshal(doc)
	model, err := LoadGLTF(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Parts) != 1 {
		t.Fatalf("parts = %d", len(model.Parts))
	}
	part := model.Parts[0]
	if part.Mesh.Material.Name != "red" || !part.Mesh.Material.DoubleSided || part.Mesh.Material.BaseColor[0] != 1 {
		t.Errorf("material = %+v", part.Mesh.Material)
	}
	if model.Bounds.Min != (Vec3{2, 0, 0}) || model.Bounds.Max != (Vec3{3, 1, 0}) {
		t.Errorf("bounds = %+v", model.Bounds)
	}

	// Pack the same document as GLB with the buffer as BIN chunk.
	doc["buffers"] = []any{map[string]any{"byteLength": len(buf)}}
	js, _ := json.Marshal(doc)
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	bin := append([]byte(nil), buf...)
	for len(bin)%4 != 0 {
		bin = append(bin, 0)
	}
	var glb []byte
	glb = append(glb, []byte("glTF")...)
	tmp := make([]byte, 8)
	binary.LittleEndian.PutUint32(tmp, 2)
	binary.LittleEndian.PutUint32(tmp[4:], uint32(12+8+len(js)+8+len(bin)))
	glb = append(glb, tmp...)
	binary.LittleEndian.PutUint32(tmp, uint32(len(js)))
	binary.LittleEndian.PutUint32(tmp[4:], 0x4E4F534A)
	glb = append(glb, tmp...)
	glb = append(glb, js...)
	binary.LittleEndian.PutUint32(tmp, uint32(len(bin)))
	binary.LittleEndian.PutUint32(tmp[4:], 0x004E4942)
	glb = append(glb, tmp...)
	glb = append(glb, bin...)
	if _, err := LoadGLTF(glb, nil); err != nil {
		t.Fatalf("GLB: %v", err)
	}
	// Required extension is rejected.
	bad := map[string]any{"asset": map[string]any{"version": "2.0"}, "extensionsRequired": []string{"KHR_draco_mesh_compression"}}
	b, _ := json.Marshal(bad)
	if _, err := LoadGLTF(b, nil); err == nil {
		t.Error("required extension was ignored")
	}
	// External URI uses the resolver.
	doc["buffers"] = []any{map[string]any{"uri": "mesh.bin", "byteLength": len(buf)}}
	b, _ = json.Marshal(doc)
	if _, err := LoadGLTF(b, func(uri string) ([]byte, error) {
		if uri != "mesh.bin" {
			t.Errorf("uri = %q", uri)
		}
		return buf, nil
	}); err != nil {
		t.Errorf("external buffer: %v", err)
	}
}

func TestGLTFRejectsMalformedGeometry(t *testing.T) {
	base := func(accessors []any, views []any, buffers []any) []byte {
		doc := map[string]any{
			"asset":       map[string]any{"version": "2.0"},
			"scene":       0,
			"scenes":      []any{map[string]any{"nodes": []int{0}}},
			"nodes":       []any{map[string]any{"mesh": 0}},
			"meshes":      []any{map[string]any{"primitives": []any{map[string]any{"attributes": map[string]int{"POSITION": 0}, "indices": 1}}}},
			"accessors":   accessors,
			"bufferViews": views,
			"buffers":     buffers,
		}
		b, _ := json.Marshal(doc)
		return b
	}
	// A huge accessor without a buffer view must be rejected before allocation.
	huge := base([]any{
		map[string]any{"componentType": 5126, "count": 1 << 30, "type": "VEC3"},
		map[string]any{"componentType": 5123, "count": 3, "type": "SCALAR"},
	}, nil, nil)
	if _, err := LoadGLTF(huge, nil); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("huge accessor error = %v, want too large", err)
	}

	// A VEC4 POSITION is rejected instead of reading misaligned vertices.
	pos := make([]byte, 3*4*4)
	for i := range 12 {
		binary.LittleEndian.PutUint32(pos[i*4:], math.Float32bits(float32(i%4)))
	}
	idx := make([]byte, 6)
	uri := "data:application/octet-stream;base64," + base64.StdEncoding.EncodeToString(append(pos, idx...))
	vec4 := base([]any{
		map[string]any{"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC4"},
		map[string]any{"bufferView": 1, "componentType": 5123, "count": 3, "type": "SCALAR"},
	}, []any{
		map[string]any{"buffer": 0, "byteOffset": 0, "byteLength": len(pos)},
		map[string]any{"buffer": 0, "byteOffset": len(pos), "byteLength": len(idx)},
	}, []any{map[string]any{"uri": uri, "byteLength": len(pos) + len(idx)}})
	if _, err := LoadGLTF(vec4, nil); err == nil || !strings.Contains(err.Error(), "VEC3") {
		t.Fatalf("VEC4 POSITION error = %v, want VEC3", err)
	}
}
