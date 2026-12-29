package sculpt

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"context-render/internal/scene3d"
)

// blocks returns the indented parts of the guide.
func blocks(t *testing.T) []string {
	t.Helper()
	var out []string
	var b strings.Builder
	for _, l := range strings.Split(Guide+"\nend", "\n") {
		switch {
		case strings.HasPrefix(l, "    "):
			b.WriteString(l[4:] + "\n")
		case l != "" && b.Len() > 0:
			out = append(out, b.String())
			b.Reset()
		case l == "":
			b.WriteString("\n")
		}
	}
	return out
}

func TestGuide(t *testing.T) {
	n := 0
	for _, b := range blocks(t) {
		if strings.Contains(b, "ctx render") {
			continue
		}
		if !strings.Contains(b, "color") && !strings.Contains(b, "key") {
			continue
		}
		n++
		if _, err := New(b, t.TempDir()); err != nil {
			t.Errorf("an example in the guide: %v\n%s", err, b)
		}
	}
	if n != 2 {
		t.Errorf("found %d examples in the guide, want 2", n)
	}
	for name := range shapes {
		if !strings.Contains(Guide, "`"+name) && name != "group" {
			t.Errorf("the guide does not explain %s", name)
		}
	}
	for s := range states {
		if !strings.Contains(Guide, "`"+s+"`") {
			t.Errorf("the guide does not explain %s", s)
		}
	}
}

func TestMistakes(t *testing.T) {
	for text, want := range map[string]string{
		"":                                                "empty",
		"box 0 0 0 1 1":                                   "line 1: box: needs 6 numbers",
		"\nbox 0 0 0 1 1 x red":                           `line 2: box: "x" is not a number`,
		"box 0 0 0 1 1 1 red":                             `no colour "red"`,
		"box 0 0 0 1 1 1 #12345":                          "no colour",
		"box 0 0 0 1 1 1 #123456 beval=.1":                `box has no "beval"`,
		"blob 1 2 3":                                      `no shape "blob"`,
		"ball 0 0 0 NaN #ffffff":                          "not a number",
		"ball 0 0 0 1 #ffffff show=always":                "it can be",
		"text 0 0 0 1 1 #ffffff \"open":                   "quote",
		"text 0 0 0 1 1 #ffffff":                          "text needs words",
		"slab 0 0 0 1 #ffffff 0,0 1,1":                    "outline",
		"tube .1 #ffffff 0,0 1,1":                         "x,y,z",
		"voxels 0 0 0 1\n|X|":                             `line 1: no key for 'X'`,
		"box 0 0 0 1 1 1 #ffffff repeat=5":                "repeat is",
		"ball 0 0 0 1 #ffffff repeat=400:1,0,0 round=200": "more than 60000 triangles",
		strings.Repeat("#", maxText+1):                    "larger than",
		"pic 0 0 0 1 1 file=../secret.png":                "cannot open the picture",
		"pic 0 0 0 1 1 file=notes.txt":                    "not a png or jpg",
	} {
		if _, err := New(text, t.TempDir()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.40q: %v, want %q", text, err, want)
		}
	}
}

func TestEverythingLooksOutwards(t *testing.T) {
	c := scene3d.Material{}
	for name, draw := range map[string]func(*solid){
		"box":      func(s *solid) { s.box(1, 1, 1, 0, c, c) },
		"bevel":    func(s *solid) { s.box(1, 2, 1, 0.1, c, c) },
		"cylinder": func(s *solid) { s.cylinder(0.5, 0.3, 1, 0, 12, c) },
		"cone":     func(s *solid) { s.cylinder(0.5, 0, 1, 0, 12, c) },
		"rounded":  func(s *solid) { s.cylinder(0.5, 0.5, 1, 0.1, 12, c) },
		"ball":     func(s *solid) { s.ball(vec{X: 1, Y: 0.5, Z: 1}, 12, c) },
		"downward": func(s *solid) { s.lathe([][2]float64{{0, 1}, {0.5, 1}, {0.5, 0}, {0, 0}}, 12, c) },
	} {
		var s solid
		draw(&s)
		mid, volume := vec{}, 0.0
		for _, t := range s.tris {
			mid = mid.Add(t.A).Add(t.B).Add(t.C)
		}
		mid = mid.Scale(1 / float64(3*len(s.tris)))
		for _, tr := range s.tris {
			a, b, c := tr.A.Sub(mid), tr.B.Sub(mid), tr.C.Sub(mid)
			v := a.Dot(b.Cross(c)) / 6
			if v < -1e-9 {
				t.Errorf("%s: a side looks inwards", name)
				break
			}
			volume += v
		}
		if volume < 0.1 {
			t.Errorf("%s: volume %v", name, volume)
		}
	}
	// An outline with a corner that points inwards is filled exactly.
	for _, pts := range [][][2]float64{{{0, 0}, {2, 0}, {2, 1}, {1, 1}, {1, 2}, {0, 2}}, {{0, 2}, {1, 2}, {1, 1}, {2, 1}, {2, 0}, {0, 0}}} {
		var s solid
		s.slab(pts, 1, c, c)
		area := 0.0
		for _, tr := range s.tris {
			if n := tr.B.Sub(tr.A).Cross(tr.C.Sub(tr.A)); n.Y > 1e-9 {
				area += n.Y / 2
			}
		}
		if math.Abs(area-3) > 1e-9 {
			t.Errorf("an L of 3 has a top of %v", area)
		}
	}
}

const lighthouse = `
name A lighthouse
box 0 0 0 1 1 1 #808080
box 2 0 0 1 1 1 #808080 watch=src
box -2 0 0 .5 1 .5 #808080 grow=src
box -3 0 0 .5 1 .5 #808080 grow=docs
box 0 0 3 .1 .1 .1 #808080 repeat=9:.2,0,0 count=docs
ball 0 2 0 .3 #ffffff glow=1 show=serving
box 0 1 0 .5 .1 .1 #ff0000 spin=.25 on=busy
`

func TestLive(t *testing.T) {
	now := time.Now()
	m, err := New(lighthouse, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := now.Add(-time.Hour)
	files := []scene3d.File{{Rel: "src/a.go", Size: 60000, Mod: old}, {Rel: "docs/a.md", Size: 100, Mod: old}, {Rel: "docs/b.md", Size: 100, Mod: old}, {Rel: "srcs/c", Size: 9, Mod: now}}
	m.Files(files, now)
	if n := len(m.still.Tris) / 12; n != 5 { // the first box, two that grow, and two files
		t.Errorf("%d boxes stand still, want 5", n)
	}
	if a, b := m.growth("src"), m.growth("docs"); a <= b {
		t.Errorf("src stands %v tall, docs %v", a, b)
	}
	if m.Files(files, now) || m.Glowing(now, Live{}) {
		t.Error("the same files changed the model")
	}
	quiet := len(m.Meshes(now, Live{}))
	files[0].Mod = now
	if !m.Files(files, now) || !m.Glowing(now, Live{}) {
		t.Error("a save does not light its part")
	}
	lit := 0
	for _, ms := range m.Meshes(now, Live{}) {
		for _, tr := range ms.Tris {
			if tr.Mat.Emissive > 0.2 {
				lit++
			}
		}
	}
	if lit != 12 {
		t.Errorf("%d triangles are lit, want the 12 of one box", lit)
	}
	if m.Glowing(now.Add(2*time.Minute), Live{}) {
		t.Error("still lit after two minutes")
	}

	// The lamp comes softly when something is served, and the bar turns while an
	// agent works.
	at := func() vec { return m.pieces[len(m.pieces)-1].out.Tris[0].A }
	before := at()
	if !m.Changing(Live{Serving: true, Busy: true}) {
		t.Error("nothing is about to change")
	}
	for i := range 60 {
		now = now.Add(50 * time.Millisecond)
		ms := m.Meshes(now, Live{Serving: true, Busy: true})
		if i == 59 && len(ms) != quiet+1 {
			t.Errorf("%d parts while serving, %d before", len(ms), quiet)
		}
	}
	if m.Changing(Live{Serving: true, Busy: true}) {
		t.Error("never comes to rest")
	}
	if at() == before {
		t.Error("the bar does not turn")
	}
	for range 60 {
		now = now.Add(50 * time.Millisecond)
		m.Meshes(now, Live{})
	}
	before = at()
	m.Meshes(now.Add(50*time.Millisecond), Live{})
	if at() != before {
		t.Error("the bar turns without an agent")
	}
	b := m.Bounds()
	for _, r := range b.Reach {
		if r > 1 || b.High-b.Low > 2 {
			t.Fatalf("it does not fit: %+v", b)
		}
	}
}

func TestPictureStaysInside(t *testing.T) {
	dir := t.TempDir()
	project := filepath.Join(dir, "project")
	os.Mkdir(project, 0o755)
	im := image.NewNRGBA(image.Rect(0, 0, 600, 30))
	im.Set(0, 0, color.NRGBA{R: 255, A: 255})
	for _, p := range []string{filepath.Join(dir, "outside.png"), filepath.Join(project, "logo.png")} {
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(f, im)
		f.Close()
	}
	os.Symlink("../outside.png", filepath.Join(project, "link.png"))
	if _, err := New("pic 0 0 0 2 1 file=logo.png", project); err != nil {
		t.Error(err)
	}
	for _, p := range []string{"link.png", "../outside.png", filepath.Join(dir, "outside.png")} {
		if _, err := New("pic 0 0 0 2 1 file="+p, project); err == nil {
			t.Errorf("%s was read", p)
		}
	}
}
