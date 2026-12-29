package ui

import (
	"context"
	"fmt"
	"image"
	"math"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"context-render/internal/config"
	"context-render/internal/live"
	"context-render/internal/project"
	"context-render/internal/render"
	"context-render/internal/sanitize"
	"context-render/internal/scene3d"
	"context-render/internal/stage"
)

const (
	filesEvery = 2 * time.Second
	liveEvery  = 3 * time.Second
	powerEvery = 5 * time.Second // also notices the lock screen
	slowly     = 3               // times as long between looks on battery

	fastFPS   = 24
	slowFrame = time.Second / 10 // on battery
	calmFrame = time.Second / 2  // not spinning, but something glows

	// SaverPercent is the battery level at which the model stops spinning.
	SaverPercent = 30
)

// activity is what runs in one project.
type activity struct {
	agents  []live.Agent
	servers []live.Server
}

// show is the moving part of the sidebar: the model and what is running.
type show struct {
	stage  *stage.Stage // of the selected project
	path   string       // that project
	active map[string]activity
	power  live.Power

	support tea.ImageSupportMsg
	frame   image.Image
	number  int // of the frame, so that the terminal gets each one once
	share   share
	shared  bool // the terminal holds a picture of this project

	paused bool // by the user
	force  bool // spin even when the battery is low
	hidden bool // the tab is out of sight

	frameBusy, filesBusy, liveBusy bool
	waiting                        bool // a frameTick is on its way
	// Only the newest tick counts, so that looking early does not start a
	// second round of looks.
	filesRound, liveRound int
}

type (
	frameTick struct{}
	frameMsg  struct {
		path string
		im   *image.NRGBA
		seq  string // shows a picture in shared memory, instead of im
		took time.Duration
	}
	filesTick struct{ round int }
	filesMsg  struct {
		path    string
		changed bool
	}
	liveTick  struct{ round int }
	liveMsg   map[string]activity
	powerTick struct{}
	powerMsg  live.Power
)

func (s *show) caption(path string) (stage.Info, bool) {
	if s.stage == nil || s.path != path {
		return stage.Info{}, false
	}
	return s.stage.Info()
}

// saving reports whether the battery is too low to spin the model.
func (s *show) saving() bool {
	return s.power.Battery && s.power.Percent <= SaverPercent && !s.force
}

func (s *show) spins() bool { return !s.paused && !s.saving() }

func (m *Model) startShow() tea.Cmd {
	cmds := []tea.Cmd{m.look(), m.enter(), m.checkPower()}
	if !m.cfg.No3D {
		cmds = append(cmds, tea.RequestImageSupport)
	}
	return tea.Batch(cmds...)
}

// enter puts the selected project on stage.
func (m *Model) enter() tea.Cmd {
	if m.cfg.No3D || m.selected == "" || m.show.path == m.selected && m.show.stage != nil {
		return nil
	}
	i := indexOf(m.projects, m.selected)
	if i < 0 {
		return nil
	}
	p := m.projects[i]
	m.show.stage = stage.New(StageOptions(p, m.modelOverride(p.Name)))
	m.show.path, m.show.frame, m.show.shared = p.Path, nil, false
	m.tellStage()
	return m.readFiles()
}

// ModelFiles lists where a model of a project can be: the user's own, then one
// that comes with the project.
func ModelFiles(name, dir string) []string {
	return []string{
		filepath.Join(filepath.Dir(config.Path()), "models", filepath.Base(name)+".model"),
		filepath.Join(dir, ".ctx.model"),
	}
}

// StageOptions describes a project to the stage.
func StageOptions(p project.Project, override string) stage.Options {
	return stage.Options{
		Name: p.Name, Path: p.Path, Override: override, Models: ModelFiles(p.Name, p.Path),
		Accent: scene3d.Accent(scene3d.Hint{Name: p.Name}),
		Fallback: func() scene3d.Scene {
			d := project.Load(p.Path)
			return scene3d.Classify(scene3d.Hint{Name: p.Name, Path: p.Path, Purpose: d.Purpose, Readme: d.Readme})
		},
	}
}

func (m *Model) tellStage() bool {
	if m.show.stage == nil {
		return false
	}
	a := m.show.active[m.show.path]
	return m.show.stage.SetLive(a.agents, len(a.servers) > 0)
}

// away reports whether nobody can see the sidebar. Then it only checks whether
// that is still so.
func (s *show) away() bool { return s.hidden || s.power.Locked }

// wake starts everything again that rests while the sidebar is out of sight.
func (m *Model) wake() tea.Cmd {
	cmds := []tea.Cmd{m.readFiles(), m.look(), m.nextFrame(0), m.loadPage(), m.loadGit()}
	if m.stale && !m.scanBusy {
		m.stale, m.scanBusy = false, true
		cmds = append(cmds, m.scan())
	}
	return tea.Batch(cmds...)
}

func (m *Model) readFiles() tea.Cmd {
	st, path := m.show.stage, m.show.path
	if st == nil || m.show.filesBusy {
		return nil
	}
	m.show.filesBusy = true
	return func() tea.Msg { return filesMsg{path, st.Refresh(context.Background())} }
}

// look finds the agents and servers of every project.
func (m *Model) look() tea.Cmd {
	if m.show.liveBusy {
		return nil
	}
	m.show.liveBusy = true
	projects := m.projects
	return func() tea.Msg { return liveMsg(assign(projects, live.Scan(context.Background()))) }
}

func assign(projects []project.Project, st live.State) map[string]activity {
	out := map[string]activity{}
	where := map[string]int{}
	find := func(dir string) int {
		i, ok := where[dir]
		if !ok {
			i = project.Containing(projects, dir)
			where[dir] = i
		}
		return i
	}
	for _, a := range st.Agents {
		if i := find(a.Cwd); i >= 0 {
			x := out[projects[i].Path]
			x.agents = append(x.agents, a)
			out[projects[i].Path] = x
		}
	}
	for _, s := range st.Servers {
		if i := find(s.Cwd); i >= 0 {
			x := out[projects[i].Path]
			x.servers = append(x.servers, s)
			out[projects[i].Path] = x
		}
	}
	return out
}

func (m *Model) checkPower() tea.Cmd {
	return func() tea.Msg { return powerMsg(live.CheckPower(context.Background())) }
}

// pace stretches a pause while the computer runs on battery.
func (m *Model) pace(d time.Duration) time.Duration {
	if m.show.power.Battery {
		return d * slowly
	}
	return d
}

// onStage reports whether the picture is on screen at all.
func (m *Model) onStage() bool {
	rows := m.visualRows()
	return rows > 0 && !m.show.away() && m.show.stage != nil && m.show.path == m.selected &&
		m.show.support.Protocol != tea.ImageProtocolAuto && m.pageTop < rows+4
}

// nextFrame takes a picture after a pause, unless one is on its way.
func (m *Model) nextFrame(after time.Duration) tea.Cmd {
	if m.show.waiting || m.show.frameBusy || !m.onStage() {
		return nil
	}
	m.show.waiting = true
	if after <= 0 {
		return func() tea.Msg { return frameTick{} }
	}
	return every(after, frameTick{})
}

func (m *Model) takeFrame() tea.Cmd {
	sup := m.show.support
	p := stage.Picture{Spin: m.show.spins(), Plain: true}
	switch cols, rows := m.pageWidth(), m.visualRows(); sup.Protocol {
	case tea.ImageProtocolHalfBlocks:
		p.W, p.H = cols, rows*2
	case tea.ImageProtocolSixel:
		p.W, p.H = cols*sup.CellWidth, rows*sup.CellHeight
	default:
		p.W, p.H, p.Plain = cols*sup.CellWidth, rows*sup.CellHeight, false
	}
	// More pixels than this are not worth their time, or their power.
	most := 250_000.0
	if m.show.power.Battery {
		most = 150_000
	}
	if k := math.Sqrt(float64(p.W*p.H) / most); k > 1 {
		p.W, p.H = int(float64(p.W)/k), int(float64(p.H)/k)
	}
	st, path, sh, shared := m.show.stage, m.show.path, &m.show.share, m.show.share.ok
	cols, rows := m.pageWidth(), m.visualRows()
	m.show.frameBusy = true // so only one picture at a time uses sh
	return func() tea.Msg {
		at := time.Now()
		if shared {
			if im, mem, seq := sh.picture(p.W, p.H, cols, rows); im != nil {
				defer mem.Close()
				p.Into = im
				if st.Take(p, at) == nil {
					seq = ""
				}
				return frameMsg{path: path, seq: seq, took: time.Since(at)}
			}
		}
		return frameMsg{path: path, im: st.Take(p, at), took: time.Since(at)}
	}
}

func (m *Model) updateShow(msg tea.Msg) tea.Cmd {
	s := &m.show
	switch msg := msg.(type) {
	case tea.ImageSupportMsg:
		s.support = msg
		if msg.Protocol == tea.ImageProtocolKitty {
			return tea.Batch(s.share.ask(), m.nextFrame(0))
		}
		return m.nextFrame(0)
	case uv.KittyGraphicsEvent:
		s.share.heard(msg.Options.ID, string(msg.Payload))
		return nil

	case frameTick:
		s.waiting = false
		if s.frameBusy || !m.onStage() {
			return nil
		}
		return m.takeFrame()
	case frameMsg:
		s.frameBusy = false
		var show tea.Cmd
		if msg.path == s.path {
			switch {
			case msg.seq != "":
				show, s.shared, s.frame = tea.Raw(msg.seq), true, nil
			case msg.im != nil:
				s.frame, s.shared = msg.im, false
				s.number++
			}
		}
		if s.stage == nil || msg.path != s.path {
			return m.nextFrame(0)
		}
		switch {
		case msg.im == nil && msg.seq == "":
			return nil // filesMsg brings the first one
		case !s.spins():
			// On a low battery only a change of shape is drawn to its end.
			if now := time.Now(); s.stage.Moving(now) || !s.saving() && s.stage.Restless(now) {
				return tea.Batch(show, m.nextFrame(calmFrame))
			}
			return show
		}
		pause := time.Second / fastFPS
		if m.cfg.FPS > 0 {
			pause = time.Second / time.Duration(m.cfg.FPS)
		}
		switch s.support.Protocol {
		case tea.ImageProtocolSixel, tea.ImageProtocolITerm2: // costly to send
			pause = max(pause, slowFrame)
		}
		if s.power.Battery {
			pause = max(pause, slowFrame)
		}
		return tea.Batch(show, m.nextFrame(max(pause-msg.took, time.Millisecond)))

	case filesTick:
		if msg.round != s.filesRound || s.away() {
			return nil
		}
		return m.readFiles()
	case filesMsg:
		s.filesBusy = false
		if msg.path != s.path {
			return m.readFiles()
		}
		s.filesRound++
		cmds := []tea.Cmd{every(m.pace(filesEvery), filesTick{s.filesRound})}
		if msg.changed {
			cmds = append(cmds, m.nextFrame(0))
		}
		return tea.Batch(cmds...)

	case liveTick:
		if msg.round != s.liveRound || s.away() {
			return nil
		}
		return m.look()
	case liveMsg:
		s.liveBusy = false
		s.active = msg
		s.liveRound++
		cmds := []tea.Cmd{every(m.pace(liveEvery), liveTick{s.liveRound})}
		if m.tellStage() {
			cmds = append(cmds, m.nextFrame(0))
		}
		return tea.Batch(cmds...)

	case powerTick:
		return m.checkPower()
	case powerMsg:
		was, wasAway := s.saving(), s.away()
		s.power = live.Power(msg)
		cmds := []tea.Cmd{every(powerEvery, powerTick{})}
		if !s.power.Battery || s.power.Percent > SaverPercent {
			s.force = false // ask again the next time it runs low
		}
		if wasAway && !s.away() {
			cmds = append(cmds, m.wake())
		}
		if now := s.saving(); now != was {
			if now && !s.paused {
				cmds = append(cmds, m.say(fmt.Sprintf("battery %d%%: 3D paused, p to spin", s.power.Percent)))
			}
			cmds = append(cmds, m.nextFrame(0))
		}
		return tea.Batch(cmds...)
	}
	return nil
}

func (m *Model) toggleSpin() tea.Cmd {
	if s := &m.show; s.spins() {
		s.paused, s.force = true, false
		return m.say("3D paused")
	} else {
		s.paused, s.force = false, true
	}
	return tea.Batch(m.say("3D spinning"), m.nextFrame(0))
}

// pictures returns the picture of the project, cut to the part of the page
// that is in view.
func (m *Model) pictures() []tea.Image {
	rows := m.visualRows()
	i := indexOf(m.projects, m.selected)
	if rows == 0 || m.show.frame == nil || m.show.path != m.selected || i < 0 || indexOf(m.visible(), m.selected) < 0 || m.width < 8 || m.height < 4 {
		return nil
	}
	list, pageRows := m.layout()
	page := m.page(m.projects[i])
	top := max(0, min(m.pageTop, len(render.Lines(page, m.pageWidth(), time.Now()))-pageRows))
	first := list + 2 // below the header, the list and the divider
	clip := image.Rect(0, first, m.pageWidth(), first+pageRows)
	return []tea.Image{{
		Image: m.show.frame, Key: "ctx-" + strconv.Itoa(m.show.number),
		Y: first + render.VisualRow(page, m.pageWidth()) - top, Width: m.pageWidth(), Height: rows,
		Fit: tea.FitStretch, Clip: &clip,
	}}
}

var toolNames = map[string]string{"claude": "Claude", "agy": "Antigravity", "codex": "Codex", "opencode": "OpenCode", "gemini": "Gemini"}

func paint(tool string) lipgloss.Style {
	c := stage.Colors[tool]
	return lipgloss.NewStyle().Foreground(lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)))
}

// mark is one agent in one character: it works, waits for you, or rests.
func mark(status string) string {
	switch status {
	case "waiting":
		return "?"
	case "idle":
		return "◇"
	}
	return "◆"
}

var urgency = map[string]int{"waiting": 3, "busy": 2, "": 1, "idle": 0}

// marks shows the agents of a project, one mark per tool.
func (s *show) marks(path string) string {
	best := map[string]string{}
	var order []string
	for _, a := range s.active[path].agents {
		old, ok := best[a.Tool]
		if !ok {
			order = append(order, a.Tool)
		}
		if !ok || urgency[a.Status] > urgency[old] {
			best[a.Tool] = a.Status
		}
	}
	slices.Sort(order)
	out := ""
	for _, t := range order {
		out += paint(t).Render(mark(best[t]))
	}
	return out
}

// liveLines says in words what the lights on the model mean.
func (m *Model) liveLines(dir string) []string {
	var out []string
	a := m.show.active[dir]
	type kind struct{ tool, status string }
	count := map[kind]int{}
	var kinds []kind
	for _, x := range a.agents {
		k := kind{x.Tool, x.Status}
		if count[k] == 0 {
			kinds = append(kinds, k)
		}
		count[k]++
	}
	slices.SortFunc(kinds, func(x, y kind) int {
		if d := urgency[y.status] - urgency[x.status]; d != 0 {
			return d
		}
		return strings.Compare(x.tool, y.tool)
	})
	for _, k := range kinds {
		status := map[string]string{"": "running", "waiting": "waiting for you"}[k.status]
		if status == "" {
			status = sanitize.Line(k.status)
		}
		l := paint(k.tool).Render(mark(k.status)+" "+toolNames[k.tool]) + " " + status
		if n := count[k]; n > 1 {
			l += " ×" + strconv.Itoa(n)
		}
		out = append(out, l)
	}
	if len(a.servers) > 0 {
		var ports, names []string
		for _, s := range a.servers {
			for _, p := range s.Ports {
				ports = append(ports, ":"+strconv.Itoa(p))
			}
			if len(s.Ports) == 0 {
				names = append(names, sanitize.Line(s.Name))
			}
		}
		out = append(out, render.Good.Render("● running ")+strings.Join(append(ports, names...), " "))
	}
	if in, ok := m.show.caption(dir); ok && in.Changed != "" {
		out = append(out, render.Dirty.Render("✎ ")+sanitize.Line(path.Base(in.Changed))+" "+render.Dim.Render(render.Ago(in.ChangedAt, time.Now())))
	}
	return out
}
