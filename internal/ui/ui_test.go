package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"context-render/internal/config"
	"context-render/internal/gitinfo"
	"context-render/internal/host"
)

type noHost struct{ host.Adapter }

func setup(t *testing.T, paired bool) (*Model, string) {
	t.Helper()
	root := t.TempDir()
	for _, n := range []string{"alpha", "beta", "a-very-long-project-name-that-does-not-fit-anywhere", "evil\x1b[2Jname"} {
		os.MkdirAll(filepath.Join(root, n), 0o755)
	}
	os.WriteFile(filepath.Join(root, "beta", "README.md"), []byte("# Beta\n\nThe second one.\n"+strings.Repeat("\nline\n", 60)), 0o644)
	o := Options{Config: config.Config{Roots: []string{root}, Width: 42}, Cwd: filepath.Join(root, "alpha")}
	if paired {
		o.Session = &host.Session{Adapter: noHost{}}
	}
	m := New(o)
	m.Update(tea.WindowSizeMsg{Width: 42, Height: 30})
	if paired {
		m.Update(cwdMsg{path: o.Cwd})
	}
	return m, root
}

func press(m *Model, keys ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range keys {
		msg := tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		case "backspace":
			msg = tea.KeyPressMsg{Code: tea.KeyBackspace}
		}
		_, cmd = m.Update(msg)
	}
	return cmd
}

func name(m *Model) string { return filepath.Base(m.selected) }

func TestSelectionModes(t *testing.T) {
	m, root := setup(t, true)
	if !m.follow || name(m) != "alpha" {
		t.Fatal("should follow and start on the current folder:", name(m))
	}
	m.Update(cwdMsg{path: filepath.Join(root, "beta")})
	if name(m) != "beta" {
		t.Fatal("did not follow:", name(m))
	}
	m.Update(cwdMsg{}) // outside every project: keep the selection
	if name(m) != "beta" {
		t.Fatal("lost the selection")
	}
	press(m, "k")
	if m.follow || name(m) != "alpha" {
		t.Fatal("k should switch to manual and move up:", m.follow, name(m))
	}
	m.pollBusy = false
	m.Update(cwdMsg{path: filepath.Join(root, "beta")})
	if name(m) != "alpha" {
		t.Fatal("manual mode followed")
	}
	press(m, "f")
	m.pollBusy = false
	m.Update(cwdMsg{path: filepath.Join(root, "beta")})
	if !m.follow || name(m) != "beta" {
		t.Fatal("f should resume following")
	}
	m.Update(cwdMsg{err: errors.New("gone")})
	if !strings.Contains(ansi.Strip(m.Screen()), "UNPAIRED") {
		t.Error("a lost pair is not shown")
	}
}

func TestStaleResultsAreDropped(t *testing.T) {
	m, root := setup(t, false)
	beta := filepath.Join(root, "beta")
	m.pageBusy, m.gitBusy = true, true
	_, cmd := m.Update(pageMsg{beta, page{width: 41, md: []string{"STALE"}}})
	m.Update(gitMsg{beta, gitinfo.Info{Repo: true, Branch: "stale"}})
	if _, ok := m.pages[beta]; ok || m.git[beta].Branch == "stale" || strings.Contains(m.Screen(), "STALE") {
		t.Fatal("a stale result was used")
	}
	if cmd == nil || !m.pageBusy {
		t.Fatal("the selected project was not loaded next")
	}
}

func TestOnlyOneLoadAtATime(t *testing.T) {
	m, _ := setup(t, false)
	if !m.pageBusy || m.loadPage() != nil || m.loadGit() != nil {
		t.Fatal("loads pile up")
	}
}

func TestFilterAndScroll(t *testing.T) {
	m, root := setup(t, true)
	press(m, "/", "z", "z")
	screen := ansi.Strip(m.Screen())
	if !strings.Contains(screen, "no matches") || !strings.Contains(screen, "/zz") || !strings.Contains(screen, "0/4") || m.follow {
		t.Fatalf("filter:\n%s", screen)
	}
	press(m, "enter")
	if cmd := press(m, "enter"); cmd != nil || m.actionBusy {
		t.Error("enter acted with nothing to act on")
	}
	press(m, "esc")
	press(m, "/", "b", "e", "t", "enter")
	if name(m) != "beta" || len(m.visible()) != 1 {
		t.Fatal("filter did not select:", name(m))
	}
	m.pageBusy = false
	m.Update(m.loadPage()())
	before := m.Screen()
	press(m, "J", "J", "J")
	if m.pageTop != 3 || m.Screen() == before {
		t.Fatal("page did not scroll")
	}
	press(m, "G")
	end := m.pageTop
	press(m, "J")
	if m.pageTop != end || end == 0 {
		t.Fatal("scrolled past the end")
	}
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp, Y: 20})
	if m.pageTop != end-3 {
		t.Fatal("wheel over the page")
	}
	press(m, "esc")
	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, Y: 1})
	if m.selected != m.projects[0].Path || !strings.HasPrefix(m.selected, root) {
		t.Fatal("click:", name(m))
	}
}

func TestScreenNeverOverflows(t *testing.T) {
	for _, paired := range []bool{true, false} {
		for _, w := range []int{8, 24, 30, 42, 60, 200} {
			for _, h := range []int{4, 6, 10, 50} {
				m, _ := setup(t, paired)
				m.Update(tea.WindowSizeMsg{Width: w, Height: h})
				m.pageBusy = false
				if cmd := m.loadPage(); cmd != nil {
					m.Update(cmd())
				}
				for _, filter := range []string{"", strings.Repeat("q", 90)} {
					m.filter, m.filtering = filter, filter != ""
					lines := strings.Split(m.Screen(), "\n")
					if len(lines) > h {
						t.Errorf("%dx%d: %d lines", w, h, len(lines))
					}
					for _, l := range lines {
						if ansi.StringWidth(l) > w {
							t.Errorf("%dx%d: %q is too wide", w, h, ansi.Strip(l))
						}
						if strings.Contains(l, "\x1b[2J") {
							t.Error("a folder name injected an escape sequence")
						}
					}
					foot := ansi.Strip(lines[len(lines)-1])
					want := "q quit"
					if filter != "" {
						want = "esc clear"
					}
					if w >= 24 && !strings.HasSuffix(foot, want) {
						t.Errorf("%dx%d: footer %q", w, h, foot)
					}
				}
			}
		}
	}
}

func TestFitter(t *testing.T) {
	// A host that moves one column per `unit` resize units.
	for _, unit := range []int{1, 4, 8, 9, 18} {
		for _, start := range []int{45, 100, 250} {
			f := &Fitter{Target: 42, PerCol: 8}
			cols, rest := start, 0
			for range 10 {
				n := f.Step(cols)
				if n == 0 {
					break
				}
				rest += n
				cols, rest = cols-rest/unit, rest%unit
			}
			if cols < 40 || cols > 44 || !f.Done() {
				t.Errorf("unit %d from %d ended at %d", unit, start, cols)
			}
		}
	}
	if f := (&Fitter{Target: 42, PerCol: 8}); f.Step(30) != 0 || !f.Done() {
		t.Error("widened a narrow split")
	}
	// No effect, or the wrong direction: stop at once.
	for _, after := range []int{100, 130} {
		f := &Fitter{Target: 42, PerCol: 8}
		if f.Step(100) == 0 || f.Step(after) != 0 {
			t.Errorf("did not give up when the width went to %d", after)
		}
	}
}

func TestEditor(t *testing.T) {
	look := func(c string) (string, error) {
		if c == "code" || c == "vim" {
			return "/bin/" + c, nil
		}
		return "", errors.New("no")
	}
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "EDITOR" {
				return v
			}
			return ""
		}
	}
	for _, c := range []struct {
		conf, env string
		argv      []string
		gui       bool
	}{
		{"", "code -w", []string{"/bin/code"}, true},
		{"", "vim", []string{"/bin/vim"}, false},
		{"hx --flag", "vim", []string{"hx", "--flag"}, false},
		{"", "", []string{"/bin/code"}, true},
	} {
		argv, gui := Editor(c.conf, env(c.env), look)
		if !slices.Equal(argv, c.argv) || gui != c.gui {
			t.Errorf("%+v: got %q %v", c, argv, gui)
		}
	}
}

type tabs struct{ dirs []string }

func (t *tabs) NewTab(_ context.Context, dir string, _ []string) error {
	t.dirs = append(t.dirs, dir)
	return nil
}

func TestUnpairedEnterDoesNothing(t *testing.T) {
	m, root := setup(t, false)
	tb := &tabs{}
	m.tabs = tb
	press(m, "enter")
	if m.actionBusy || !strings.Contains(m.status, "no paired shell") {
		t.Fatal("enter without a pair:", m.status)
	}
	cmd := press(m, "t")
	m.Update(cmd())
	if !slices.Equal(tb.dirs, []string{filepath.Join(root, "alpha")}) {
		t.Fatal("t:", tb.dirs)
	}
}

// An agent can work in another folder than the shell that started it.
func TestAgentsFolderStaysSelected(t *testing.T) {
	m, root := setup(t, true)
	alpha, beta := filepath.Join(root, "alpha"), filepath.Join(root, "beta")
	m.Update(signalMsg{dir: beta, source: "codex"})
	m.Update(cwdMsg{path: alpha})
	if name(m) != "beta" {
		t.Error("went back to the shell's folder although the shell did not move")
	}
	press(m, "f")
	m.Update(cwdMsg{path: alpha})
	if name(m) != "alpha" {
		t.Error("f did not go to the shell's folder")
	}
	m.Update(cwdMsg{path: beta})
	if name(m) != "beta" {
		t.Error("did not follow the shell when it moved")
	}
}

func TestSignalSwitch(t *testing.T) {
	m, root := setup(t, true)
	sigPath := filepath.Join(t.TempDir(), "sig")
	m.signalPath = sigPath

	// Signal file switches selected project without needing manual focus.
	beta := filepath.Join(root, "beta")
	os.WriteFile(sigPath, []byte(beta+"\nclaude\n"), 0o600)
	if msg := m.checkSignal()(); msg != nil {
		m.Update(msg)
	}
	if name(m) != "beta" || !m.follow {
		t.Fatalf("signal switch failed: selected=%q follow=%v", name(m), m.follow)
	}
}
