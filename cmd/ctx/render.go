package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"context-render/internal/config"
	"context-render/internal/project"
	"context-render/internal/render"
	"context-render/internal/scene3d"
)

func renderCmd(args []string, out io.Writer, cfg config.Config) error {
	fs := flag.NewFlagSet("ctx render", flag.ContinueOnError)
	fs.SetOutput(out)
	var (
		modelOverride = fs.String("model", "", "built-in model name or .obj/.stl path")
		singleFrame   = fs.Bool("frame", false, "print one static frame and exit")
		cols          = fs.Int("cols", 40, "viewport width in columns (for --frame)")
		rows          = fs.Int("rows", 12, "viewport height in rows (for --frame)")
		angle         = fs.Float64("angle", 0.55, "rotation angle in radians (for --frame)")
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
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	name := filepath.Base(absDir)
	d := project.Load(absDir)
	ov := *modelOverride
	if ov == "" && len(cfg.Models) > 0 {
		if v, ok := cfg.Models[name]; ok {
			ov = v
		}
	}
	sc := scene3d.Classify(scene3d.Hint{
		Name: name, Path: absDir, Purpose: d.Purpose,
		Readme: d.Readme, Commands: d.Commands, Tree: d.Tree, Override: ov,
		Exts: scene3d.ScanExts(absDir),
	})
	if *singleFrame {
		lines := sc.RenderFrame(*cols, *rows, *angle)
		for _, l := range lines {
			fmt.Fprintln(out, l)
		}
		fmt.Fprintf(out, "%s %s (%s)\n", sc.Icon, sc.Label, name)
		return nil
	}

	m := &renderPreviewModel{
		projectName: name,
		purpose:     d.Purpose,
		scene:       sc,
		allModels:   scene3d.BuiltinNames(),
		phase:       *angle,
		width:       44,
		height:      18,
	}
	if i := slices.Index(m.allModels, sc.Kind); i >= 0 {
		m.modelIdx = i
	}
	_, err = tea.NewProgram(m).Run()
	if errors.Is(err, tea.ErrInterrupted) {
		return nil
	}
	return err
}

type renderPreviewModel struct {
	projectName string
	purpose     string
	scene       scene3d.Scene
	allModels   []string
	modelIdx    int
	phase       float64
	paused      bool
	width       int
	height      int
}

type previewTick struct{}

func (m *renderPreviewModel) Init() tea.Cmd {
	return tea.Tick(75*time.Millisecond, func(time.Time) tea.Msg { return previewTick{} })
}

func (m *renderPreviewModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case previewTick:
		if !m.paused {
			m.phase += 0.085
			if m.phase > 2*math.Pi*120 {
				m.phase -= 2 * math.Pi * 120
			}
		}
		return m, tea.Tick(75*time.Millisecond, func(time.Time) tea.Msg { return previewTick{} })
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "ctrl+c", "esc":
			return m, tea.Quit
		case "p", "space":
			m.paused = !m.paused
		case "right", "n", "l":
			m.modelIdx = (m.modelIdx + 1) % len(m.allModels)
			if sc, ok := scene3d.Builtin(m.allModels[m.modelIdx], scene3d.RGB{R: 80, G: 212, B: 245}); ok {
				m.scene = sc
			}
		case "left", "h":
			m.modelIdx = (m.modelIdx - 1 + len(m.allModels)) % len(m.allModels)
			if sc, ok := scene3d.Builtin(m.allModels[m.modelIdx], scene3d.RGB{R: 80, G: 212, B: 245}); ok {
				m.scene = sc
			}
		}
	}
	return m, nil
}

func (m *renderPreviewModel) View() tea.View {
	cols := max(min(m.width-2, 64), 16)
	rows := max(min(m.height-5, 22), 6)
	var b strings.Builder
	b.WriteString(render.Title.Render(m.projectName))
	b.WriteString("  ")
	b.WriteString(render.Dim.Render(m.scene.Icon + " " + m.scene.Label + " (" + m.scene.Kind + ")"))
	b.WriteByte('\n')
	for _, l := range m.scene.RenderFrame(cols, rows, m.phase) {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	if m.purpose != "" {
		b.WriteString(lipgloss.NewStyle().Faint(true).Render(ansi.Truncate(m.purpose, max(m.width-1, 10), "…")))
		b.WriteByte('\n')
	}
	b.WriteString(render.Dim.Render("←/→ switch model   p pause   q quit"))
	v := tea.NewView(b.String())
	v.AltScreen = true
	v.WindowTitle = "ctx render: " + m.projectName
	return v
}
