package scene3d

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const (
	maxPartBytes = 48 << 20
	maxPartTris  = 1_500_000 // read at most
	drawnTris    = 60_000    // drawn at most; finer parts are simplified
)

// PartExts are the 3D files that can be shown.
var PartExts = map[string]bool{".stl": true, ".obj": true, ".glb": true, ".3mf": true}

var errTooBig = errors.New("3D model is too large")

// readCapped reads a regular file of at most limit bytes.
func readCapped(name string, limit int64) ([]byte, error) {
	f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	if st.Size() > limit {
		return nil, errTooBig
	}
	return io.ReadAll(io.LimitReader(f, limit))
}

// LoadPart reads an STL, OBJ, GLB or 3MF file as an upright model that fits a
// ball of radius 0.92, with smooth surfaces. Files without colours get accent.
func LoadPart(name string, accent RGB) (Mesh, error) {
	ext := strings.ToLower(filepath.Ext(name))
	if !PartExts[ext] {
		return Mesh{}, errors.New("unsupported 3D model format (want .stl, .obj, .glb or .3mf)")
	}
	data, err := readCapped(name, maxPartBytes)
	if err != nil {
		return Mesh{}, err
	}
	mat := Material{Color: accent, Specular: 0.45, TwoSided: true}
	var m Mesh
	switch ext {
	case ".obj":
		m, err = parseOBJ(data, mat)
	case ".stl":
		m, err = parseSTL(data, mat)
	case ".glb":
		m, err = parseGLB(data, mat)
	case ".3mf":
		m, err = parse3MF(data, mat)
	}
	if err != nil {
		return Mesh{}, err
	}
	if m = sound(m); len(m.Tris) == 0 {
		return Mesh{}, errors.New("3D model contains no triangles")
	}
	m.Normalize(0.92)
	m = simplify(m, drawnTris)
	m.Smooth(38)
	return m, nil
}

// sound drops triangles with corners that are not real numbers.
func sound(m Mesh) Mesh {
	ok := func(v Vec3) bool {
		s := math.Abs(v.X) + math.Abs(v.Y) + math.Abs(v.Z)
		return s < 1e12 // false for NaN too
	}
	out := m.Tris[:0]
	for _, t := range m.Tris {
		if ok(t.A) && ok(t.B) && ok(t.C) {
			out = append(out, t)
		}
	}
	return Mesh{Tris: out}
}

type cell [3]int32

func snap(v Vec3, size float64) cell {
	return cell{int32(math.Round(v.X / size)), int32(math.Round(v.Y / size)), int32(math.Round(v.Z / size))}
}

// simplify merges corners that lie close together until few enough triangles
// are left. The model must be normalized.
func simplify(m Mesh, limit int) Mesh {
	for size := 0.006; len(m.Tris) > limit && size < 0.2; size *= 1.4 {
		type sum struct {
			v Vec3
			n float64
		}
		at := make(map[cell]*sum, len(m.Tris)/2)
		for i := range m.Tris {
			t := &m.Tris[i]
			for _, v := range [3]Vec3{t.A, t.B, t.C} {
				c := snap(v, size)
				s := at[c]
				if s == nil {
					s = &sum{}
					at[c] = s
				}
				s.v, s.n = s.v.Add(v), s.n+1
			}
		}
		mid := func(v Vec3) (Vec3, cell) {
			c := snap(v, size)
			return at[c].v.Scale(1 / at[c].n), c
		}
		out := make([]Tri, 0, limit)
		seen := make(map[[3]cell]bool, limit)
		for _, t := range m.Tris {
			a, ca := mid(t.A)
			b, cb := mid(t.B)
			c, cc := mid(t.C)
			if ca == cb || cb == cc || ca == cc || seen[[3]cell{ca, cb, cc}] {
				continue
			}
			seen[[3]cell{ca, cb, cc}] = true
			t.A, t.B, t.C = a, b, c
			out = append(out, t)
		}
		m = Mesh{Tris: out}
	}
	return m
}

// Smooth gives every corner a normal averaged over the faces that meet there at
// less than crease degrees, so round parts look round and edges stay sharp.
func (m *Mesh) Smooth(crease float64) {
	limit := math.Cos(crease * math.Pi / 180)
	faces := make(map[cell][]int32, len(m.Tris)/2)
	area := make([]Vec3, len(m.Tris)) // normal, as long as twice the area
	unit := make([]Vec3, len(m.Tris))
	const weld = 1e-5
	for i := range m.Tris {
		t := &m.Tris[i]
		area[i] = t.B.Sub(t.A).Cross(t.C.Sub(t.A))
		unit[i] = area[i].Norm()
		for _, v := range [3]Vec3{t.A, t.B, t.C} {
			c := snap(v, weld)
			if len(faces[c]) < 64 {
				faces[c] = append(faces[c], int32(i))
			}
		}
	}
	normals := make([][3]Vec3, len(m.Tris))
	const step = 1024
	parallel((len(m.Tris)+step-1)/step, func(k int) {
		for i := k * step; i < min((k+1)*step, len(m.Tris)); i++ {
			t := &m.Tris[i]
			for j, v := range [3]Vec3{t.A, t.B, t.C} {
				sum := area[i]
				for _, f := range faces[snap(v, weld)] {
					if int(f) != i && unit[f].Dot(unit[i]) >= limit {
						sum = sum.Add(area[f])
					}
				}
				normals[i][j] = sum.Norm()
			}
			t.N = &normals[i]
		}
	})
}

func parseOBJ(data []byte, mat Material) (Mesh, error) {
	var verts []Vec3
	var m Mesh
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() && len(m.Tris) < maxPartTris {
		f := strings.Fields(sc.Text())
		if len(f) < 4 {
			continue
		}
		switch f[0] {
		case "v":
			x, e1 := strconv.ParseFloat(f[1], 64)
			y, e2 := strconv.ParseFloat(f[2], 64)
			z, e3 := strconv.ParseFloat(f[3], 64)
			if e1 != nil || e2 != nil || e3 != nil {
				x, y, z = math.NaN(), 0, 0 // keep the numbering
			}
			verts = append(verts, Vec3{x, y, z})
		case "f":
			idx := make([]int, 0, len(f)-1)
			for _, tok := range f[1:] {
				head, _, _ := strings.Cut(tok, "/")
				n, err := strconv.Atoi(head)
				if err != nil || n == 0 {
					continue
				}
				if n < 0 {
					n = len(verts) + n
				} else {
					n--
				}
				if n >= 0 && n < len(verts) {
					idx = append(idx, n)
				}
			}
			for i := 1; i+1 < len(idx); i++ {
				m.AddTri(verts[idx[0]], verts[idx[i]], verts[idx[i+1]], mat)
			}
		}
	}
	return m, sc.Err()
}

// upright turns the Z-up axes of CAD programs into Y-up.
func upright(x, y, z float64) Vec3 { return Vec3{x, z, -y} }

func parseSTL(data []byte, mat Material) (Mesh, error) {
	le := binary.LittleEndian
	f32 := func(o int) float64 { return float64(math.Float32frombits(le.Uint32(data[o:]))) }
	// Binary STL: 80-byte header, a count, then 50 bytes per triangle.
	if len(data) >= 84 {
		count := int64(le.Uint32(data[80:84]))
		if count > 0 && int64(len(data)) >= 84+count*50 && !bytes.HasPrefix(bytes.TrimSpace(data[84:min(len(data), 200)]), []byte("facet")) {
			if count > maxPartTris {
				return Mesh{}, errTooBig
			}
			m := Mesh{Tris: make([]Tri, 0, count)}
			for i := range int(count) {
				o := 84 + i*50 + 12 // after the normal
				v := func(o int) Vec3 { return upright(f32(o), f32(o+4), f32(o+8)) }
				m.AddTri(v(o), v(o+12), v(o+24), mat)
			}
			return m, nil
		}
	}
	var m Mesh
	var verts []Vec3
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() && len(m.Tris) < maxPartTris {
		f := strings.Fields(sc.Text())
		if len(f) < 4 || !strings.EqualFold(f[0], "vertex") {
			continue
		}
		x, e1 := strconv.ParseFloat(f[1], 64)
		y, e2 := strconv.ParseFloat(f[2], 64)
		z, e3 := strconv.ParseFloat(f[3], 64)
		if e1 != nil || e2 != nil || e3 != nil {
			continue
		}
		if verts = append(verts, upright(x, y, z)); len(verts) == 3 {
			m.AddTri(verts[0], verts[1], verts[2], mat)
			verts = verts[:0]
		}
	}
	return m, sc.Err()
}

// matrix is a 3D transform: v' = v.X*X + v.Y*Y + v.Z*Z + T.
type matrix struct{ X, Y, Z, T Vec3 }

var identity = matrix{X: Vec3{1, 0, 0}, Y: Vec3{0, 1, 0}, Z: Vec3{0, 0, 1}}

func (m matrix) turn(v Vec3) Vec3  { return m.X.Scale(v.X).Add(m.Y.Scale(v.Y)).Add(m.Z.Scale(v.Z)) }
func (m matrix) apply(v Vec3) Vec3 { return m.turn(v).Add(m.T) }

// then returns the transform that applies n first and m after it.
func (m matrix) then(n matrix) matrix {
	return matrix{m.turn(n.X), m.turn(n.Y), m.turn(n.Z), m.apply(n.T)}
}

// parseGLB reads the triangles and plain colours of a binary glTF file.
func parseGLB(data []byte, mat Material) (Mesh, error) {
	le := binary.LittleEndian
	if len(data) < 20 || string(data[:4]) != "glTF" || le.Uint32(data[4:]) != 2 {
		return Mesh{}, errors.New("not a glTF 2 file")
	}
	var head, bin []byte
	for o := 12; o+8 <= len(data); {
		n := int(le.Uint32(data[o:]))
		if n < 0 || n > len(data)-o-8 {
			break
		}
		body := data[o+8 : o+8+n]
		switch le.Uint32(data[o+4:]) {
		case 0x4E4F534A: // JSON
			head = body
		case 0x004E4942: // BIN
			if bin == nil {
				bin = body
			}
		}
		o += 8 + n
	}
	var g struct {
		Scene  int
		Scenes []struct{ Nodes []int }
		Nodes  []struct {
			Mesh        *int
			Children    []int
			Matrix      []float64
			Translation []float64
			Rotation    []float64
			Scale       []float64
		}
		Meshes []struct {
			Primitives []struct {
				Attributes map[string]int
				Indices    *int
				Material   *int
				Mode       *int
				Extensions map[string]json.RawMessage
			}
		}
		Materials []struct {
			PBR struct {
				Base  []float64 `json:"baseColorFactor"`
				Metal *float64  `json:"metallicFactor"`
				Rough *float64  `json:"roughnessFactor"`
			} `json:"pbrMetallicRoughness"`
			Emissive []float64 `json:"emissiveFactor"`
		}
		Accessors []struct {
			BufferView    *int
			ByteOffset    int
			ComponentType int
			Count         int
			Type          string
		}
		BufferViews []struct{ Buffer, ByteOffset, ByteLength, ByteStride int }
		Buffers     []struct{ URI string }
	}
	if err := json.Unmarshal(head, &g); err != nil {
		return Mesh{}, fmt.Errorf("glTF: %w", err)
	}
	if len(g.Buffers) > 0 && strings.HasPrefix(g.Buffers[0].URI, "data:") {
		if _, b64, ok := strings.Cut(g.Buffers[0].URI, "base64,"); ok {
			bin, _ = base64.StdEncoding.DecodeString(b64)
		}
	}
	// view returns the bytes of element i of an accessor.
	view := func(acc, size int) (func(i int) []byte, int) {
		if acc < 0 || acc >= len(g.Accessors) {
			return nil, 0
		}
		a := g.Accessors[acc]
		if a.BufferView == nil || *a.BufferView < 0 || *a.BufferView >= len(g.BufferViews) {
			return nil, 0
		}
		v := g.BufferViews[*a.BufferView]
		stride := v.ByteStride
		if stride == 0 {
			stride = size
		}
		base := v.ByteOffset + a.ByteOffset
		if v.Buffer != 0 || base < 0 || stride < size || a.Count < 1 || a.Count > 3*maxPartTris || base+(a.Count-1)*stride+size > len(bin) {
			return nil, 0
		}
		return func(i int) []byte { return bin[base+i*stride:] }, a.Count
	}
	mats := make([]Material, len(g.Materials))
	for i, gm := range g.Materials {
		mats[i] = mat
		if b := gm.PBR.Base; len(b) >= 3 {
			c := func(v float64) uint8 { return toSRGB[int(max(0, min(1, v))*float64(len(toSRGB)-1))] }
			mats[i].Color = RGB{c(b[0]), c(b[1]), c(b[2])}
		} else {
			mats[i].Color = RGB{205, 208, 214}
		}
		if r := gm.PBR.Rough; r != nil {
			mats[i].Specular = max(0, min(1, 1-*r)) * 0.9
		}
	}
	var m Mesh
	addMesh := func(n int, at matrix) {
		if n < 0 || n >= len(g.Meshes) {
			return
		}
		for _, p := range g.Meshes[n].Primitives {
			if p.Mode != nil && *p.Mode != 4 || p.Extensions["KHR_draco_mesh_compression"] != nil {
				continue
			}
			pa, ok := p.Attributes["POSITION"]
			if !ok {
				continue
			}
			pos, count := view(pa, 12)
			if pos == nil || g.Accessors[pa].ComponentType != 5126 || g.Accessors[pa].Type != "VEC3" {
				continue
			}
			vert := func(i int) (Vec3, bool) {
				if i < 0 || i >= count {
					return Vec3{}, false
				}
				b := pos(i)
				f := func(o int) float64 { return float64(math.Float32frombits(le.Uint32(b[o:]))) }
				return at.apply(Vec3{f(0), f(4), f(8)}), true
			}
			pm := mat
			if p.Material != nil && *p.Material >= 0 && *p.Material < len(mats) {
				pm = mats[*p.Material]
			}
			index, n := func(i int) int { return i }, count
			if p.Indices != nil {
				if *p.Indices < 0 || *p.Indices >= len(g.Accessors) {
					continue
				}
				size := map[int]int{5121: 1, 5123: 2, 5125: 4}[g.Accessors[*p.Indices].ComponentType]
				if size == 0 {
					continue
				}
				at, c := view(*p.Indices, size)
				if at == nil {
					continue
				}
				n = c
				index = func(i int) int {
					b := at(i)
					switch size {
					case 1:
						return int(b[0])
					case 2:
						return int(le.Uint16(b))
					}
					return int(le.Uint32(b))
				}
			}
			for i := 0; i+2 < n && len(m.Tris) < maxPartTris; i += 3 {
				a, ok1 := vert(index(i))
				b, ok2 := vert(index(i + 1))
				c, ok3 := vert(index(i + 2))
				if ok1 && ok2 && ok3 {
					m.AddTri(a, b, c, pm)
				}
			}
		}
	}
	visits := 0
	var walk func(n int, at matrix, depth int)
	walk = func(n int, at matrix, depth int) {
		if visits++; n < 0 || n >= len(g.Nodes) || depth > 32 || visits > 50_000 {
			return
		}
		nd := g.Nodes[n]
		local := identity
		if q := nd.Matrix; len(q) == 16 {
			local = matrix{Vec3{q[0], q[1], q[2]}, Vec3{q[4], q[5], q[6]}, Vec3{q[8], q[9], q[10]}, Vec3{q[12], q[13], q[14]}}
		} else {
			if q := nd.Rotation; len(q) == 4 {
				x, y, z, w := q[0], q[1], q[2], q[3]
				local = matrix{
					X: Vec3{1 - 2*(y*y+z*z), 2 * (x*y + z*w), 2 * (x*z - y*w)},
					Y: Vec3{2 * (x*y - z*w), 1 - 2*(x*x+z*z), 2 * (y*z + x*w)},
					Z: Vec3{2 * (x*z + y*w), 2 * (y*z - x*w), 1 - 2*(x*x+y*y)},
				}
			}
			if s := nd.Scale; len(s) == 3 {
				local.X, local.Y, local.Z = local.X.Scale(s[0]), local.Y.Scale(s[1]), local.Z.Scale(s[2])
			}
			if t := nd.Translation; len(t) == 3 {
				local.T = Vec3{t[0], t[1], t[2]}
			}
		}
		at = at.then(local)
		if nd.Mesh != nil {
			addMesh(*nd.Mesh, at)
		}
		for _, c := range nd.Children {
			walk(c, at, depth+1)
		}
	}
	if g.Scene >= 0 && g.Scene < len(g.Scenes) {
		for _, n := range g.Scenes[g.Scene].Nodes {
			walk(n, identity, 0)
		}
	} else {
		for i := range g.Meshes {
			addMesh(i, identity)
		}
	}
	return m, nil
}

type mfObject struct {
	ID         string  `xml:"id,attr"`
	Type       string  `xml:"type,attr"`
	Mesh       *mfMesh `xml:"mesh"`
	Components []struct {
		ID        string `xml:"objectid,attr"`
		Path      string `xml:"path,attr"`
		Transform string `xml:"transform,attr"`
	} `xml:"components>component"`
}

type mfMesh struct {
	V []struct {
		X float64 `xml:"x,attr"`
		Y float64 `xml:"y,attr"`
		Z float64 `xml:"z,attr"`
	} `xml:"vertices>vertex"`
	T []struct {
		A int `xml:"v1,attr"`
		B int `xml:"v2,attr"`
		C int `xml:"v3,attr"`
	} `xml:"triangles>triangle"`
}

// parse3MF reads the objects placed on the build plate of a 3MF file.
func parse3MF(data []byte, mat Material) (Mesh, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Mesh{}, fmt.Errorf("3MF: %w", err)
	}
	type model struct {
		Objects []mfObject `xml:"resources>object"`
		Items   []struct {
			ID        string `xml:"objectid,attr"`
			Path      string `xml:"path,attr"`
			Transform string `xml:"transform,attr"`
		} `xml:"build>item"`
	}
	const root = "3D/3dmodel.model"
	models := map[string]*model{}
	budget := int64(256 << 20) // unpacked bytes, over all parts
	load := func(name string) *model {
		name = strings.TrimPrefix(path.Clean("/"+name), "/")
		if md, ok := models[name]; ok {
			return md
		}
		models[name] = nil
		for _, f := range zr.File {
			if !strings.EqualFold(f.Name, name) || budget <= 0 {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return nil
			}
			defer rc.Close()
			lr := &io.LimitedReader{R: rc, N: budget}
			var md model
			err = xml.NewDecoder(lr).Decode(&md)
			budget = lr.N
			if err != nil {
				return nil
			}
			models[name] = &md
			return &md
		}
		return nil
	}
	place := func(s string) matrix {
		f := strings.Fields(s)
		if len(f) != 12 {
			return identity
		}
		var q [12]float64
		for i := range q {
			q[i], _ = strconv.ParseFloat(f[i], 64)
		}
		return matrix{Vec3{q[0], q[1], q[2]}, Vec3{q[3], q[4], q[5]}, Vec3{q[6], q[7], q[8]}, Vec3{q[9], q[10], q[11]}}
	}
	var m Mesh
	visits := 0
	var add func(file, id string, at matrix, depth int)
	add = func(file, id string, at matrix, depth int) {
		md := load(file)
		if visits++; md == nil || depth > 16 || visits > 20_000 {
			return
		}
		for i := range md.Objects {
			o := &md.Objects[i]
			if o.ID != id || o.Type != "" && o.Type != "model" && o.Type != "solidsupport" {
				continue
			}
			if o.Mesh != nil {
				for _, t := range o.Mesh.T {
					n := len(o.Mesh.V)
					if t.A < 0 || t.B < 0 || t.C < 0 || t.A >= n || t.B >= n || t.C >= n || len(m.Tris) >= maxPartTris {
						continue
					}
					v := func(i int) Vec3 {
						p := at.apply(Vec3{o.Mesh.V[i].X, o.Mesh.V[i].Y, o.Mesh.V[i].Z})
						return upright(p.X, p.Y, p.Z)
					}
					m.AddTri(v(t.A), v(t.B), v(t.C), mat)
				}
			}
			for _, c := range o.Components {
				next := file
				if c.Path != "" {
					next = c.Path
				}
				add(next, c.ID, at.then(place(c.Transform)), depth+1)
			}
			return
		}
	}
	md := load(root)
	if md == nil {
		return Mesh{}, errors.New("3MF: no model inside")
	}
	for _, it := range md.Items {
		file := root
		if it.Path != "" {
			file = it.Path
		}
		add(file, it.ID, place(it.Transform), 0)
	}
	return m, nil
}
