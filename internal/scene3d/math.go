// Package scene3d builds 3D models of projects and draws them in software, as
// pictures for terminals that show images and as half-blocks (▀/▄) elsewhere.
package scene3d

import "math"

// Vec3 is a 3D point or vector.
type Vec3 struct{ X, Y, Z float64 }

func (v Vec3) Add(o Vec3) Vec3      { return Vec3{v.X + o.X, v.Y + o.Y, v.Z + o.Z} }
func (v Vec3) Sub(o Vec3) Vec3      { return Vec3{v.X - o.X, v.Y - o.Y, v.Z - o.Z} }
func (v Vec3) Scale(s float64) Vec3 { return Vec3{v.X * s, v.Y * s, v.Z * s} }
func (v Vec3) Dot(o Vec3) float64   { return v.X*o.X + v.Y*o.Y + v.Z*o.Z }
func (v Vec3) Cross(o Vec3) Vec3 {
	return Vec3{
		v.Y*o.Z - v.Z*o.Y,
		v.Z*o.X - v.X*o.Z,
		v.X*o.Y - v.Y*o.X,
	}
}
func (v Vec3) Len() float64 { return math.Sqrt(v.Dot(v)) }
func (v Vec3) Norm() Vec3 {
	l := v.Len()
	if l < 1e-12 {
		return Vec3{}
	}
	return v.Scale(1 / l)
}

func (v Vec3) RotX(a float64) Vec3 {
	c, s := math.Cos(a), math.Sin(a)
	return Vec3{v.X, v.Y*c - v.Z*s, v.Y*s + v.Z*c}
}

func (v Vec3) RotY(a float64) Vec3 {
	c, s := math.Cos(a), math.Sin(a)
	return Vec3{v.X*c + v.Z*s, v.Y, -v.X*s + v.Z*c}
}

func (v Vec3) RotZ(a float64) Vec3 {
	c, s := math.Cos(a), math.Sin(a)
	return Vec3{v.X*c - v.Y*s, v.X*s + v.Y*c, v.Z}
}

// RGB is a 24-bit color.
type RGB struct{ R, G, B uint8 }

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}

func lerpRGB(a, b RGB, t float64) RGB {
	t = max(0, min(1, t))
	return RGB{
		R: clampByte(float64(a.R)*(1-t) + float64(b.R)*t),
		G: clampByte(float64(a.G)*(1-t) + float64(b.G)*t),
		B: clampByte(float64(a.B)*(1-t) + float64(b.B)*t),
	}
}

// Material defines surface appearance for a triangle.
type Material struct {
	Color    RGB
	Specular float64 // 0..1 shininess boost
	Emissive float64 // 0..1 self-illumination (LEDs, engines, screens)
	TwoSided bool    // render both front and back faces
	Windows  bool    // draw rows of lit windows on upright faces
	Seed     uint32  // which windows are lit
}

// Tri is one shaded triangle.
type Tri struct {
	A, B, C Vec3
	Mat     Material
	N       *[3]Vec3 // vertex normals; nil means flat
	Tex     *TexTri  // picture on the triangle; nil means Mat.Color
}

// TexTri places a texture on a triangle.
type TexTri struct {
	T  *Texture
	UV [3][2]float64 // 0..1, v down
}

// Texture is a picture used as a surface. Alpha below half is a hole.
type Texture struct {
	W, H  int
	Pix   []uint8 // RGBA, not premultiplied
	Gloss []uint8 // shininess per pixel; nil means none
	Solid bool    // has no holes
}

// Mesh is a collection of triangles.
type Mesh struct {
	Tris []Tri
}

func (m *Mesh) AddTri(a, b, c Vec3, mat Material) {
	m.Tris = append(m.Tris, Tri{A: a, B: b, C: c, Mat: mat})
}

func (m *Mesh) AddQuad(a, b, c, d Vec3, mat Material) {
	m.AddTri(a, b, c, mat)
	m.AddTri(a, c, d, mat)
}

// AddBox adds an axis-aligned box centered at center with size (sx, sy, sz).
func (m *Mesh) AddBox(center, size Vec3, mat Material) {
	m.AddBoxFaceColors(center, size, [6]Material{mat, mat, mat, mat, mat, mat})
}

// AddBoxFaceColors adds a box with distinct materials per face:
// 0:+Y(top), 1:-Y(bottom), 2:+Z(front), 3:-Z(back), 4:+X(right), 5:-X(left).
func (m *Mesh) AddBoxFaceColors(center, size Vec3, mats [6]Material) {
	hx, hy, hz := size.X/2, size.Y/2, size.Z/2
	cx, cy, cz := center.X, center.Y, center.Z
	p := func(x, y, z float64) Vec3 { return Vec3{cx + x, cy + y, cz + z} }

	// +Y top
	m.AddQuad(p(-hx, hy, -hz), p(-hx, hy, hz), p(hx, hy, hz), p(hx, hy, -hz), mats[0])
	// -Y bottom
	m.AddQuad(p(-hx, -hy, hz), p(-hx, -hy, -hz), p(hx, -hy, -hz), p(hx, -hy, hz), mats[1])
	// +Z front
	m.AddQuad(p(-hx, -hy, hz), p(hx, -hy, hz), p(hx, hy, hz), p(-hx, hy, hz), mats[2])
	// -Z back
	m.AddQuad(p(hx, -hy, -hz), p(-hx, -hy, -hz), p(-hx, hy, -hz), p(hx, hy, -hz), mats[3])
	// +X right
	m.AddQuad(p(hx, -hy, hz), p(hx, -hy, -hz), p(hx, hy, -hz), p(hx, hy, hz), mats[4])
	// -X left
	m.AddQuad(p(-hx, -hy, -hz), p(-hx, -hy, hz), p(-hx, hy, hz), p(-hx, hy, -hz), mats[5])
}

// AddCylinder adds a Y-axis cylinder (or tapered frustum when rTop != rBot).
func (m *Mesh) AddCylinder(center Vec3, rBot, rTop, height float64, segs int, mat Material) {
	if segs < 3 {
		segs = 3
	}
	y0, y1 := center.Y-height/2, center.Y+height/2
	botCenter := Vec3{center.X, y0, center.Z}
	topCenter := Vec3{center.X, y1, center.Z}
	for i := range segs {
		a0 := 2 * math.Pi * float64(i) / float64(segs)
		a1 := 2 * math.Pi * float64(i+1) / float64(segs)
		c0, s0 := math.Cos(a0), math.Sin(a0)
		c1, s1 := math.Cos(a1), math.Sin(a1)
		b0 := Vec3{center.X + rBot*c0, y0, center.Z + rBot*s0}
		b1 := Vec3{center.X + rBot*c1, y0, center.Z + rBot*s1}
		t0 := Vec3{center.X + rTop*c0, y1, center.Z + rTop*s0}
		t1 := Vec3{center.X + rTop*c1, y1, center.Z + rTop*s1}
		if rBot > 0 && rTop > 0 {
			m.AddQuad(b0, t0, t1, b1, mat)
		} else if rBot > 0 {
			m.AddTri(b0, topCenter, b1, mat)
		} else if rTop > 0 {
			m.AddTri(botCenter, t0, t1, mat)
		}
		if rBot > 0 {
			m.AddTri(botCenter, b0, b1, mat)
		}
		if rTop > 0 {
			m.AddTri(topCenter, t1, t0, mat)
		}
	}
}

// AddSphere adds a UV sphere centered at center with radius r.
func (m *Mesh) AddSphere(center Vec3, r float64, rings, segs int, colorFn func(dir Vec3) Material) {
	if rings < 3 {
		rings = 3
	}
	if segs < 4 {
		segs = 4
	}
	pt := func(lat, lon float64) Vec3 {
		cl := math.Cos(lat)
		return Vec3{
			X: center.X + r*cl*math.Cos(lon),
			Y: center.Y + r*math.Sin(lat),
			Z: center.Z + r*cl*math.Sin(lon),
		}
	}
	for i := range rings {
		lat0 := -math.Pi/2 + math.Pi*float64(i)/float64(rings)
		lat1 := -math.Pi/2 + math.Pi*float64(i+1)/float64(rings)
		latMid := (lat0 + lat1) / 2
		for j := range segs {
			lon0 := 2 * math.Pi * float64(j) / float64(segs)
			lon1 := 2 * math.Pi * float64(j+1) / float64(segs)
			lonMid := (lon0 + lon1) / 2
			dir := Vec3{math.Cos(latMid) * math.Cos(lonMid), math.Sin(latMid), math.Cos(latMid) * math.Sin(lonMid)}
			mat := colorFn(dir)
			p00, p01 := pt(lat0, lon0), pt(lat0, lon1)
			p10, p11 := pt(lat1, lon0), pt(lat1, lon1)
			if i > 0 {
				m.AddTri(p00, p11, p01, mat)
			}
			if i < rings-1 {
				m.AddTri(p00, p10, p11, mat)
			}
		}
	}
}

// AddTorus adds a ring in the XZ plane centered at center.
func (m *Mesh) AddTorus(center Vec3, majorR, minorR float64, majorSegs, minorSegs int, mat Material) {
	pt := func(u, v float64) Vec3 {
		cu, su := math.Cos(u), math.Sin(u)
		cv, sv := math.Cos(v), math.Sin(v)
		r := majorR + minorR*cv
		return Vec3{center.X + r*cu, center.Y + minorR*sv, center.Z + r*su}
	}
	for i := range majorSegs {
		u0 := 2 * math.Pi * float64(i) / float64(majorSegs)
		u1 := 2 * math.Pi * float64(i+1) / float64(majorSegs)
		for j := range minorSegs {
			v0 := 2 * math.Pi * float64(j) / float64(minorSegs)
			v1 := 2 * math.Pi * float64(j+1) / float64(minorSegs)
			m.AddQuad(pt(u0, v0), pt(u0, v1), pt(u1, v1), pt(u1, v0), mat)
		}
	}
}

// AddOctahedron adds a diamond/octahedron centered at center with half-extents (rx, ry, rz).
func (m *Mesh) AddOctahedron(center Vec3, rx, ry, rz float64, topMat, botMat Material) {
	top := center.Add(Vec3{0, ry, 0})
	bot := center.Add(Vec3{0, -ry, 0})
	ring := [4]Vec3{
		center.Add(Vec3{rx, 0, 0}),
		center.Add(Vec3{0, 0, rz}),
		center.Add(Vec3{-rx, 0, 0}),
		center.Add(Vec3{0, 0, -rz}),
	}
	for i := range 4 {
		n := (i + 1) % 4
		m.AddTri(top, ring[n], ring[i], topMat)
		m.AddTri(bot, ring[i], ring[n], botMat)
	}
}

// Transform applies a vertex transform function to every triangle in place.
func (m *Mesh) Transform(fn func(Vec3) Vec3) {
	for i := range m.Tris {
		m.Tris[i].A = fn(m.Tris[i].A)
		m.Tris[i].B = fn(m.Tris[i].B)
		m.Tris[i].C = fn(m.Tris[i].C)
	}
}

// Append copies all triangles from other into m.
func (m *Mesh) Append(other Mesh) {
	m.Tris = append(m.Tris, other.Tris...)
}

// Normalize centers the mesh at the origin and scales it so its bounding sphere
// has radius targetRadius.
func (m *Mesh) Normalize(targetRadius float64) {
	m.Transform(m.Fit(targetRadius))
}

// Fit returns the transform Normalize would apply, so animated parts added later
// can share it and the model does not change size from frame to frame.
func (m *Mesh) Fit(targetRadius float64) func(Vec3) Vec3 {
	if len(m.Tris) == 0 {
		return func(v Vec3) Vec3 { return v }
	}
	minV := m.Tris[0].A
	maxV := m.Tris[0].A
	upd := func(v Vec3) {
		minV.X, maxV.X = min(minV.X, v.X), max(maxV.X, v.X)
		minV.Y, maxV.Y = min(minV.Y, v.Y), max(maxV.Y, v.Y)
		minV.Z, maxV.Z = min(minV.Z, v.Z), max(maxV.Z, v.Z)
	}
	for _, t := range m.Tris {
		upd(t.A)
		upd(t.B)
		upd(t.C)
	}
	center := minV.Add(maxV).Scale(0.5)
	maxR := 0.0
	for _, t := range m.Tris {
		for _, v := range [3]Vec3{t.A, t.B, t.C} {
			if r := v.Sub(center).Len(); r > maxR {
				maxR = r
			}
		}
	}
	if maxR < 1e-9 {
		return func(v Vec3) Vec3 { return v.Sub(center) }
	}
	scale := targetRadius / maxR
	return func(v Vec3) Vec3 { return v.Sub(center).Scale(scale) }
}

// clone returns a copy whose triangles can be changed freely.
func (m Mesh) clone(extra int) Mesh {
	out := Mesh{Tris: make([]Tri, len(m.Tris), len(m.Tris)+extra)}
	copy(out.Tris, m.Tris)
	return out
}
