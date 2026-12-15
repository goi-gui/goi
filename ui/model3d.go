package ui

import (
	"fmt"
	"math"
	"path"
	"path/filepath"
	"strings"

	"github.com/goi-gui/goi/internal/img"
	"github.com/goi-gui/goi/internal/render"
	"github.com/goi-gui/goi/internal/scene3d"
	"github.com/goi-gui/goi/internal/tree"
)

// 3D model types are aliases of internal/scene3d so apps need only the ui
// package.
type (
	Model         = scene3d.Model
	Mesh          = scene3d.Mesh
	ModelMaterial = scene3d.Material
	ModelVertex   = scene3d.Vertex
	ModelPart     = scene3d.Part
	ModelHit      = scene3d.Hit
	Vec3D         = scene3d.Vec3
	ModelBounds   = scene3d.AABB
)

// NewCube returns a centered cube mesh of the given size.
func NewCube(size float64) *Mesh { return scene3d.Cube(size) }

// NewSphere returns a UV sphere mesh.
func NewSphere(radius float64, segments, rings int) *Mesh {
	return scene3d.Sphere(radius, segments, rings)
}

// NewPlane returns a horizontal plane mesh facing +Y.
func NewPlane(width, depth float64) *Mesh { return scene3d.Plane(width, depth) }

// ModelFromMesh wraps one mesh at identity.
func ModelFromMesh(mesh *Mesh) *Model { return scene3d.ModelFromMesh(mesh) }

// LoadOBJ parses Wavefront OBJ text and optional MTL text. Textures named by
// map_Kd are not loaded by this helper; use a Model3D src file for textures.
func LoadOBJ(obj, mtl []byte) (*Model, error) { return scene3d.LoadOBJ(obj, mtl, nil) }

// LoadGLTF parses glTF 2.0 JSON or GLB data; external URIs resolve through
// loadURI (nil accepts only embedded data URIs/GLB chunks).
func LoadGLTF(data []byte, loadURI func(uri string) ([]byte, error)) (*Model, error) {
	return scene3d.LoadGLTF(data, loadURI)
}

type modelRenderKey struct {
	src            string
	model          *scene3d.Model
	revision       uint64
	yaw, pitch     float64
	distance       float64
	wireframe      bool
	azimuth, elev  float64
	ambient        float64
	lightColor     uint32
	pixelW, pixelH int
}

type modelRenderState struct {
	loadedSrc string
	loadErr   string
	key       modelRenderKey
	rendered  bool
}

// syncModels loads src models, renders dirty/auto-rotating Model3D nodes and
// reports whether any of them wants another frame.
func (a *App) syncModels(d *gpuDriver) bool {
	if !a.hasModels || a.win == nil || a.win.tree == nil || d == nil {
		return false
	}
	gpu, ok := d.gpu.(*render.GPU)
	if !ok || gpu == nil {
		return false
	}
	if a.modelStates == nil {
		a.modelStates = map[*tree.Model3D]modelRenderState{}
	}
	if a.models == nil {
		a.models = map[string]*scene3d.Model{}
	}
	seen := map[*tree.Model3D]bool{}
	animating := false
	scale := maxScale(d.pendingScale)
	a.win.tree.WalkVisible(func(n tree.Node) {
		m, ok := n.(*tree.Model3D)
		if !ok {
			return
		}
		seen[m] = true
		st := a.modelStates[m]
		src := strings.TrimSpace(m.Src.Get())
		if src != st.loadedSrc {
			st.loadedSrc = src
			st.loadErr = ""
			m.LoadErr = ""
			if src != "" {
				model, err := a.loadModel3DSrc(src)
				if err != nil {
					m.Model = nil
					m.LoadErr = err.Error()
					st.loadErr = err.Error()
					a.reportError(fmt.Errorf("ui: model %s: %w", m.Base().ID(), err))
				} else {
					m.Model = model
				}
			}
			a.modelStates[m] = st
		}
		if st.loadErr != "" || m.Model == nil {
			return
		}
		if m.AutoRotate.Get() {
			yaw := m.CameraYaw.Get() + 1.5
			if yaw > 360 {
				yaw -= 360
			}
			m.CameraYaw.Set(yaw)
			animating = true
		}
		b := m.Bounds()
		if b.W <= 0 || b.H <= 0 {
			return
		}
		pixelW := max(1, int(b.W*float64(scale)+0.9999))
		pixelH := max(1, int(b.H*float64(scale)+0.9999))
		const maxModelPixels = 2048
		if pixelW > maxModelPixels || pixelH > maxModelPixels {
			f := min(float64(maxModelPixels)/float64(pixelW), float64(maxModelPixels)/float64(pixelH))
			pixelW = max(1, int(float64(pixelW)*f))
			pixelH = max(1, int(float64(pixelH)*f))
		}
		key := modelRenderKey{
			src: src, model: m.Model, revision: m.Revision(),
			yaw: m.CameraYaw.Get(), pitch: m.CameraPitch.Get(), distance: m.CameraDistance.Get(),
			wireframe: m.Wireframe.Get(), azimuth: m.LightAzimuth.Get(), elev: m.LightElevation.Get(),
			ambient: m.Ambient.Get(), lightColor: m.LightColor.Get(), pixelW: pixelW, pixelH: pixelH,
		}
		if st.rendered && st.key == key && !m.AutoRotate.Get() {
			return
		}
		cam := m.Camera(float64(pixelW) / float64(pixelH))
		az := key.azimuth * 3.141592653589793 / 180
		el := key.elev * 3.141592653589793 / 180
		toLight := scene3d.Vec3{
			X: math.Cos(el) * math.Sin(az),
			Y: math.Sin(el),
			Z: math.Cos(el) * math.Cos(az),
		}
		lc := key.lightColor
		opts := render.Model3DRenderOptions{
			Wireframe:      key.wireframe,
			LightDirection: toLight.Neg(),
			LightColor:     scene3d.Vec3{X: float64((lc>>24)&0xFF) / 255, Y: float64((lc>>16)&0xFF) / 255, Z: float64((lc>>8)&0xFF) / 255},
			Ambient:        scene3d.Vec3{X: clampUnit(key.ambient), Y: clampUnit(key.ambient), Z: clampUnit(key.ambient)},
		}
		frame, err := gpu.RenderModel3D(m.Model, pixelW, pixelH, cam, opts)
		if err != nil {
			a.reportError(fmt.Errorf("ui: model %s: %w", m.Base().ID(), err))
			st.rendered = true
			st.key = key
			a.modelStates[m] = st
			return
		}
		m.SetFrame(frame)
		st.rendered = true
		st.key = key
		a.modelStates[m] = st
	})
	for m := range a.modelStates {
		if !seen[m] {
			delete(a.modelStates, m)
		}
	}
	return animating
}

// loadModel3DSrc loads an OBJ/glTF/GLB file from the app container or disk,
// resolving sibling MTL/textures/buffers through the same source rules.
func (a *App) loadModel3DSrc(src string) (*scene3d.Model, error) {
	if m := a.models[src]; m != nil {
		return m, nil
	}
	data, err := a.readSrc(src)
	if err != nil {
		return nil, err
	}
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(src, "\\", "/")))
	var model *scene3d.Model
	switch ext {
	case ".obj":
		var mtl []byte
		if name := objMTLLibrary(data); name != "" {
			if b, err := a.readSrc(resolveModelRef(src, name)); err == nil {
				mtl = b
			}
		}
		model, err = scene3d.LoadOBJ(data, mtl, func(texPath string) (*img.Data, error) {
			b, err := a.readSrc(resolveModelRef(src, texPath))
			if err != nil {
				return nil, err
			}
			return img.Decode(b)
		})
	case ".gltf", ".glb":
		model, err = scene3d.LoadGLTF(data, func(uri string) ([]byte, error) {
			return a.readSrc(resolveModelRef(src, uri))
		})
	default:
		return nil, fmt.Errorf("unsupported model format %q (use .obj, .gltf or .glb)", ext)
	}
	if err != nil {
		return nil, err
	}
	if a.models == nil {
		a.models = map[string]*scene3d.Model{}
	}
	a.models[src] = model
	return model, nil
}

func objMTLLibrary(data []byte) string {
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "mtllib ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "mtllib "))
		}
	}
	return ""
}

func resolveModelRef(base, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.HasPrefix(ref, "data:") || filepath.IsAbs(ref) {
		return ref
	}
	if strings.HasPrefix(base, "goi://") {
		b := strings.TrimPrefix(base, "goi://")
		dir := path.Dir(b)
		return "goi://" + path.Clean(path.Join(dir, ref))
	}
	return filepath.Join(filepath.Dir(base), filepath.FromSlash(ref))
}
