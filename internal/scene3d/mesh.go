package scene3d

import (
	"math"

	"github.com/goi-gui/goi/internal/img"
)

// AABB is an axis-aligned bounding box.
type AABB struct {
	Min, Max Vec3
}

// EmptyAABB returns an inverted box that unions cleanly with points.
func EmptyAABB() AABB {
	return AABB{Min: Vec3{math.Inf(1), math.Inf(1), math.Inf(1)}, Max: Vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}}
}

// Empty reports whether the box has no points.
func (b AABB) Empty() bool { return b.Min.X > b.Max.X }

func (b AABB) Expand(p Vec3) AABB {
	if b.Empty() {
		return AABB{Min: p, Max: p}
	}
	return AABB{
		Min: Vec3{math.Min(b.Min.X, p.X), math.Min(b.Min.Y, p.Y), math.Min(b.Min.Z, p.Z)},
		Max: Vec3{math.Max(b.Max.X, p.X), math.Max(b.Max.Y, p.Y), math.Max(b.Max.Z, p.Z)},
	}
}

func (b AABB) Union(o AABB) AABB {
	if b.Empty() {
		return o
	}
	if o.Empty() {
		return b
	}
	return b.Expand(o.Min).Expand(o.Max)
}

func (b AABB) Center() Vec3 {
	if b.Empty() {
		return Vec3{}
	}
	return b.Min.Add(b.Max).Mul(0.5)
}

func (b AABB) Size() Vec3 {
	if b.Empty() {
		return Vec3{}
	}
	return b.Max.Sub(b.Min)
}

func (b AABB) Radius() float64 {
	if b.Empty() {
		return 0
	}
	return b.Size().Length() * 0.5
}

// Transform returns the AABB of the eight transformed corners.
func (b AABB) Transform(m Mat4) AABB {
	if b.Empty() {
		return b
	}
	out := EmptyAABB()
	for i := 0; i < 8; i++ {
		p := Vec3{
			X: b.Min.X + float64(i&1)*(b.Max.X-b.Min.X),
			Y: b.Min.Y + float64((i>>1)&1)*(b.Max.Y-b.Min.Y),
			Z: b.Min.Z + float64((i>>2)&1)*(b.Max.Z-b.Min.Z),
		}
		out = out.Expand(m.TransformPoint(p))
	}
	return out
}

// Material is the surface description for one mesh or draw call.
type Material struct {
	Name        string
	BaseColor   [4]float64
	Texture     *img.Data
	DoubleSided bool
	Unlit       bool
}

// Vertex is one vertex in a mesh.
type Vertex struct {
	Position Vec3
	Normal   Vec3
	UV       Vec2
	Color    [4]float32
}

// Mesh is a triangle mesh with one material.
type Mesh struct {
	Name     string
	Vertices []Vertex
	Indices  []uint32
	Material Material
	Bounds   AABB
}

// NewMesh builds a mesh, fills a white vertex colour when missing, computes
// bounds and normalizes absent normals.
func NewMesh(name string, vertices []Vertex, indices []uint32, mat Material) *Mesh {
	if mat.BaseColor == [4]float64{} {
		mat.BaseColor = [4]float64{0.85, 0.85, 0.85, 1}
	}
	hasColor := false
	for i := range vertices {
		if vertices[i].Color[3] != 0 {
			hasColor = true
			break
		}
	}
	for i := range vertices {
		if !hasColor {
			vertices[i].Color = [4]float32{1, 1, 1, 1}
		}
		if vertices[i].Normal.Length() < 1e-12 && len(indices) >= 3 {
			// Compute a flat face normal from adjacent vertices when absent.
			var n Vec3
			for j := 0; j+2 < len(indices); j += 3 {
				if int(indices[j]) == i || int(indices[j+1]) == i || int(indices[j+2]) == i {
					a := vertices[indices[j]].Position
					b := vertices[indices[j+1]].Position
					c := vertices[indices[j+2]].Position
					n = b.Sub(a).Cross(c.Sub(a))
					if n.Length() > 1e-12 {
						vertices[i].Normal = n.Normalize()
						break
					}
				}
			}
		} else {
			vertices[i].Normal = vertices[i].Normal.Normalize()
		}
	}
	m := &Mesh{Name: name, Vertices: vertices, Indices: indices, Material: mat}
	m.ComputeBounds()
	return m
}

// ComputeBounds recomputes the local AABB from vertices.
func (m *Mesh) ComputeBounds() {
	b := EmptyAABB()
	for _, v := range m.Vertices {
		b = b.Expand(v.Position)
	}
	m.Bounds = b
}

// Part is one mesh placed by a transform in a Model.
type Part struct {
	Mesh      *Mesh
	Transform Mat4
}

// Model is a list of transformed meshes with a combined world-space bound.
type Model struct {
	Parts  []Part
	Bounds AABB
	// visibleScratch is reused by VisibleParts so culling a static model does
	// not allocate a new index slice on every frame.
	visibleScratch []int
}

// NewModel builds a Model from parts and computes its bounds.
func NewModel(parts ...Part) *Model {
	m := &Model{Parts: parts}
	m.ComputeBounds()
	return m
}

// ModelFromMesh wraps one mesh at identity.
func ModelFromMesh(mesh *Mesh) *Model {
	return NewModel(Part{Mesh: mesh, Transform: Identity()})
}

// AddPart appends a transformed mesh and updates bounds.
func (m *Model) AddPart(mesh *Mesh, t Mat4) {
	if m == nil || mesh == nil {
		return
	}
	m.Parts = append(m.Parts, Part{Mesh: mesh, Transform: t})
	m.ComputeBounds()
}

// ComputeBounds recomputes the combined world bounds of all parts.
func (m *Model) ComputeBounds() {
	if m == nil {
		return
	}
	b := EmptyAABB()
	for _, p := range m.Parts {
		if p.Mesh == nil {
			continue
		}
		if p.Mesh.Bounds.Empty() {
			p.Mesh.ComputeBounds()
		}
		b = b.Union(p.Mesh.Bounds.Transform(p.Transform))
	}
	m.Bounds = b
}

// TriangleCount returns the total number of triangles in the model.
func (m *Model) TriangleCount() int {
	if m == nil {
		return 0
	}
	n := 0
	for _, p := range m.Parts {
		if p.Mesh != nil {
			n += len(p.Mesh.Indices) / 3
		}
	}
	return n
}

// Primitives.

func defaultMaterial() Material {
	return Material{BaseColor: [4]float64{0.85, 0.85, 0.85, 1}}
}

// Cube returns a centered cube with separate vertices per face for crisp
// normals and UVs.
func Cube(size float64) *Mesh {
	if size <= 0 {
		size = 1
	}
	h := size / 2
	white := [4]float32{1, 1, 1, 1}
	type face struct {
		n    Vec3
		u, v Vec3
	}
	faces := []face{
		{Vec3{0, 0, 1}, Vec3{1, 0, 0}, Vec3{0, 1, 0}},
		{Vec3{0, 0, -1}, Vec3{-1, 0, 0}, Vec3{0, 1, 0}},
		{Vec3{1, 0, 0}, Vec3{0, 0, -1}, Vec3{0, 1, 0}},
		{Vec3{-1, 0, 0}, Vec3{0, 0, 1}, Vec3{0, 1, 0}},
		{Vec3{0, 1, 0}, Vec3{1, 0, 0}, Vec3{0, 0, -1}},
		{Vec3{0, -1, 0}, Vec3{1, 0, 0}, Vec3{0, 0, 1}},
	}
	var verts []Vertex
	var idx []uint32
	for _, f := range faces {
		base := uint32(len(verts))
		center := f.n.Mul(h)
		u := f.u.Mul(h)
		v := f.v.Mul(h)
		verts = append(verts,
			Vertex{Position: center.Sub(u).Sub(v), Normal: f.n, UV: Vec2{0, 0}, Color: white},
			Vertex{Position: center.Add(u).Sub(v), Normal: f.n, UV: Vec2{1, 0}, Color: white},
			Vertex{Position: center.Sub(u).Add(v), Normal: f.n, UV: Vec2{0, 1}, Color: white},
			Vertex{Position: center.Add(u).Add(v), Normal: f.n, UV: Vec2{1, 1}, Color: white},
		)
		idx = append(idx, base, base+1, base+2, base+1, base+3, base+2)
	}
	return NewMesh("cube", verts, idx, defaultMaterial())
}

// Plane returns a horizontal plane centered at the origin facing +Y.
func Plane(width, depth float64) *Mesh {
	if width <= 0 {
		width = 1
	}
	if depth <= 0 {
		depth = 1
	}
	hx, hz := width/2, depth/2
	white := [4]float32{1, 1, 1, 1}
	n := Vec3{0, 1, 0}
	verts := []Vertex{
		{Position: Vec3{-hx, 0, hz}, Normal: n, UV: Vec2{0, 0}, Color: white},
		{Position: Vec3{hx, 0, hz}, Normal: n, UV: Vec2{1, 0}, Color: white},
		{Position: Vec3{-hx, 0, -hz}, Normal: n, UV: Vec2{0, 1}, Color: white},
		{Position: Vec3{hx, 0, -hz}, Normal: n, UV: Vec2{1, 1}, Color: white},
	}
	return NewMesh("plane", verts, []uint32{0, 1, 2, 1, 3, 2}, defaultMaterial())
}

// Sphere returns a UV sphere with smooth normals. segments and rings below the
// useful minimum are raised to 8 and 4.
func Sphere(radius float64, segments, rings int) *Mesh {
	if radius <= 0 {
		radius = 1
	}
	if segments < 8 {
		segments = 32
	}
	if rings < 4 {
		rings = 16
	}
	var verts []Vertex
	for r := 0; r <= rings; r++ {
		phi := math.Pi * float64(r) / float64(rings)
		sp, cp := math.Sin(phi), math.Cos(phi)
		for s := 0; s <= segments; s++ {
			theta := 2 * math.Pi * float64(s) / float64(segments)
			st, ct := math.Sin(theta), math.Cos(theta)
			n := Vec3{sp * ct, cp, sp * st}
			verts = append(verts, Vertex{
				Position: n.Mul(radius), Normal: n,
				UV:    Vec2{float64(s) / float64(segments), 1 - float64(r)/float64(rings)},
				Color: [4]float32{1, 1, 1, 1},
			})
		}
	}
	var idx []uint32
	stride := segments + 1
	for r := 0; r < rings; r++ {
		for s := 0; s < segments; s++ {
			a := uint32(r*stride + s)
			b := a + uint32(stride)
			idx = append(idx, a, b, a+1, b, b+1, a+1)
		}
	}
	return NewMesh("sphere", verts, idx, defaultMaterial())
}
