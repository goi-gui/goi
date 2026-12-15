package scene3d

import "math"

// OrbitCamera looks at Target from a spherical orbit. Angles are radians; Yaw
// turns around the Y axis and Pitch tilts above the horizon.
type OrbitCamera struct {
	Target   Vec3
	Distance float64
	Yaw      float64
	Pitch    float64
	FOV      float64
	Near     float64
	Far      float64
	Ortho    bool
	OrthoH   float64
}

// NewOrbitCamera returns a camera with sensible defaults.
func NewOrbitCamera() OrbitCamera {
	return OrbitCamera{Distance: 4, FOV: math.Pi / 4, Near: 0.05, Far: 200, OrthoH: 2}
}

func (c OrbitCamera) fov() float64 {
	if c.FOV <= 0 || c.FOV >= math.Pi {
		return math.Pi / 4
	}
	return c.FOV
}

func (c OrbitCamera) nearFar() (float64, float64) {
	n, f := c.Near, c.Far
	if n <= 0 {
		n = 0.05
	}
	if f <= n {
		f = n + 200
	}
	return n, f
}

// Eye returns the camera position.
func (c OrbitCamera) Eye() Vec3 {
	d := c.Distance
	if d <= 0 {
		d = 4
	}
	cp := math.Cos(c.Pitch)
	return c.Target.Add(Vec3{
		X: d * math.Sin(c.Yaw) * cp,
		Y: d * math.Sin(c.Pitch),
		Z: d * math.Cos(c.Yaw) * cp,
	})
}

// View returns the look-at matrix from Eye to Target.
func (c OrbitCamera) View() Mat4 {
	return LookAt(c.Eye(), c.Target, Vec3{0, 1, 0})
}

// Projection returns the perspective or orthographic projection.
func (c OrbitCamera) Projection(aspect float64) Mat4 {
	if aspect <= 0 {
		aspect = 1
	}
	n, f := c.nearFar()
	if c.Ortho {
		h := c.OrthoH
		if h <= 0 {
			h = c.Distance * 0.5
		}
		w := h * aspect
		return Orthographic(-w, w, -h, h, n, f)
	}
	return Perspective(c.fov(), aspect, n, f)
}

// ViewProjection returns Projection(aspect) * View().
func (c OrbitCamera) ViewProjection(aspect float64) Mat4 {
	return c.Projection(aspect).Mul(c.View())
}

// Orbit turns the camera by deltaYaw and deltaPitch radians; pitch is clamped
// just short of the poles.
func (c *OrbitCamera) Orbit(deltaYaw, deltaPitch float64) {
	c.Yaw += deltaYaw
	c.Pitch = clampPitch(c.Pitch + deltaPitch)
}

func clampPitch(p float64) float64 {
	const lim = 1.553343 // ~89 degrees
	if p > lim {
		return lim
	}
	if p < -lim {
		return -lim
	}
	return p
}

// Pan moves Target in the camera plane by pixel deltas scaled to the view size.
func (c *OrbitCamera) Pan(dx, dy, viewportW, viewportH float64) {
	if viewportW <= 0 {
		viewportW = 1
	}
	if viewportH <= 0 {
		viewportH = 1
	}
	eye := c.Eye()
	f := c.Target.Sub(eye).Normalize()
	right := f.Cross(Vec3{0, 1, 0}).Normalize()
	if right.Length() == 0 {
		right = Vec3{1, 0, 0}
	}
	up := right.Cross(f).Normalize()
	scale := 2 * math.Tan(c.fov()/2) * c.Distance / viewportH
	if c.Ortho {
		h := c.OrthoH
		if h <= 0 {
			h = c.Distance * 0.5
		}
		scale = 2 * h / viewportH
	}
	c.Target = c.Target.Sub(right.Mul(dx * scale)).Add(up.Mul(dy * scale))
}

// Zoom changes Distance exponentially; positive delta zooms in.
func (c *OrbitCamera) Zoom(delta float64) {
	if c.Distance <= 0 {
		c.Distance = 4
	}
	c.Distance *= math.Exp(-delta)
	if c.Distance < 0.01 {
		c.Distance = 0.01
	}
	if c.Distance > 1e7 {
		c.Distance = 1e7
	}
}

// Fit frames the given bounds from the current yaw and pitch.
func (c *OrbitCamera) Fit(b AABB) {
	if b.Empty() {
		return
	}
	c.Target = b.Center()
	r := b.Radius()
	if r < 0.01 {
		r = 0.01
	}
	c.Distance = r / math.Sin(c.fov()/2) * 1.15
	c.OrthoH = r * 1.15
}

// Ray is a world-space picking ray.
type Ray struct {
	Origin Vec3
	Dir    Vec3
}

// Ray builds a world-space ray through local pixel (px, py) in a width by
// height viewport.
func (c OrbitCamera) Ray(px, py, width, height float64) Ray {
	if width <= 0 || height <= 0 {
		return Ray{Dir: Vec3{0, 0, -1}}
	}
	nx := 2*px/width - 1
	ny := 1 - 2*py/height
	inv := c.ViewProjection(width / height).Inverse()
	near := transformPointDivide(inv, Vec3{nx, ny, 0})
	far := transformPointDivide(inv, Vec3{nx, ny, 1})
	dir := far.Sub(near).Normalize()
	return Ray{Origin: near, Dir: dir}
}
