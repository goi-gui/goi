package scene3d

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/goi-gui/goi/internal/img"
)

const (
	maxModelVertices = 2_000_000
	maxModelIndices  = 6_000_000
)

// LoadOBJ parses Wavefront OBJ data and optional MTL data. Faces may use
// v, v/vt, v//vn or v/vt/vn references, including negative (relative) indices;
// polygons triangulate as fans. Materials come from usemtl names in mtlData;
// map_Kd textures resolve through loadTexture (nil ignores textures).
func LoadOBJ(obj, mtl []byte, loadTexture func(path string) (*img.Data, error)) (*Model, error) {
	mats := map[string]Material{}
	if len(mtl) > 0 {
		parseMTL(mtl, mats, loadTexture)
	}
	var positions []Vec3
	var uvs []Vec2
	var normals []Vec3
	type builder struct {
		name string
		mat  string
		v    []Vertex
		idx  []uint32
	}
	order := []string{}
	builders := map[string]*builder{}
	curName, curMat := "default", ""
	var curBuilder *builder
	src := string(obj)
	var fieldBuf [8]string
	lineNo := 0
	for start := 0; start <= len(src); {
		lineNo++
		line := src[start:]
		if i := strings.IndexByte(line, '\n'); i >= 0 {
			line, start = line[:i], start+i+1
		} else {
			start = len(src) + 1
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			if start > len(src) {
				break
			}
			continue
		}
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		fields := fieldBuf[:0]
		for i := 0; i < len(line); {
			for i < len(line) && (line[i] == ' ' || line[i] == '\t' || line[i] == '\r' || line[i] == '\v' || line[i] == '\f') {
				i++
			}
			if i >= len(line) {
				break
			}
			j := i
			for j < len(line) && line[j] != ' ' && line[j] != '\t' && line[j] != '\r' && line[j] != '\v' && line[j] != '\f' {
				j++
			}
			fields = append(fields, line[i:j])
			i = j
		}
		if len(fields) == 0 {
			if start > len(src) {
				break
			}
			continue
		}
		switch fields[0] {
		case "v":
			if len(fields) < 4 {
				return nil, fmt.Errorf("scene3d: obj line %d: vertex needs 3 coordinates", lineNo)
			}
			x, e1 := strconv.ParseFloat(fields[1], 64)
			y, e2 := strconv.ParseFloat(fields[2], 64)
			z, e3 := strconv.ParseFloat(fields[3], 64)
			if e1 != nil || e2 != nil || e3 != nil {
				return nil, fmt.Errorf("scene3d: obj line %d: invalid vertex", lineNo)
			}
			positions = append(positions, Vec3{x, y, z})
		case "vt":
			if len(fields) < 3 {
				return nil, fmt.Errorf("scene3d: obj line %d: texture coordinate needs 2 values", lineNo)
			}
			u, _ := strconv.ParseFloat(fields[1], 64)
			v, _ := strconv.ParseFloat(fields[2], 64)
			uvs = append(uvs, Vec2{u, 1 - v})
		case "vn":
			if len(fields) < 4 {
				return nil, fmt.Errorf("scene3d: obj line %d: normal needs 3 values", lineNo)
			}
			x, _ := strconv.ParseFloat(fields[1], 64)
			y, _ := strconv.ParseFloat(fields[2], 64)
			z, _ := strconv.ParseFloat(fields[3], 64)
			normals = append(normals, Vec3{x, y, z})
		case "o", "g":
			if len(fields) > 1 {
				curName = strings.Join(fields[1:], " ")
			} else {
				curName = "default"
			}
			curBuilder = nil
		case "usemtl":
			if len(fields) > 1 {
				curMat = strings.Join(fields[1:], " ")
			} else {
				curMat = ""
			}
			curBuilder = nil
		case "f":
			if len(fields) < 4 {
				continue
			}
			if curBuilder == nil {
				key := curName + "\x00" + curMat
				curBuilder = builders[key]
				if curBuilder == nil {
					curBuilder = &builder{name: curName, mat: curMat}
					builders[key] = curBuilder
					order = append(order, key)
				}
			}
			b := curBuilder
			base := uint32(len(b.v))
			first := uint32(0)
			for i, spec := range fields[1:] {
				posIdx, uvIdx, nIdx, err := parseOBJRef(spec, len(positions), len(uvs), len(normals))
				if err != nil {
					return nil, fmt.Errorf("scene3d: obj line %d: %w", lineNo, err)
				}
				vert := Vertex{Position: positions[posIdx], Color: [4]float32{1, 1, 1, 1}}
				if uvIdx >= 0 {
					vert.UV = uvs[uvIdx]
				}
				if nIdx >= 0 {
					vert.Normal = normals[nIdx]
				}
				b.v = append(b.v, vert)
				if len(b.v) > maxModelVertices {
					return nil, fmt.Errorf("scene3d: obj exceeds %d vertices", maxModelVertices)
				}
				if i == 0 {
					first = base
				} else if i >= 2 {
					if len(b.idx)+3 > maxModelIndices {
						return nil, fmt.Errorf("scene3d: obj exceeds %d indices", maxModelIndices)
					}
					b.idx = append(b.idx, first, base+uint32(i-1), base+uint32(i))
				}
			}
		}
		if start > len(src) {
			break
		}
	}
	if len(order) == 0 {
		return nil, errors.New("scene3d: obj has no faces")
	}
	model := &Model{}
	for _, key := range order {
		b := builders[key]
		if len(b.idx) == 0 {
			continue
		}
		mat, ok := mats[b.mat]
		if !ok {
			mat = defaultMaterial()
			mat.Name = b.mat
		}
		mesh := NewMesh(b.name, b.v, b.idx, mat)
		model.Parts = append(model.Parts, Part{Mesh: mesh, Transform: Identity()})
	}
	if len(model.Parts) == 0 {
		return nil, errors.New("scene3d: obj has no triangles")
	}
	model.ComputeBounds()
	return model, nil
}

func resolveOBJIndex(s string, n int) (int, error) {
	if s == "" {
		return -1, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil || v == 0 {
		return 0, fmt.Errorf("invalid index %q", s)
	}
	if v < 0 {
		v = n + v + 1
	}
	if v < 1 || v > n {
		return 0, fmt.Errorf("index %q out of range", s)
	}
	return v - 1, nil
}

func parseOBJRef(spec string, nPos, nUV, nNorm int) (int, int, int, error) {
	p0 := spec
	var p1, p2 string
	has1, has2 := false, false
	if i := strings.IndexByte(p0, '/'); i >= 0 {
		rest := p0[i+1:]
		p0, has1 = p0[:i], true
		if j := strings.IndexByte(rest, '/'); j >= 0 {
			p1, p2, has2 = rest[:j], rest[j+1:], true
			if strings.IndexByte(p2, '/') >= 0 {
				return 0, 0, 0, fmt.Errorf("malformed face reference %q", spec)
			}
		} else {
			p1 = rest
		}
	}
	pos, err := resolveOBJIndex(p0, nPos)
	if err != nil || pos < 0 {
		return 0, 0, 0, fmt.Errorf("bad position in %q", spec)
	}
	uv, norm := -1, -1
	if has1 {
		uv, err = resolveOBJIndex(p1, nUV)
		if err != nil {
			return 0, 0, 0, fmt.Errorf("bad uv in %q", spec)
		}
	}
	if has2 {
		norm, err = resolveOBJIndex(p2, nNorm)
		if err != nil {
			return 0, 0, 0, fmt.Errorf("bad normal in %q", spec)
		}
	}
	return pos, uv, norm, nil
}

func parseMTL(data []byte, mats map[string]Material, loadTexture func(string) (*img.Data, error)) {
	var cur *Material
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "newmtl":
			name := strings.TrimSpace(strings.TrimPrefix(line, "newmtl"))
			m := defaultMaterial()
			m.Name = name
			mats[name] = m
			cur = &m
		case "Kd":
			if cur != nil && len(fields) >= 4 {
				r, _ := strconv.ParseFloat(fields[1], 64)
				g, _ := strconv.ParseFloat(fields[2], 64)
				b, _ := strconv.ParseFloat(fields[3], 64)
				cur.BaseColor[0], cur.BaseColor[1], cur.BaseColor[2] = clamp01(r), clamp01(g), clamp01(b)
			}
		case "d":
			if cur != nil && len(fields) >= 2 {
				a, _ := strconv.ParseFloat(fields[1], 64)
				cur.BaseColor[3] = clamp01(a)
			}
		case "Tr":
			if cur != nil && len(fields) >= 2 {
				a, _ := strconv.ParseFloat(fields[1], 64)
				cur.BaseColor[3] = 1 - clamp01(a)
			}
		case "map_Kd":
			if cur != nil && loadTexture != nil {
				path := strings.TrimSpace(strings.TrimPrefix(line, "map_Kd"))
				if len(path) >= 2 && path[0] == '"' && path[len(path)-1] == '"' {
					path = path[1 : len(path)-1]
				}
				if tex, err := loadTexture(path); err == nil {
					cur.Texture = tex
				}
			}
		}
		if cur != nil {
			mats[cur.Name] = *cur
		}
	}
	for _, m := range mats {
		if m.Name == "" {
			m.Name = "default"
		}
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
