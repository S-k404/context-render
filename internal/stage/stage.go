// Package stage keeps the 3D model of one project up to date with what happens
// in it, and takes pictures of it.
package stage

import (
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"context-render/internal/live"
	"context-render/internal/scene3d"
	"context-render/internal/sculpt"
)

const (
	namesEvery = 8 * time.Second // the list of files; sizes and times are read every time
	spinSpeed  = 0.5             // radians per second
	justNow    = 90 * time.Second
	maxLights  = 8
	// A project counts as hardware when it has a part or board for every so
	// many source files.
	codePerPart = 12
)

// City is the name of the model made from a project's files, for the config.
const City = "city"

// Options describe a project to show.
type Options struct {
	Name, Path string
	Override   string   // "city", a built-in model or a 3D file; "" chooses
	Models     []string // model files made for this project; the first that exists is shown
	// Fallback is the model for a project without files.
	Fallback func() scene3d.Scene
	Accent   scene3d.RGB
}

// Info says in words what is on stage.
type Info struct {
	Problem     string // what is wrong with the project's model file
	Icon, Label string
	Changed     string    // file saved last, if that was just now
	ChangedAt   time.Time // when
}

type source struct {
	file string // slash path of a part or board
	mod  time.Time
	size int64
}

// Stage is safe for use from several goroutines.
type Stage struct {
	opt Options

	refresh sync.Mutex // one Refresh at a time
	names   []string
	listed  time.Time
	broken  map[source]bool

	mu      sync.Mutex // guards the rest
	src     source
	mesh    *scene3d.Mesh // part or board
	scene   *scene3d.Scene
	city    *scene3d.City
	model   *sculpt.Model
	modelAt source
	problem string         // with the project's model file
	bounds  scene3d.Bounds // where the picture is heading
	view    scene3d.Bounds // what is in the picture now
	info    Info
	ready   bool
	fresh   bool // no picture of this model was taken yet
	tilt    float64
	agents  []live.Agent
	angles  map[int]float64 // of the agents' lights
	ring    float64
	serving bool
	angle   float64
	held    bool // turned by hand: do not sway
	last    time.Time
}

func New(opt Options) *Stage {
	return &Stage{opt: opt, broken: map[source]bool{}, angles: map[int]float64{}, angle: 0.6}
}

func isBoard(name string) bool { return strings.EqualFold(path.Ext(name), ".kicad_pcb") }

func isShape(name string) bool {
	return isBoard(name) || scene3d.PartExts[strings.ToLower(path.Ext(name))]
}

// Shapes lists the parts and boards among files, the one changed last first.
func Shapes(files []scene3d.File) []scene3d.File {
	var out []scene3d.File
	for _, f := range files {
		if isShape(f.Rel) && f.Size > 0 {
			out = append(out, f)
		}
	}
	slices.SortStableFunc(out, func(a, b scene3d.File) int {
		if c := b.Mod.Compare(a.Mod); c != 0 {
			return c
		}
		return int(max(-1, min(1, b.Size-a.Size)))
	})
	return out
}

// Files reads the project's files as they are now.
func (s *Stage) Files(ctx context.Context) []scene3d.File {
	if s.names == nil || time.Since(s.listed) > namesEvery {
		s.names, s.listed = live.Names(ctx, s.opt.Path), time.Now()
		if s.names == nil {
			s.names = []string{}
		}
	}
	return live.Stat(s.opt.Path, s.names)
}

// Refresh looks at the project's files and changes the model to match. It
// reports whether there is something new to see.
func (s *Stage) Refresh(ctx context.Context) bool {
	s.refresh.Lock()
	defer s.refresh.Unlock()
	files := s.Files(ctx)
	now := time.Now()
	info := newest(files, now)

	if changed, ok := s.showModel(files, info, now); ok {
		return changed
	}
	want, shapes := s.choose(files)
	if want == City {
		return s.showCity(files, info, now)
	}
	if want != "" {
		return s.showScene(info)
	}
	for _, f := range shapes[:min(len(shapes), 12)] {
		src := source{f.Rel, f.Mod, f.Size}
		s.mu.Lock()
		same := s.src == src && s.mesh != nil
		if same {
			changed := s.info.Changed != info.Changed
			s.info.Changed, s.info.ChangedAt = info.Changed, info.ChangedAt
			s.mu.Unlock()
			return changed
		}
		held := s.src.file == f.Rel && s.mesh != nil
		s.mu.Unlock()
		if s.broken[src] {
			continue
		}
		full := filepath.Join(s.opt.Path, filepath.FromSlash(f.Rel))
		if filepath.IsAbs(f.Rel) {
			full = f.Rel
		}
		load := func() (scene3d.Mesh, error) { return scene3d.LoadPart(full, s.opt.Accent) }
		if isBoard(f.Rel) {
			load = func() (scene3d.Mesh, error) { return scene3d.LoadBoard(full) }
		}
		m, err := load()
		if err != nil {
			if held && now.Sub(f.Mod) < 5*time.Second {
				return false // probably still being written: keep the old model
			}
			s.broken[src] = true
			continue
		}
		info.Icon, info.Label = "◭", path.Base(f.Rel)
		tilt := 0.38
		if isBoard(f.Rel) {
			info.Icon, tilt = "▣", 0.2
		}
		s.mu.Lock()
		s.put(info, tilt, scene3d.Measure(m))
		s.src, s.mesh = src, &m
		s.mu.Unlock()
		return true
	}
	return s.showCity(files, info, now)
}

// choose decides what kind of model to show: a named one, or "" for the first
// of shapes that can be read.
func (s *Stage) choose(files []scene3d.File) (string, []scene3d.File) {
	if ov := strings.TrimSpace(s.opt.Override); ov != "" {
		if isShape(ov) {
			full := ov
			if !filepath.IsAbs(ov) {
				full = filepath.Join(s.opt.Path, ov)
			}
			if fs := live.Stat("", []string{full}); len(fs) == 1 {
				rel := filepath.ToSlash(ov)
				return "", []scene3d.File{{Rel: rel, Size: fs[0].Size, Mod: fs[0].Mod}}
			}
		}
		if _, ok := scene3d.Builtin(strings.ToLower(ov), s.opt.Accent); ok {
			return ov, nil
		}
		if strings.EqualFold(ov, City) {
			return City, nil
		}
	}
	if len(files) == 0 {
		return "none", nil
	}
	shapes := Shapes(files)
	code := 0
	for _, f := range files {
		if scene3d.IsCode(f.Rel) {
			code++
		}
	}
	if len(shapes) == 0 || code > codePerPart*len(shapes) {
		return City, nil
	}
	return "", shapes
}

func newest(files []scene3d.File, now time.Time) Info {
	var in Info
	for _, f := range files {
		if f.Mod.After(in.ChangedAt) && f.Mod.Before(now.Add(time.Minute)) {
			in.Changed, in.ChangedAt = f.Rel, f.Mod
		}
	}
	if now.Sub(in.ChangedAt) > justNow {
		return Info{}
	}
	return in
}

// put starts a new model. s.mu is held.
func (s *Stage) put(info Info, tilt float64, b scene3d.Bounds) {
	s.info, s.tilt, s.bounds = info, tilt, b
	s.mesh, s.scene, s.city, s.src, s.model = nil, nil, nil, source{}, nil
	s.ready, s.fresh = true, true
}

func (s *Stage) showCity(files []scene3d.File, info Info, now time.Time) bool {
	info.Icon, info.Label = "▦", describe(files)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.city == nil {
		s.put(info, 0.5, scene3d.Bounds{})
		s.city = scene3d.NewCity()
	}
	changed := s.city.Update(files, now)
	changed = changed || s.fresh || info != s.info
	s.info, s.bounds = info, s.city.Bounds()
	return changed
}

// showModel shows the model file that was made for this project, if there is
// one. One that cannot be read is told about, not hidden.
func (s *Stage) showModel(files []scene3d.File, info Info, now time.Time) (changed, ok bool) {
	for _, name := range s.opt.Models {
		st, err := os.Lstat(name)
		if err != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
			continue
		}
		src := source{name, st.ModTime(), st.Size()}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.modelAt != src {
			s.modelAt = src
			text, err := os.ReadFile(name)
			var m *sculpt.Model
			if err == nil {
				m, err = sculpt.New(string(text), s.opt.Path)
			}
			if err != nil {
				s.problem = filepath.Base(name) + ": " + err.Error()
			} else {
				s.problem = ""
				m.Files(files, now)
				s.put(info, m.Tilt(), m.Bounds())
				s.model = m
				changed = true
			}
		}
		if s.model == nil {
			return false, false
		}
		changed = s.model.Files(files, now) || changed
		info.Label = s.model.Name()
		if info.Label == "" {
			info.Label = describe(files)
		}
		changed = changed || info != s.info
		s.info, s.bounds = info, s.model.Bounds()
		return changed, true
	}
	return false, false
}

func (s *Stage) state() sculpt.Live {
	is := func(status string) bool {
		return slices.ContainsFunc(s.agents, func(a live.Agent) bool { return a.Status == status })
	}
	return sculpt.Live{Serving: s.serving, Busy: is("busy"), Waiting: is("waiting"), Agent: len(s.agents) > 0}
}

func (s *Stage) showScene(info Info) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scene != nil {
		return false
	}
	var sc scene3d.Scene
	if b, ok := scene3d.Builtin(strings.ToLower(s.opt.Override), s.opt.Accent); ok {
		sc = b
	} else {
		sc = s.opt.Fallback()
	}
	info.Icon, info.Label = sc.Icon, sc.Label
	var poses []scene3d.Mesh // its parts move: make room for all of it
	for i := range 24 {
		poses = append(poses, sc.Build(4*math.Pi*float64(i)/24))
	}
	s.put(info, sc.BaseTilt+0.08, scene3d.Measure(poses...))
	s.scene = &sc
	return true
}

// describe says how large a project is and what it is written in.
func describe(files []scene3d.File) string {
	bytes := map[string]int64{}
	for _, f := range files {
		if l := scene3d.Language(f.Rel); l != "" {
			bytes[l] += min(f.Size, 32<<10) + 2<<10 // one huge file does not make a language
		}
	}
	var langs []string
	for l := range bytes {
		langs = append(langs, l)
	}
	slices.SortFunc(langs, func(a, b string) int {
		if bytes[a] != bytes[b] {
			return int(max(-1, min(1, bytes[b]-bytes[a])))
		}
		return strings.Compare(a, b)
	})
	word := "files"
	if len(files) == 1 {
		word = "file"
	}
	out := fmt.Sprintf("%d %s", len(files), word)
	if len(langs) > 0 {
		out += " · " + strings.Join(langs[:min(len(langs), 2)], ", ")
	}
	return out
}

// SetLive tells which agents work in the project and whether something is
// served from it. It reports whether that changed.
func (s *Stage) SetLive(agents []live.Agent, serving bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.Equal(agents, s.agents) && serving == s.serving {
		return false
	}
	s.agents, s.serving = slices.Clone(agents), serving
	return true
}

// Info describes what is on stage. ok is false until the first Refresh.
func (s *Stage) Info() (Info, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	in := s.info
	in.Problem = s.problem
	return in, s.ready
}

// Turn sets how far the model is turned, in radians.
func (s *Stage) Turn(angle float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.angle, s.held = angle, true
}

// Restless reports whether the picture changes even when the model does not
// spin: a file glows, the city moves or an agent works.
func (s *Stage) Restless(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fresh || s.city != nil && (s.city.Moving(now) || s.city.Glowing(now)) || s.model != nil && s.model.Glowing(now, s.state()) {
		return true
	}
	return slices.ContainsFunc(s.agents, func(a live.Agent) bool { return a.Status == "busy" || a.Status == "waiting" })
}

// Moving reports whether the model is still changing shape.
func (s *Stage) Moving(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fresh || s.city != nil && s.city.Moving(now) || s.model != nil && s.model.Changing(s.state())
}

// Colors of the agents, by tool.
var Colors = map[string]scene3d.RGB{
	"claude":   {R: 226, G: 122, B: 82},
	"agy":      {R: 74, G: 138, B: 246},
	"codex":    {R: 110, G: 226, B: 190},
	"opencode": {R: 236, G: 206, B: 92},
	"gemini":   {R: 162, G: 122, B: 250},
}

// Picture says how to take a picture.
type Picture struct {
	W, H int
	Spin bool
	// Plain leaves out see-through parts, for terminals that cannot blend.
	Plain bool
	// Into is an empty picture of that size to draw on, or nil for a new one.
	Into *image.NRGBA
}

// Take draws the project as it is now. It returns nil before the first Refresh.
func (s *Stage) Take(p Picture, now time.Time) *image.NRGBA {
	s.mu.Lock()
	if !s.ready {
		s.mu.Unlock()
		return nil
	}
	dt := 0.0
	if !s.last.IsZero() {
		dt = min(max(now.Sub(s.last).Seconds(), 0), 0.25)
	}
	s.last = now
	if p.Spin {
		s.angle = math.Mod(s.angle+dt*spinSpeed, 2*math.Pi)
	}
	b := s.bounds
	radius := 0.0
	for _, r := range b.Reach {
		radius = max(radius, r)
	}
	turn := s.angle
	if s.model != nil && s.model.Sway() > 0 && !s.held {
		turn = s.model.Sway() * math.Sin(s.angle)
	}
	shot := scene3d.Shot{
		W: p.W, H: p.H, Samples: 2, RotY: turn, Tilt: s.tilt + 0.05*math.Sin(s.angle), Ground: !p.Plain, Into: p.Into,
	}
	if p.W < 200 {
		shot.Samples = 3
	}
	switch {
	case s.model != nil:
		shot.Meshes = append(shot.Meshes, s.model.Meshes(now, s.state())...)
		if s.model.Stand() {
			shot.Meshes = append(shot.Meshes, table(&b, radius, s.serving, now))
		}
	case s.city != nil:
		shot.Meshes = append(shot.Meshes, s.city.Mesh(now, s.serving))
	case s.scene != nil:
		shot.Meshes = append(shot.Meshes, s.scene.Build(s.angle*2), table(&b, radius, s.serving, now))
	case s.mesh != nil:
		shot.Meshes = append(shot.Meshes, *s.mesh, table(&b, radius, s.serving, now))
	}
	shot.Lights = s.lights(&b, radius, dt, now)
	if s.fresh {
		s.view, s.fresh = b, false
	}
	s.view = s.view.Toward(b, 1-math.Exp(-5*dt))
	view := s.view
	s.mu.Unlock()

	shot.Bounds = &view
	im := shot.Take()
	if p.Plain {
		for i := 3; i < len(im.Pix); i += 4 {
			if im.Pix[i] < 128 {
				im.Pix[i-3], im.Pix[i-2], im.Pix[i-1], im.Pix[i] = 0, 0, 0, 0
			} else {
				im.Pix[i] = 255
			}
		}
	}
	return im
}

// table is the round plate under a model. Its rim shines while something is
// served from the project.
func table(b *scene3d.Bounds, radius float64, serving bool, now time.Time) scene3d.Mesh {
	const thick = 0.05
	r := radius * 1.02
	y := b.Low - 0.02 - thick/2
	var m scene3d.Mesh
	m.AddCylinder(scene3d.Vec3{Y: y}, r, r, thick, 72, scene3d.Material{Color: scene3d.RGB{R: 44, G: 49, B: 63}, Specular: 0.4})
	rim := scene3d.Material{Color: scene3d.RGB{R: 70, G: 78, B: 98}, Specular: 0.5, TwoSided: true}
	if serving {
		pulse := 0.75 + 0.25*math.Sin(float64(now.UnixMilli()%600_000)/1000*2.2)
		rim = scene3d.Material{Color: scene3d.RGB{R: 64, G: 240, B: 170}, Emissive: pulse, TwoSided: true}
	}
	m.AddTorus(scene3d.Vec3{Y: y}, r, thick*0.42, 72, 6, rim)
	*b = b.Include(r, y, thick*0.6)
	return m
}

// lights places one light per agent on a ring above the model: working ones
// circle, idle ones rest, and ones that wait for an answer blink.
func (s *Stage) lights(b *scene3d.Bounds, radius, dt float64, now time.Time) []scene3d.Light {
	if len(s.agents) == 0 {
		return nil
	}
	const ball = 0.036
	secs := float64(now.UnixMilli()%600_000) / 1000
	ring, height := radius*0.72, b.High+0.1
	shown := s.agents[:min(len(s.agents), maxLights)]
	if slices.ContainsFunc(shown, func(a live.Agent) bool { return a.Status == "busy" }) {
		s.ring = math.Mod(s.ring+dt*0.7, 2*math.Pi)
	}
	var out []scene3d.Light
	seen := map[int]bool{}
	for i, a := range shown {
		want := s.ring + 2*math.Pi*float64(i)/float64(len(shown))
		at, ok := s.angles[a.PID]
		if !ok {
			at = want
		}
		// Glide to the new place when others come or go.
		at += math.Remainder(want-at, 2*math.Pi) * (1 - math.Exp(-3*dt))
		l := scene3d.Light{Color: Colors[a.Tool], Power: 0.55, Radius: ball}
		y := height
		switch a.Status {
		case "busy":
			l.Power = 0.9 + 0.1*math.Sin(secs*6+at)
			y += 0.025 * math.Sin(secs*2.4+float64(i))
		case "idle":
			l.Power = 0.3
		case "waiting":
			l.Power = 0.25 + 0.75*math.Pow(0.5+0.5*math.Sin(secs*4), 2)
			y += 0.04
		}
		at = math.Mod(at, 2*math.Pi)
		s.angles[a.PID] = at
		seen[a.PID] = true
		l.Pos = scene3d.Vec3{X: ring * math.Cos(at), Y: y, Z: ring * math.Sin(at)}
		out = append(out, l)
	}
	for pid := range s.angles {
		if !seen[pid] {
			delete(s.angles, pid)
		}
	}
	*b = b.Include(ring, height+0.02, ball*2.2)
	return out
}
