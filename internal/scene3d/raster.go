package scene3d

import (
	"image"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	camDist = 4.2 // from the eye to the middle of the model
	workers = 2   // more would save little time and cost a lot of power
)

// Shot is one picture to take.
type Shot struct {
	W, H       int     // size in pixels
	Samples    int     // samples per pixel along each axis; 2 when zero
	RotY, Tilt float64 // turn and lean of the model
	Meshes     []Mesh
	Lights     []Light
	// Bounds is the space the model turns in. Nil means it is measured.
	Bounds *Bounds
	// Ground draws the model's soft shadow on the floor under it.
	Ground bool
	Into   *image.NRGBA // an empty picture of that size to draw on, or nil for a new one
}

// ptri is a triangle in camera space and on screen.
type ptri struct {
	a, b, c    Vec3
	sx, sy, iz [3]float64
	n          Vec3
	inv        float64 // 1 / screen area
	flip       bool    // seen from behind
	sun        float32 // how squarely the key light hits a flat face
	fill, sky  col     // the other lights on it
	src        *Tri
}

type renderer struct {
	Shot
	w, h       int     // in samples
	scale      float64 // samples per unit at distance 1
	cx, cy     float64
	radius     float64
	cosY, sinY float64
	cosX, sinX float64
	tris       []ptri
	depth      []float32 // larger is nearer
	id         []int32   // index into tris, or -1
	shadow     []float32
	shadowRes  int
	textured   bool
	lu, lv     Vec3 // axes of the shadow picture
	reach      float64
	lights     []Light // in camera space
	lamps      []lamp  // the same ones on screen
	rawAO, ao  grid
	floor      grid // how dark the floor is
}

// parallel runs fn for 0..n-1 on a few cores.
func parallel(n int, fn func(i int)) {
	workers := min(runtime.GOMAXPROCS(0), workers, n)
	if workers <= 1 {
		for i := range n {
			fn(i)
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				fn(i)
			}
		})
	}
	wg.Wait()
}

func (r *renderer) toCamera(v Vec3) Vec3 {
	x := v.X*r.cosY + v.Z*r.sinY
	z := -v.X*r.sinY + v.Z*r.cosY
	return Vec3{x, v.Y*r.cosX - z*r.sinX, v.Y*r.sinX + z*r.cosX}
}

func (r *renderer) project(v Vec3) (x, y, iz float64) {
	iz = 1 / (camDist - v.Z)
	return r.cx + v.X*r.scale*iz, r.cy - v.Y*r.scale*iz, iz
}

// Bounds is the outline of a model that turns around the vertical axis: its
// lowest and highest point and, in slices between them, its reach.
type Bounds struct {
	Low, High float64
	Reach     [24]float64
}

// Measure returns the bounds of meshes.
func Measure(meshes ...Mesh) Bounds {
	b := Bounds{Low: math.Inf(1), High: math.Inf(-1)}
	corners := func(fn func(v Vec3)) {
		for _, m := range meshes {
			for i := range m.Tris {
				t := &m.Tris[i]
				fn(t.A)
				fn(t.B)
				fn(t.C)
			}
		}
	}
	corners(func(v Vec3) { b.Low, b.High = min(b.Low, v.Y), max(b.High, v.Y) })
	if b.Low > b.High {
		return Bounds{Low: -0.5, High: 0.5}
	}
	k := float64(len(b.Reach)) / max(b.High-b.Low, 1e-9)
	corners(func(v Vec3) {
		i := min(int((v.Y-b.Low)*k), len(b.Reach)-1)
		b.Reach[i] = max(b.Reach[i], math.Hypot(v.X, v.Z), 1e-6) // a tip counts, too
	})
	return b
}

// Include makes room for a ball that circles the axis.
func (b Bounds) Include(reach, y, r float64) Bounds {
	n := Bounds{Low: min(b.Low, y-r), High: max(b.High, y+r)}
	h := float64(len(b.Reach))
	for i := range n.Reach {
		lo := n.Low + (n.High-n.Low)*float64(i)/h
		hi := n.Low + (n.High-n.Low)*float64(i+1)/h
		for j, v := range b.Reach {
			at := b.Low + (b.High-b.Low)*(float64(j)+0.5)/h
			if at >= lo-(b.High-b.Low)/h && at <= hi+(b.High-b.Low)/h {
				n.Reach[i] = max(n.Reach[i], v)
			}
		}
		if hi >= y-r && lo <= y+r {
			n.Reach[i] = max(n.Reach[i], reach+r)
		}
	}
	return n
}

// Toward returns bounds part of the way to o.
func (b Bounds) Toward(o Bounds, k float64) Bounds {
	b.Low += (o.Low - b.Low) * k
	b.High += (o.High - b.High) * k
	for i := range b.Reach {
		b.Reach[i] += (o.Reach[i] - b.Reach[i]) * k
	}
	return b
}

func (b *Bounds) radius() float64 {
	r := 1e-6
	for _, v := range b.Reach {
		r = max(r, v)
	}
	return r
}

// frame returns what a lens must take in at a tilt: half the width, the top
// and the bottom, for an eye at camDist and a picture at distance 1.
func (b *Bounds) frame(tilt float64) (half, top, bottom float64) {
	s, c := math.Sincos(tilt)
	half, top, bottom = 1e-6, -1e9, 1e9
	for i, r := range b.Reach {
		if r == 0 {
			continue
		}
		for _, y := range [2]float64{
			b.Low + (b.High-b.Low)*float64(i)/float64(len(b.Reach)),
			b.Low + (b.High-b.Low)*float64(i+1)/float64(len(b.Reach)),
		} {
			for a := range 16 {
				sn, cs := math.Sincos(2 * math.Pi * float64(a) / 16)
				x, z := r*sn, r*cs
				iz := 1 / max(camDist-(y*s+z*c), 0.3)
				half = max(half, x*iz)
				v := (y*c - z*s) * iz
				top, bottom = max(top, v), min(bottom, v)
			}
		}
	}
	return half, top, bottom
}

// spare holds renderers whose buffers can be used again.
var spare = sync.Pool{New: func() any { return new(renderer) }}

// sized returns a buffer of n values, b itself when it is large enough. What
// is in it is left over from the last picture.
func sized[T any](b []T, n int) []T {
	if cap(b) < n {
		return make([]T, n)
	}
	return b[:n]
}

// Take draws the shot. The background is transparent.
func (s Shot) Take() *image.NRGBA {
	out := s.Into
	if out == nil || out.Rect != image.Rect(0, 0, s.W, s.H) {
		out = image.NewNRGBA(image.Rect(0, 0, max(s.W, 0), max(s.H, 0)))
	}
	if s.W < 2 || s.H < 2 {
		return out
	}
	if s.Samples < 1 {
		s.Samples = 2
	}
	if s.Bounds == nil {
		b := Measure(s.Meshes...)
		s.Bounds = &b
	}
	r := spare.Get().(*renderer)
	defer func() {
		r.Shot, r.lights = Shot{}, r.lights[:0]
		r.lamps = r.lamps[:0]
		clear(r.tris) // they hold on to the meshes
		spare.Put(r)
	}()
	r.Shot, r.w, r.h = s, s.W*s.Samples, s.H*s.Samples
	r.cosY, r.sinY = math.Cos(s.RotY), math.Sin(s.RotY)
	r.cosX, r.sinX = math.Cos(s.Tilt), math.Sin(s.Tilt)
	half, top, bottom := s.Bounds.frame(s.Tilt)
	r.scale = 0.95 * min(float64(r.w)/2/half, float64(r.h)/(top-bottom))
	r.cx, r.cy = float64(r.w)/2, float64(r.h)/2+(top+bottom)/2*r.scale
	r.radius = s.Bounds.radius()

	r.setup()
	r.castShadow()
	r.draw()
	r.occlude()
	r.finish(out)
	return out
}

func (r *renderer) setup() {
	for _, l := range r.Lights {
		l.Pos = r.toCamera(l.Pos)
		r.lights = append(r.lights, l)
		x, y, iz := r.project(l.Pos)
		// A weak one shines, but not so far that it lights up the model.
		far := linear(l.Color).scale(float32(max(0, l.Power-0.3) / 0.7 * 0.16))
		r.lamps = append(r.lamps, lamp{x, y, iz, l.Radius * r.scale * iz, far})
	}
	total := 0
	r.textured = false
	for _, m := range r.Meshes {
		total += len(m.Tris)
		r.textured = r.textured || slices.ContainsFunc(m.Tris, func(t Tri) bool { return t.Tex != nil && !t.Tex.T.Solid })
	}
	r.tris = sized(r.tris, total)
	base := 0
	const step = 2048
	for _, m := range r.Meshes {
		parallel((len(m.Tris)+step-1)/step, func(k int) {
			for i := k * step; i < min((k+1)*step, len(m.Tris)); i++ {
				src := &m.Tris[i]
				t := ptri{a: r.toCamera(src.A), b: r.toCamera(src.B), c: r.toCamera(src.C), src: src}
				t.n = t.b.Sub(t.a).Cross(t.c.Sub(t.a)).Norm()
				if t.n == (Vec3{}) || max(t.a.Z, t.b.Z, t.c.Z) > camDist-0.2 {
					r.tris[base+i] = ptri{src: src} // inv 0: skipped everywhere
					continue
				}
				mid := t.a.Add(t.b).Add(t.c).Scale(1.0 / 3)
				if t.n.Dot(Vec3{0, 0, camDist}.Sub(mid)) < 0 {
					t.flip = true
					t.n = t.n.Scale(-1)
				}
				for j, v := range [3]Vec3{t.a, t.b, t.c} {
					t.sx[j], t.sy[j], t.iz[j] = r.project(v)
				}
				area := (t.sx[1]-t.sx[0])*(t.sy[2]-t.sy[0]) - (t.sy[1]-t.sy[0])*(t.sx[2]-t.sx[0])
				if math.Abs(area) > 1e-9 {
					t.inv = 1 / area
				}
				t.sun, t.fill, t.sky = daylight(t.n)
				r.tris[base+i] = t
			}
		})
		base += len(m.Tris)
	}
}

// fill rasterizes triangles into a depth buffer, and their numbers into id when
// it is not nil. get returns a triangle's corners as x, y and a depth that is
// larger when nearer.
func fill(n, w, h int, depth []float32, id []int32, get func(i int) (x, y, z [3]float64, ok bool), hole func(i int, wa, wb, wc float64) bool) {
	const bandH = 32
	bands := (h + bandH - 1) / bandH
	const parts = workers
	chunk := max((n+parts-1)/parts, 1)
	bins := make([][][]int32, parts)
	parallel(parts, func(p int) {
		mine := make([][]int32, bands)
		for i := p * chunk; i < min((p+1)*chunk, n); i++ {
			_, y, _, ok := get(i)
			if !ok {
				continue
			}
			lo, hi := min(y[0], y[1], y[2]), max(y[0], y[1], y[2])
			if hi < 0 || lo >= float64(h) {
				continue
			}
			for b := max(int(lo), 0) / bandH; b <= min(int(hi), h-1)/bandH; b++ {
				mine[b] = append(mine[b], int32(i))
			}
		}
		bins[p] = mine
	})
	parallel(bands, func(b int) {
		y0, y1 := b*bandH, min((b+1)*bandH, h)
		for p := range bins {
			for _, i := range bins[p][b] {
				x, y, z, _ := get(int(i))
				area := (x[1]-x[0])*(y[2]-y[0]) - (y[1]-y[0])*(x[2]-x[0])
				if math.Abs(area) < 1e-9 {
					continue
				}
				inv := 1 / area
				minX := max(0, int(math.Floor(min(x[0], x[1], x[2])-0.5)))
				maxX := min(w-1, int(math.Ceil(max(x[0], x[1], x[2]))))
				minY := max(y0, int(math.Floor(min(y[0], y[1], y[2])-0.5)))
				maxY := min(y1-1, int(math.Ceil(max(y[0], y[1], y[2]))))
				// Weights and depth change by a fixed step from pixel to pixel.
				dax, dbx := -(y[2]-y[1])*inv, -(y[0]-y[2])*inv
				dz := dax*(z[0]-z[2]) + dbx*(z[1]-z[2])
				ia, ib, ic := 1/dax, 1/dbx, 1/(-dax-dbx) // infinite ones are not used
				fx := float64(minX) + 0.5
				for py := minY; py <= maxY; py++ {
					fy := float64(py) + 0.5
					wa := ((x[1]-fx)*(y[2]-fy) - (y[1]-fy)*(x[2]-fx)) * inv
					wb := ((x[2]-fx)*(y[0]-fy) - (y[2]-fy)*(x[0]-fx)) * inv
					lo, hi := 0.0, float64(maxX-minX)
					lo, hi = narrow(lo, hi, wa, dax, ia)
					lo, hi = narrow(lo, hi, wb, dbx, ib)
					lo, hi = narrow(lo, hi, 1-wa-wb, -dax-dbx, ic)
					if lo > hi {
						continue
					}
					from, to := int(math.Ceil(lo)), int(math.Floor(hi))
					z0 := wa*z[0] + wb*z[1] + (1-wa-wb)*z[2]
					row := py*w + minX
					for k := from; k <= to; k++ {
						d := float32(z0 + dz*float64(k))
						if o := row + k; d > depth[o] {
							if hole != nil {
								if a, b := wa+dax*float64(k), wb+dbx*float64(k); hole(int(i), a, b, 1-a-b) {
									continue
								}
							}
							depth[o] = d
							if id != nil {
								id[o] = i
							}
						}
					}
				}
			}
		}
	})
}

// narrow cuts the steps lo to hi to those where a weight that starts at w
// and changes by d is not negative. inv is 1/d.
func narrow(lo, hi, w, d, inv float64) (float64, float64) {
	const slack = 1e-9
	switch {
	case d > 0:
		lo = max(lo, (-slack-w)*inv)
	case d < 0:
		hi = min(hi, (-slack-w)*inv)
	case w < -slack:
		return 1, 0
	}
	return lo, hi
}

// uv returns where on its texture a point of a triangle lies.
func (t *ptri) uv(wa, wb, wc float64) (u, v float64) {
	q := &t.src.Tex.UV
	return wa*q[0][0] + wb*q[1][0] + wc*q[2][0], wa*q[0][1] + wb*q[1][1] + wc*q[2][1]
}

// correct turns weights on screen into weights on the triangle in space.
func (t *ptri) correct(wa, wb, wc float64) (float64, float64, float64) {
	wa, wb, wc = wa*t.iz[0], wb*t.iz[1], wc*t.iz[2]
	s := 1 / (wa + wb + wc)
	return wa * s, wb * s, wc * s
}

func (t *Texture) at(u, v float64) (o int) {
	x := min(max(int(u*float64(t.W)), 0), t.W-1)
	y := min(max(int(v*float64(t.H)), 0), t.H-1)
	return y*t.W + x
}

func (r *renderer) draw() {
	r.depth = sized(r.depth, r.w*r.h)
	clear(r.depth)
	r.id = sized(r.id, r.w*r.h)
	for i := range r.id {
		r.id[i] = -1
	}
	hole := func(i int, wa, wb, wc float64) bool {
		t := &r.tris[i]
		if t.src.Tex == nil || t.src.Tex.T.Solid {
			return false
		}
		u, v := t.uv(t.correct(wa, wb, wc))
		return t.src.Tex.T.Pix[t.src.Tex.T.at(u, v)*4+3] < 128
	}
	if !r.textured {
		hole = nil
	}
	fill(len(r.tris), r.w, r.h, r.depth, r.id,
		func(i int) (x, y, z [3]float64, ok bool) {
			t := &r.tris[i]
			if t.inv == 0 || t.flip && !t.src.Mat.TwoSided {
				return x, y, z, false
			}
			return t.sx, t.sy, t.iz, true
		}, hole)
}

// castShadow draws the model as the key light sees it.
func (r *renderer) castShadow() {
	r.lu = Vec3{0, 0, 1}.Cross(keyLight).Norm()
	r.lv = keyLight.Cross(r.lu)
	r.reach = math.Hypot(r.radius, max(math.Abs(r.Bounds.Low), math.Abs(r.Bounds.High))) * 1.05
	r.shadowRes = min(max((r.w+r.h)/3, 192), 800)
	r.shadow = sized(r.shadow, r.shadowRes*r.shadowRes)
	for i := range r.shadow {
		r.shadow[i] = -1e9
	}
	hole := func(i int, wa, wb, wc float64) bool {
		t := &r.tris[i]
		if t.src.Tex == nil || t.src.Tex.T.Solid {
			return false
		}
		u, v := t.uv(wa, wb, wc)
		return t.src.Tex.T.Pix[t.src.Tex.T.at(u, v)*4+3] < 128
	}
	if !r.textured {
		hole = nil
	}
	fill(len(r.tris), r.shadowRes, r.shadowRes, r.shadow, nil,
		func(i int) (x, y, z [3]float64, ok bool) {
			t := &r.tris[i]
			if t.inv == 0 && t.n == (Vec3{}) || t.src.Mat.Emissive > 0.95 {
				return x, y, z, false
			}
			// A closed model needs only the faces that the light can see.
			if away := t.n.Dot(keyLight) < 0; !t.src.Mat.TwoSided && away != t.flip {
				return x, y, z, false
			}
			for j, v := range [3]Vec3{t.a, t.b, t.c} {
				x[j], y[j], z[j] = r.toLight(v)
			}
			return x, y, z, true
		}, hole)
}

func (r *renderer) toLight(v Vec3) (x, y, d float64) {
	mid := float64(r.shadowRes) / 2
	k := mid / r.reach
	return mid + v.Dot(r.lu)*k, mid - v.Dot(r.lv)*k, v.Dot(keyLight)
}

// lit returns how much of the key light reaches p, from 0 to 1, averaged over
// a spread of shadow pixels.
func (r *renderer) lit(p Vec3, bias, spread float64, rings int) float32 {
	x, y, d := r.toLight(p)
	d += bias
	near, res := float32(d), r.shadowRes
	var cols [5]int // rings is at most 2
	n := 2*rings + 1
	for i := range n {
		cols[i] = int(x + float64(i-rings)*spread)
	}
	open := n * n
	for j := range n {
		sy := int(y + float64(j-rings)*spread)
		if sy < 0 || sy >= res {
			continue
		}
		row := r.shadow[sy*res : (sy+1)*res]
		for _, sx := range cols[:n] {
			if uint(sx) < uint(len(row)) && row[sx] > near {
				open--
			}
		}
	}
	return float32(open) / float32(n*n)
}

// ring is a spiral of points on a disc, in 16 turns.
const ringSize = 10

var ring = func() (out [16][ringSize][2]float64) {
	for t := range out {
		for i := range ringSize {
			s, c := math.Sincos(float64(t)*math.Pi/8 + float64(i)*2.399963)
			r := math.Sqrt((float64(i) + 0.7) / ringSize)
			out[t][i] = [2]float64{c * r, s * r}
		}
	}
	return out
}()

// grid is a soft picture with one value for every step×step pixels.
type grid struct {
	step, w, h int
	v          []float32
}

func (g *grid) reset(w, h, step int) {
	g.step, g.w, g.h = step, (w+step-1)/step+1, (h+step-1)/step+1
	g.v = sized(g.v, g.w*g.h)
}

// at blends the four values around a pixel.
func (g *grid) at(x, y int) float32 {
	gx, gy := x/g.step, y/g.step
	fx, fy := float32(x%g.step)/float32(g.step), float32(y%g.step)/float32(g.step)
	o := gy*g.w + gx
	if fx == 0 && fy == 0 {
		return g.v[o]
	}
	top := g.v[o]*(1-fx) + g.v[o+1]*fx
	return top*(1-fy) + (g.v[o+g.w]*(1-fx)+g.v[o+g.w+1]*fx)*fy
}

// occlude darkens creases: places whose surroundings are nearer to the eye.
func (r *renderer) occlude() {
	s := r.Samples
	step := 1
	if r.W >= 200 {
		step = 2
	}
	r.rawAO.reset(r.W, r.H, step)
	r.ao.reset(r.W, r.H, step)
	const nothing = 2
	raw, w, h := r.rawAO.v, r.ao.w, r.ao.h
	reach := r.reach * 0.10
	parallel(h, func(y int) {
		for x := range w {
			cx, cy := min(x*step*s+s/2, r.w-1), min(y*step*s+s/2, r.h-1)
			o := cy*r.w + cx
			raw[y*w+x] = nothing
			if r.id[o] < 0 {
				continue
			}
			t := &r.tris[r.id[o]]
			iz := float64(r.depth[o])
			z := 1 / iz
			px := reach * r.scale * iz // the reach in samples
			k := 1 / (r.scale * iz)
			// Turn the ring of samples from pixel to pixel; the blur hides it.
			turn := &ring[(x*7+y*13)%16]
			sum := 0.0
			for i := range turn {
				dx, dy := turn[i][0]*px, turn[i][1]*px
				qx, qy := cx+int(dx), cy+int(dy)
				if qx < 0 || qy < 0 || qx >= r.w || qy >= r.h {
					continue
				}
				near := r.depth[qy*r.w+qx]
				if near == 0 {
					continue // nothing there
				}
				// The offset from here to the neighbour, in space.
				ox, oy, oz := dx*k, -dy*k, z-1/float64(near)
				up := ox*t.n.X + oy*t.n.Y + oz*t.n.Z
				d := ox*ox + oy*oy + oz*oz
				if up > 0.012*r.reach && d < 4*reach*reach {
					sum += up / math.Sqrt(d) * (1 - d/(4*reach*reach))
				}
			}
			raw[y*w+x] = float32(max(0, 1-1.7*sum/ringSize))
		}
	})
	// A smaller blur does on the coarser grid.
	from, to := -1, 2
	if step > 1 {
		to = 1
	}
	parallel(h, func(y int) {
		for x := range w {
			if raw[y*w+x] == nothing {
				r.ao.v[y*w+x] = 1
				continue
			}
			sum, n := float32(0), 0
			for qy := max(y+from, 0); qy <= min(y+to, h-1); qy++ {
				for qx := max(x+from, 0); qx <= min(x+to, w-1); qx++ {
					sum += min(raw[qy*w+qx], 1)
					n++
				}
			}
			r.ao.v[y*w+x] = sum / float32(n)
		}
	})
}

// sample is one point of the picture that the model covers: the triangle there
// and where on it the point lies.
type sample struct {
	t          *ptri
	wa, wb, wc float64
}

func (r *renderer) sample(x, y int, id int32) sample {
	t := &r.tris[id]
	fx, fy := float64(x)+0.5, float64(y)+0.5
	wa := ((t.sx[1]-fx)*(t.sy[2]-fy) - (t.sy[1]-fy)*(t.sx[2]-fx)) * t.inv
	wb := ((t.sx[2]-fx)*(t.sy[0]-fy) - (t.sy[2]-fy)*(t.sx[0]-fx)) * t.inv
	wa, wb, wc := t.correct(wa, wb, 1-wa-wb)
	return sample{t, wa, wb, wc}
}

// paint returns the colour of the surface itself, and how much it shines by
// itself.
func (r *renderer) paint(p sample) (albedo col, gloss, glow float64) {
	t := p.t
	mat := &t.src.Mat
	albedo, gloss, glow = linear(mat.Color), mat.Specular, mat.Emissive
	if tx := t.src.Tex; tx != nil {
		o := tx.T.at(t.uv(p.wa, p.wb, p.wc))
		albedo = linear(RGB{tx.T.Pix[o*4], tx.T.Pix[o*4+1], tx.T.Pix[o*4+2]})
		if tx.T.Gloss != nil {
			gloss = float64(tx.T.Gloss[o]) / 255
		}
	}
	if mat.Windows {
		q := t.src.A.Scale(p.wa).Add(t.src.B.Scale(p.wb)).Add(t.src.C.Scale(p.wc))
		albedo, glow = r.windows(t, q, albedo, glow)
	}
	return albedo, gloss, glow
}

// light is what reaches a place, whatever its colour.
type light struct {
	matte col     // spread evenly by the surface
	plain col     // sent back without taking on its colour
	key   float32 // of the key light
	shine float64 // cosine for its reflection
}

// daylight returns what the lights that shine everywhere send to a surface that
// looks towards n: how squarely the key light hits it, the fill light, and the
// light from the sky and the ground.
func daylight(n Vec3) (sun float32, fill, sky col) {
	return float32(max(0, n.Dot(keyLight))), fillColor.scale(float32(max(0, n.Dot(fillLight)))),
		groundColor.mix(skyColor, float32(n.Y*0.5+0.5))
}

// power returns x to the n.
func power(x float64, n int) float64 {
	out := 1.0
	for ; n > 0; n >>= 1 {
		if n&1 == 1 {
			out *= x
		}
		x *= x
	}
	return out
}

func (r *renderer) light(at sample, ao float32) light {
	t := at.t
	p := t.a.Scale(at.wa).Add(t.b.Scale(at.wb)).Add(t.c.Scale(at.wc))
	n := t.n
	if t.src.N != nil {
		v := t.src.N
		n = r.toCamera(v[0].Scale(at.wa).Add(v[1].Scale(at.wb)).Add(v[2].Scale(at.wc))).Norm()
		if t.flip {
			n = n.Scale(-1)
		}
	}
	eye := Vec3{0, 0, camDist}.Sub(p).Norm()
	key, fill, sky := t.sun, t.fill, t.sky
	if t.src.N != nil {
		key, fill, sky = daylight(n)
	}
	if key > 0 {
		// Off the surface by more than one step of the shadow map, or it would
		// throw stripes on itself.
		off := max(0.004, 2.4/float64(r.shadowRes)) * r.reach
		key *= r.lit(p.Add(t.n.Scale(off)), 2*off, 1.3, 1)
	}
	l := light{key: key}
	l.matte = keyColor.scale(key).add(fill).add(sky.scale(ao))
	if key > 0 {
		l.shine = max(0, n.Dot(keyLight.Add(eye).Norm()))
	}
	edge := float32(1 - max(0, n.Dot(eye)))
	l.plain = rimColor.scale(edge * edge * edge * edge * 0.45 * ao)
	for i := range r.lamps {
		b := &r.lamps[i]
		if b.reach == (col{}) {
			continue
		}
		d := r.lights[i].Pos.Sub(p)
		q := d.Dot(d)
		face := float32(max(0.12, n.Dot(d)/math.Sqrt(q+1e-9)))
		c := b.reach.scale(face / float32(q+0.03))
		l.matte = l.matte.add(c)
		l.plain = l.plain.add(c.scale(0.04))
	}
	return l
}

// on returns the light a surface sends to the eye.
func (l *light) on(albedo col, gloss, glow float64) col {
	c := albedo.mul(l.matte).add(l.plain)
	if gloss > 0 && l.key > 0 && l.shine > 0.6 { // below that nothing is left of it
		s := float32(power(l.shine, int(12.5+70*gloss))*gloss) * l.key
		// Shiny things mirror their own colour, plastic mirrors white.
		tint := col{1, 1, 1}.mix(albedo.scale(2), float32(max(0, gloss-0.6)*2))
		c = c.add(tint.scale(s * 1.3))
	}
	if glow > 0 {
		c = c.mix(albedo.scale(1.5), float32(glow))
	}
	return c
}

// windows puts rows of windows on the upright faces of a building. They fade to
// an even tone when they get too small to see.
func (r *renderer) windows(t *ptri, q Vec3, base col, glow float64) (col, float64) {
	e1, e2 := t.src.B.Sub(t.src.A), t.src.C.Sub(t.src.A)
	fn := e1.Cross(e2).Norm()
	if math.Abs(fn.Y) > 0.5 {
		return base, glow
	}
	const size = 0.052
	along := q.X
	if math.Abs(fn.X) > math.Abs(fn.Z) {
		along = q.Z
	}
	u, v := along/size, q.Y/size
	iu, iv := math.Floor(u), math.Floor(v)
	fu, fv := u-iu, v-iv
	visible := (r.scale / camDist * size / float64(r.Samples)) // pixels per window
	fade := float32(min(max((visible-2.5)/3, 0), 1))
	if fade == 0 {
		return base, glow
	}
	if fu < 0.24 || fu > 0.76 || fv < 0.25 || fv > 0.75 {
		return base, glow
	}
	h := uint32(int32(iu))*73856093 ^ uint32(int32(iv))*19349663 ^ t.src.Mat.Seed*83492791
	h ^= h >> 13
	h *= 0x5bd1e995
	h ^= h >> 15
	if h%100 < 22 {
		return base.mix(col{1.0, 0.72, 0.34}, 0.85*fade), max(glow, 0.8*float64(fade))
	}
	return base.scale(1 - 0.55*fade), glow
}

// finish shades every sample and averages them into pixels.
func (r *renderer) finish(out *image.NRGBA) {
	s := r.Samples
	floor := r.toCamera(Vec3{0, r.Bounds.Low, 0})
	floorN := r.toCamera(Vec3{0, 1, 0})
	if r.Ground {
		step := 1
		if r.W >= 200 {
			step = 8
		}
		r.floor.reset(r.W, r.H, step)
		parallel(r.floor.h, func(y int) {
			for x := range r.floor.w {
				r.floor.v[y*r.floor.w+x] = r.floorShadow((float64(x*step)+0.5)*float64(s), (float64(y*step)+0.5)*float64(s), floor, floorN)
			}
		})
	}
	parallel(r.H, func(y int) {
		var room [16]int
		near := room[:0] // lamps whose glow reaches this row
		for i := range r.lamps {
			if l := &r.lamps[i]; math.Abs((float64(y)+0.5)*float64(s)-l.y) <= 6*max(l.size, 1) {
				near = append(near, i)
			}
		}
		for x := range r.W {
			var sum col
			n := 0
			o := y*s*r.w + x*s
			first, same := r.id[o], true
			for j := 0; j < s && same; j++ {
				for _, id := range r.id[o+j*r.w : o+j*r.w+s] {
					same = same && id == first
				}
			}
			var ao float32
			if !same || first >= 0 {
				ao = r.ao.at(x, y)
			}
			last, lastC := int32(-2), col{}
			var lit light
			rows := s
			if same {
				if first < 0 {
					rows = 0
				} else if src := r.tris[first].src; src.Tex == nil && !src.Mat.Windows {
					at := r.sample(x*s+s/2, y*s+s/2, first)
					lit = r.light(at, ao)
					sum, n, rows = lit.on(r.paint(at)).scale(float32(s*s)), s*s, 0
				}
			}
			for j := range rows {
				for i := range s {
					sx, sy := x*s+i, y*s+j
					id := r.id[sy*r.w+sx]
					if id < 0 {
						continue
					}
					// Samples of one pixel on one triangle are lit alike; only a
					// pattern can still differ between them.
					if src := r.tris[id].src; id != last || src.Tex != nil || src.Mat.Windows {
						at := r.sample(sx, sy, id)
						if id != last {
							lit = r.light(at, ao)
						}
						last, lastC = id, lit.on(r.paint(at))
					}
					sum = sum.add(lastC)
					n++
				}
			}
			var c col
			alpha := float32(n) / float32(s*s)
			if n > 0 {
				c = sum.scale(1 / float32(n))
			}
			if r.Ground && n < s*s {
				if dark := r.floor.at(x, y); dark > 0 {
					// The model over its shadow.
					a := alpha + dark*(1-alpha)
					c = c.scale(alpha / a)
					alpha = a
				}
			}
			if len(near) > 0 {
				c, alpha = r.halo(x, y, near, c, alpha)
			}
			if alpha <= 0 {
				continue
			}
			o = out.PixOffset(x, y)
			out.Pix[o], out.Pix[o+1], out.Pix[o+2] = encode(c.r), encode(c.g), encode(c.b)
			out.Pix[o+3] = clampByte(float64(alpha) * 255)
		}
	})
}

// floorShadow is how dark the floor is behind a point on screen.
func (r *renderer) floorShadow(sx, sy float64, floor, n Vec3) float32 {
	eye := Vec3{0, 0, camDist}
	dir := Vec3{(sx - r.cx) / r.scale, -(sy - r.cy) / r.scale, -1}
	down := dir.Dot(n)
	if down > -1e-6 {
		return 0
	}
	p := eye.Add(dir.Scale(floor.Sub(eye).Dot(n) / down))
	d := p.Sub(floor).Len() / (r.radius * 1.7)
	if d >= 1 {
		return 0
	}
	return (1 - r.lit(p, 0, 7*float64(r.shadowRes)/1024, 2)) * 0.5 * float32(1-d*d)
}

// lamp is a light on screen: its place, nearness and size in samples, and what
// it sends to the model.
type lamp struct {
	x, y, iz, size float64
	reach          col
}

// halo adds the lights themselves: a bright ball in a soft glow, hidden where
// the model is in front of it.
func (r *renderer) halo(x, y int, lamps []int, c col, alpha float32) (col, float32) {
	s := r.Samples
	for _, i := range lamps {
		l, on := &r.lights[i], &r.lamps[i]
		size, iz := on.size, on.iz
		dx, dy := float64(x*s)+float64(s)/2-on.x, float64(y*s)+float64(s)/2-on.y
		if math.Abs(dx) > 6*max(size, 1) {
			continue
		}
		d := math.Sqrt(dx*dx+dy*dy) / max(size, 1)
		if d > 6 {
			continue
		}
		if o := min((y*s+s/2)*r.w+x*s+s/2, len(r.depth)-1); float64(r.depth[o]) > iz {
			continue
		}
		lc := linear(l.Color)
		glow := float32(l.Power) * float32(0.55*power(max(0, 1-d/6), 3))
		core := float32(min(max((1.1-d)*size/float64(s), 0), 1))
		a := min(max(glow, core), 1)
		shine := lc.scale(1.15).mix(col{1, 1, 1}, core*float32(0.25+0.5*l.Power)*float32(max(0, 1-d*0.8)))
		na := a + alpha*(1-a)
		if na > 0 {
			c = shine.scale(a / na).add(c.scale(alpha * (1 - a) / na))
		}
		alpha = na
	}
	return c, alpha
}

// HalfBlocks turns a picture into rows of text, two pixels per character.
// Pixels less than half covered are left to the terminal's background.
func HalfBlocks(im *image.NRGBA) []string {
	w, h := im.Rect.Dx(), im.Rect.Dy()
	type px struct {
		c  RGB
		on bool
	}
	at := func(x, y int) px {
		if y >= h {
			return px{}
		}
		o := y*im.Stride + x*4
		return px{RGB{im.Pix[o], im.Pix[o+1], im.Pix[o+2]}, im.Pix[o+3] >= 128}
	}
	lines := make([]string, 0, (h+1)/2)
	var b strings.Builder
	for y := 0; y < h; y += 2 {
		b.Reset()
		var fg, bg px
		for x := range w {
			top, bot := at(x, y), at(x, y+1)
			glyph := "▀"
			if !top.on {
				top, bot, glyph = bot, px{}, "▄"
			}
			if !top.on {
				if fg.on || bg.on {
					b.WriteString("\x1b[0m")
					fg, bg = px{}, px{}
				}
				b.WriteByte(' ')
				continue
			}
			if bg.on && !bot.on {
				b.WriteString("\x1b[0m")
				fg, bg = px{}, px{}
			}
			if fg != top {
				writeColor(&b, "38", top.c)
				fg = top
			}
			if bot.on && bg != bot {
				writeColor(&b, "48", bot.c)
				bg = bot
			}
			b.WriteString(glyph)
		}
		if fg.on || bg.on {
			b.WriteString("\x1b[0m")
		}
		lines = append(lines, b.String())
	}
	return lines
}

func writeColor(b *strings.Builder, ground string, c RGB) {
	b.WriteString("\x1b[" + ground + ";2;" + strconv.Itoa(int(c.R)) + ";" + strconv.Itoa(int(c.G)) + ";" + strconv.Itoa(int(c.B)) + "m")
}
