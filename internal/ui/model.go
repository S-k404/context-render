// Package ui is the sidebar itself. Everything that touches the disk, git or
// the terminal host runs in a command, off the UI loop.
package ui

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"context-render/internal/config"
	"context-render/internal/gitinfo"
	"context-render/internal/host"
	"context-render/internal/project"
	"context-render/internal/render"
)

const (
	followEvery  = 2 * time.Second
	lostEvery    = 10 * time.Second
	refreshEvery = 4 * time.Second
	rescanEvery  = 45 * time.Second // asks git about every project
	fitEvery     = 300 * time.Millisecond
	signalEvery  = 350 * time.Millisecond
	statusFor    = 5 * time.Second
)

type Options struct {
	Config     config.Config
	Session    *host.Session // nil when the sidebar has no paired terminal
	Tabs       Tabber        // opens tabs when there is no pair; may be nil
	Fitter     *Fitter       // nil unless the pane must be shrunk after opening
	Cwd        string        // folder to select first
	SignalPath string        // optional file written by hooks to switch projects without stealing focus
	Warning    string
}

// Tabber is the part of a host that an unpaired sidebar may use.
type Tabber interface {
	NewTab(ctx context.Context, dir string, argv []string) error
}

type page struct {
	details project.Details
	md      []string
	width   int // width the Markdown was rendered for
}

type Model struct {
	cfg        config.Config
	session    *host.Session
	tabs       Tabber
	fitter     *Fitter
	cwd        string
	signalPath string
	signalMod  time.Time

	projects []project.Project
	git      map[string]gitinfo.Info
	pages    map[string]page
	selected string // project path

	follow, lost, filtering bool
	// Following means going where the shell goes. shellAt is where it was last;
	// a project that an agent was started for stays selected until it moves.
	shellAt          string
	atKnown          bool
	rejoin           bool // go to the shell's project even if it did not move
	stale            bool // the project list was not read while nobody could see it
	filter           string
	width, height    int
	listTop, pageTop int

	show show

	// At most one of each is in flight.
	pageBusy, gitBusy, scanBusy, pollBusy, actionBusy, fitting bool

	status   string
	statusID int
}

type (
	scanMsg struct {
		projects []project.Project
		git      map[string]gitinfo.Info
	}
	gitMsg struct {
		path string
		info gitinfo.Info
	}
	pageMsg struct {
		path string
		page page
	}
	cwdMsg struct {
		path   string // project holding the shell's folder, or ""
		hidden bool   // the tab is out of sight
		err    error
	}
	signalMsg struct {
		dir    string
		source string
		mod    time.Time
	}
	actionMsg struct {
		text string
		err  error
	}
	followTick  struct{}
	refreshTick struct{}
	rescanTick  struct{}
	fitTick     struct{}
	signalTick  struct{}
	clearStatus struct{ id int }
	nudged      struct{ err error }
)

func New(o Options) *Model {
	m := &Model{
		cfg: o.Config, session: o.Session, fitter: o.Fitter, cwd: o.Cwd, signalPath: o.SignalPath,
		git: map[string]gitinfo.Info{}, pages: map[string]page{},
		follow: o.Session != nil, status: o.Warning, scanBusy: true, pollBusy: o.Session != nil,
	}
	if o.SignalPath != "" {
		if st, err := os.Stat(o.SignalPath); err == nil {
			m.signalMod = st.ModTime()
		}
	}
	if o.Session != nil {
		m.tabs = o.Session
	} else {
		m.tabs = o.Tabs
	}
	m.projects = project.Scan(o.Config.Roots, o.Config.Ignore)
	if i := project.Containing(m.projects, o.Cwd); i >= 0 {
		m.selected = m.projects[i].Path
	} else if len(m.projects) > 0 {
		m.selected = m.projects[0].Path
	}
	return m
}

func every(d time.Duration, msg tea.Msg) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return msg })
}

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.scan(), every(refreshEvery, refreshTick{}), every(rescanEvery, rescanTick{})}
	if m.session != nil {
		cmds = append(cmds, m.poll())
	}
	if m.signalPath != "" {
		cmds = append(cmds, every(signalEvery, signalTick{}))
	}
	return tea.Batch(append(cmds, m.startShow())...)
}

func (m *Model) scan() tea.Cmd {
	cfg := m.cfg
	return func() tea.Msg {
		ps := project.Scan(cfg.Roots, cfg.Ignore)
		dirs := make([]string, len(ps))
		for i, p := range ps {
			dirs[i] = p.Path
		}
		return scanMsg{ps, gitinfo.All(context.Background(), dirs)}
	}
}

func (m *Model) poll() tea.Cmd {
	s, projects := m.session, m.projects
	return func() tea.Msg {
		dir, hidden, err := s.Look(context.Background())
		if err != nil {
			return cwdMsg{err: err}
		}
		if i := project.Containing(projects, dir); i >= 0 {
			return cwdMsg{path: projects[i].Path, hidden: hidden}
		}
		return cwdMsg{hidden: hidden}
	}
}

// pageWidth leaves one column free at the right edge.
func (m *Model) pageWidth() int { return max(m.width-1, 0) }

// modelOverride looks up a configured 3D model override by exact or lower-case
// project name.
func (m *Model) modelOverride(name string) string {
	if len(m.cfg.Models) == 0 {
		return ""
	}
	if v, ok := m.cfg.Models[name]; ok {
		return v
	}
	low := strings.ToLower(name)
	for k, v := range m.cfg.Models {
		if strings.ToLower(k) == low {
			return v
		}
	}
	return ""
}

// loadPage reads the selected project, unless a load is already running; the
// running one starts the next when it finishes.
func (m *Model) loadPage() tea.Cmd {
	if m.pageBusy || m.selected == "" || m.width == 0 {
		return nil
	}
	m.pageBusy = true
	path, width, old := m.selected, m.pageWidth(), m.pages[m.selected]
	return func() tea.Msg {
		d := project.Load(path)
		p := page{details: d, width: width}
		if old.width == width && old.details.Readme == d.Readme {
			p.md = old.md
		} else {
			p.md = render.Markdown(d.Readme, width)
		}
		return pageMsg{path, p}
	}
}

func (m *Model) loadGit() tea.Cmd {
	if m.gitBusy || m.selected == "" {
		return nil
	}
	m.gitBusy = true
	path := m.selected
	return func() tea.Msg { return gitMsg{path, gitinfo.Full(context.Background(), path)} }
}

func (m *Model) choose(path string) tea.Cmd {
	if path == "" || path == m.selected {
		return nil
	}
	m.selected, m.pageTop = path, 0
	m.showSelected()
	return tea.Batch(m.loadPage(), m.loadGit(), m.enter())
}

// visible is the project list after filtering.
func (m *Model) visible() []project.Project {
	if m.filter == "" {
		return m.projects
	}
	want := strings.ToLower(m.filter)
	var out []project.Project
	for _, p := range m.projects {
		if strings.Contains(strings.ToLower(p.Name), want) {
			out = append(out, p)
		}
	}
	return out
}

func indexOf(ps []project.Project, path string) int {
	return slices.IndexFunc(ps, func(p project.Project) bool { return p.Path == path })
}

// layout divides the height: a header line, the list, a divider, the page and
// a footer line.
func (m *Model) layout() (list, pageRows int) {
	body := max(m.height-3, 0)
	maxList := max(body*2/5, min(body, 3))
	if !m.cfg.No3D && body >= 18 {
		maxList = min(max(body/3, 3), 12)
	}
	list = min(max(len(m.visible()), 1), maxList)
	return list, body - list
}

func (m *Model) visualRows() int {
	if m.cfg.No3D || m.pageWidth() < 16 {
		return 0
	}
	_, pageRows := m.layout()
	if pageRows < 10 {
		return 0
	}
	return min(max(pageRows*2/5, 7), 15)
}

func (m *Model) checkSignal() tea.Cmd {
	path, last := m.signalPath, m.signalMod
	return func() tea.Msg {
		st, err := os.Stat(path)
		if err != nil || !st.ModTime().After(last) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		dir, src, _ := strings.Cut(strings.TrimSpace(string(data)), "\n")
		return signalMsg{dir: strings.TrimSpace(dir), source: strings.TrimSpace(src), mod: st.ModTime()}
	}
}

// showSelected scrolls the list so that the selection is on screen.
func (m *Model) showSelected() {
	rows, _ := m.layout()
	vis := m.visible()
	i := indexOf(vis, m.selected)
	if i >= 0 && i < m.listTop {
		m.listTop = i
	}
	if i >= m.listTop+rows {
		m.listTop = i - rows + 1
	}
	m.listTop = max(0, min(m.listTop, len(vis)-rows))
}

func (m *Model) pageLines() []string {
	i := indexOf(m.projects, m.selected)
	if i < 0 || indexOf(m.visible(), m.selected) < 0 {
		return nil
	}
	page := m.page(m.projects[i])
	lines := render.Lines(page, m.pageWidth(), time.Now())
	if m.show.shared && m.show.path == m.selected && page.Visual > 0 {
		copy(lines[render.VisualRow(page, m.pageWidth()):], m.show.share.rows(m.pageWidth(), page.Visual))
	}
	return lines
}

func (m *Model) page(p project.Project) render.Page {
	pg, ok := m.pages[p.Path]
	out := render.Page{
		Name: p.Name, Path: p.Path, Details: pg.details, Loaded: ok,
		Markdown: pg.md, Git: m.git[p.Path], Live: m.liveLines(p.Path),
	}
	if out.Visual = m.visualRows(); out.Visual > 0 {
		out.VisualCaption = " " // keeps its line while the model loads
		if in, ok := m.show.caption(p.Path); ok {
			out.VisualCaption = in.Label
			if in.Problem != "" {
				out.VisualCaption = in.Problem
			}
		}
	}
	return out
}

func (m *Model) scroll(n int) {
	_, rows := m.layout()
	m.pageTop = max(0, min(m.pageTop+n, len(m.pageLines())-rows))
}

// step moves the selection by hand, which ends following.
func (m *Model) step(n int) tea.Cmd {
	m.follow = false
	vis := m.visible()
	if len(vis) == 0 {
		return nil
	}
	i := indexOf(vis, m.selected)
	if i < 0 {
		return m.choose(vis[0].Path)
	}
	return m.choose(vis[max(0, min(i+n, len(vis)-1))].Path)
}

func (m *Model) setFilter(f string) tea.Cmd {
	m.filter, m.listTop = f, 0
	vis := m.visible()
	if len(vis) > 0 && indexOf(vis, m.selected) < 0 {
		return m.choose(vis[0].Path)
	}
	m.showSelected()
	return nil
}

func (m *Model) say(text string) tea.Cmd {
	m.status = text
	m.statusID++
	return every(statusFor, clearStatus{m.statusID})
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.showSelected()
		m.scroll(0)
		cmds := []tea.Cmd{}
		if m.pages[m.selected].width != m.pageWidth() {
			cmds = append(cmds, m.loadPage())
		}
		if _, ok := m.git[m.selected]; !ok || m.git[m.selected].Hash == "" {
			cmds = append(cmds, m.loadGit())
		}
		if m.fitter != nil && !m.fitter.Done() && !m.fitting {
			m.fitting = true
			cmds = append(cmds, every(fitEvery, fitTick{}))
		}
		return m, tea.Batch(append(cmds, m.enter(), m.nextFrame(0))...)

	case tea.ImageSupportMsg, uv.KittyGraphicsEvent, frameTick, frameMsg, filesTick, filesMsg, liveTick, liveMsg, powerTick, powerMsg:
		return m, m.updateShow(msg)

	case signalTick:
		if m.signalPath == "" {
			return m, nil
		}
		return m, tea.Batch(every(signalEvery, signalTick{}), m.checkSignal())

	case signalMsg:
		if msg.mod.After(m.signalMod) {
			m.signalMod = msg.mod
		}
		if msg.dir == "" {
			return m, nil
		}
		var cmds []tea.Cmd
		if i := project.Containing(m.projects, msg.dir); i >= 0 {
			m.follow = true
			cmds = append(cmds, m.setFilter(""), m.choose(m.projects[i].Path))
			if msg.source != "" {
				cmds = append(cmds, m.say("loaded in "+msg.source))
			}
		} else if !m.scanBusy {
			// Brand-new project folder not scanned yet: rescan now.
			m.scanBusy = true
			cmds = append(cmds, m.scan())
		}
		return m, tea.Batch(cmds...)

	case fitTick:
		n := m.fitter.Step(m.width)
		if n == 0 {
			m.fitting = false
			return m, nil
		}
		s := m.session
		return m, func() tea.Msg { return nudged{s.Resize(context.Background(), n)} }
	case nudged:
		if msg.err != nil {
			m.fitting, m.fitter = false, nil
			return m, m.say("could not resize the sidebar")
		}
		return m, every(fitEvery, fitTick{})

	case scanMsg:
		m.scanBusy = false
		m.projects = msg.projects
		for path, in := range msg.git {
			// Keep the commit details that only the selected project loads.
			old := m.git[path]
			in.Hash, in.When, in.Author, in.Subject = old.Hash, old.When, old.Author, old.Subject
			m.git[path] = in
		}
		var cmd tea.Cmd
		if vis := m.visible(); len(vis) > 0 && indexOf(m.projects, m.selected) < 0 {
			cmd = m.choose(vis[0].Path)
		}
		m.showSelected()
		return m, cmd
	case rescanTick:
		cmds := []tea.Cmd{every(rescanEvery, rescanTick{})}
		if m.show.away() {
			m.stale = true
			return m, tea.Batch(cmds...)
		}
		if !m.scanBusy {
			m.scanBusy = true
			cmds = append(cmds, m.scan())
		}
		return m, tea.Batch(cmds...)
	case refreshTick:
		if m.show.away() {
			return m, every(refreshEvery, refreshTick{}) // wake reads everything again
		}
		return m, tea.Batch(every(refreshEvery, refreshTick{}), m.loadPage(), m.loadGit())

	case pageMsg:
		m.pageBusy = false
		// A result for a project that is no longer selected is dropped.
		if msg.path != m.selected {
			return m, m.loadPage()
		}
		m.pages[msg.path] = msg.page
		m.scroll(0)
		if msg.page.width != m.pageWidth() {
			return m, m.loadPage()
		}
		return m, nil
	case gitMsg:
		m.gitBusy = false
		if msg.path != m.selected {
			return m, m.loadGit()
		}
		m.git[msg.path] = msg.info
		return m, nil

	case followTick:
		if m.session == nil || m.pollBusy {
			return m, nil
		}
		if m.show.power.Locked {
			return m, every(followEvery, followTick{})
		}
		m.pollBusy = true
		return m, m.poll()
	case cwdMsg:
		m.pollBusy = false
		m.lost = msg.err != nil
		wasAway := m.show.away()
		m.show.hidden = msg.hidden
		wait := followEvery
		if m.lost {
			wait = lostEvery
		}
		var cmd tea.Cmd
		if msg.err == nil {
			moved := m.atKnown && msg.path != m.shellAt || !m.atKnown && m.selected == ""
			m.shellAt, m.atKnown = msg.path, true
			if m.follow && (moved || m.rejoin) {
				cmd = m.choose(msg.path)
			}
			m.rejoin = false
		}
		if wasAway && !m.show.away() {
			cmd = tea.Batch(cmd, m.wake())
		}
		return m, tea.Batch(cmd, every(wait, followTick{}))

	case actionMsg:
		m.actionBusy = false
		if msg.err != nil {
			return m, m.say(msg.err.Error())
		}
		if msg.text == "" {
			return m, nil
		}
		return m, m.say(msg.text)
	case clearStatus:
		if msg.id == m.statusID {
			m.status = ""
		}
		return m, nil

	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft {
			return m, nil
		}
		rows, _ := m.layout()
		vis := m.visible()
		if i := m.listTop + msg.Y - 1; msg.Y >= 1 && msg.Y <= rows && i < len(vis) {
			m.follow = false
			return m, m.choose(vis[i].Path)
		}
		return m, nil
	case tea.MouseWheelMsg:
		n := 0
		switch msg.Button {
		case tea.MouseWheelUp:
			n = -1
		case tea.MouseWheelDown:
			n = 1
		}
		if rows, _ := m.layout(); msg.Y <= rows {
			return m, m.step(n)
		}
		m.scroll(3 * n)
		return m, m.nextFrame(0)

	case tea.KeyPressMsg:
		return m.key(msg)
	}
	return m, nil
}

// Close lets go of the memory that pictures were shared through. It is safe to
// call at any time.
func (m *Model) Close() { m.show.share.free() }

// quit closes the sidebar and takes its picture out of the terminal.
func (m *Model) quit() tea.Cmd {
	if seq := m.show.share.end(); seq != "" {
		return tea.Sequence(tea.Raw(seq), tea.Quit)
	}
	return tea.Quit
}

func (m *Model) key(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	_, rows := m.layout()
	switch key {
	case "ctrl+c":
		return m, m.quit()
	case "up":
		return m, m.step(-1)
	case "down":
		return m, m.step(1)
	case "pgup", "ctrl+u":
		m.scroll(-max(rows/2, 1))
		return m, m.nextFrame(0)
	case "pgdown", "ctrl+d":
		m.scroll(max(rows/2, 1))
		return m, m.nextFrame(0)
	}
	if m.filtering {
		switch key {
		case "esc":
			m.filtering = false
			return m, m.setFilter("")
		case "enter":
			m.filtering = false
		case "backspace":
			if r := []rune(m.filter); len(r) > 0 {
				return m, m.setFilter(string(r[:len(r)-1]))
			}
		default:
			if msg.Text != "" {
				return m, m.setFilter(m.filter + msg.Text)
			}
		}
		return m, nil
	}
	switch key {
	case "q":
		return m, m.quit()
	case "j":
		return m, m.step(1)
	case "k":
		return m, m.step(-1)
	case "J":
		m.scroll(1)
		return m, m.nextFrame(0)
	case "K":
		m.scroll(-1)
		return m, m.nextFrame(0)
	case "space":
		m.scroll(max(rows-1, 1))
		return m, m.nextFrame(0)
	case "b":
		m.scroll(-max(rows-1, 1))
		return m, m.nextFrame(0)
	case "g", "home":
		m.pageTop = 0
		return m, m.nextFrame(0)
	case "G", "end":
		m.scroll(1 << 20)
	case "p":
		return m, m.toggleSpin()
	case "/":
		m.filtering, m.follow = true, false
	case "esc":
		return m, m.setFilter("")
	case "f":
		if m.session == nil {
			return m, m.say("no paired shell: start with `ctx` to follow")
		}
		m.follow, m.rejoin = true, true
		cmd := m.setFilter("")
		if !m.pollBusy {
			m.pollBusy = true
			cmd = tea.Batch(cmd, m.poll())
		}
		return m, cmd
	case "enter", "t", "e":
		return m.act(key)
	}
	return m, nil
}

// act runs enter, t or e on the selected project.
func (m *Model) act(key string) (tea.Model, tea.Cmd) {
	if m.actionBusy || indexOf(m.visible(), m.selected) < 0 {
		return m, nil
	}
	dir, s, tabs := m.selected, m.session, m.tabs
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return m, m.say("that folder is gone")
	}
	var run func() (string, error)
	switch key {
	case "enter":
		if s == nil {
			return m, m.say("no paired shell: start with `ctx` to use ⏎")
		}
		run = func() (string, error) { return s.GoTo(context.Background(), dir) }
	case "t":
		if tabs == nil {
			return m, m.say("no terminal host: cannot open a tab")
		}
		run = func() (string, error) { return "opened a new tab", tabs.NewTab(context.Background(), dir, nil) }
	case "e":
		argv, gui := Editor(m.cfg.Editor, os.Getenv, exec.LookPath)
		switch {
		case argv == nil:
			return m, m.say("no editor: set $EDITOR or `editor` in the config")
		case gui:
			run = func() (string, error) {
				cmd := exec.Command(argv[0], append(argv[1:], dir)...)
				if err := cmd.Start(); err != nil {
					return "", err
				}
				go cmd.Wait()
				return "opened in the editor", nil
			}
		case tabs != nil:
			argv = append(argv, ".")
			run = func() (string, error) {
				return "editor opened in a new tab", tabs.NewTab(context.Background(), dir, argv)
			}
		default:
			cmd := exec.Command(argv[0], append(argv[1:], ".")...)
			cmd.Dir = dir
			return m, tea.ExecProcess(cmd, func(err error) tea.Msg { return actionMsg{err: err} })
		}
	}
	m.actionBusy = true
	return m, func() tea.Msg {
		text, err := run()
		return actionMsg{text, err}
	}
}
