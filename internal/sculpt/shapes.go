package sculpt

import (
	"math"
	"slices"

	"context-render/internal/scene3d"
)

type vec = scene3d.Vec3

// frame places a part: three axes and an origin.
type frame struct{ X, Y, Z, T vec }

var origin = frame{X: vec{X: 1}, Y: vec{Y: 1}, Z: vec{Z: 1}}

func (f frame) dir(v vec) vec { return f.X.Scale(v.X).Add(f.Y.Scale(v.Y)).Add(f.Z.Scale(v.Z)) }
func (f frame) at(v vec) vec  { return f.dir(v).Add(f.T) }

// with returns the frame of something placed by g inside f.
func (f frame) with(g frame) frame {
	return frame{f.dir(g.X), f.dir(g.Y), f.dir(g.Z), f.at(g.T)}
}

// normal turns a normal along; parts are only ever stretched along their own
// axes.
func (f frame) normal(n vec) vec {
	k := func(a vec) vec { return a.Scale(1 / max(a.Dot(a), 1e-12)) }
	return frame{X: k(f.X), Y: k(f.Y), Z: k(f.Z)}.dir(n).Norm()
}

func moved(v vec) frame { f := origin; f.T = v; return f }

func turned(deg vec) frame {
	const r = math.Pi / 180
	turn := func(v vec) vec { return v.RotZ(deg.Z * r).RotX(deg.X * r).RotY(deg.Y * r) }
	return frame{X: turn(origin.X), Y: turn(origin.Y), Z: turn(origin.Z)}
}

func scaled(x, y, z float64) frame { return frame{X: vec{X: x}, Y: vec{Y: y}, Z: vec{Z: z}} }

// solid collects triangles.
type solid struct{ tris []scene3d.Tri }

// tri adds a triangle that looks the way of its corners' normals.
func (s *solid) tri(a, b, c, na, nb, nc vec, mat scene3d.Material) {
	face := b.Sub(a).Cross(c.Sub(a))
	if face.Dot(face) < 1e-18 {
		return
	}
	if face.Dot(na.Add(nb).Add(nc)) < 0 {
		b, c, nb, nc = c, b, nc, nb
	}
	t := scene3d.Tri{A: a, B: b, C: c, Mat: mat}
	if na != nb || nb != nc {
		t.N = &[3]vec{na, nb, nc}
	}
	s.tris = append(s.tris, t)
}

func (s *solid) quad(p, n [4]vec, mat scene3d.Material) {
	s.tri(p[0], p[1], p[2], n[0], n[1], n[2], mat)
	s.tri(p[0], p[2], p[3], n[0], n[2], n[3], mat)
}

// put adds what draw makes, placed by f.
func (s *solid) put(f frame, draw func(*solid)) {
	var in solid
	draw(&in)
	for _, t := range in.tris {
		s.tris = append(s.tris, place(t, f, new([3]vec)))
	}
}

// place moves a triangle. room holds its normals if it has any.
func place(t scene3d.Tri, f frame, room *[3]vec) scene3d.Tri {
	t.A, t.B, t.C = f.at(t.A), f.at(t.B), f.at(t.C)
	if t.N != nil {
		*room = [3]vec{f.normal(t.N[0]), f.normal(t.N[1]), f.normal(t.N[2])}
		t.N = room
	}
	return t
}

// box stands on the middle of its underside. Its edges are cut off by bevel and
// shaded as if they were round.
func (s *solid) box(w, h, d, bevel float64, mat, top scene3d.Material) {
	hx, hy, hz := w/2, h/2, d/2
	b := min(bevel, hx*0.98, hy*0.98, hz*0.98)
	axes := [3]vec{{X: 1}, {Y: 1}, {Z: 1}}
	size := [3]float64{hx, hy, hz}
	// at is a corner of the face that looks along axis k.
	at := func(k int, sg [3]float64) vec {
		v := vec{Y: hy}
		for i := range 3 {
			in := size[i] - b
			if i == k {
				in = size[i]
			}
			v = v.Add(axes[i].Scale(sg[i] * in))
		}
		return v
	}
	sign := [2]float64{-1, 1}
	for k := range 3 {
		i, j := (k+1)%3, (k+2)%3
		for _, sk := range sign {
			var p, n [4]vec
			for q, c := range [4][2]float64{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
				var sg [3]float64
				sg[k], sg[i], sg[j] = sk, c[0], c[1]
				p[q], n[q] = at(k, sg), axes[k].Scale(sk)
			}
			m := mat
			if k == 1 && sk > 0 {
				m = top
			}
			s.quad(p, n, m)
		}
		if b <= 0 {
			continue
		}
		// The edges along axis k, between the faces of axes i and j.
		for _, si := range sign {
			for _, sj := range sign {
				var lo, hi [3]float64
				lo[k], lo[i], lo[j], hi[k], hi[i], hi[j] = -1, si, sj, 1, si, sj
				ni, nj := axes[i].Scale(si), axes[j].Scale(sj)
				m := mat
				if i == 1 && si > 0 || j == 1 && sj > 0 {
					m = top
				}
				s.quad([4]vec{at(i, lo), at(i, hi), at(j, hi), at(j, lo)}, [4]vec{ni, ni, nj, nj}, m)
			}
		}
	}
	if b <= 0 {
		return
	}
	for _, x := range sign {
		for _, y := range sign {
			for _, z := range sign {
				sg := [3]float64{x, y, z}
				m := mat
				if y > 0 {
					m = top
				}
				s.tri(at(0, sg), at(1, sg), at(2, sg), vec{X: x}, vec{Y: y}, vec{Z: z}, m)
			}
		}
	}
}

// lathe turns an outline of (radius, height) points around the y axis. Corners
// sharper than 40 degrees stay sharp.
func (s *solid) lathe(line [][2]float64, sides int, mat scene3d.Material) {
	type side struct{ r, y float64 }
	var ns []side
	for i := 1; i < len(line); i++ {
		dr, dy := line[i][0]-line[i-1][0], line[i][1]-line[i-1][1]
		l := max(math.Hypot(dr, dy), 1e-9)
		ns = append(ns, side{dy / l, -dr / l})
	}
	mix := func(a, b side) side {
		if a.r*b.r+a.y*b.y < 0.77 {
			return a
		}
		l := max(math.Hypot(a.r+b.r, a.y+b.y), 1e-9)
		return side{(a.r + b.r) / l, (a.y + b.y) / l}
	}
	// The outline may go up or down: outside is away from the axis.
	area := 0.0
	for i := 1; i < len(line); i++ {
		area += (line[i][0] + line[i-1][0]) * (line[i][1] - line[i-1][1])
	}
	out := 1.0
	if area < 0 {
		out = -1
	}
	for i := 1; i < len(line); i++ {
		n0, n1 := ns[i-1], ns[i-1]
		if i > 1 {
			n0 = mix(n0, ns[i-2])
		}
		if i < len(ns) {
			n1 = mix(n1, ns[i])
		}
		for k := range sides {
			c0, s0 := circle(k, sides)
			c1, s1 := circle(k+1, sides)
			p := func(q [2]float64, c, s float64) vec { return vec{X: q[0] * c, Y: q[1], Z: q[0] * s} }
			n := func(q side, c, s float64) vec { return vec{X: q.r * c, Y: q.y, Z: q.r * s}.Scale(out) }
			s.quad([4]vec{p(line[i-1], c0, s0), p(line[i], c0, s0), p(line[i], c1, s1), p(line[i-1], c1, s1)},
				[4]vec{n(n0, c0, s0), n(n1, c0, s0), n(n1, c1, s1), n(n0, c1, s1)}, mat)
		}
	}
}

func circle(i, n int) (cos, sin float64) {
	a := 2 * math.Pi * float64(i%n) / float64(n)
	return math.Cos(a), math.Sin(a)
}

func (s *solid) cylinder(r, top, h, bevel float64, sides int, mat scene3d.Material) {
	if b := min(bevel, h*0.49, max(r, top)*0.98); b > 0 {
		s.lathe([][2]float64{{0, 0}, {max(r-b, 0), 0}, {max(r-b*0.3, 0), b * 0.3}, {r, b}, {top, h - b}, {max(top-b*0.3, 0), h - b*0.3}, {max(top-b, 0), h}, {0, h}}, sides, mat)
		return
	}
	s.lathe([][2]float64{{0, 0}, {r, 0}, {top, h}, {0, h}}, sides, mat)
}

func (s *solid) ball(r vec, sides int, mat scene3d.Material) {
	rows := max(sides/2, 4)
	at := func(i, k int) (p, n vec) {
		c, z := circle(k, sides)
		a := math.Pi*float64(i)/float64(rows) - math.Pi/2
		d := vec{X: math.Cos(a) * c, Y: math.Sin(a), Z: math.Cos(a) * z}
		return vec{X: d.X * r.X, Y: d.Y * r.Y, Z: d.Z * r.Z}, vec{X: d.X / r.X, Y: d.Y / r.Y, Z: d.Z / r.Z}.Norm()
	}
	for i := range rows {
		for k := range sides {
			var p, n [4]vec
			p[0], n[0] = at(i, k)
			p[1], n[1] = at(i+1, k)
			p[2], n[2] = at(i+1, k+1)
			p[3], n[3] = at(i, k+1)
			s.quad(p, n, mat)
		}
	}
}

func (s *solid) ring(big, small float64, sides int, mat scene3d.Material) {
	at := func(i, k int) (p, n vec) {
		c, z := circle(i, sides)
		u, y := circle(k, 10)
		n = vec{X: c * u, Y: y, Z: z * u}
		return vec{X: c * big, Z: z * big}.Add(n.Scale(small)), n
	}
	for i := range sides {
		for k := range 10 {
			var p, n [4]vec
			p[0], n[0] = at(i, k)
			p[1], n[1] = at(i+1, k)
			p[2], n[2] = at(i+1, k+1)
			p[3], n[3] = at(i, k+1)
			s.quad(p, n, mat)
		}
	}
}

// tube follows a smooth curve through pts.
func (s *solid) tube(r float64, pts []vec, straight bool, mat scene3d.Material) {
	line := pts
	if !straight && len(pts) > 2 {
		line = nil
		get := func(i int) vec { return pts[min(max(i, 0), len(pts)-1)] }
		for i := range len(pts) - 1 {
			a, b, c, d := get(i-1), get(i), get(i+1), get(i+2)
			for k := range 7 {
				t := float64(k) / 7
				line = append(line, b.Scale(2).Add(c.Sub(a).Scale(t)).
					Add(a.Scale(2).Sub(b.Scale(5)).Add(c.Scale(4)).Sub(d).Scale(t*t)).
					Add(b.Scale(3).Sub(a).Sub(c.Scale(3)).Add(d).Scale(t*t*t)).Scale(0.5))
			}
		}
		line = append(line, pts[len(pts)-1])
	}
	const sides = 8
	var last [sides][2]vec
	var u vec
	for i, p := range line {
		d := line[min(i+1, len(line)-1)].Sub(line[max(i-1, 0)]).Norm()
		if u == (vec{}) {
			u = d.Cross(vec{Y: 1})
			if u.Len() < 0.1 {
				u = d.Cross(vec{X: 1})
			}
		}
		u = u.Sub(d.Scale(u.Dot(d))).Norm() // carried along, so that it does not twist
		v := d.Cross(u)
		var now [sides][2]vec
		for k := range sides {
			c, z := circle(k, sides)
			n := u.Scale(c).Add(v.Scale(z))
			now[k] = [2]vec{p.Add(n.Scale(r)), n}
		}
		for k := range sides {
			q := (k + 1) % sides
			if i > 0 {
				s.quad([4]vec{last[k][0], now[k][0], now[q][0], last[q][0]}, [4]vec{last[k][1], now[k][1], now[q][1], last[q][1]}, mat)
			}
			if i == 0 || i == len(line)-1 {
				end := d
				if i == 0 {
					end = d.Scale(-1)
				}
				s.tri(p, now[k][0], now[q][0], end, end, end, mat)
			}
		}
		last = now
	}
}

// slab raises a flat outline of (x, z) points to height h.
func (s *solid) slab(outline [][2]float64, h float64, mat, top scene3d.Material) {
	pts := slices.Clone(outline)
	area := 0.0
	for i, p := range pts {
		q := pts[(i+1)%len(pts)]
		area += p[0]*q[1] - q[0]*p[1]
	}
	if area < 0 {
		slices.Reverse(pts)
	}
	at := func(p [2]float64, y float64) vec { return vec{X: p[0], Y: y, Z: p[1]} }
	for i, p := range pts {
		q := pts[(i+1)%len(pts)]
		n := vec{X: q[1] - p[1], Z: p[0] - q[0]}.Norm()
		s.quad([4]vec{at(p, 0), at(q, 0), at(q, h), at(p, h)}, [4]vec{n, n, n, n}, mat)
	}
	up, down := vec{Y: 1}, vec{Y: -1}
	cross := func(a, b, c [2]float64) float64 { return (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0]) }
	for len(pts) >= 3 { // cut off one ear after another
		cut := false
		for i := range pts {
			a, b, c := pts[(i+len(pts)-1)%len(pts)], pts[i], pts[(i+1)%len(pts)]
			if cross(a, b, c) <= 0 {
				continue
			}
			if slices.ContainsFunc(pts, func(p [2]float64) bool {
				return p != a && p != b && p != c && cross(a, b, p) >= 0 && cross(b, c, p) >= 0 && cross(c, a, p) >= 0
			}) {
				continue
			}
			s.tri(at(a, h), at(b, h), at(c, h), up, up, up, top)
			s.tri(at(a, 0), at(b, 0), at(c, 0), down, down, down, mat)
			pts = slices.Delete(pts, i, i+1)
			cut = true
			break
		}
		if !cut {
			return // crosses itself, or nothing is left
		}
	}
}

// voxels builds blocks from layers of rows, the lowest layer first. Sides that
// touch another block are left out.
func (s *solid) voxels(layers [][]string, size float64, pick func(ch byte, x, y, z int, side int) (scene3d.Material, *scene3d.Texture, bool)) {
	wide, deep := 0, 0
	for _, l := range layers {
		deep = max(deep, len(l))
		for _, row := range l {
			wide = max(wide, len(row))
		}
	}
	get := func(x, y, z int) byte {
		if y < 0 || y >= len(layers) || z < 0 || z >= len(layers[y]) || x < 0 || x >= len(layers[y][z]) {
			return ' '
		}
		return layers[y][z][x]
	}
	full := func(ch byte) bool { return ch != ' ' && ch != '.' }
	sides := [6]struct {
		n    [3]int
		u, v [3]int
	}{
		{[3]int{0, 1, 0}, [3]int{1, 0, 0}, [3]int{0, 0, 1}}, {[3]int{0, -1, 0}, [3]int{1, 0, 0}, [3]int{0, 0, 1}},
		{[3]int{1, 0, 0}, [3]int{0, 0, 1}, [3]int{0, -1, 0}}, {[3]int{-1, 0, 0}, [3]int{0, 0, 1}, [3]int{0, -1, 0}},
		{[3]int{0, 0, 1}, [3]int{1, 0, 0}, [3]int{0, -1, 0}}, {[3]int{0, 0, -1}, [3]int{1, 0, 0}, [3]int{0, -1, 0}},
	}
	to := func(a [3]int) vec { return vec{X: float64(a[0]), Y: float64(a[1]), Z: float64(a[2])} }
	for y := range layers {
		for z := range layers[y] {
			for x := range layers[y][z] {
				ch := get(x, y, z)
				if !full(ch) {
					continue
				}
				mid := vec{X: float64(x) - float64(wide)/2 + 0.5, Y: float64(y) + 0.5, Z: float64(z) - float64(deep)/2 + 0.5}
				for i, sd := range sides {
					if full(get(x+sd.n[0], y+sd.n[1], z+sd.n[2])) {
						continue
					}
					mat, tex, ok := pick(ch, x, y, z, i)
					if !ok {
						continue
					}
					n, u, v := to(sd.n), to(sd.u).Scale(0.5), to(sd.v).Scale(0.5)
					c := mid.Add(n.Scale(0.5))
					p := [4]vec{c.Sub(u).Sub(v), c.Add(u).Sub(v), c.Add(u).Add(v), c.Sub(u).Add(v)}
					for j := range p {
						p[j] = p[j].Scale(size)
					}
					s.picture(p, n, tex, mat)
				}
			}
		}
	}
}

// picture puts a texture on a rectangle, whose corners run from the top left
// clockwise. Without one it is plain.
func (s *solid) picture(p [4]vec, n vec, tex *scene3d.Texture, mat scene3d.Material) {
	uv := [4][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}}
	for _, t := range [2][3]int{{0, 1, 2}, {0, 2, 3}} {
		a, b, c := t[0], t[1], t[2]
		if p[b].Sub(p[a]).Cross(p[c].Sub(p[a])).Dot(n) < 0 {
			b, c = c, b
		}
		tri := scene3d.Tri{A: p[a], B: p[b], C: p[c], Mat: mat}
		if tex != nil {
			tri.Tex = &scene3d.TexTri{T: tex, UV: [3][2]float64{uv[a], uv[b], uv[c]}}
		}
		s.tris = append(s.tris, tri)
	}
}

// letters writes text that stands on y = 0 and looks along +z.
func (s *solid) letters(text string, size, depth float64, mat scene3d.Material) {
	px := size / 7
	x := -float64(len(text)*6-1) / 2 * px
	for i := range len(text) {
		g := glyph(text[i])
		for row := range 7 {
			for a := 0; a < 5; {
				if g[a]>>row&1 == 0 {
					a++
					continue
				}
				b := a
				for b < 5 && g[b]>>row&1 == 1 {
					b++
				}
				f := moved(vec{X: x + float64(a+b)/2*px, Y: float64(6-row) * px})
				s.put(f, func(s *solid) { s.box(float64(b-a)*px, px, depth, 0, mat, mat) })
				a = b
			}
		}
		x += 6 * px
	}
}

// glyph returns the five columns of a character, the top row in the lowest bit.
func glyph(ch byte) [5]byte {
	if ch >= 'a' && ch <= 'z' {
		ch -= 'a' - 'A'
	}
	if ch < ' ' || ch > '_' {
		ch = '?'
	}
	return font[ch-' ']
}

var font = [64][5]byte{
	{}, {0, 0, 0x5f, 0, 0}, {0, 7, 0, 7, 0}, {0x14, 0x7f, 0x14, 0x7f, 0x14}, {0x24, 0x2a, 0x7f, 0x2a, 0x12}, {0x23, 0x13, 8, 0x64, 0x62}, {0x36, 0x49, 0x55, 0x22, 0x50}, {0, 5, 3, 0, 0},
	{0, 0x1c, 0x22, 0x41, 0}, {0, 0x41, 0x22, 0x1c, 0}, {0x14, 8, 0x3e, 8, 0x14}, {8, 8, 0x3e, 8, 8}, {0, 0x50, 0x30, 0, 0}, {8, 8, 8, 8, 8}, {0, 0x60, 0x60, 0, 0}, {0x20, 0x10, 8, 4, 2},
	{0x3e, 0x51, 0x49, 0x45, 0x3e}, {0, 0x42, 0x7f, 0x40, 0}, {0x42, 0x61, 0x51, 0x49, 0x46}, {0x21, 0x41, 0x45, 0x4b, 0x31}, {0x18, 0x14, 0x12, 0x7f, 0x10}, {0x27, 0x45, 0x45, 0x45, 0x39}, {0x3c, 0x4a, 0x49, 0x49, 0x30}, {1, 0x71, 9, 5, 3},
	{0x36, 0x49, 0x49, 0x49, 0x36}, {6, 0x49, 0x49, 0x29, 0x1e}, {0, 0x36, 0x36, 0, 0}, {0, 0x56, 0x36, 0, 0}, {8, 0x14, 0x22, 0x41, 0}, {0x14, 0x14, 0x14, 0x14, 0x14}, {0, 0x41, 0x22, 0x14, 8}, {2, 1, 0x51, 9, 6},
	{0x32, 0x49, 0x79, 0x41, 0x3e}, {0x7e, 0x11, 0x11, 0x11, 0x7e}, {0x7f, 0x49, 0x49, 0x49, 0x36}, {0x3e, 0x41, 0x41, 0x41, 0x22}, {0x7f, 0x41, 0x41, 0x22, 0x1c}, {0x7f, 0x49, 0x49, 0x49, 0x41}, {0x7f, 9, 9, 9, 1}, {0x3e, 0x41, 0x49, 0x49, 0x7a},
	{0x7f, 8, 8, 8, 0x7f}, {0, 0x41, 0x7f, 0x41, 0}, {0x20, 0x40, 0x41, 0x3f, 1}, {0x7f, 8, 0x14, 0x22, 0x41}, {0x7f, 0x40, 0x40, 0x40, 0x40}, {0x7f, 2, 0xc, 2, 0x7f}, {0x7f, 4, 8, 0x10, 0x7f}, {0x3e, 0x41, 0x41, 0x41, 0x3e},
	{0x7f, 9, 9, 9, 6}, {0x3e, 0x41, 0x51, 0x21, 0x5e}, {0x7f, 9, 0x19, 0x29, 0x46}, {0x46, 0x49, 0x49, 0x49, 0x31}, {1, 1, 0x7f, 1, 1}, {0x3f, 0x40, 0x40, 0x40, 0x3f}, {0x1f, 0x20, 0x40, 0x20, 0x1f}, {0x3f, 0x40, 0x38, 0x40, 0x3f},
	{0x63, 0x14, 8, 0x14, 0x63}, {7, 8, 0x70, 8, 7}, {0x61, 0x51, 0x49, 0x45, 0x43}, {0, 0x7f, 0x41, 0x41, 0}, {2, 4, 8, 0x10, 0x20}, {0, 0x41, 0x41, 0x7f, 0}, {4, 2, 1, 2, 4}, {0x40, 0x40, 0x40, 0x40, 0x40},
}
