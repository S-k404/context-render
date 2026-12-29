package scene3d

import (
	"hash/fnv"
	"math"
	"path"
	"slices"
	"strings"
	"time"
)

// File is one file of a project, as the city needs it.
type File struct {
	Rel  string // path inside the project, with slashes
	Size int64
	Mod  time.Time
}

const (
	cityBlocks = 340 // buildings at most; the rest share one per folder
	cityHubs   = 90  // platforms at most
	settle     = 700 * time.Millisecond
	glowFor    = 90 * time.Second // how long a changed file stays lit
)

// Colours of the kinds of files, near the ones GitHub uses.
var fileColors = map[string]RGB{
	".go": {0, 173, 216}, ".rs": {222, 122, 72}, ".py": {72, 132, 196}, ".ts": {49, 120, 198}, ".tsx": {72, 156, 232},
	".js": {240, 219, 79}, ".mjs": {240, 219, 79}, ".cjs": {240, 219, 79}, ".jsx": {240, 200, 60}, ".swift": {240, 81, 56},
	".java": {190, 120, 40}, ".kt": {169, 123, 255}, ".c": {120, 130, 150}, ".h": {140, 150, 170}, ".cpp": {243, 75, 125},
	".cs": {60, 150, 60}, ".rb": {190, 40, 45}, ".php": {120, 124, 180}, ".lua": {60, 60, 170}, ".sh": {137, 224, 81},
	".zig": {236, 145, 92}, ".ino": {0, 150, 157}, ".vue": {65, 184, 131}, ".svelte": {255, 90, 40}, ".html": {227, 96, 58},
	".css": {130, 90, 200}, ".scss": {198, 83, 140}, ".sql": {226, 140, 20}, ".proto": {110, 160, 170},
	".md": {120, 160, 220}, ".txt": {150, 156, 170}, ".pdf": {214, 72, 66}, ".json": {200, 180, 90}, ".yml": {203, 90, 100},
	".yaml": {203, 90, 100}, ".toml": {170, 100, 70}, ".xml": {110, 150, 110}, ".lock": {110, 112, 120},
	".png": {186, 104, 200}, ".jpg": {186, 104, 200}, ".jpeg": {186, 104, 200}, ".webp": {186, 104, 200}, ".gif": {186, 104, 200},
	".svg": {255, 177, 59}, ".mp3": {80, 200, 160}, ".wav": {80, 200, 160}, ".flac": {80, 200, 160}, ".m4a": {80, 200, 160},
	".mp4": {200, 90, 160}, ".mov": {200, 90, 160}, ".jar": {180, 110, 60}, ".zip": {150, 130, 100},
	".stl": {240, 140, 70}, ".3mf": {240, 140, 70}, ".step": {240, 140, 70}, ".kicad_pcb": {60, 160, 90}, ".kicad_sch": {60, 160, 90},
}

func fileColor(rel string) RGB {
	if c, ok := fileColors[strings.ToLower(path.Ext(rel))]; ok {
		return c
	}
	return RGB{138, 146, 164}
}

// spot is a place in the city: a building or a platform.
type spot struct{ x, z, w, d, y, h float64 }

func (s spot) toward(t spot, k float64) spot {
	m := func(a, b float64) float64 { return a + (b-a)*k }
	return spot{m(s.x, t.x), m(s.z, t.z), m(s.w, t.w), m(s.d, t.d), m(s.y, t.y), m(s.h, t.h)}
}

type building struct {
	from, to spot
	color    RGB
	seed     uint32
	mod      time.Time
	many     bool // stands for several files
	gone     bool
}

// City is a project as a small town: folders are platforms, files are
// buildings, taller for larger files. It moves smoothly when files change.
type City struct {
	blocks  map[string]*building
	hubs    map[string]*building
	moved   time.Time // when the last change of layout began
	started bool
}

func NewCity() *City {
	return &City{blocks: map[string]*building{}, hubs: map[string]*building{}}
}

type folder struct {
	rel   string
	dirs  map[string]*folder
	files []File
	rest  File // files that share one building
	extra int
	leafs int
}

func (f *folder) sub(name string) *folder {
	if f.dirs == nil {
		f.dirs = map[string]*folder{}
	}
	d := f.dirs[name]
	if d == nil {
		d = &folder{rel: path.Join(f.rel, name)}
		f.dirs[name] = d
	}
	return d
}

func (f *folder) each(fn func(*folder)) {
	fn(f)
	for _, d := range f.dirs {
		d.each(fn)
	}
}

// plan sorts files into folders, no deeper and no more than fit in the city.
func plan(files []File) *folder {
	var root *folder
	for depth := 5; ; depth-- {
		root = &folder{}
		n := 0
		for _, f := range files {
			at := root
			parts := strings.Split(f.Rel, "/")
			for i, p := range parts[:len(parts)-1] {
				if i >= depth {
					break
				}
				at = at.sub(p)
			}
			at.files = append(at.files, f)
		}
		root.each(func(*folder) { n++ })
		if n <= cityHubs || depth == 1 {
			break
		}
	}
	// The same number of files per folder may stand alone everywhere, the
	// largest number that still fits.
	fits := func(k int) bool {
		n := 0
		root.each(func(f *folder) {
			n += min(len(f.files), k)
			if len(f.files) > k {
				n++
			}
		})
		return n <= cityBlocks
	}
	k := 1
	for k < cityBlocks && fits(k+1) {
		k++
	}
	root.each(func(f *folder) {
		if len(f.files) > k {
			// Keep the newest and the largest.
			slices.SortFunc(f.files, func(a, b File) int {
				if c := b.Mod.Compare(a.Mod); c != 0 {
					return c
				}
				return strings.Compare(a.Rel, b.Rel)
			})
			lately := f.files[:k/2]
			others := f.files[k/2:]
			slices.SortFunc(others, func(a, b File) int {
				if a.Size != b.Size {
					return int(max(-1, min(1, b.Size-a.Size)))
				}
				return strings.Compare(a.Rel, b.Rel)
			})
			for _, x := range others[k-k/2:] {
				f.rest.Size += x.Size
				f.extra++
				if x.Mod.After(f.rest.Mod) {
					f.rest.Mod = x.Mod
				}
			}
			f.files = append(slices.Clone(lately), others[:k-k/2]...)
		}
		slices.SortFunc(f.files, func(a, b File) int { return strings.Compare(a.Rel, b.Rel) })
	})
	var count func(f *folder) int
	count = func(f *folder) int {
		f.leafs = len(f.files)
		if f.extra > 0 {
			f.leafs++
		}
		for _, d := range f.dirs {
			f.leafs += count(d)
		}
		return f.leafs
	}
	count(root)
	return root
}

func rise(size int64) float64 {
	return 0.035 + 0.058*math.Log2(float64(max(size, 0))/400+1)
}

// Update takes the project's current files. It reports whether anything moved.
func (c *City) Update(files []File, now time.Time) bool {
	root := plan(files)
	blocks, hubs := map[string]spot{}, map[string]spot{}
	info := map[string]File{}
	many := map[string]bool{}
	var lay func(f *folder, at spot, depth int)
	lay = func(f *folder, at spot, depth int) {
		const thick = 0.035
		at.h = thick
		hubs[f.rel] = at
		pad := min(at.w, at.d) * 0.045
		in := spot{x: at.x, z: at.z, w: at.w - 2*pad, d: at.d - 2*pad, y: at.y + thick}
		type item struct {
			key    string
			weight float64
			dir    *folder
		}
		var items []item
		for name, d := range f.dirs {
			if d.leafs > 0 {
				items = append(items, item{name, float64(d.leafs) + 0.6, d})
			}
		}
		for _, x := range f.files {
			items = append(items, item{x.Rel, 1, nil})
			info[x.Rel] = x
		}
		if f.extra > 0 {
			key := path.Join(f.rel, "…")
			items = append(items, item{key, 1.6, nil})
			info[key], many[key] = f.rest, true
		}
		slices.SortFunc(items, func(a, b item) int {
			if a.weight != b.weight {
				return int(max(-1, min(1, (b.weight-a.weight)*1e6)))
			}
			return strings.Compare(a.key, b.key)
		})
		weights := make([]float64, len(items))
		for i := range items {
			weights[i] = items[i].weight
		}
		for i, s := range squarify(weights, in) {
			if it := items[i]; it.dir != nil {
				gap := min(s.w, s.d) * 0.05
				s.w, s.d = s.w-gap, s.d-gap
				lay(it.dir, s, depth+1)
			} else {
				side := min(s.w, s.d)
				s.w, s.d = min(s.w, side*1.5)*0.74, min(s.d, side*1.5)*0.74
				s.w, s.d = min(s.w, 0.2), min(s.d, 0.2)
				s.h = rise(info[it.key].Size)
				blocks[it.key] = s
			}
		}
	}
	lay(root, spot{w: 1.7, d: 1.7}, 0)

	changed := false
	k := c.progress(now)
	apply := func(old map[string]*building, next map[string]spot, fill func(key string, b *building)) {
		for key, b := range old {
			if _, ok := next[key]; ok || b.gone && k < 1 {
				continue
			}
			if b.gone {
				delete(old, key)
				continue
			}
			// It sinks into the ground before it disappears.
			b.from = b.from.toward(b.to, k)
			b.to, b.gone = b.from, true
			b.to.h = 0
			changed = true
		}
		for key, s := range next {
			b := old[key]
			if b == nil {
				b = &building{from: s, to: s}
				b.from.h = 0
				if !c.started {
					b.from.y = 0
				}
				old[key] = b
				changed = true
			} else if b.to != s {
				b.from, b.to, b.gone = b.from.toward(b.to, k), s, false
				changed = true
			} else {
				b.from = b.from.toward(b.to, k)
			}
			fill(key, b)
		}
	}
	apply(c.blocks, blocks, func(key string, b *building) {
		h := fnv.New32a()
		h.Write([]byte(key))
		b.seed, b.many = h.Sum32(), many[key]
		if b.color = fileColor(key); b.many {
			b.color = RGB{104, 110, 126}
		}
		b.mod = info[key].Mod
	})
	apply(c.hubs, hubs, func(key string, b *building) {
		b.color = lerpRGB(RGB{46, 52, 68}, RGB{88, 98, 124}, min(float64(strings.Count(key, "/"))+1, 5)/5)
		if key == "" {
			b.color = RGB{38, 43, 56}
		}
	})
	if changed || k < 1 {
		c.moved = now // everything was rebased on its present place
	}
	c.started = true
	return changed
}

// progress is how far the last move has come, eased, from 0 to 1.
func (c *City) progress(now time.Time) float64 {
	t := float64(now.Sub(c.moved)) / float64(settle)
	if t >= 1 || c.moved.IsZero() {
		return 1
	}
	t = max(t, 0)
	return t * t * (3 - 2*t)
}

// Moving reports whether the city still changes by itself.
func (c *City) Moving(now time.Time) bool { return c.progress(now) < 1 }

// Glowing reports whether a file changed lately enough to be lit.
func (c *City) Glowing(now time.Time) bool {
	for _, b := range c.blocks {
		if now.Sub(b.mod) < glowFor {
			return true
		}
	}
	return false
}

const cityBase = -0.3 // height of the ground

// Bounds is the space the city takes up once it has settled.
func (c *City) Bounds() Bounds {
	b := Bounds{Low: cityBase, High: cityBase + 0.12}
	for _, h := range c.blocks {
		b.High = max(b.High, cityBase+h.to.y+h.to.h)
	}
	reach := func(low, high, r float64) {
		n := float64(len(b.Reach)) / (b.High - b.Low)
		for i := max(int((low-b.Low)*n), 0); i <= min(int((high-b.Low)*n-1e-9), len(b.Reach)-1); i++ {
			b.Reach[i] = max(b.Reach[i], r)
		}
	}
	for _, s := range c.hubs {
		reach(cityBase+s.to.y, cityBase+s.to.y+s.to.h, math.Hypot(math.Abs(s.to.x)+s.to.w/2, math.Abs(s.to.z)+s.to.d/2))
	}
	for _, s := range c.blocks {
		reach(cityBase+s.to.y, cityBase+s.to.y+s.to.h, math.Hypot(math.Abs(s.to.x)+s.to.w/2, math.Abs(s.to.z)+s.to.d/2))
	}
	return b
}

// Mesh builds the city at a moment. serving lights up the edge of the ground.
func (c *City) Mesh(now time.Time, serving bool) Mesh {
	k := c.progress(now)
	m := Mesh{Tris: make([]Tri, 0, (len(c.blocks)+len(c.hubs))*10)}
	secs := float64(now.UnixMilli()%600_000) / 1000
	block := func(s spot, top, wall Material) {
		if s.h < 1e-3 || s.w < 1e-3 || s.d < 1e-3 {
			return
		}
		m.addTower(Vec3{s.x, cityBase + s.y, s.z}, s.w, s.h, s.d, top, wall)
	}
	for key, b := range c.hubs {
		s := b.from.toward(b.to, k)
		top := Material{Color: b.color, Specular: 0.35}
		wall := Material{Color: lerpRGB(b.color, RGB{0, 0, 0}, 0.25), Specular: 0.2}
		if key == "" && serving {
			pulse := 0.75 + 0.25*math.Sin(secs*2.2)
			wall = Material{Color: RGB{64, 240, 170}, Emissive: pulse}
		}
		block(s, top, wall)
	}
	for _, b := range c.blocks {
		s := b.from.toward(b.to, k)
		wall := Material{Color: b.color, Specular: 0.3, Windows: s.h > 0.12 && !b.many, Seed: b.seed}
		top := Material{Color: lerpRGB(b.color, RGB{255, 255, 255}, 0.18), Specular: 0.45}
		if age := now.Sub(b.mod); age < glowFor && age > -time.Minute {
			fresh := 1 - max(0, float64(age)/float64(glowFor))
			fresh *= fresh
			beat := 0.85 + 0.15*math.Sin(secs*5)
			lit := lerpRGB(b.color, RGB{255, 244, 214}, 0.6*fresh)
			wall.Color, wall.Emissive = lit, fresh*beat*0.9
			top.Color, top.Emissive = lit, fresh*beat
			s.h *= 1 + 0.12*fresh*beat
			// A thin beam shows where it is, also behind taller buildings.
			if tall := 0.42*fresh - s.h*0.2; tall > 0.05 {
				beam := Material{Color: RGB{255, 226, 150}, Emissive: 1}
				m.addTower(Vec3{s.x, cityBase + s.y + s.h, s.z}, 0.011, tall, 0.011, beam, beam)
			}
		}
		block(s, top, wall)
	}
	return m
}

// addTower adds a box that stands on a point, without its underside.
func (m *Mesh) addTower(at Vec3, w, h, d float64, top, wall Material) {
	x, z := w/2, d/2
	p := func(sx, y, sz float64) Vec3 { return Vec3{at.X + sx*x, at.Y + y, at.Z + sz*z} }
	m.AddQuad(p(-1, h, -1), p(-1, h, 1), p(1, h, 1), p(1, h, -1), top)
	m.AddQuad(p(-1, 0, 1), p(1, 0, 1), p(1, h, 1), p(-1, h, 1), wall)
	m.AddQuad(p(1, 0, -1), p(-1, 0, -1), p(-1, h, -1), p(1, h, -1), wall)
	m.AddQuad(p(1, 0, 1), p(1, 0, -1), p(1, h, -1), p(1, h, 1), wall)
	m.AddQuad(p(-1, 0, -1), p(-1, 0, 1), p(-1, h, 1), p(-1, h, -1), wall)
}

// squarify divides a rectangle by weight into pieces that are close to square.
// The weights must be in falling order.
func squarify(weights []float64, in spot) []spot {
	out := make([]spot, len(weights))
	total := 0.0
	for _, w := range weights {
		total += w
	}
	if total <= 0 {
		return out
	}
	unit := in.w * in.d / total // area of weight 1
	x0, z0, w, d := in.x-in.w/2, in.z-in.d/2, in.w, in.d
	for i := 0; i < len(weights); {
		short := min(w, d)
		worst := func(sum, lo, hi float64) float64 {
			a := sum * unit
			return max(short*short*hi*unit/(a*a), a*a/(short*short*lo*unit))
		}
		sum := weights[i]
		j := i + 1
		for j < len(weights) && worst(sum+weights[j], weights[j], weights[i]) <= worst(sum, weights[j-1], weights[i]) {
			sum += weights[j]
			j++
		}
		// Lay this row along the shorter side.
		thick := sum * unit / short
		off := 0.0
		for q := i; q < j; q++ {
			l := weights[q] * unit / thick
			s := in
			if w >= d {
				s.x, s.z, s.w, s.d = x0+thick/2, z0+off+l/2, thick, l
			} else {
				s.x, s.z, s.w, s.d = x0+off+l/2, z0+thick/2, l, thick
			}
			out[q] = s
			off += l
		}
		if w >= d {
			x0, w = x0+thick, w-thick
		} else {
			z0, d = z0+thick, d-thick
		}
		i = j
	}
	return out
}
