package scene3d

import (
	"errors"
	"image"
	"image/color"
	"math"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/image/vector"
)

const (
	maxBoardBytes = 48 << 20
	boardPixels   = 1500 // length of the longer side of a board's picture
)

// sexp is a KiCad expression: a word, or a list that starts with one.
type sexp struct {
	word string
	list []sexp
}

func (s *sexp) name() string {
	if len(s.list) > 0 {
		return s.list[0].word
	}
	return ""
}

// get returns the first sub-list with a name, or nil.
func (s *sexp) get(name string) *sexp {
	if s == nil {
		return nil
	}
	for i := range s.list {
		if s.list[i].name() == name {
			return &s.list[i]
		}
	}
	return nil
}

func (s *sexp) str(i int) string {
	if s == nil || i >= len(s.list) {
		return ""
	}
	return s.list[i].word
}

func (s *sexp) num(i int) float64 {
	v, err := strconv.ParseFloat(s.str(i), 64)
	if err != nil || math.IsNaN(v) || math.Abs(v) > 1e5 {
		return 0
	}
	return v
}

func (s *sexp) xy(name string) (pt, bool) {
	g := s.get(name)
	if g == nil || len(g.list) < 3 {
		return pt{}, false
	}
	return pt{g.num(1), g.num(2)}, true
}

// Lists that say nothing about how a board looks.
var skipLists = map[string]bool{
	"uuid": true, "tstamp": true, "effects": true, "model": true, "embedded_files": true, "embedded_fonts": true,
	"net": true, "nets": true, "group": true, "descr": true, "tags": true, "path": true, "sheetname": true,
	"sheetfile": true, "pcbplotparams": true, "polygon_hatch": true, "image": true, "title_block": true,
}

// readBoard calls each for every list directly inside (kicad_pcb ...).
func readBoard(data []byte, each func(s *sexp)) error {
	pos := 0
	space := func() {
		for pos < len(data) && (data[pos] == ' ' || data[pos] == '\n' || data[pos] == '\t' || data[pos] == '\r') {
			pos++
		}
	}
	word := func() string {
		if data[pos] == '"' {
			pos++
			start, plain := pos, true
			for pos < len(data) && data[pos] != '"' {
				if data[pos] == '\\' {
					plain = false
					pos++
				}
				pos++
			}
			s := string(data[start:min(pos, len(data))])
			pos++
			if !plain {
				s = strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(s)
			}
			return s
		}
		start := pos
		for pos < len(data) && !strings.ContainsRune(" \n\t\r()\"", rune(data[pos])) {
			pos++
		}
		if pos == start {
			pos++
		}
		return string(data[start:pos])
	}
	skip := func() { // to the end of the list that is open
		for depth := 1; pos < len(data) && depth > 0; {
			switch data[pos] {
			case '(':
				depth++
			case ')':
				depth--
			case '"':
				word()
				continue
			}
			pos++
		}
	}
	var list func(depth int) (sexp, bool)
	list = func(depth int) (sexp, bool) { // data[pos] is just after '('
		var s sexp
		for {
			space()
			if pos >= len(data) {
				return s, true
			}
			switch data[pos] {
			case ')':
				pos++
				return s, true
			case '(':
				pos++
				if depth > 40 {
					skip()
					continue
				}
				if sub, ok := list(depth + 1); ok {
					s.list = append(s.list, sub)
				}
			default:
				w := word()
				if len(s.list) == 0 && skipLists[w] {
					skip()
					return s, false
				}
				s.list = append(s.list, sexp{word: w})
			}
		}
	}
	space()
	if !strings.HasPrefix(string(data[pos:min(pos+10, len(data))]), "(kicad_pcb") {
		return errors.New("not a KiCad board")
	}
	pos += len("(kicad_pcb")
	for {
		space()
		if pos >= len(data) {
			return errors.New("the board file ends early") // perhaps it is being saved
		}
		if data[pos] == ')' {
			return nil
		}
		if data[pos] != '(' {
			word()
			continue
		}
		pos++
		if s, ok := list(0); ok {
			each(&s)
		}
	}
}

type pt struct{ x, y float64 }

func (p pt) add(q pt) pt        { return pt{p.x + q.x, p.y + q.y} }
func (p pt) sub(q pt) pt        { return pt{p.x - q.x, p.y - q.y} }
func (p pt) scale(k float64) pt { return pt{p.x * k, p.y * k} }
func (p pt) dist(q pt) float64  { return math.Hypot(p.x-q.x, p.y-q.y) }
func (p pt) turn(deg float64) pt { // KiCad turns counter-clockwise, with y down
	s, c := math.Sincos(deg * math.Pi / 180)
	return pt{p.x*c + p.y*s, -p.x*s + p.y*c}
}

// shape is one filled outline on a layer.
type shape struct {
	pts   []pt
	erase bool
}

type side struct{ copper, mask, silk []shape }

type body struct {
	at     [4]pt // corners on the board
	height float64
	mat    Material
	back   bool
}

type board struct {
	sides     [2]side // front, back
	edges     [][]pt
	holes     []shape
	bodies    []body
	thickness float64
	maskCol   RGB
	silkCol   RGB
	tin       bool
}

var maskColors = map[string]RGB{
	"green": {16, 92, 48}, "red": {150, 22, 28}, "blue": {18, 52, 140}, "purple": {70, 26, 110},
	"black": {20, 21, 24}, "white": {232, 233, 230}, "yellow": {196, 160, 20},
}

func boardColor(s string, def RGB) RGB {
	if c, ok := maskColors[strings.ToLower(s)]; ok {
		return c
	}
	if len(s) >= 7 && s[0] == '#' {
		if v, err := strconv.ParseUint(s[1:7], 16, 32); err == nil {
			return RGB{uint8(v >> 16), uint8(v >> 8), uint8(v)}
		}
	}
	return def
}

// onLayers calls fn with each list of shapes that a layer name stands for.
func (b *board) onLayers(name string, fn func(l *[]shape)) {
	front, kind, ok := strings.Cut(name, ".")
	if !ok {
		return
	}
	for i := range b.sides {
		if front != "*" && front != "F&B" && front != [2]string{"F", "B"}[i] {
			continue
		}
		switch kind {
		case "Cu":
			fn(&b.sides[i].copper)
		case "Mask":
			fn(&b.sides[i].mask)
		case "SilkS", "Silkscreen":
			fn(&b.sides[i].silk)
		}
	}
}

func layersOf(s *sexp) []string {
	var out []string
	for _, k := range []string{"layer", "layers"} {
		if l := s.get(k); l != nil {
			for i := 1; i < len(l.list); i++ {
				out = append(out, l.str(i))
			}
		}
	}
	return out
}

// round is a circle as a polygon.
func round(c pt, r float64) []pt {
	n := min(max(int(r*14), 12), 96)
	out := make([]pt, n)
	for i := range out {
		s, co := math.Sincos(2 * math.Pi * float64(i) / float64(n))
		out[i] = pt{c.x + r*co, c.y + r*s}
	}
	return out
}

// capsule is a line with round ends as a polygon.
func capsule(a, b pt, width float64) []pt {
	r := width / 2
	d := b.sub(a)
	if l := math.Hypot(d.x, d.y); l < 1e-6 {
		return round(a, r)
	}
	from := math.Atan2(d.y, d.x) + math.Pi/2
	const n = 7
	out := make([]pt, 0, 2*n+2)
	for k, c := range []pt{a, b} {
		for i := range n + 1 {
			s, co := math.Sincos(from + math.Pi*(float64(k)+float64(i)/n))
			out = append(out, pt{c.x + r*co, c.y + r*s})
		}
	}
	return out
}

// arc returns points on the circle through three points.
func arc(a, m, b pt) []pt {
	d := 2 * (a.x*(m.y-b.y) + m.x*(b.y-a.y) + b.x*(a.y-m.y))
	if math.Abs(d) < 1e-9 {
		return []pt{a, b}
	}
	sq := func(p pt) float64 { return p.x*p.x + p.y*p.y }
	c := pt{
		(sq(a)*(m.y-b.y) + sq(m)*(b.y-a.y) + sq(b)*(a.y-m.y)) / d,
		(sq(a)*(b.x-m.x) + sq(m)*(a.x-b.x) + sq(b)*(m.x-a.x)) / d,
	}
	r := c.dist(a)
	ang := func(p pt) float64 { return math.Atan2(p.y-c.y, p.x-c.x) }
	from := ang(a)
	norm := func(v float64) float64 { return math.Mod(v-from+4*math.Pi, 2*math.Pi) }
	mid, to := norm(ang(m)), norm(ang(b))
	if mid > to { // the other way round
		to -= 2 * math.Pi
	}
	n := min(max(int(math.Abs(to)*r*4), 8), 96)
	out := make([]pt, n+1)
	for i := range out {
		s, co := math.Sincos(from + to*float64(i)/float64(n))
		out[i] = pt{c.x + r*co, c.y + r*s}
	}
	out[0], out[n] = a, b
	return out
}

// lines returns a drawing as open or closed runs of points, its pen width and
// whether it is filled.
func lines(s *sexp) (pts []pt, width float64, filled bool) {
	width = s.get("width").num(1)
	if st := s.get("stroke"); st != nil {
		width = st.get("width").num(1)
	}
	if f := s.get("fill"); f != nil {
		v := f.str(1)
		if t := f.get("type"); t != nil {
			v = t.str(1)
		}
		filled = v == "yes" || v == "solid"
	}
	kind := s.name()
	_, kind, _ = strings.Cut(kind, "_")
	a, _ := s.xy("start")
	b, _ := s.xy("end")
	switch kind {
	case "line":
		pts = []pt{a, b}
	case "rect":
		pts = []pt{a, {b.x, a.y}, b, {a.x, b.y}, a}
	case "circle":
		c, _ := s.xy("center")
		pts = round(c, c.dist(b))
		pts = append(pts, pts[0])
	case "arc":
		if m, ok := s.xy("mid"); ok {
			pts = arc(a, m, b)
		} else if g := s.get("angle"); g != nil { // before KiCad 6: centre, start, angle
			n := 24
			for i := range n + 1 {
				pts = append(pts, a.add(b.sub(a).turn(-g.num(1)*float64(i)/float64(n))))
			}
		}
	case "poly":
		if pts = points(s.get("pts")); len(pts) > 0 {
			pts = append(pts, pts[0])
		}
		if s.get("fill") == nil {
			filled = true
		}
	case "curve":
		if p := points(s.get("pts")); len(p) == 4 {
			for i := range 25 {
				t := float64(i) / 24
				u := 1 - t
				pts = append(pts, p[0].scale(u*u*u).add(p[1].scale(3*u*u*t)).add(p[2].scale(3*u*t*t)).add(p[3].scale(t*t*t)))
			}
		}
	}
	return pts, width, filled
}

func points(s *sexp) []pt {
	if s == nil {
		return nil
	}
	var out []pt
	for i := range s.list {
		switch q := &s.list[i]; q.name() {
		case "xy":
			out = append(out, pt{q.num(1), q.num(2)})
		case "arc":
			a, _ := q.xy("start")
			m, _ := q.xy("mid")
			b, _ := q.xy("end")
			out = append(out, arc(a, m, b)...)
		}
	}
	return out
}

// draw adds a drawing to its layers, moved by place.
func (b *board) draw(s *sexp, place func(pt) pt) {
	pts, width, filled := lines(s)
	if len(pts) < 2 {
		return
	}
	for i := range pts {
		pts[i] = place(pts[i])
	}
	var out []shape
	if filled {
		out = append(out, shape{pts: pts})
	}
	if width > 0 {
		for i := range len(pts) - 1 {
			out = append(out, shape{pts: capsule(pts[i], pts[i+1], width)})
		}
	}
	for _, l := range layersOf(s) {
		if l == "Edge.Cuts" {
			b.edges = append(b.edges, pts)
		}
		b.onLayers(l, func(to *[]shape) { *to = append(*to, out...) })
	}
}

// text draws letters that KiCad stored as outlines, which it does for text in
// a computer font. Text in KiCad's own line font is left out.
func (b *board) text(s *sexp, place func(pt) pt) {
	cache := s.get("render_cache")
	if cache == nil {
		return
	}
	for i := range cache.list {
		if q := &cache.list[i]; q.name() == "polygon" {
			p := points(q.get("pts"))
			for j := range p {
				p[j] = place(p[j])
			}
			for _, l := range layersOf(s) {
				b.onLayers(l, func(to *[]shape) { *to = append(*to, shape{pts: p}) })
			}
		}
	}
}

func box(w, h float64) []pt {
	return []pt{{-w / 2, -h / 2}, {w / 2, -h / 2}, {w / 2, h / 2}, {-w / 2, h / 2}}
}

func roundBox(w, h, r float64) []pt {
	if r = min(r, w/2, h/2); r < 0.01 {
		return box(w, h)
	}
	var out []pt
	for i, c := range box(w-2*r, h-2*r) {
		for k := range 6 {
			s, co := math.Sincos(math.Pi/2*(float64(i)+float64(k)/5) + math.Pi)
			out = append(out, pt{c.x + r*co, c.y + r*s})
		}
	}
	return out
}

func (b *board) footprint(s *sexp) {
	at := s.get("at")
	org, rot := pt{at.num(1), at.num(2)}, at.num(3)
	place := func(p pt) pt { return org.add(p.turn(rot)) }
	ref := ""
	pads, back := 0, false
	if l := layersOf(s); len(l) > 0 {
		back = l[0] == "B.Cu"
	}
	// The body is as large as the drawing on the Fab layer, else the pads.
	type extent struct{ lo, hi pt }
	empty := extent{pt{1e9, 1e9}, pt{-1e9, -1e9}}
	fab, yard, land := empty, empty, empty
	grow := func(e *extent, ps ...pt) {
		for _, p := range ps {
			e.lo, e.hi = pt{min(e.lo.x, p.x), min(e.lo.y, p.y)}, pt{max(e.hi.x, p.x), max(e.hi.y, p.y)}
		}
	}
	for i := range s.list {
		q := &s.list[i]
		switch q.name() {
		case "property":
			if q.str(1) == "Reference" {
				ref = q.str(2)
			}
		case "fp_text":
			if q.str(1) == "reference" {
				ref = q.str(2)
			}
			b.text(q, place)
		case "fp_line", "fp_rect", "fp_circle", "fp_arc", "fp_poly", "fp_curve":
			for _, l := range layersOf(q) {
				switch {
				case strings.HasSuffix(l, ".Fab"):
					p, _, _ := lines(q)
					grow(&fab, p...)
				case strings.HasSuffix(l, ".CrtYd"), strings.HasSuffix(l, ".Courtyard"):
					p, _, _ := lines(q)
					grow(&yard, p...)
				}
			}
			b.draw(q, place)
		case "zone":
			b.zone(q)
		case "pad":
			pads++
			pa, sz := q.get("at"), q.get("size")
			c, w, h := pt{pa.num(1), pa.num(2)}, sz.num(1), sz.num(2)
			// A pad's own angle already includes the footprint's.
			turn := pa.num(3)
			put := func(p pt) pt { return place(c).add(p.turn(turn)) }
			var outline []shape
			switch q.str(3) {
			case "circle":
				outline = append(outline, shape{pts: round(pt{}, w/2)})
			case "oval":
				d := pt{max(w-h, 0) / 2, max(h-w, 0) / 2}
				outline = append(outline, shape{pts: capsule(d.scale(-1), d, min(w, h))})
			case "roundrect":
				outline = append(outline, shape{pts: roundBox(w, h, q.get("roundrect_rratio").num(1)*min(w, h))})
			case "custom":
				outline = append(outline, shape{pts: box(w, h)})
				if pr := q.get("primitives"); pr != nil {
					for k := range pr.list {
						p, pen, filled := lines(&pr.list[k])
						if filled && len(p) > 2 {
							outline = append(outline, shape{pts: p})
						}
						for j := 0; pen > 0 && j+1 < len(p); j++ {
							outline = append(outline, shape{pts: capsule(p[j], p[j+1], pen)})
						}
					}
				}
			default:
				outline = append(outline, shape{pts: box(w, h)})
			}
			if dr := q.get("drill"); dr != nil {
				dw, dh := dr.num(1), dr.num(1)
				if dr.str(1) == "oval" {
					dw, dh = dr.num(2), dr.num(3)
					if dh == 0 {
						dh = dw
					}
				}
				if dw > 0 {
					d := pt{max(dw-dh, 0) / 2, max(dh-dw, 0) / 2}
					b.holes = append(b.holes, shape{pts: capsule(put(d.scale(-1)), put(d), min(dw, dh))})
				}
			}
			grow(&land, c.sub(pt{w / 2, h / 2}), c.add(pt{w / 2, h / 2}))
			for i := range outline {
				for j := range outline[i].pts {
					outline[i].pts[j] = put(outline[i].pts[j])
				}
			}
			if q.str(2) == "np_thru_hole" {
				continue
			}
			for _, l := range layersOf(q) {
				b.onLayers(l, func(to *[]shape) { *to = append(*to, outline...) })
			}
		}
	}

	e := fab
	if e.lo.x > e.hi.x {
		if e = yard; e.lo.x > e.hi.x {
			e = land
		}
		m := pt{(e.hi.x - e.lo.x) * 0.1, (e.hi.y - e.lo.y) * 0.1}
		e.lo, e.hi = e.lo.add(m), e.hi.sub(m)
	}
	w, h := e.hi.x-e.lo.x, e.hi.y-e.lo.y
	height, mat, ok := bodyOf(ref, w, h)
	if !ok || pads < 2 || w < 0.2 || h < 0.2 || w > 120 || h > 120 {
		return
	}
	b.bodies = append(b.bodies, body{
		at:     [4]pt{place(e.lo), place(pt{e.hi.x, e.lo.y}), place(e.hi), place(pt{e.lo.x, e.hi.y})},
		height: height, mat: mat, back: back,
	})
}

// bodyOf guesses a part's height in millimetres and its look from its
// reference, such as R12 or U3.
func bodyOf(ref string, w, h float64) (float64, Material, bool) {
	kind := strings.TrimRight(strings.ToUpper(ref), "0123456789?*")
	short := min(w, h)
	black := Material{Color: RGB{34, 35, 40}, Specular: 0.45}
	metal := Material{Color: RGB{188, 192, 200}, Specular: 0.9}
	switch kind {
	case "R", "RN", "FB":
		return min(max(short*0.4, 0.3), 2), black, true
	case "C":
		return min(max(short*0.7, 0.4), 4), Material{Color: RGB{176, 138, 96}, Specular: 0.4}, true
	case "L":
		return min(max(short*0.6, 0.6), 5), Material{Color: RGB{70, 72, 78}, Specular: 0.3}, true
	case "D", "LED":
		return min(max(short*0.5, 0.5), 3), Material{Color: RGB{250, 236, 200}, Specular: 0.6, Emissive: 0.25}, true
	case "Q", "U", "IC", "VR":
		return min(max(short*0.25, 0.8), 3), black, true
	case "Y", "X":
		return min(max(short*0.35, 0.8), 4), metal, true
	case "J", "P", "CN", "CON", "USB":
		return min(max(short*0.6, 2), 8), metal, true
	case "SW", "S", "K", "BTN":
		return min(max(short*0.6, 1.5), 6), black, true
	case "BT", "BAT":
		return min(max(short*0.3, 2), 8), metal, true
	case "F", "T", "TR", "RV", "LS", "DS", "A", "M", "MK":
		return min(max(short*0.4, 1), 6), black, true
	}
	return 0, Material{}, false
}

func (b *board) zone(s *sexp) {
	for i := range s.list {
		if q := &s.list[i]; q.name() == "filled_polygon" {
			p := points(q.get("pts"))
			ls := layersOf(q)
			if len(ls) == 0 {
				ls = layersOf(s)
			}
			for _, l := range ls {
				b.onLayers(l, func(to *[]shape) { *to = append(*to, shape{pts: p}) })
			}
		}
	}
}

func (b *board) setup(s *sexp) {
	st := s.get("stackup")
	if st == nil {
		return
	}
	b.tin = strings.HasPrefix(strings.ToUpper(st.get("copper_finish").str(1)), "HAL") ||
		strings.Contains(strings.ToLower(st.get("copper_finish").str(1)), "tin")
	silk := false
	for i := range st.list {
		l := &st.list[i]
		c := l.get("color")
		if l.name() != "layer" || c == nil {
			continue
		}
		switch l.str(1) {
		case "F.Mask":
			b.maskCol = boardColor(c.str(1), b.maskCol)
		case "F.SilkS":
			b.silkCol, silk = boardColor(c.str(1), b.silkCol), true
		}
	}
	if !silk && int(b.maskCol.R)+int(b.maskCol.G)+int(b.maskCol.B) > 560 {
		b.silkCol = RGB{24, 24, 26} // white boards get black print
	}
}

// loops joins the pieces of the outline into closed rings.
func loops(parts [][]pt) [][]pt {
	const near = 0.06
	left := slices.Clone(parts)
	var out [][]pt
	for len(left) > 0 {
		ring := slices.Clone(left[0])
		left = left[1:]
		for ring[0].dist(ring[len(ring)-1]) > near {
			end := ring[len(ring)-1]
			best, bestD, flip := -1, near, false
			for i, p := range left {
				if d := p[0].dist(end); d <= bestD {
					best, bestD, flip = i, d, false
				}
				if d := p[len(p)-1].dist(end); d <= bestD {
					best, bestD, flip = i, d, true
				}
			}
			if best < 0 {
				break
			}
			p := slices.Clone(left[best])
			if flip {
				slices.Reverse(p)
			}
			left = slices.Delete(left, best, best+1)
			ring = append(ring, p[1:]...)
		}
		if len(ring) > 3 {
			out = append(out, ring)
		}
	}
	return out
}

func inside(p pt, ring []pt) bool {
	in := false
	for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
		a, b := ring[i], ring[j]
		if (a.y > p.y) != (b.y > p.y) && p.x < (b.x-a.x)*(p.y-a.y)/(b.y-a.y)+a.x {
			in = !in
		}
	}
	return in
}

// canvas draws shapes given in millimetres into a picture of coverage.
type canvas struct {
	im    *image.Alpha
	org   pt
	scale float64
	r     vector.Rasterizer
}

func (c *canvas) fill(s shape, on bool) {
	lo, hi := pt{1e9, 1e9}, pt{-1e9, -1e9}
	for _, p := range s.pts {
		p = p.sub(c.org).scale(c.scale)
		lo, hi = pt{min(lo.x, p.x), min(lo.y, p.y)}, pt{max(hi.x, p.x), max(hi.y, p.y)}
	}
	// Shapes that reach outside the board are cut at a margin around it.
	b := c.im.Rect
	box := image.Rect(int(math.Floor(lo.x)), int(math.Floor(lo.y)), int(math.Ceil(hi.x))+1, int(math.Ceil(hi.y))+1)
	vis := box.Intersect(b)
	if len(s.pts) < 3 || vis.Empty() {
		return
	}
	c.r.Reset(vis.Dx(), vis.Dy())
	for i, p := range s.pts {
		p = p.sub(c.org).scale(c.scale)
		x := float32(min(max(p.x, -4e3), 8e3) - float64(vis.Min.X))
		y := float32(min(max(p.y, -4e3), 8e3) - float64(vis.Min.Y))
		if i == 0 {
			c.r.MoveTo(x, y)
		} else {
			c.r.LineTo(x, y)
		}
	}
	c.r.ClosePath()
	if on {
		c.r.Draw(c.im, vis, image.Opaque, image.Point{})
		return
	}
	hole := image.NewAlpha(vis)
	c.r.Draw(hole, vis, image.Opaque, image.Point{})
	for y := vis.Min.Y; y < vis.Max.Y; y++ {
		for x := vis.Min.X; x < vis.Max.X; x++ {
			if a := hole.AlphaAt(x, y).A; a > 0 {
				v := c.im.AlphaAt(x, y).A
				c.im.SetAlpha(x, y, color.Alpha{A: uint8(int(v) * (255 - int(a)) / 255)})
			}
		}
	}
}

// LoadBoard reads a .kicad_pcb file as an upright board: outline, holes,
// copper, solder mask, printing and simple boxes for the parts.
func LoadBoard(name string) (Mesh, error) {
	data, err := readCapped(name, maxBoardBytes)
	if err != nil {
		return Mesh{}, err
	}
	b := &board{thickness: 1.6, maskCol: maskColors["green"], silkCol: RGB{236, 238, 236}}
	same := func(p pt) pt { return p }
	err = readBoard(data, func(s *sexp) {
		switch s.name() {
		case "general":
			if t := s.get("thickness").num(1); t > 0.1 && t < 10 {
				b.thickness = t
			}
		case "setup":
			b.setup(s)
		case "gr_line", "gr_rect", "gr_circle", "gr_arc", "gr_poly", "gr_curve":
			b.draw(s, same)
		case "gr_text", "gr_text_box":
			b.text(s, same)
		case "footprint", "module":
			b.footprint(s)
		case "segment", "arc":
			var p []pt
			a, _ := s.xy("start")
			e, _ := s.xy("end")
			if p = []pt{a, e}; s.name() == "arc" {
				if m, ok := s.xy("mid"); ok {
					p = arc(a, m, e)
				}
			}
			for i := range len(p) - 1 {
				sh := shape{pts: capsule(p[i], p[i+1], s.get("width").num(1))}
				for _, l := range layersOf(s) {
					b.onLayers(l, func(to *[]shape) { *to = append(*to, sh) })
				}
			}
		case "via":
			c, _ := s.xy("at")
			ring := shape{pts: round(c, s.get("size").num(1)/2)}
			b.sides[0].copper = append(b.sides[0].copper, ring)
			b.sides[1].copper = append(b.sides[1].copper, ring)
			if d := s.get("drill").num(1); d > 0 {
				b.holes = append(b.holes, shape{pts: round(c, d/2)})
			}
		case "zone":
			b.zone(s)
		}
	})
	if err != nil {
		return Mesh{}, err
	}
	return b.mesh()
}

func (b *board) mesh() (Mesh, error) {
	rings := loops(b.edges)
	if len(rings) == 0 {
		return Mesh{}, errors.New("the board has no closed outline")
	}
	lo, hi := pt{1e9, 1e9}, pt{-1e9, -1e9}
	for _, r := range rings {
		for _, p := range r {
			lo, hi = pt{min(lo.x, p.x), min(lo.y, p.y)}, pt{max(hi.x, p.x), max(hi.y, p.y)}
		}
	}
	w, h := hi.x-lo.x, hi.y-lo.y
	if w < 0.5 || h < 0.5 {
		return Mesh{}, errors.New("the board has no size")
	}
	scale := boardPixels / max(w, h)
	bounds := image.Rect(0, 0, max(int(math.Ceil(w*scale)), 1), max(int(math.Ceil(h*scale)), 1))
	layer := func(shapes []shape) *image.Alpha {
		c := canvas{im: image.NewAlpha(bounds), org: lo, scale: scale}
		for _, s := range shapes {
			c.fill(s, true)
		}
		return c.im
	}

	// A ring inside an odd number of others is a hole.
	slab := canvas{im: image.NewAlpha(bounds), org: lo, scale: scale}
	depth := make([]int, len(rings))
	order := make([]int, len(rings))
	for i, r := range rings {
		order[i] = i
		for j, q := range rings {
			if i != j && inside(r[0], q) {
				depth[i]++
			}
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return depth[a] - depth[b] })
	for _, i := range order {
		slab.fill(shape{pts: rings[i]}, depth[i]%2 == 0)
	}
	for _, s := range b.holes {
		slab.fill(s, false)
	}

	metal, metalGloss := RGB{226, 178, 74}, uint8(235)
	if b.tin {
		metal = RGB{200, 203, 208}
	}
	fr4 := RGB{188, 172, 120}
	// Copper shows through the mask as a slightly lighter tone.
	under := lerpRGB(b.maskCol, RGB{222, 200, 120}, 0.16)
	var tex [2]*Texture
	parallel(2, func(i int) {
		cu, mask, silk := layer(b.sides[i].copper), layer(b.sides[i].mask), layer(b.sides[i].silk)
		t := &Texture{W: bounds.Dx(), H: bounds.Dy()}
		t.Pix, t.Gloss = make([]uint8, t.W*t.H*4), make([]uint8, t.W*t.H)
		parallel(t.H, func(y int) {
			for x := range t.W {
				o := y*t.W + x
				f := func(im *image.Alpha) float64 { return float64(im.Pix[y*im.Stride+x]) / 255 }
				c, open := f(cu), f(mask)
				covered := lerpRGB(b.maskCol, under, c)
				bare := lerpRGB(fr4, metal, c)
				col := lerpRGB(covered, bare, open)
				gloss := (1-open)*120 + open*c*float64(metalGloss)
				s := f(silk) * (1 - open)
				col = lerpRGB(col, b.silkCol, s)
				gloss *= 1 - 0.8*s
				t.Pix[o*4], t.Pix[o*4+1], t.Pix[o*4+2] = col.R, col.G, col.B
				t.Pix[o*4+3] = slab.im.Pix[y*slab.im.Stride+x]
				t.Gloss[o] = uint8(gloss)
			}
		})
		tex[i] = t
	})

	// The board stands upright: x to the right, y up, front to the viewer.
	mid := lo.add(hi).scale(0.5)
	at := func(p pt, z float64) Vec3 { return Vec3{p.x - mid.x, mid.y - p.y, z} }
	var m Mesh
	z := b.thickness / 2
	face := func(t *Texture, z float64, front bool) {
		c := [4]pt{lo, {lo.x, hi.y}, hi, {hi.x, lo.y}}
		uv := [4][2]float64{{0, 0}, {0, 1}, {1, 1}, {1, 0}}
		for _, q := range [2][3]int{{0, 1, 2}, {0, 2, 3}} {
			if !front {
				q[1], q[2] = q[2], q[1]
			}
			m.Tris = append(m.Tris, Tri{
				A: at(c[q[0]], z), B: at(c[q[1]], z), C: at(c[q[2]], z),
				Tex: &TexTri{T: t, UV: [3][2]float64{uv[q[0]], uv[q[1]], uv[q[2]]}},
			})
		}
	}
	face(tex[0], z, true)
	face(tex[1], -z, false)
	rim := Material{Color: lerpRGB(fr4, b.maskCol, 0.35), Specular: 0.2, TwoSided: true}
	wall := func(ring []pt, mat Material) {
		for i := range ring {
			p, q := ring[i], ring[(i+1)%len(ring)]
			if p.dist(q) > 1e-6 {
				m.AddQuad(at(p, -z), at(q, -z), at(q, z), at(p, z), mat)
			}
		}
	}
	for _, r := range rings {
		wall(r, rim)
	}
	if len(b.holes) < 600 {
		for _, s := range b.holes {
			wall(s.pts, Material{Color: metal, Specular: 0.7, TwoSided: true})
		}
	}
	for _, p := range b.bodies {
		z0, z1 := z, z+p.height
		if p.back {
			z0, z1 = -z, -z-p.height
		}
		mat := p.mat
		mat.TwoSided = true
		c := p.at
		m.AddQuad(at(c[0], z1), at(c[1], z1), at(c[2], z1), at(c[3], z1), mat)
		for i := range c {
			j := (i + 1) % 4
			m.AddQuad(at(c[i], z0), at(c[j], z0), at(c[j], z1), at(c[i], z1), mat)
		}
	}
	m.Normalize(0.92)
	return m, nil
}
