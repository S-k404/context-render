package scene3d

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	maxModelBytes = 2 << 20 // 2 MiB safety cap
	maxModelTris  = 1200    // keeps frame rasterization under ~1 ms
)

// LoadFile loads a .obj or .stl (binary or ASCII) 3D model from disk,
// normalizes it, and wraps it as a rotating Scene.
func LoadFile(path string, accent RGB) (Scene, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".obj" && ext != ".stl" {
		return Scene{}, errors.New("unsupported 3D model format (want .obj or .stl)")
	}
	f, err := os.Open(path)
	if err != nil {
		return Scene{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return Scene{}, errors.New("not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxModelBytes+1))
	if err != nil {
		return Scene{}, err
	}
	if len(data) > maxModelBytes {
		return Scene{}, errors.New("3D model exceeds 2 MiB limit")
	}

	mat := Material{Color: accent, Specular: 0.65, TwoSided: true}
	var m Mesh
	if ext == ".obj" {
		m, err = parseOBJ(data, mat)
	} else {
		m, err = parseSTL(data, mat)
	}
	if err != nil {
		return Scene{}, err
	}
	if len(m.Tris) == 0 {
		return Scene{}, errors.New("3D model contains no triangles")
	}
	m = downsample(m, maxModelTris)
	label := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return staticScene("custom", "❖", label, 0.30, m), nil
}

func downsample(m Mesh, limit int) Mesh {
	if len(m.Tris) <= limit {
		return m
	}
	step := float64(len(m.Tris)) / float64(limit)
	out := make([]Tri, 0, limit)
	for i := range limit {
		out = append(out, m.Tris[int(float64(i)*step)])
	}
	return Mesh{Tris: out}
}

func parseOBJ(data []byte, mat Material) (Mesh, error) {
	var verts []Vec3
	var m Mesh
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		switch f[0] {
		case "v":
			if len(f) < 4 {
				continue
			}
			x, e1 := strconv.ParseFloat(f[1], 64)
			y, e2 := strconv.ParseFloat(f[2], 64)
			z, e3 := strconv.ParseFloat(f[3], 64)
			if e1 == nil && e2 == nil && e3 == nil {
				verts = append(verts, Vec3{x, y, z})
			}
		case "f":
			if len(f) < 4 {
				continue
			}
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

func parseSTL(data []byte, mat Material) (Mesh, error) {
	// Binary STL: 80-byte header + uint32 count + count*50 bytes.
	if len(data) >= 84 {
		count := binary.LittleEndian.Uint32(data[80:84])
		if uint64(len(data)) == 84+uint64(count)*50 && count > 0 {
			m := Mesh{Tris: make([]Tri, 0, min(int(count), maxModelTris))}
			step := 1
			if int(count) > maxModelTris {
				step = int(count) / maxModelTris
			}
			for i := 0; i < int(count); i += step {
				off := 84 + i*50 + 12 // skip 12-byte normal
				v := func(o int) Vec3 {
					x := float64(math.Float32frombits(binary.LittleEndian.Uint32(data[o : o+4])))
					y := float64(math.Float32frombits(binary.LittleEndian.Uint32(data[o+4 : o+8])))
					z := float64(math.Float32frombits(binary.LittleEndian.Uint32(data[o+8 : o+12])))
					return Vec3{x, z, -y} // CAD Z-up -> Y-up
				}
				m.AddTri(v(off), v(off+12), v(off+24), mat)
			}
			return m, nil
		}
	}
	// ASCII STL fallback.
	var m Mesh
	var verts [3]Vec3
	vi := 0
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		f := strings.Fields(strings.TrimSpace(sc.Text()))
		if len(f) >= 4 && strings.EqualFold(f[0], "vertex") {
			x, e1 := strconv.ParseFloat(f[1], 64)
			y, e2 := strconv.ParseFloat(f[2], 64)
			z, e3 := strconv.ParseFloat(f[3], 64)
			if e1 == nil && e2 == nil && e3 == nil {
				verts[vi] = Vec3{x, z, -y}
				vi++
				if vi == 3 {
					m.AddTri(verts[0], verts[1], verts[2], mat)
					vi = 0
				}
			}
		}
	}
	return m, sc.Err()
}
