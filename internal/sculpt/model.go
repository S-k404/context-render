package sculpt

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"image"
	_ "image/jpeg" // pictures of the project
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"context-render/internal/scene3d"
)

// Live is what goes on in the project.
type Live struct{ Serving, Busy, Waiting, Agent bool }

func (l Live) is(state string) bool {
	switch state {
	case "serving":
		return l.Serving
	case "busy":
		return l.Busy
	case "waiting":
		return l.Waiting
	case "agent":
		return l.Agent
	case "quiet":
		return !l.Agent && !l.Serving
	}
	return true
}

const glowFor = 90 * time.Second // how long a part stays lit after a save

// Model is a model file, built for a project.
type Model struct {
	file *file
	dir  string

	sizes  map[string]float64 // of the folders that parts grow with
	counts map[string]int
	still  scene3d.Mesh
	pieces []*piece
	bounds scene3d.Bounds
	pics   map[string]*scene3d.Texture
	grain  map[scene3d.RGB]*scene3d.Texture
	tris   int
	err    error

	clocks map[string]*clock
	last   time.Time
	saved  map[string]time.Time // by watched folder
}

// clock runs while its state holds, and starts and stops softly.
type clock struct{ level, phase float64 }

// piece is the part of the model below one node that moves.
type piece struct {
	path []*node // the moving nodes above and including it
	pre  []frame // where each of them stands inside the one before
	src  []scene3d.Tri
	out  scene3d.Mesh
	room [][3]vec
	glow float64
	set  bool
}

// New reads a model file for the project in dir.
func New(text, dir string) (*Model, error) {
	f, err := parse(text)
	if err != nil {
		return nil, err
	}
	m := &Model{file: f, dir: dir, clocks: map[string]*clock{}, saved: map[string]time.Time{}}
	m.build()
	if m.err != nil {
		return nil, m.err
	}
	return m, nil
}

func (m *Model) Name() string  { return m.file.name }
func (m *Model) Tilt() float64 { return m.file.tilt }
func (m *Model) Stand() bool   { return m.file.stand }

// Sway is how far the model turns to each side, in radians, or 0 when it turns
// all the way round.
func (m *Model) Sway() float64 { return m.file.sway * math.Pi / 180 }

func (m *Model) Bounds() scene3d.Bounds { return m.bounds }

// under reports whether a file belongs to one of the folders or files.
func under(rel, folder string) bool {
	return folder == "" || folder == "." || rel == folder || strings.HasPrefix(rel, folder+"/")
}

// Files tells which files the project has. It reports whether that changed the
// model or lit a part.
func (m *Model) Files(files []scene3d.File, now time.Time) bool {
	sizes, counts := map[string]float64{}, map[string]int{}
	saved := map[string]time.Time{}
	var walk func(n *node)
	walk = func(n *node) {
		for _, w := range n.watch {
			saved[w] = time.Time{}
		}
		if n.grow != "" {
			sizes[n.grow] = 0
		}
		if n.count != "" {
			counts[n.count] = 0
		}
		for _, k := range n.kids {
			walk(k)
		}
	}
	walk(m.file.root)
	for _, f := range files {
		for w, at := range saved {
			if f.Mod.After(at) && under(f.Rel, w) && f.Mod.Before(now.Add(time.Minute)) {
				saved[w] = f.Mod
			}
		}
		for g := range sizes {
			if under(f.Rel, g) {
				sizes[g] += float64(min(f.Size, 64<<10)) + 2048
			}
		}
		for c := range counts {
			if under(f.Rel, c) {
				counts[c]++
			}
		}
	}
	changed := false
	for w, at := range saved {
		changed = changed || !at.Equal(m.saved[w]) && now.Sub(at) < glowFor
	}
	m.saved = saved
	// Parts keep their size until a folder grew or shrank a good bit.
	old := m.sizes
	differs := len(old) != len(sizes) || !equal(counts, m.counts)
	for g, s := range sizes {
		if o := old[g]; math.Abs(s-o) > 0.04*max(o, 1) {
			differs = true
		}
	}
	if differs {
		m.sizes, m.counts = sizes, counts
		m.build()
		changed = true
	}
	return changed
}

func equal(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// growth is how tall a part stands: 1 for the average folder that parts grow
// with.
func (m *Model) growth(folder string) float64 {
	sum := 0.0
	for _, s := range m.sizes {
		sum += math.Sqrt(s)
	}
	if sum == 0 {
		return 1
	}
	return min(max(math.Sqrt(m.sizes[folder])/(sum/float64(len(m.sizes))), 0.3), 1.8)
}

func (m *Model) build() {
	m.pieces, m.still, m.tris, m.err = nil, scene3d.Mesh{}, 0, nil
	if m.pics == nil {
		m.pics, m.grain = map[string]*scene3d.Texture{}, map[scene3d.RGB]*scene3d.Texture{}
	}
	m.add(m.file.root, origin, nil)
	if m.err != nil {
		return
	}
	// Bring it to the size that everything else on stage has.
	poses := []scene3d.Mesh{m.still}
	for i := range 24 {
		for _, p := range m.pieces {
			poses = append(poses, scene3d.Mesh{Tris: slices.Clone(m.pose(p, func(string) (float64, float64) { return float64(i) * 0.37, 1 }, origin))})
		}
	}
	all := scene3d.Mesh{}
	for _, p := range poses {
		all.Tris = append(all.Tris, p.Tris...)
	}
	if len(all.Tris) == 0 {
		m.err = fmt.Errorf("the model is empty")
		return
	}
	fit := all.Fit(0.95)
	base := fit(vec{})
	to := frame{X: fit(vec{X: 1}).Sub(base), Y: fit(vec{Y: 1}).Sub(base), Z: fit(vec{Z: 1}).Sub(base), T: base}
	for i := range m.still.Tris {
		t := &m.still.Tris[i]
		t.A, t.B, t.C = to.at(t.A), to.at(t.B), to.at(t.C) // turned nowhere: normals stay
	}
	for _, p := range m.pieces {
		p.pre[0] = to.with(p.pre[0])
		p.set = false
	}
	all.Transform(fit)
	m.bounds = scene3d.Measure(all)
}

// add builds n below up. above is the moving piece that it belongs to.
func (m *Model) add(n *node, up frame, above *piece) {
	if m.err != nil {
		return
	}
	times := n.repeat
	if n.count != "" {
		times = min(max(m.counts[n.count], 1), n.repeat)
	}
	for i := range times {
		for k := range n.round {
			at := up
			if n.round > 1 {
				at = at.with(turned(vec{Y: 360 * float64(k) / float64(n.round)}))
			}
			at = at.with(moved(n.step.Scale(float64(i)))).with(n.place)
			if n.grow != "" {
				at = at.with(scaled(1, m.growth(n.grow), 1))
			}
			own := above
			if n.moves() {
				own = &piece{}
				if above != nil {
					own.path, own.pre = slices.Clone(above.path), slices.Clone(above.pre)
				}
				own.path, own.pre = append(own.path, n), append(own.pre, at)
				at = origin
				m.pieces = append(m.pieces, own)
			}
			if n.kind == "group" {
				for _, kid := range n.kids {
					m.add(kid, at, own)
				}
			} else {
				var s solid
				s.put(at, func(s *solid) { m.draw(n, s) })
				if m.tris += len(s.tris); m.tris > maxTris {
					m.err = fmt.Errorf("line %d: the model has more than %d triangles", n.line, maxTris)
					return
				}
				if own != nil {
					own.src = append(own.src, s.tris...)
				} else {
					m.still.Tris = append(m.still.Tris, s.tris...)
				}
			}
			if m.err != nil {
				return
			}
		}
	}
}

func (m *Model) draw(n *node, s *solid) {
	v := n.nums
	switch n.kind {
	case "box":
		s.box(v[3], v[4], v[5], n.bevel, n.mat, n.top)
	case "cyl":
		top := v[3]
		if n.r2 != 0 {
			top = max(n.r2, 0)
		}
		s.cylinder(v[3], top, v[4], n.bevel, n.sides, n.mat)
	case "ball":
		r := vec{X: v[3], Y: v[3], Z: v[3]}
		if len(n.pts) == 1 && len(n.pts[0]) == 3 {
			r = vec{X: max(n.pts[0][0], 1e-3), Y: max(n.pts[0][1], 1e-3), Z: max(n.pts[0][2], 1e-3)}
		}
		s.ball(r, min(n.sides, 32), n.mat)
	case "ring":
		s.ring(v[3], v[4], n.sides, n.mat)
	case "lathe":
		s.lathe(pairs(n.pts), n.sides, n.mat)
	case "slab":
		s.slab(pairs(n.pts), v[3], n.mat, n.top)
	case "tube":
		pts := make([]vec, len(n.pts))
		for i, p := range n.pts {
			pts[i] = vec{X: p[0], Y: p[1], Z: p[2]}
		}
		s.tube(v[0], pts, n.r2 == 1, n.mat)
	case "text":
		s.letters(n.word[:min(len(n.word), 40)], v[3], v[4], n.mat)
	case "pic":
		t, err := m.picture(n.word)
		if err != nil {
			m.err = fmt.Errorf("line %d: %w", n.line, err)
			return
		}
		w, h := v[3]/2, v[4]
		s.picture([4]vec{{X: -w, Y: h}, {X: w, Y: h}, {X: w}, {X: -w}}, vec{Z: 1}, t, n.mat)
	case "voxels":
		s.voxels(n.rows, v[3], func(ch byte, x, y, z, side int) (scene3d.Material, *scene3d.Texture, bool) {
			name, ok := m.file.keys[ch]
			if !ok {
				m.err = fmt.Errorf("line %d: no key for %q", n.line, ch)
				return scene3d.Material{}, nil, false
			}
			l, err := m.file.look(name, nil)
			if err == nil && side == 0 && l.top != "" {
				l, err = m.file.look(l.top, nil)
			}
			if err != nil {
				m.err = fmt.Errorf("line %d: %w", n.line, err)
				return scene3d.Material{}, nil, false
			}
			if l.pixel {
				return l.mat, m.grainy(l.mat.Color), true
			}
			return l.mat, nil, true
		})
	}
}

func pairs(pts [][]float64) [][2]float64 {
	out := make([][2]float64, len(pts))
	for i, p := range pts {
		out[i] = [2]float64{p[0], p[1]}
	}
	return out
}

// grainy is a small pixelated texture around a colour.
func (m *Model) grainy(c scene3d.RGB) *scene3d.Texture {
	if t := m.grain[c]; t != nil {
		return t
	}
	const n = 8
	t := &scene3d.Texture{W: n, H: n, Pix: make([]uint8, n*n*4), Solid: true}
	h := fnv.New32a()
	h.Write([]byte{c.R, c.G, c.B})
	seed := h.Sum32()
	for i := range n * n {
		seed ^= seed << 13
		seed ^= seed >> 17
		seed ^= seed << 5
		k := 0.80 + 0.32*float64(seed%5)/4
		for j, v := range [3]uint8{c.R, c.G, c.B} {
			t.Pix[i*4+j] = uint8(min(float64(v)*k, 255))
		}
		t.Pix[i*4+3] = 255
	}
	m.grain[c] = t
	return t
}

// picture reads one of the project's own pictures.
func (m *Model) picture(rel string) (*scene3d.Texture, error) {
	if t := m.pics[rel]; t != nil {
		return t, nil
	}
	root, err := os.OpenRoot(m.dir) // nothing outside the project, also not through a link
	if err != nil {
		return nil, fmt.Errorf("cannot open the project")
	}
	defer root.Close()
	ext := strings.ToLower(filepath.Ext(rel))
	if ext != ".png" && ext != ".jpg" && ext != ".jpeg" {
		return nil, fmt.Errorf("%q is not a png or jpg", rel)
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, fmt.Errorf("cannot open the picture %q", rel)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("cannot read the picture %q", rel)
	}
	if c, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil || c.Width*c.Height > 40_000_000 || c.Width < 1 || c.Height < 1 {
		return nil, fmt.Errorf("cannot use the picture %q", rel)
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("cannot use the picture %q", rel)
	}
	b := im.Bounds()
	k := max(float64(max(b.Dx(), b.Dy()))/420, 1)
	w, h := max(int(float64(b.Dx())/k), 1), max(int(float64(b.Dy())/k), 1)
	t := &scene3d.Texture{W: w, H: h, Pix: make([]uint8, w*h*4), Solid: true}
	for y := range h {
		for x := range w {
			var sum [4]uint32
			x0, x1 := b.Min.X+x*b.Dx()/w, b.Min.X+max((x+1)*b.Dx()/w, x*b.Dx()/w+1)
			y0, y1 := b.Min.Y+y*b.Dy()/h, b.Min.Y+max((y+1)*b.Dy()/h, y*b.Dy()/h+1)
			n := uint32(0)
			for sy := y0; sy < y1; sy += max((y1-y0)/4, 1) {
				for sx := x0; sx < x1; sx += max((x1-x0)/4, 1) {
					r, g, bl, a := im.At(sx, sy).RGBA()
					sum[0], sum[1], sum[2], sum[3], n = sum[0]+r>>8, sum[1]+g>>8, sum[2]+bl>>8, sum[3]+a>>8, n+1
				}
			}
			o := (y*w + x) * 4
			if a := sum[3] / n; a > 0 {
				for i := range 3 {
					t.Pix[o+i] = uint8(min(sum[i]*255/max(sum[3], 1), 255))
				}
				t.Pix[o+3] = uint8(a)
			}
			t.Solid = t.Solid && t.Pix[o+3] >= 128
		}
	}
	m.pics[rel] = t
	return t, nil
}

// pose places a piece. at gives, for a state, how long it has lasted and how
// much of it there is.
func (m *Model) pose(p *piece, at func(state string) (phase, level float64), f frame) []scene3d.Tri {
	for i, n := range p.path {
		f = f.with(p.pre[i])
		t, _ := at(n.on)
		if s := n.bob; s.speed != 0 {
			var d [3]float64
			d[s.axis] = s.by * math.Sin(t*s.speed*2*math.Pi)
			f = f.with(moved(vec{X: d[0], Y: d[1], Z: d[2]}))
		}
		var deg [3]float64
		if s := n.spin; s.speed != 0 {
			deg[s.axis] += math.Mod(t*s.speed, 1) * 360
		}
		if s := n.swing; s.speed != 0 {
			deg[s.axis] += s.by * math.Sin(t*s.speed*2*math.Pi)
		}
		if deg != [3]float64{} {
			f = f.with(turned(vec{X: deg[0], Y: deg[1], Z: deg[2]}))
		}
		if n.show != "" {
			_, level := at("=" + n.show)
			if level < 0.02 {
				return nil
			}
			f = f.with(scaled(level, level, level))
		}
	}
	if len(p.out.Tris) != len(p.src) {
		p.out.Tris, p.room = make([]scene3d.Tri, len(p.src)), make([][3]vec, len(p.src))
	}
	for i := range p.src {
		p.out.Tris[i] = place(p.src[i], f, &p.room[i])
	}
	return p.out.Tris
}

func (p *piece) fixed() bool {
	return !slices.ContainsFunc(p.path, func(n *node) bool {
		return n.spin.speed != 0 || n.bob.speed != 0 || n.swing.speed != 0 || n.show != ""
	})
}

// Meshes returns the model as it is now. They are good until the next call.
func (m *Model) Meshes(now time.Time, live Live) []scene3d.Mesh {
	dt := 0.0
	if !m.last.IsZero() {
		dt = min(max(now.Sub(m.last).Seconds(), 0), 0.25)
	}
	first := m.last.IsZero()
	m.last = now
	at := func(state string) (float64, float64) {
		c := m.clocks[state]
		if c == nil {
			c = &clock{}
			if live.is(strings.TrimPrefix(state, "=")) {
				c.level = 1
			}
			m.clocks[state] = c
		}
		return c.phase, c.level
	}
	for state, c := range m.clocks {
		goal := 0.0
		if live.is(strings.TrimPrefix(state, "=")) {
			goal = 1
		}
		c.level += (goal - c.level) * (1 - math.Exp(-4*dt))
		if math.Abs(goal-c.level) < 0.002 || first {
			c.level = goal
		}
		c.phase = math.Mod(c.phase+dt*c.level, 3600)
	}
	out := []scene3d.Mesh{m.still}
	secs := float64(now.UnixMilli()%600_000) / 1000
	for _, p := range m.pieces {
		if len(p.src) == 0 {
			continue
		}
		glow := 0.0
		for _, n := range p.path {
			for _, w := range n.watch {
				if age := now.Sub(m.saved[w]); age < glowFor && age > -time.Minute {
					f := 1 - max(0, float64(age)/float64(glowFor))
					glow = max(glow, f*f*(0.8+0.2*math.Sin(secs*5)))
				}
			}
		}
		if !p.set || !p.fixed() || glow != p.glow {
			if m.pose(p, at, origin) == nil {
				continue
			}
			if glow > 0 {
				for i := range p.out.Tris {
					c := &p.out.Tris[i].Mat
					c.Color = mix(c.Color, scene3d.RGB{R: 255, G: 226, B: 150}, 0.28*glow)
					c.Emissive = max(c.Emissive, 0.5*glow)
				}
			}
			p.set, p.glow = true, glow
		}
		out = append(out, p.out)
	}
	return out
}

func mix(a, b scene3d.RGB, t float64) scene3d.RGB {
	f := func(x, y uint8) uint8 { return uint8(float64(x)*(1-t) + float64(y)*t + 0.5) }
	return scene3d.RGB{R: f(a.R, b.R), G: f(a.G, b.G), B: f(a.B, b.B)}
}

// Glowing reports whether a part is lit by a save, or fades in or out.
func (m *Model) Glowing(now time.Time, live Live) bool {
	for _, at := range m.saved {
		if now.Sub(at) < glowFor {
			return true
		}
	}
	return m.Changing(live)
}

// Changing reports whether parts come, go, start or stop.
func (m *Model) Changing(live Live) bool {
	for state, c := range m.clocks {
		goal := 0.0
		if live.is(strings.TrimPrefix(state, "=")) {
			goal = 1
		}
		if math.Abs(goal-c.level) > 0.02 {
			return true
		}
	}
	return false
}
