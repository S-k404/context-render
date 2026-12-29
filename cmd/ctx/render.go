package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image/png"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"context-render/internal/config"
	"context-render/internal/live"
	"context-render/internal/project"
	"context-render/internal/render"
	"context-render/internal/sanitize"
	"context-render/internal/scene3d"
	"context-render/internal/stage"
	"context-render/internal/ui"
)

// graphics turns the config's choice into a program option.
func graphics(cfg config.Config) tea.ProgramOption {
	return tea.WithImageProtocol(map[string]tea.ImageProtocol{
		"kitty": tea.ImageProtocolKitty, "iterm2": tea.ImageProtocolITerm2,
		"sixel": tea.ImageProtocolSixel, "blocks": tea.ImageProtocolHalfBlocks,
	}[cfg.Graphics])
}

func renderCmd(args []string, out io.Writer, cfg config.Config) error {
	fs := flag.NewFlagSet("ctx render", flag.ContinueOnError)
	fs.SetOutput(out)
	var (
		model  = fs.String("model", "", "what to show: city, a built-in model, or a 3D file")
		frame  = fs.Bool("frame", false, "print one picture as text and exit")
		cols   = fs.Int("cols", 40, "width in columns (for --frame)")
		rows   = fs.Int("rows", 12, "height in rows (for --frame)")
		file   = fs.String("png", "", "write one picture to this PNG file and exit")
		width  = fs.Int("width", 1200, "width in pixels (for --png)")
		height = fs.Int("height", 800, "height in pixels (for --png)")
		turn   = fs.Float64("turn", 34, "how far the model is turned, in degrees (for one picture)")
		while  = fs.String("while", "", "draw it as if this goes on: serving, busy, waiting or idle, with commas between (for one picture)")
	)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	p := project.Project{Name: filepath.Base(dir), Path: dir}
	options := func(view string) stage.Options {
		opt := ui.StageOptions(p, view)
		if view != "" {
			opt.Models = nil // asked for something else than the project's own model
		} else {
			opt.Override = cfg.Models[p.Name]
		}
		return opt
	}
	if *model != "" && *model != stage.City {
		_, known := scene3d.Builtin(strings.ToLower(*model), scene3d.RGB{})
		if _, err := os.Stat(*model); err == nil && !known { // relative to here, not to the project
			*model, _ = filepath.Abs(*model)
		}
	}

	if *frame || *file != "" {
		st := stage.New(options(*model))
		st.Refresh(context.Background())
		st.Turn(*turn * math.Pi / 180)
		var agents []live.Agent
		for i, w := range strings.Split(*while, ",") {
			switch w {
			case "busy", "waiting", "idle":
				agents = append(agents, live.Agent{Tool: "claude", Status: w, PID: i + 1})
			case "", "serving":
			default:
				return fmt.Errorf("--while %s: it can be serving, busy, waiting or idle", w)
			}
		}
		st.SetLive(agents, slices.Contains(strings.Split(*while, ","), "serving"))
		pic := stage.Picture{W: *cols, H: *rows * 2, Plain: true}
		if *file != "" {
			pic = stage.Picture{W: *width, H: *height}
		}
		if pic.W < 6 || pic.H < 6 || pic.W > 8000 || pic.H > 8000 {
			return errors.New("the picture must be between 6 and 8000 pixels wide and high")
		}
		im := st.Take(pic, time.Now().Add(time.Second)) // after the city has risen
		in, _ := st.Info()
		if in.Problem != "" {
			return errors.New(sanitize.Line(in.Problem))
		}
		if *file != "" {
			f, err := os.Create(*file)
			if err != nil {
				return err
			}
			defer f.Close()
			if err := png.Encode(f, im); err != nil {
				return err
			}
			return f.Close()
		}
		for _, l := range scene3d.HalfBlocks(im) {
			fmt.Fprintln(out, l)
		}
		fmt.Fprintf(out, "%s %s (%s)\n", in.Icon, sanitize.Line(in.Label), sanitize.Line(p.Name))
		return nil
	}

	m := &preview{p: p, options: options, views: []string{*model}, width: 44, height: 18, spin: true}
	m.stage = stage.New(options(*model))
	for _, v := range []string{"", stage.City} {
		if v != *model {
			m.views = append(m.views, v)
		}
	}
	shapes := stage.Shapes(m.stage.Files(context.Background()))
	for _, f := range shapes[:min(len(shapes), 40)] {
		m.views = append(m.views, f.Rel)
	}
	_, err = tea.NewProgram(m, graphics(cfg)).Run()
	if errors.Is(err, tea.ErrInterrupted) {
		return nil
	}
	return err
}

// preview shows one project's model as large as the terminal allows.
type preview struct {
	options       func(view string) stage.Options
	p             project.Project
	stage         *stage.Stage
	views         []string // overrides: "" is what ctx chooses itself
	at            int
	spin          bool
	width, height int
	support       tea.ImageSupportMsg
	frame         tea.Image
	n             int
}

type (
	previewTick  struct{}
	previewFiles struct{ st *stage.Stage }
)

func (m *preview) refresh(after time.Duration) tea.Cmd {
	st := m.stage
	return func() tea.Msg {
		time.Sleep(after)
		st.Refresh(context.Background())
		return previewFiles{st}
	}
}

func previewNext(d time.Duration) tea.Cmd {
	return tea.Tick(max(d, time.Millisecond), func(time.Time) tea.Msg { return previewTick{} })
}

func (m *preview) Init() tea.Cmd {
	return tea.Batch(tea.RequestImageSupport, m.refresh(0), previewNext(0))
}

func (m *preview) box() (cols, rows int) { return max(m.width, 6), max(m.height-3, 3) }

func (m *preview) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.ImageSupportMsg:
		m.support = msg
	case previewFiles:
		if msg.st == m.stage {
			return m, m.refresh(2 * time.Second)
		}
	case previewTick:
		at := time.Now()
		if m.support.Protocol != tea.ImageProtocolAuto {
			cols, rows := m.box()
			pic := stage.Picture{W: cols * m.support.CellWidth, H: rows * m.support.CellHeight, Spin: m.spin}
			if m.support.Protocol == tea.ImageProtocolHalfBlocks {
				pic = stage.Picture{W: cols, H: rows * 2, Spin: m.spin, Plain: true}
			}
			for pic.W*pic.H > 1_600_000 {
				pic.W, pic.H = pic.W*3/4, pic.H*3/4
			}
			if im := m.stage.Take(pic, at); im != nil {
				m.n++
				m.frame = tea.Image{Image: im, Key: fmt.Sprint(m.n), Y: 1, Width: cols, Height: rows, Fit: tea.FitStretch}
			}
		}
		return m, previewNext(time.Second/30 - time.Since(at))
	case tea.KeyPressMsg:
		step := 0
		switch msg.String() {
		case "q", "ctrl+c", "esc":
			return m, tea.Quit
		case "p", "space":
			m.spin = !m.spin
		case "right", "n", "l":
			step = 1
		case "left", "h":
			step = len(m.views) - 1
		}
		if step > 0 {
			m.at = (m.at + step) % len(m.views)
			m.stage = stage.New(m.options(m.views[m.at]))
			return m, m.refresh(0)
		}
	}
	return m, nil
}

func (m *preview) View() tea.View {
	_, rows := m.box()
	in, _ := m.stage.Info()
	label := in.Icon + " " + in.Label
	if v := m.views[m.at]; strings.Contains(v, "/") {
		label = in.Icon + " " + path.Clean(v)
	}
	line := func(s string) string { return ansi.Truncate(s, max(m.width-1, 1), "…") }
	v := tea.NewView(line(render.Title.Render(sanitize.Line(m.p.Name))+"  "+render.Dim.Render(sanitize.Line(label))) +
		strings.Repeat("\n", rows+1) +
		line(render.Dim.Render(fmt.Sprintf("←/→ model %d of %d   p pause   q quit", m.at+1, len(m.views)))))
	v.AltScreen = true
	v.WindowTitle = "ctx render: " + sanitize.Line(m.p.Name)
	if m.frame.Image != nil {
		v.Images = []tea.Image{m.frame}
	}
	return v
}
