// Package sculpt reads model files: a small language that describes what a
// project is about, with parts tied to its folders and to what runs in it. A
// file is only ever drawn, so one from somebody else can do no harm.
package sculpt

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"context-render/internal/scene3d"
)

const (
	maxText  = 256 << 10
	maxNodes = 3000
	maxTris  = 60_000
)

// node is a shape or a group of them.
type node struct {
	line  int
	kind  string
	nums  []float64
	pts   [][]float64
	word  string // text to write, or a picture's file
	mat   scene3d.Material
	top   scene3d.Material
	pixel bool // blocks get a grainy, pixelated surface
	bevel float64
	r2    float64
	sides int
	rows  [][]string
	kids  []*node

	place  frame
	repeat int
	step   vec
	round  int
	grow   string
	count  string

	spin, bob, swing motion
	on               string // when it moves
	show             string // when it is there
	watch            []string
}

type motion struct {
	axis  int
	by    float64 // turns per second, height, or degrees
	speed float64
}

func (n *node) moves() bool {
	return n.spin.speed != 0 || n.bob.speed != 0 || n.swing.speed != 0 || n.show != "" || len(n.watch) > 0
}

type file struct {
	name   string
	tilt   float64
	sway   float64 // degrees to each side; 0 turns all the way round
	stand  bool
	colors map[string]look
	keys   map[byte]string
	nodes  int
	root   *node
}

type look struct {
	mat   scene3d.Material
	pixel bool
	top   string // colour of upper sides, for blocks such as grass
}

// arguments of every shape: how many numbers it takes before its colour.
var shapes = map[string]int{
	"box": 6, "cyl": 5, "ball": 4, "ring": 5, "lathe": 3, "tube": 1, "slab": 4, "voxels": 4, "text": 5, "pic": 5, "group": 0,
}

var states = map[string]bool{"serving": true, "busy": true, "waiting": true, "agent": true, "quiet": true}

func parse(text string) (*file, error) {
	if len(text) > maxText {
		return nil, fmt.Errorf("larger than %d KB", maxText>>10)
	}
	f := &file{tilt: 0.42, stand: true, colors: map[string]look{}, keys: map[byte]string{}, root: &node{kind: "group", place: origin, repeat: 1, round: 1}}
	type level struct {
		indent int
		n      *node
	}
	open := []level{{-1, f.root}}
	var blocks *node // takes the rows that follow
	for i, raw := range strings.Split(text, "\n") {
		raw = strings.TrimRight(raw, " \t\r")
		body := strings.TrimLeft(raw, " \t")
		fail := func(format string, a ...any) error { return fmt.Errorf("line %d: %s", i+1, fmt.Sprintf(format, a...)) }
		if blocks != nil && strings.HasPrefix(body, "|") {
			l := &blocks.rows[len(blocks.rows)-1]
			*l = append(*l, strings.TrimSuffix(body[1:], "|"))
			continue
		}
		if blocks != nil && body == "-" {
			blocks.rows = append(blocks.rows, nil)
			continue
		}
		if body == "" || body[0] == '#' {
			continue
		}
		blocks = nil
		words, err := split(body)
		if err != nil {
			return nil, fail("%v", err)
		}
		switch words[0] {
		case "name":
			f.name = strings.Join(words[1:], " ")
			continue
		case "tilt":
			v, err := numbers(words[1:], 1)
			if err != nil {
				return nil, fail("%v", err)
			}
			f.tilt = min(max(v[0], 0), 1.2)
			continue
		case "sway":
			v, err := numbers(words[1:], 1)
			if err != nil {
				return nil, fail("%v", err)
			}
			f.sway = min(max(v[0], 0), 180)
			continue
		case "stand":
			f.stand = len(words) < 2 || words[1] != "no"
			continue
		case "color", "colour":
			if len(words) < 3 {
				return nil, fail("a colour needs a name and a value, such as: color grass #5fae45")
			}
			l, err := f.look(words[2], words[3:])
			if err != nil {
				return nil, fail("%v", err)
			}
			f.colors[words[1]] = l
			continue
		case "key":
			for _, w := range words[1:] {
				k, v, ok := strings.Cut(w, "=")
				if !ok || len(k) != 1 || k == "." || k == "|" {
					return nil, fail("a key is one character and a colour, such as G=grass")
				}
				f.keys[k[0]] = v
			}
			continue
		}
		if f.nodes++; f.nodes > maxNodes {
			return nil, fail("more than %d shapes", maxNodes)
		}
		n, err := f.shape(words)
		if err != nil {
			return nil, fail("%v", err)
		}
		n.line = i + 1
		indent := len(raw) - len(body)
		for len(open) > 1 && indent <= open[len(open)-1].indent {
			open = open[:len(open)-1]
		}
		parent := open[len(open)-1].n
		parent.kids = append(parent.kids, n)
		if n.kind == "group" {
			open = append(open, level{indent, n})
		}
		if n.kind == "voxels" {
			n.rows = [][]string{nil}
			blocks = n
		}
	}
	return f, nil
}

func split(s string) ([]string, error) {
	var out []string
	var b strings.Builder
	quoted, any := false, false
	for _, r := range s {
		switch {
		case r == '"':
			quoted, any = !quoted, true
		case (r == ' ' || r == '\t') && !quoted:
			if any {
				out = append(out, b.String())
			}
			b.Reset()
			any = false
		default:
			b.WriteRune(r)
			any = true
		}
	}
	if quoted {
		return nil, fmt.Errorf("a quote is not closed")
	}
	if any {
		out = append(out, b.String())
	}
	return out, nil
}

func number(s string) (float64, error) {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.Abs(v) > 1e4 {
		return 0, fmt.Errorf("%q is not a number", s)
	}
	return v, nil
}

func numbers(words []string, n int) ([]float64, error) {
	if len(words) < n {
		return nil, fmt.Errorf("needs %d numbers", n)
	}
	out := make([]float64, n)
	for i := range out {
		var err error
		if out[i], err = number(words[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func list(s string, least, most int) ([]float64, error) {
	w := strings.Split(s, ",")
	if len(w) < least || len(w) > most {
		return nil, fmt.Errorf("%q needs %d numbers with commas between", s, most)
	}
	return numbers(w, len(w))
}

func vector(s string) (vec, error) {
	v, err := list(s, 3, 3)
	if err != nil {
		return vec{}, err
	}
	return vec{X: v[0], Y: v[1], Z: v[2]}, nil
}

func (f *file) look(value string, opts []string) (look, error) {
	l, ok := f.colors[value]
	if !ok {
		var c scene3d.RGB
		if n, err := fmt.Sscanf(value, "#%02x%02x%02x", &c.R, &c.G, &c.B); n != 3 || err != nil || len(value) != 7 {
			return look{}, fmt.Errorf("no colour %q; write one like #5fae45 or name it first", value)
		}
		l.mat = scene3d.Material{Color: c, Specular: 0.35}
	}
	for _, o := range opts {
		k, v, _ := strings.Cut(o, "=")
		if used, err := l.set(k, v); err != nil {
			return look{}, err
		} else if !used {
			return look{}, fmt.Errorf("a colour has no %q", k)
		}
	}
	return l, nil
}

func (l *look) set(k, v string) (used bool, err error) {
	switch k {
	case "glow":
		l.mat.Emissive, err = number(v)
	case "gloss":
		l.mat.Specular, err = number(v)
	case "pixel":
		l.pixel = true
	case "top":
		l.top = v
	default:
		return false, nil
	}
	l.mat.Emissive, l.mat.Specular = min(max(l.mat.Emissive, 0), 1), min(max(l.mat.Specular, 0), 1)
	return true, err
}

func (f *file) shape(words []string) (*node, error) {
	n := &node{kind: words[0], place: origin, repeat: 1, round: 1, sides: 28}
	want, ok := shapes[n.kind]
	if !ok {
		return nil, fmt.Errorf("no shape %q", n.kind)
	}
	words = words[1:]
	var err error
	if n.nums, err = numbers(words, want); err != nil {
		return nil, fmt.Errorf("%s: %w", n.kind, err)
	}
	words = words[want:]
	l := look{mat: scene3d.Material{Color: scene3d.RGB{R: 200, G: 204, B: 214}, Specular: 0.35}}
	switch n.kind {
	case "group", "voxels":
	case "pic":
		l.mat.Specular = 0.5
	default:
		if len(words) == 0 {
			return nil, fmt.Errorf("%s needs a colour", n.kind)
		}
		if l, err = f.look(words[0], nil); err != nil {
			return nil, err
		}
		words = words[1:]
	}
	if n.kind == "text" {
		if len(words) == 0 {
			return nil, fmt.Errorf("text needs words to write, in quotes")
		}
		n.word, words = words[0], words[1:]
	}
	turn, scale, at := vec{}, vec{X: 1, Y: 1, Z: 1}, vec{}
	for _, w := range words {
		k, v, pair := strings.Cut(w, "=")
		if !pair && strings.Contains(w, ",") {
			p, err := list(w, 2, 3)
			if err != nil {
				return nil, err
			}
			n.pts = append(n.pts, p)
			continue
		}
		if used, err := l.set(k, v); err != nil {
			return nil, err
		} else if used {
			continue
		}
		var e error
		num := func(lo, hi float64) float64 {
			x, err := number(v)
			if err != nil {
				e = err
			}
			return min(max(x, lo), hi)
		}
		move := func(least int) motion {
			m := motion{axis: 1}
			if a, rest, ok := strings.Cut(v, ":"); ok && len(a) == 1 && strings.Contains("xyz", a) {
				m.axis, v = strings.Index("xyz", a), rest
			}
			p, err := list(strings.ReplaceAll(v, ":", ","), least, least)
			if err != nil {
				e = err
				return m
			}
			m.speed = min(max(p[len(p)-1], -20), 20)
			if least > 1 {
				m.by = p[0]
			}
			return m
		}
		switch k {
		case "at":
			at, e = vector(v)
		case "turn":
			turn, e = vector(v)
		case "scale":
			if strings.Contains(v, ",") {
				scale, e = vector(v)
			} else {
				s := num(0.001, 1000)
				scale = vec{X: s, Y: s, Z: s}
			}
		case "bevel":
			n.bevel = num(0, 100)
		case "to":
			n.r2 = num(0, 1000)
			if n.r2 == 0 {
				n.r2 = -1
			}
		case "sides":
			n.sides = int(num(3, 64))
		case "size": // of a ball that is not round
			var s vec
			s, e = vector(v)
			n.pts = [][]float64{{s.X, s.Y, s.Z}}
		case "file":
			n.word = v
		case "straight":
			n.r2 = 1
		case "repeat":
			c, step, ok := strings.Cut(v, ":")
			if !ok {
				return nil, fmt.Errorf("repeat is a number and a step, such as repeat=5:0.3,0,0")
			}
			v = c
			n.repeat = int(num(1, 400))
			if e == nil {
				n.step, e = vector(step)
			}
		case "round":
			n.round = int(num(1, 200))
		case "grow":
			n.grow = v
		case "count":
			n.count = v
		case "spin":
			n.spin = move(1)
		case "bob":
			n.bob = move(2)
		case "swing":
			n.swing = move(2)
		case "on", "show":
			if !states[v] {
				return nil, fmt.Errorf("%s=%s: it can be serving, busy, waiting, agent or quiet", k, v)
			}
			if k == "on" {
				n.on = v
			} else {
				n.show = v
			}
		case "watch":
			for _, p := range strings.Split(v, ",") {
				n.watch = append(n.watch, strings.Trim(p, "/"))
			}
		default:
			return nil, fmt.Errorf("%s has no %q", n.kind, k)
		}
		if e != nil {
			return nil, fmt.Errorf("%s: %w", k, e)
		}
	}
	n.mat, n.top, n.pixel = l.mat, l.mat, l.pixel
	if l.top != "" {
		t, err := f.look(l.top, nil)
		if err != nil {
			return nil, err
		}
		n.top = t.mat
	}
	switch n.kind {
	case "group", "tube":
	default:
		at = at.Add(vec{X: n.nums[0], Y: n.nums[1], Z: n.nums[2]})
	}
	switch {
	case n.kind == "lathe" && len(n.pts) < 2:
		return nil, fmt.Errorf("lathe needs an outline of radius,height points")
	case n.kind == "slab" && len(n.pts) < 3:
		return nil, fmt.Errorf("slab needs an outline of x,z points")
	case n.kind == "tube":
		for _, p := range n.pts {
			if len(p) != 3 {
				return nil, fmt.Errorf("tube needs x,y,z points")
			}
		}
		if len(n.pts) < 2 {
			return nil, fmt.Errorf("tube needs at least two x,y,z points")
		}
	}
	n.place = moved(at).with(turned(turn)).with(scaled(scale.X, scale.Y, scale.Z))
	return n, nil
}
