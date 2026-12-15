package scene3d

import "math"

// Hit is one raycast result in world space.
type Hit struct {
	Distance float64
	Point    Vec3
	Normal   Vec3
	Part     int
	Mesh     *Mesh
	UV       Vec2
}

func transformPointDivide(m Mat4, v Vec3) Vec3 {
	x := m[0]*v.X + m[4]*v.Y + m[8]*v.Z + m[12]
	y := m[1]*v.X + m[5]*v.Y + m[9]*v.Z + m[13]
	z := m[2]*v.X + m[6]*v.Y + m[10]*v.Z + m[14]
	w := m[3]*v.X + m[7]*v.Y + m[11]*v.Z + m[15]
	if math.Abs(w) > 1e-12 {
		return Vec3{x / w, y / w, z / w}
	}
	return Vec3{x, y, z}
}

// Raycast intersects a model with a world-space ray and returns the nearest hit.
func Raycast(model *Model, ray Ray) (Hit, bool) {
	if model == nil {
		return Hit{}, false
	}
	best := Hit{Distance: math.Inf(1)}
	found := false
	dir := ray.Dir.Normalize()
	if dir == (Vec3{}) {
		return Hit{}, false
	}
	for pi, part := range model.Parts {
		if part.Mesh == nil || len(part.Mesh.Indices) < 3 {
			continue
		}
		inv := part.Transform.Inverse()
		lo := inv.TransformPoint(ray.Origin)
		ld := inv.TransformDir(dir)
		// NormalMatrix is the inverse-transpose of the upper 3x3; reuse the
		// inverse already computed for the ray instead of running Gauss-Jordan
		// a second time per part.
		normMat := Mat4{
			inv[0], inv[4], inv[8], 0,
			inv[1], inv[5], inv[9], 0,
			inv[2], inv[6], inv[10], 0,
			0, 0, 0, 1,
		}
		verts := part.Mesh.Vertices
		idx := part.Mesh.Indices
		for i := 0; i+2 < len(idx); i += 3 {
			ai, bi, ci := idx[i], idx[i+1], idx[i+2]
			ap := &verts[ai].Position
			e1 := verts[bi].Position.Sub(*ap)
			e2 := verts[ci].Position.Sub(*ap)
			pv := ld.Cross(e2)
			det := e1.Dot(pv)
			if math.Abs(det) < 1e-10 {
				continue
			}
			invDet := 1 / det
			tv := lo.Sub(*ap)
			u := tv.Dot(pv) * invDet
			if u < -1e-6 || u > 1+1e-6 {
				continue
			}
			qv := tv.Cross(e1)
			v := ld.Dot(qv) * invDet
			if v < -1e-6 || u+v > 1+1e-6 {
				continue
			}
			t := e2.Dot(qv) * invDet
			if t <= 1e-6 {
				continue
			}
			// Convert local t to world distance along the normalized ray.
			worldPt := part.Transform.TransformPoint(lo.Add(ld.Mul(t)))
			dist := worldPt.Sub(ray.Origin).Dot(dir)
			if dist <= 1e-6 || dist >= best.Distance {
				continue
			}
			a, b, c := &verts[ai], &verts[bi], &verts[ci]
			nLocal := a.Normal.Mul(1 - u - v).Add(b.Normal.Mul(u)).Add(c.Normal.Mul(v))
			if nLocal.Length() < 1e-12 {
				nLocal = e1.Cross(e2)
			}
			nWorld := normMat.TransformDir(nLocal).Normalize()
			uv := Vec2{
				X: a.UV.X*(1-u-v) + b.UV.X*u + c.UV.X*v,
				Y: a.UV.Y*(1-u-v) + b.UV.Y*u + c.UV.Y*v,
			}
			best = Hit{Distance: dist, Point: worldPt, Normal: nWorld, Part: pi, Mesh: part.Mesh, UV: uv}
			found = true
		}
	}
	return best, found
}

// ScreenRay is a convenience for OrbitCamera plus Raycast.
func (c OrbitCamera) Pick(model *Model, px, py, width, height float64) (Hit, bool) {
	return Raycast(model, c.Ray(px, py, width, height))
}
