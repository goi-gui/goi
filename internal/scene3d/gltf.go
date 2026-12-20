package scene3d

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/goi-gui/goi/internal/img"
)

type gltfDoc struct {
	Asset struct {
		Version string `json:"version"`
	} `json:"asset"`
	Scene  *int `json:"scene"`
	Scenes []struct {
		Nodes []int `json:"nodes"`
	} `json:"scenes"`
	Nodes       []gltfNode       `json:"nodes"`
	Meshes      []gltfMesh       `json:"meshes"`
	Accessors   []gltfAccessor   `json:"accessors"`
	BufferViews []gltfBufferView `json:"bufferViews"`
	Buffers     []gltfBuffer     `json:"buffers"`
	Materials   []gltfMaterial   `json:"materials"`
	Textures    []struct {
		Source *int `json:"source"`
	} `json:"textures"`
	Images             []gltfImage `json:"images"`
	ExtensionsRequired []string    `json:"extensionsRequired"`
}

type gltfNode struct {
	Name        string    `json:"name"`
	Mesh        *int      `json:"mesh"`
	Children    []int     `json:"children"`
	Matrix      []float64 `json:"matrix"`
	Translation []float64 `json:"translation"`
	Rotation    []float64 `json:"rotation"`
	Scale       []float64 `json:"scale"`
}

type gltfMesh struct {
	Name       string          `json:"name"`
	Primitives []gltfPrimitive `json:"primitives"`
}

type gltfPrimitive struct {
	Attributes map[string]int `json:"attributes"`
	Indices    *int           `json:"indices"`
	Material   *int           `json:"material"`
	Mode       *int           `json:"mode"`
}

type gltfAccessor struct {
	BufferView    *int   `json:"bufferView"`
	ByteOffset    int    `json:"byteOffset"`
	ComponentType int    `json:"componentType"`
	Count         int    `json:"count"`
	Type          string `json:"type"`
	Normalized    bool   `json:"normalized"`
}

type gltfBufferView struct {
	Buffer     int `json:"buffer"`
	ByteOffset int `json:"byteOffset"`
	ByteLength int `json:"byteLength"`
	ByteStride int `json:"byteStride"`
}

type gltfBuffer struct {
	URI        string `json:"uri"`
	ByteLength int    `json:"byteLength"`
}

type gltfMaterial struct {
	Name        string `json:"name"`
	DoubleSided bool   `json:"doubleSided"`
	PBR         struct {
		BaseColorFactor  []float64 `json:"baseColorFactor"`
		BaseColorTexture *struct {
			Index int `json:"index"`
		} `json:"baseColorTexture"`
	} `json:"pbrMetallicRoughness"`
}

type gltfImage struct {
	URI        string `json:"uri"`
	MimeType   string `json:"mimeType"`
	BufferView *int   `json:"bufferView"`
}

// LoadGLTF parses glTF 2.0 JSON or GLB data. External buffer/image URIs and
// data URIs resolve through loadURI; nil loadURI still accepts embedded data
// URIs and GLB BIN chunks. Triangle primitives, node transforms, base-color
// factors/textures and double-sided materials are supported; compressed or
// non-triangle extensions return an error or are skipped.
func LoadGLTF(data []byte, loadURI func(uri string) ([]byte, error)) (*Model, error) {
	jsonBytes := data
	haveJSON := false
	var binChunk []byte
	if len(data) >= 12 && string(data[:4]) == "glTF" {
		version := binary.LittleEndian.Uint32(data[4:8])
		if version != 2 {
			return nil, fmt.Errorf("scene3d: glb version %d is not supported", version)
		}
		off := 12
		for off+8 <= len(data) {
			n := int(binary.LittleEndian.Uint32(data[off : off+4]))
			typ := binary.LittleEndian.Uint32(data[off+4 : off+8])
			off += 8
			if n < 0 || off+n > len(data) {
				return nil, errors.New("scene3d: glb chunk out of range")
			}
			if typ == 0x4E4F534A && !haveJSON {
				jsonBytes = data[off : off+n]
				haveJSON = true
			} else if typ == 0x004E4942 {
				binChunk = data[off : off+n]
			}
			off += n
		}
	}
	var doc gltfDoc
	if err := json.Unmarshal(jsonBytes, &doc); err != nil {
		return nil, fmt.Errorf("scene3d: gltf: %w", err)
	}
	if doc.Asset.Version != "" && !strings.HasPrefix(doc.Asset.Version, "2") {
		return nil, fmt.Errorf("scene3d: gltf version %q is not supported", doc.Asset.Version)
	}
	if len(doc.ExtensionsRequired) > 0 {
		return nil, fmt.Errorf("scene3d: gltf requires unsupported extension %s", strings.Join(doc.ExtensionsRequired, ", "))
	}
	getBytes := func(uri string) ([]byte, error) {
		if strings.HasPrefix(uri, "data:") {
			i := strings.Index(uri, ";base64,")
			if i < 0 {
				return nil, errors.New("scene3d: gltf: unsupported data URI")
			}
			return base64.StdEncoding.DecodeString(uri[i+len(";base64,"):])
		}
		if loadURI == nil {
			return nil, fmt.Errorf("scene3d: gltf: cannot load %q without a URI resolver", uri)
		}
		return loadURI(uri)
	}
	buffers := make([][]byte, len(doc.Buffers))
	for i, b := range doc.Buffers {
		if b.ByteLength < 0 || b.ByteLength > 512<<20 {
			return nil, fmt.Errorf("scene3d: gltf buffer %d is too large", i)
		}
		if b.URI == "" {
			if i == 0 && binChunk != nil {
				buffers[i] = binChunk
			} else {
				return nil, fmt.Errorf("scene3d: gltf buffer %d has no URI or BIN chunk", i)
			}
		} else {
			data, err := getBytes(b.URI)
			if err != nil {
				return nil, fmt.Errorf("scene3d: gltf buffer %d: %w", i, err)
			}
			buffers[i] = data
		}
		if b.ByteLength > len(buffers[i]) {
			return nil, fmt.Errorf("scene3d: gltf buffer %d is shorter than declared", i)
		}
	}
	viewBytes := func(i int) ([]byte, gltfBufferView, error) {
		if i < 0 || i >= len(doc.BufferViews) {
			return nil, gltfBufferView{}, fmt.Errorf("scene3d: gltf bufferView %d out of range", i)
		}
		v := doc.BufferViews[i]
		if v.Buffer < 0 || v.Buffer >= len(buffers) || v.ByteOffset < 0 || v.ByteLength < 0 || v.ByteOffset+v.ByteLength > len(buffers[v.Buffer]) {
			return nil, v, fmt.Errorf("scene3d: gltf bufferView %d out of range", i)
		}
		return buffers[v.Buffer][v.ByteOffset : v.ByteOffset+v.ByteLength], v, nil
	}
	compSize := func(ct int) int {
		switch ct {
		case 5120, 5121:
			return 1
		case 5122, 5123:
			return 2
		case 5125, 5126:
			return 4
		}
		return 0
	}
	typeCount := func(typ string) int {
		switch typ {
		case "SCALAR":
			return 1
		case "VEC2":
			return 2
		case "VEC3":
			return 3
		case "VEC4":
			return 4
		case "MAT4":
			return 16
		}
		return 0
	}
	readFloats := func(accIndex int) ([]float64, int, error) {
		if accIndex < 0 || accIndex >= len(doc.Accessors) {
			return nil, 0, fmt.Errorf("scene3d: gltf accessor %d out of range", accIndex)
		}
		a := doc.Accessors[accIndex]
		nc := typeCount(a.Type)
		cs := compSize(a.ComponentType)
		if nc == 0 || cs == 0 || a.Count < 0 {
			return nil, 0, fmt.Errorf("scene3d: gltf accessor %d has unsupported type", accIndex)
		}
		if a.Count > maxModelIndices || a.Count > 0 && nc > maxModelIndices/a.Count {
			return nil, 0, fmt.Errorf("scene3d: gltf accessor %d is too large", accIndex)
		}
		if a.BufferView == nil {
			return make([]float64, a.Count*nc), nc, nil
		}
		raw, v, err := viewBytes(*a.BufferView)
		if err != nil {
			return nil, 0, err
		}
		stride := v.ByteStride
		if stride == 0 {
			stride = nc * cs
		}
		if a.ByteOffset < 0 || stride < nc*cs || a.Count > 0 && a.ByteOffset+(a.Count-1)*stride+nc*cs > len(raw) {
			return nil, 0, fmt.Errorf("scene3d: gltf accessor %d out of range", accIndex)
		}
		out := make([]float64, a.Count*nc)
		for i := 0; i < a.Count; i++ {
			base := a.ByteOffset + i*stride
			for c := 0; c < nc; c++ {
				at := base + c*cs
				var f float64
				switch a.ComponentType {
				case 5126:
					f = float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[at:])))
				case 5121:
					f = float64(raw[at])
					if a.Normalized {
						f /= 255
					}
				case 5120:
					f = float64(int8(raw[at]))
					if a.Normalized {
						f = math.Max(f/127, -1)
					}
				case 5123:
					f = float64(binary.LittleEndian.Uint16(raw[at:]))
					if a.Normalized {
						f /= 65535
					}
				case 5122:
					f = float64(int16(binary.LittleEndian.Uint16(raw[at:])))
					if a.Normalized {
						f = math.Max(f/32767, -1)
					}
				case 5125:
					f = float64(binary.LittleEndian.Uint32(raw[at:]))
				}
				out[i*nc+c] = f
			}
		}
		return out, nc, nil
	}
	// Decode textures lazily.
	textures := map[int]*img.Data{}
	loadImage := func(imgIndex int) *img.Data {
		if imgIndex < 0 || imgIndex >= len(doc.Images) {
			return nil
		}
		im := doc.Images[imgIndex]
		var b []byte
		var err error
		if im.BufferView != nil {
			var v gltfBufferView
			b, v, err = viewBytes(*im.BufferView)
			_ = v
		} else if im.URI != "" {
			b, err = getBytes(im.URI)
		} else {
			return nil
		}
		if err != nil {
			return nil
		}
		d, err := img.Decode(b)
		if err != nil {
			return nil
		}
		return d
	}
	matFor := func(mi *int) Material {
		m := defaultMaterial()
		if mi == nil || *mi < 0 || *mi >= len(doc.Materials) {
			return m
		}
		gm := doc.Materials[*mi]
		m.Name = gm.Name
		m.DoubleSided = gm.DoubleSided
		if f := gm.PBR.BaseColorFactor; len(f) >= 3 {
			m.BaseColor = [4]float64{clamp01(f[0]), clamp01(f[1]), clamp01(f[2]), 1}
			if len(f) >= 4 {
				m.BaseColor[3] = clamp01(f[3])
			}
		}
		if gm.PBR.BaseColorTexture != nil {
			ti := gm.PBR.BaseColorTexture.Index
			if ti >= 0 && ti < len(doc.Textures) && doc.Textures[ti].Source != nil {
				src := *doc.Textures[ti].Source
				tex, ok := textures[src]
				if !ok {
					tex = loadImage(src)
					textures[src] = tex
				}
				m.Texture = tex
			}
		}
		return m
	}
	buildMeshPart := func(mi int, tm Mat4) ([]Part, error) {
		if mi < 0 || mi >= len(doc.Meshes) {
			return nil, fmt.Errorf("scene3d: gltf mesh %d out of range", mi)
		}
		var parts []Part
		for pi, prim := range doc.Meshes[mi].Primitives {
			if prim.Mode != nil && *prim.Mode != 4 {
				return nil, fmt.Errorf("scene3d: gltf primitive mode %d is not supported", *prim.Mode)
			}
			posIdx, ok := prim.Attributes["POSITION"]
			if !ok {
				return nil, fmt.Errorf("scene3d: gltf mesh %d primitive %d has no POSITION", mi, pi)
			}
			pos, posComp, err := readFloats(posIdx)
			if err != nil {
				return nil, err
			}
			if posComp != 3 {
				return nil, fmt.Errorf("scene3d: gltf POSITION must be VEC3, got %d components", posComp)
			}
			count := len(pos) / 3
			if count == 0 {
				continue
			}
			if count > maxModelVertices {
				return nil, fmt.Errorf("scene3d: gltf mesh %d is too large", mi)
			}
			var normals, uvs, colors []float64
			var nComp, uvComp, cComp int
			if ni, ok := prim.Attributes["NORMAL"]; ok {
				normals, nComp, err = readFloats(ni)
				if err != nil {
					return nil, err
				}
			}
			if ti, ok := prim.Attributes["TEXCOORD_0"]; ok {
				uvs, uvComp, err = readFloats(ti)
				if err != nil {
					return nil, err
				}
			}
			if ci, ok := prim.Attributes["COLOR_0"]; ok {
				colors, cComp, err = readFloats(ci)
				if err != nil {
					return nil, err
				}
			}
			verts := make([]Vertex, count)
			for i := 0; i < count; i++ {
				v := Vertex{
					Position: Vec3{pos[i*3], pos[i*3+1], pos[i*3+2]},
					Color:    [4]float32{1, 1, 1, 1},
				}
				if nComp == 3 && (i+1)*3 <= len(normals) {
					v.Normal = Vec3{normals[i*3], normals[i*3+1], normals[i*3+2]}
				}
				if uvComp >= 2 && (i+1)*uvComp <= len(uvs) {
					v.UV = Vec2{uvs[i*uvComp], 1 - uvs[i*uvComp+1]}
				}
				if cComp >= 3 && (i+1)*cComp <= len(colors) {
					v.Color = [4]float32{float32(colors[i*cComp]), float32(colors[i*cComp+1]), float32(colors[i*cComp+2]), 1}
					if cComp >= 4 {
						v.Color[3] = float32(colors[i*cComp+3])
					}
				}
				verts[i] = v
			}
			var idx []uint32
			if prim.Indices != nil {
				vals, _, err := readFloats(*prim.Indices)
				if err != nil {
					return nil, err
				}
				if len(vals) > maxModelIndices {
					return nil, fmt.Errorf("scene3d: gltf mesh %d is too large", mi)
				}
				idx = make([]uint32, len(vals))
				for i, f := range vals {
					if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) || f < 0 || f >= float64(count) {
						return nil, fmt.Errorf("scene3d: gltf index %v is invalid", f)
					}
					idx[i] = uint32(f)
				}
			} else {
				if count > maxModelIndices {
					return nil, fmt.Errorf("scene3d: gltf mesh %d is too large", mi)
				}
				idx = make([]uint32, count)
				for i := range idx {
					idx[i] = uint32(i)
				}
			}
			mat := matFor(prim.Material)
			mesh := NewMesh(doc.Meshes[mi].Name, verts, idx, mat)
			parts = append(parts, Part{Mesh: mesh, Transform: tm})
		}
		return parts, nil
	}
	// Atlas material overrides? Node transforms.
	var model Model
	var walk func(node int, parent Mat4, depth int, visiting map[int]bool) error
	walk = func(node int, parent Mat4, depth int, visiting map[int]bool) error {
		if node < 0 || node >= len(doc.Nodes) {
			return fmt.Errorf("scene3d: gltf node %d out of range", node)
		}
		if depth > 64 || visiting[node] {
			return errors.New("scene3d: gltf node hierarchy is cyclic or too deep")
		}
		visiting[node] = true
		defer delete(visiting, node)
		nd := doc.Nodes[node]
		local := Identity()
		switch {
		case len(nd.Matrix) == 16:
			copy(local[:], nd.Matrix)
		default:
			var t, s Vec3
			t = Vec3{0, 0, 0}
			s = Vec3{1, 1, 1}
			if len(nd.Translation) >= 3 {
				t = Vec3{nd.Translation[0], nd.Translation[1], nd.Translation[2]}
			}
			if len(nd.Scale) >= 3 {
				s = Vec3{nd.Scale[0], nd.Scale[1], nd.Scale[2]}
			}
			q := QuatIdentity()
			if len(nd.Rotation) >= 4 {
				q = Quat{nd.Rotation[0], nd.Rotation[1], nd.Rotation[2], nd.Rotation[3]}
			}
			local = Translate(t).Mul(q.Mat4()).Mul(Scale(s))
		}
		world := parent.Mul(local)
		if nd.Mesh != nil {
			parts, err := buildMeshPart(*nd.Mesh, world)
			if err != nil {
				return err
			}
			model.Parts = append(model.Parts, parts...)
		}
		for _, child := range nd.Children {
			if err := walk(child, world, depth+1, visiting); err != nil {
				return err
			}
		}
		return nil
	}
	roots := []int{}
	if doc.Scene != nil && *doc.Scene >= 0 && *doc.Scene < len(doc.Scenes) {
		roots = doc.Scenes[*doc.Scene].Nodes
	} else if len(doc.Scenes) > 0 {
		roots = doc.Scenes[0].Nodes
	} else {
		for i := range doc.Nodes {
			roots = append(roots, i)
		}
	}
	if len(roots) > 0 {
		for _, r := range roots {
			if err := walk(r, Identity(), 0, map[int]bool{}); err != nil {
				return nil, err
			}
		}
	} else {
		// No nodes: render all meshes directly.
		for i := range doc.Meshes {
			parts, err := buildMeshPart(i, Identity())
			if err != nil {
				return nil, err
			}
			model.Parts = append(model.Parts, parts...)
		}
	}
	if len(model.Parts) == 0 {
		return nil, errors.New("scene3d: gltf has no triangle geometry")
	}
	model.ComputeBounds()
	return &model, nil
}
