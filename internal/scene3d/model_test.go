package scene3d

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func alpha(im *image.NRGBA, x, y int) uint8 { return im.NRGBAAt(x, y).A }

// Whatever the angle, nothing may touch the edge of the picture.
func TestModelsStayInThePicture(t *testing.T) {
	models := map[string]Mesh{}
	for _, name := range BuiltinNames() {
		sc, _ := Builtin(name, RGB{80, 210, 245})
		models[name] = sc.Build(0)
	}
	c := NewCity()
	now := time.Now()
	c.Update([]File{{"a.go", 90_000, now}, {"b/c.py", 400, now}, {"b/d/e.rs", 2000, now}}, now.Add(-time.Minute))
	models["city"] = c.Mesh(now, true)
	for name, m := range models {
		b := Measure(m)
		for i := range 8 {
			im := Shot{W: 72, H: 60, Samples: 2, RotY: float64(i) * 0.8, Tilt: 0.35, Meshes: []Mesh{m}, Bounds: &b}.Take()
			seen := false
			for y := range 60 {
				for x := range 72 {
					if alpha(im, x, y) == 0 {
						continue
					}
					seen = true
					if x == 0 || y == 0 || x == 71 || y == 59 {
						t.Fatalf("%s is cut off at %d,%d (turn %d)", name, x, y, i)
					}
				}
			}
			if !seen {
				t.Fatalf("%s is not in the picture", name)
			}
		}
	}
}

func TestShadowAndLight(t *testing.T) {
	var floor, ball Mesh
	grey := Material{Color: RGB{150, 150, 150}}
	floor.AddBox(Vec3{0, -0.5, 0}, Vec3{2, 0.05, 2}, grey)
	ball.AddBox(Vec3{0, 0.1, 0}, Vec3{0.5, 0.3, 0.5}, grey)
	b := Measure(floor, ball)
	sum := func(s Shot) (n int) {
		s.W, s.H, s.Samples, s.Tilt, s.Bounds = 90, 90, 2, 0.6, &b
		im := s.Take()
		for i := 0; i < len(im.Pix); i += 4 {
			n += int(im.Pix[i]) + int(im.Pix[i+1]) + int(im.Pix[i+2])
		}
		return n
	}
	alone, both := sum(Shot{Meshes: []Mesh{floor}}), sum(Shot{Meshes: []Mesh{floor, ball}})
	if both >= alone {
		t.Errorf("a box above the floor casts no shadow: %d, without it %d", both, alone)
	}
	lit := sum(Shot{Meshes: []Mesh{floor, ball}, Lights: []Light{{Pos: Vec3{0.6, 0.2, 0.6}, Color: RGB{255, 120, 60}, Power: 1, Radius: 0.03}}})
	if lit <= both {
		t.Errorf("a light does not light anything: %d, without it %d", lit, both)
	}
}

func TestCityFollowsItsFiles(t *testing.T) {
	now := time.Now()
	old := now.Add(-time.Hour)
	files := []File{{"main.go", 4000, old}, {"web/app.ts", 9000, old}, {"web/style.css", 700, old}, {"docs/a.md", 100, old}}
	c := NewCity()
	if !c.Update(files, now) || !c.Moving(now) {
		t.Error("a new city does not rise")
	}
	later := now.Add(2 * time.Second)
	if c.Update(files, later) || c.Moving(later) || c.Glowing(later) {
		t.Error("an unchanged city moves or glows")
	}
	before := c.Bounds().High

	files[1].Size, files[1].Mod = 900_000, later
	if !c.Update(files, later) || !c.Moving(later) || !c.Glowing(later) {
		t.Error("a saved file does not grow or glow")
	}
	if c.Bounds().High <= before {
		t.Error("the block of a file that grew is no higher")
	}
	if end := later.Add(3 * time.Minute); c.Glowing(end) {
		t.Error("a file saved minutes ago still glows")
	}
	if !c.Update(files[:3], later) {
		t.Error("a deleted file was not noticed")
	}
	quiet, serving := c.Mesh(later, false), c.Mesh(later, true)
	glow := func(m Mesh) (n int) {
		for _, t := range m.Tris {
			if t.Mat.Emissive > 0.3 {
				n++
			}
		}
		return n
	}
	if glow(serving) <= glow(quiet) {
		t.Error("nothing lights up while a server runs")
	}
}

func TestCityHoldsAnyNumberOfFiles(t *testing.T) {
	now := time.Now()
	for _, n := range []int{0, 1, 2, 339, 341, 6000} {
		var files []File
		for i := range n {
			files = append(files, File{fmt.Sprintf("d%d/e%d/f%d.go", i%7, i%130, i), int64(i * 37), now.Add(-time.Hour)})
		}
		c := NewCity()
		c.Update(files, now)
		m := c.Mesh(now.Add(time.Second), false)
		if len(m.Tris) == 0 || len(m.Tris) > 9000 {
			t.Errorf("%d files: %d triangles", n, len(m.Tris))
		}
		for _, tr := range m.Tris {
			for _, v := range [3]Vec3{tr.A, tr.B, tr.C} {
				if math.IsNaN(v.X+v.Y+v.Z) || math.Abs(v.X) > 1.5 || math.Abs(v.Z) > 1.5 {
					t.Fatalf("%d files: a corner at %v", n, v)
				}
			}
		}
	}
}

const testBoard = `(kicad_pcb (version 20240108) (generator "test")
 (general (thickness 1.6))
 (layers (0 "F.Cu" signal) (31 "B.Cu" signal) (37 "F.SilkS" user) (44 "Edge.Cuts" user))
 (gr_rect (start 100 100) (end 140 130) (stroke (width 0.1) (type default)) (fill none) (layer "Edge.Cuts"))
 (gr_circle (center 120 115) (end 126 115) (stroke (width 0.1) (type default)) (fill none) (layer "Edge.Cuts"))
 (segment (start 103 103) (end 137 103) (width 0.5) (layer "F.Cu") (net 1))
 (footprint "R_0805" (layer "F.Cu") (at 106 122 90)
  (property "Reference" "R1" (at 0 0) (layer "F.SilkS"))
  (pad "1" smd roundrect (at -1 0 90) (size 1 1.4) (layers "F.Cu" "F.Mask") (roundrect_rratio 0.25))
  (pad "2" smd roundrect (at 1 0 90) (size 1 1.4) (layers "F.Cu" "F.Mask") (roundrect_rratio 0.25)))
 (footprint "Hole" (layer "F.Cu") (at 134 124)
  (pad "1" thru_hole circle (at 0 0) (size 3 3) (drill 1.6) (layers "*.Cu" "*.Mask")))
)`

func TestBoard(t *testing.T) {
	m, err := LoadBoard(write(t, "made-up.kicad_pcb", []byte(testBoard)))
	if err != nil {
		t.Fatal(err)
	}
	b := Measure(m)
	if w, h := 2*b.radius(), b.High-b.Low; h/w < 0.6 || h/w > 0.9 {
		t.Errorf("a 40x30 board is %.2f wide and %.2f high", w, h)
	}
	im := Shot{W: 200, H: 160, Samples: 2, Meshes: []Mesh{m}, Bounds: &b}.Take()
	if a := alpha(im, 100, 80); a != 0 {
		t.Errorf("the hole in the middle is filled (alpha %d)", a)
	}
	c := im.NRGBAAt(60, 80)
	if c.A != 255 || c.G <= c.R || c.G <= c.B {
		t.Errorf("the board is not green: %v", c)
	}
	for name, data := range map[string]string{"empty": "", "no outline": "(kicad_pcb (version 1))", "cut": testBoard[:300], "other": "hello"} {
		if _, err := LoadBoard(write(t, "x.kicad_pcb", []byte(data))); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// cube is a closed cube of side 2 as corners and triangles.
func cube() (v [][3]float32, f [][3]uint16) {
	for i := range 8 {
		v = append(v, [3]float32{float32(i&1)*2 - 1, float32(i>>1&1)*2 - 1, float32(i>>2&1)*2 - 1})
	}
	return v, [][3]uint16{{0, 2, 1}, {1, 2, 3}, {4, 5, 6}, {5, 7, 6}, {0, 1, 4}, {1, 5, 4}, {2, 6, 3}, {3, 6, 7}, {0, 4, 2}, {2, 4, 6}, {1, 3, 5}, {3, 7, 5}}
}

func TestPartFormats(t *testing.T) {
	verts, faces := cube()
	var obj, bin, xml bytes.Buffer
	for _, v := range verts {
		fmt.Fprintf(&obj, "v %g %g %g\n", v[0], v[1], v[2])
		fmt.Fprintf(&xml, `<vertex x="%g" y="%g" z="%g"/>`, v[0], v[1], v[2])
		binary.Write(&bin, binary.LittleEndian, v)
	}
	xml.WriteString("</vertices><triangles>")
	for _, f := range faces {
		fmt.Fprintf(&obj, "f %d %d %d\n", f[0]+1, f[1]+1, f[2]+1)
		fmt.Fprintf(&xml, `<triangle v1="%d" v2="%d" v3="%d"/>`, f[0], f[1], f[2])
		binary.Write(&bin, binary.LittleEndian, f)
	}
	gltf, _ := json.Marshal(map[string]any{
		"asset": map[string]any{"version": "2.0"}, "scene": 0,
		"scenes": []any{map[string]any{"nodes": []int{0}}}, "nodes": []any{map[string]any{"mesh": 0, "scale": []float64{2, 2, 2}}},
		"meshes":  []any{map[string]any{"primitives": []any{map[string]any{"attributes": map[string]int{"POSITION": 0}, "indices": 1}}}},
		"buffers": []any{map[string]any{"byteLength": bin.Len()}},
		"bufferViews": []any{map[string]any{"buffer": 0, "byteOffset": 0, "byteLength": 96},
			map[string]any{"buffer": 0, "byteOffset": 96, "byteLength": 72}},
		"accessors": []any{map[string]any{"bufferView": 0, "componentType": 5126, "count": 8, "type": "VEC3"},
			map[string]any{"bufferView": 1, "componentType": 5123, "count": 36, "type": "SCALAR"}},
	})
	for len(gltf)%4 != 0 {
		gltf = append(gltf, ' ')
	}
	var glb bytes.Buffer
	le := func(v ...uint32) { binary.Write(&glb, binary.LittleEndian, v) }
	le(0x46546C67, 2, uint32(12+8+len(gltf)+8+bin.Len()), uint32(len(gltf)), 0x4E4F534A)
	glb.Write(gltf)
	le(uint32(bin.Len()), 0x004E4942)
	glb.Write(bin.Bytes())

	var pack bytes.Buffer
	z := zip.NewWriter(&pack)
	w, _ := z.Create("3D/3dmodel.model")
	fmt.Fprintf(w, `<?xml version="1.0"?><model unit="millimeter" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02"><resources><object id="1" type="model"><mesh><vertices>%s</triangles></mesh></object></resources><build><item objectid="1"/></build></model>`, xml.String())
	z.Close()

	for name, data := range map[string][]byte{"a.obj": obj.Bytes(), "b.glb": glb.Bytes(), "c.3mf": pack.Bytes()} {
		m, err := LoadPart(write(t, name, data), RGB{200, 100, 50})
		if err != nil || len(m.Tris) != 12 {
			t.Errorf("%s: %d triangles, err %v", name, len(m.Tris), err)
			continue
		}
		if b := Measure(m); math.Abs(b.High-b.Low-2*0.92/math.Sqrt(3)) > 0.01 {
			t.Errorf("%s: height %.3f", name, b.High-b.Low)
		}
		// Files that end early or hold nonsense give an error, not a crash.
		for _, n := range []int{0, 1, 13, len(data) / 2, len(data) - 5} {
			LoadPart(write(t, name, data[:n]), RGB{})
		}
		noise, _ := base64.StdEncoding.DecodeString("AAAA////AAAA////AAAA////AAAA////")
		if _, err := LoadPart(write(t, name, noise), RGB{}); err == nil {
			t.Errorf("%s: nonsense gave no error", name)
		}
	}
}
