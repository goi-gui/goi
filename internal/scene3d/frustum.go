package scene3d

import "math"

// Frustum is six normalized clip planes (a, b, c, d) where inside is >= 0.
type Frustum [6][4]float64

// FrustumFromViewProjection extracts the WebGPU clip volume planes from a
// column-major view-projection matrix.
func FrustumFromViewProjection(m Mat4) Frustum {
	row := func(i int) [4]float64 {
		return [4]float64{m[i], m[4+i], m[8+i], m[12+i]}
	}
	r0, r1, r2, r3 := row(0), row(1), row(2), row(3)
	add := func(a, b [4]float64, sign float64) [4]float64 {
		p := [4]float64{a[0] + sign*b[0], a[1] + sign*b[1], a[2] + sign*b[2], a[3] + sign*b[3]}
		l := math.Sqrt(p[0]*p[0] + p[1]*p[1] + p[2]*p[2])
		if l > 1e-12 {
			p[0] /= l
			p[1] /= l
			p[2] /= l
			p[3] /= l
		}
		return p
	}
	return Frustum{
		add(r3, r0, 1),  // left
		add(r3, r0, -1), // right
		add(r3, r1, 1),  // bottom
		add(r3, r1, -1), // top
		add(r2, r2, 0),  // near: z >= 0
		add(r3, r2, -1), // far: z <= w
	}
}

// Intersects reports whether the frustum intersects an AABB.
func (f Frustum) Intersects(b AABB) bool {
	if b.Empty() {
		return false
	}
	for _, p := range f {
		var x, y, z float64
		if p[0] >= 0 {
			x = b.Max.X
		} else {
			x = b.Min.X
		}
		if p[1] >= 0 {
			y = b.Max.Y
		} else {
			y = b.Min.Y
		}
		if p[2] >= 0 {
			z = b.Max.Z
		} else {
			z = b.Min.Z
		}
		if p[0]*x+p[1]*y+p[2]*z+p[3] < 0 {
			return false
		}
	}
	return true
}

// VisibleParts returns indices of model parts whose world AABB intersects the
// view-projection frustum.
func VisibleParts(model *Model, viewProjection Mat4) []int {
	if model == nil {
		return nil
	}
	f := FrustumFromViewProjection(viewProjection)
	out := model.visibleScratch[:0]
	for i, part := range model.Parts {
		if part.Mesh == nil {
			continue
		}
		b := part.Mesh.Bounds
		if b.Empty() {
			part.Mesh.ComputeBounds()
			b = part.Mesh.Bounds
		}
		if f.Intersects(b.Transform(part.Transform)) {
			out = append(out, i)
		}
	}
	if len(out) == 0 {
		return nil
	}
	model.visibleScratch = out
	return out
}
